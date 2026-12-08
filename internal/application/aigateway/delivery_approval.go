package aigateway

import (
	"context"
	"fmt"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const protectedDeliveryTriggerTool = "delivery.actions.trigger"

type gatewayDeliveryApprovalGrantedKey struct{}

type deliveryApprovalTarget struct {
	applicationID string
	bindingID     string
}

type gatewayDeliveryApprovalGrant struct {
	requestID string
	target    deliveryApprovalTarget
}

func withGatewayDeliveryApprovalGranted(ctx context.Context, requestID string, target deliveryApprovalTarget) context.Context {
	return context.WithValue(ctx, gatewayDeliveryApprovalGrantedKey{}, gatewayDeliveryApprovalGrant{requestID: requestID, target: target})
}

func gatewayDeliveryApprovalGranted(ctx context.Context) bool {
	grant, ok := ctx.Value(gatewayDeliveryApprovalGrantedKey{}).(gatewayDeliveryApprovalGrant)
	if !ok || grant.requestID == "" || grant.target.applicationID == "" || grant.target.bindingID == "" {
		return false
	}
	authorization, ok := domainaigateway.ExecutionAuthorizationFrom(ctx)
	if !ok || authorization.ApprovalID != grant.requestID || authorization.Call.ToolName != protectedDeliveryTriggerTool {
		return false
	}
	target, err := deliveryTargetFromInput(authorization.Call.Input)
	return err == nil && target == grant.target
}

func deliveryTargetFromInput(input map[string]any) (deliveryApprovalTarget, error) {
	// encoding/json accepts case-folded struct keys, including aliases that sort after the canonical key.
	canonicalFields := [...]string{
		"applicationId", "applicationEnvironmentId", "action", "targetId", "targetIds", "buildSourceId",
		"releaseBundleId", "refType", "refName", "repositoryRefs", "imageTag", "releaseName", "containerName",
		"valuesContent", "variables", "buildArgs",
	}
	for key := range input {
		for _, canonical := range canonicalFields {
			if key != canonical && strings.EqualFold(key, canonical) {
				return deliveryApprovalTarget{}, fmt.Errorf("%w: delivery action input must use the canonical field %s", apperrors.ErrInvalidArgument, canonical)
			}
		}
	}
	applicationID, err := deliveryTargetField(input, "applicationId")
	if err != nil {
		return deliveryApprovalTarget{}, err
	}
	bindingID, err := deliveryTargetField(input, "applicationEnvironmentId")
	return deliveryApprovalTarget{applicationID: applicationID, bindingID: bindingID}, err
}

func deliveryTargetField(input map[string]any, key string) (string, error) {
	value, exists := input[key]
	if !exists {
		return "", nil
	}
	field, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%w: delivery action field %s must be a string", apperrors.ErrInvalidArgument, key)
	}
	return strings.TrimSpace(field), nil
}

func isDeliveryEnvironmentApprovalRequest(request domainaigateway.ApprovalRequest) bool {
	return request.ToolName == protectedDeliveryTriggerTool && boolFromAny(request.RelatedIDs["deliveryEnvironmentApprovalRequired"])
}

func (s *Service) deliveryActionRequiresApproval(ctx context.Context, principal domainidentity.Principal, toolName string, input map[string]any) (bool, error) {
	if toolName != protectedDeliveryTriggerTool {
		return false, nil
	}
	target, err := deliveryTargetFromInput(input)
	if err != nil {
		return false, err
	}
	if s.delivery == nil || target.bindingID == "" {
		return false, nil
	}
	if gate, ok := s.delivery.(DeliveryEnvironmentApprovalGate); ok && target.applicationID != "" {
		return gate.DeliveryActionRequiresApproval(ctx, principal, target.applicationID, target.bindingID)
	}
	detail, err := s.delivery.GetApplicationEnvironmentDetail(ctx, principal, target.bindingID)
	if err != nil {
		return false, err
	}
	if target.applicationID != "" && detail.Binding.ApplicationID != "" && detail.Binding.ApplicationID != target.applicationID {
		return false, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	return detail.RequiresApproval || detail.Binding.ReleasePolicy.RequiresApproval || (detail.Environment != nil && detail.Environment.RequiresApproval), nil
}

func (s *Service) authorizeDeliveryEnvironmentApproval(ctx context.Context, approver domainidentity.Principal, request domainaigateway.ApprovalRequest, action string) error {
	if request.ToolName != protectedDeliveryTriggerTool || (action != "approve" && action != "reject") {
		return nil
	}
	target, err := deliveryApprovalRequestTarget(request)
	if err != nil {
		return err
	}
	if !isDeliveryEnvironmentApprovalRequest(request) {
		return nil
	}
	actorType, actorID := gatewaySubject(approver)
	if action == "approve" && request.ActorType == actorType && actorID != "" && strings.TrimSpace(request.ActorID) == actorID {
		return fmt.Errorf("%w: requester cannot self-approve a delivery environment approval request", apperrors.ErrAccessDenied)
	}
	if target.applicationID == "" || target.bindingID == "" {
		return fmt.Errorf("%w: approval request is missing its delivery target", apperrors.ErrAccessDenied)
	}
	if gate, ok := s.delivery.(DeliveryEnvironmentApprovalGate); ok {
		return gate.AuthorizeDeliveryEnvironmentApproval(ctx, approver, target.applicationID, target.bindingID)
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, approver, appaccess.PermDeliveryApplicationEnvApprove); err != nil {
		return err
	}
	if s.delivery == nil {
		return fmt.Errorf("%w: delivery service is not configured", apperrors.ErrServiceUnavailable)
	}
	detail, err := s.delivery.GetApplicationEnvironmentDetail(ctx, approver, target.bindingID)
	if err != nil {
		return err
	}
	if detail.Binding.ApplicationID != "" && detail.Binding.ApplicationID != target.applicationID {
		return fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrAccessDenied)
	}
	return authorizeDeliveryGatewayApproverRoles(approver, detail.Binding.ReleasePolicy.ApproverRoles)
}

func deliveryApprovalRequestTarget(request domainaigateway.ApprovalRequest) (deliveryApprovalTarget, error) {
	target, err := deliveryTargetFromInput(request.ToolInput)
	if err != nil {
		return deliveryApprovalTarget{}, fmt.Errorf("%w: invalid approved delivery input: %v", apperrors.ErrAccessDenied, err)
	}
	for _, field := range []struct {
		key   string
		value string
	}{
		{"deliveryApplicationId", target.applicationID},
		{"deliveryApplicationEnvironmentId", target.bindingID},
	} {
		if stored, exists := request.RelatedIDs[field.key]; exists && stored != field.value {
			return deliveryApprovalTarget{}, fmt.Errorf("%w: approved delivery target changed", apperrors.ErrAccessDenied)
		}
	}
	return target, nil
}

func authorizeDeliveryGatewayApproverRoles(principal domainidentity.Principal, requiredRoles []string) error {
	if len(requiredRoles) == 0 {
		return nil
	}
	for _, required := range requiredRoles {
		for _, role := range principal.Roles {
			if strings.EqualFold(strings.TrimSpace(required), strings.TrimSpace(role)) {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: principal is not assigned an approver role", apperrors.ErrAccessDenied)
}
