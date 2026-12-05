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

func withGatewayDeliveryApprovalGranted(ctx context.Context) context.Context {
	return context.WithValue(ctx, gatewayDeliveryApprovalGrantedKey{}, true)
}

func gatewayDeliveryApprovalGranted(ctx context.Context) bool {
	granted, _ := ctx.Value(gatewayDeliveryApprovalGrantedKey{}).(bool)
	return granted
}

func isDeliveryEnvironmentApprovalRequest(request domainaigateway.ApprovalRequest) bool {
	return request.ToolName == protectedDeliveryTriggerTool && boolFromAny(request.RelatedIDs["deliveryEnvironmentApprovalRequired"])
}

func (s *Service) deliveryActionRequiresApproval(ctx context.Context, principal domainidentity.Principal, toolName string, input map[string]any) (bool, error) {
	if toolName != protectedDeliveryTriggerTool || s.delivery == nil {
		return false, nil
	}
	applicationID := strings.TrimSpace(firstMapString(input, "applicationId"))
	bindingID := strings.TrimSpace(firstMapString(input, "applicationEnvironmentId"))
	if bindingID == "" {
		return false, nil
	}
	if gate, ok := s.delivery.(DeliveryEnvironmentApprovalGate); ok && applicationID != "" {
		return gate.DeliveryActionRequiresApproval(ctx, principal, applicationID, bindingID)
	}
	detail, err := s.delivery.GetApplicationEnvironmentDetail(ctx, principal, bindingID)
	if err != nil {
		return false, err
	}
	if applicationID != "" && detail.Binding.ApplicationID != "" && detail.Binding.ApplicationID != applicationID {
		return false, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	return detail.RequiresApproval || detail.Binding.ReleasePolicy.RequiresApproval || (detail.Environment != nil && detail.Environment.RequiresApproval), nil
}

func (s *Service) authorizeDeliveryEnvironmentApproval(ctx context.Context, approver domainidentity.Principal, request domainaigateway.ApprovalRequest, action string) error {
	if !isDeliveryEnvironmentApprovalRequest(request) {
		return nil
	}
	if action == "approve" && request.ActorType == "user" && strings.TrimSpace(request.ActorID) != "" && strings.TrimSpace(request.ActorID) == strings.TrimSpace(approver.UserID) {
		return fmt.Errorf("%w: requester cannot self-approve a delivery environment approval request", apperrors.ErrAccessDenied)
	}
	if action != "approve" && action != "reject" {
		return nil
	}
	applicationID := strings.TrimSpace(firstMapString(request.ToolInput, "applicationId"))
	bindingID := strings.TrimSpace(firstNonEmpty(
		firstMapString(request.RelatedIDs, "deliveryApplicationEnvironmentId"),
		firstMapString(request.ToolInput, "applicationEnvironmentId"),
	))
	if gate, ok := s.delivery.(DeliveryEnvironmentApprovalGate); ok {
		return gate.AuthorizeDeliveryEnvironmentApproval(ctx, approver, applicationID, bindingID)
	}
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, approver, appaccess.PermDeliveryApplicationEnvApprove); err != nil {
		return err
	}
	if s.delivery == nil || bindingID == "" {
		return nil
	}
	detail, err := s.delivery.GetApplicationEnvironmentDetail(ctx, approver, bindingID)
	if err != nil {
		return err
	}
	return authorizeDeliveryGatewayApproverRoles(approver, detail.Binding.ReleasePolicy.ApproverRoles)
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
