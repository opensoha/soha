package aigateway

import (
	"context"
	"errors"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type approvalRequiredDeliveryStub struct {
	*fakeDeliveryService
	requiresApproval bool
	approverRoles    []string
	confirmCalled    bool
}

func (s *approvalRequiredDeliveryStub) GetApplicationEnvironmentDetail(_ context.Context, _ domainidentity.Principal, bindingID string) (domaindelivery.ApplicationEnvironmentDetail, error) {
	return domaindelivery.ApplicationEnvironmentDetail{
		Binding: domaincatalog.ApplicationEnvironment{
			ID:            bindingID,
			ApplicationID: "app-1",
			EnvironmentID: "env-prod",
			ReleasePolicy: domaincatalog.ReleasePolicy{
				RequiresApproval: s.requiresApproval,
				ApproverRoles:    s.approverRoles,
			},
		},
		Application:      domainapp.App{ID: "app-1", Name: "Billing", Key: "billing"},
		Environment:      &domaincatalog.Environment{ID: "env-prod", Name: "Production", Key: "prod", RequiresApproval: s.requiresApproval},
		RequiresApproval: s.requiresApproval,
	}, nil
}

func (s *approvalRequiredDeliveryStub) TriggerApplicationDeliveryAction(ctx context.Context, principal domainidentity.Principal, applicationID string, input domaindelivery.ApplicationDeliveryActionInput) (domaindelivery.ApplicationDeliveryActionResult, error) {
	if s.requiresApproval && !input.ApprovalGranted {
		return domaindelivery.ApplicationDeliveryActionResult{}, apperrors.ErrInvalidArgument
	}
	return s.fakeDeliveryService.TriggerApplicationDeliveryAction(ctx, principal, applicationID, input)
}

func (s *approvalRequiredDeliveryStub) ConfirmDeliveryPlan(_ context.Context, _ domainidentity.Principal, planID string) (domaindelivery.DeliveryPlanConfirmResult, error) {
	s.confirmCalled = true
	return domaindelivery.DeliveryPlanConfirmResult{
		Plan: domaindelivery.DeliveryPlan{
			ID:               planID,
			ApplicationID:    "app-1",
			Status:           domaindelivery.DeliveryPlanStatusWaitingApproval,
			RequiresApproval: true,
		},
	}, nil
}

func TestDeliveryActionTriggerOnApprovalRequiredEnvironment(t *testing.T) {
	repo := &memoryGatewayRepository{
		accessPolicies: []domainaigateway.AccessPolicy{
			{
				ID:           "allow-delivery-trigger",
				Enabled:      true,
				SubjectType:  "role",
				SubjectID:    "developer",
				Effect:       "allow",
				ToolPatterns: []string{"delivery.actions.trigger"},
			},
		},
	}
	delivery := &approvalRequiredDeliveryStub{
		fakeDeliveryService: &fakeDeliveryService{workflowRunID: "wf-prod-1"},
		requiresApproval:    true,
		approverRoles:       []string{"release-approver"},
	}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"developer":        {appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger, appaccess.PermAIGatewayApprovalsManage, appaccess.PermDeliveryApplicationEnvApprove},
		"gateway-only-adm": {appaccess.PermAIGatewayApprovalsManage},
		"release-approver": {appaccess.PermAIGatewayApprovalsManage, appaccess.PermDeliveryApplicationEnvApprove},
	}}), nil, repo)
	service.SetDeliveryServices(&fakeApplicationService{}, delivery)
	actor := domainidentity.Principal{UserID: "dev-1", UserName: "Dev", Roles: []string{"developer"}}
	service.identity = approvalPrincipalFunc(func(_ context.Context, id string) (domainidentity.Principal, error) {
		if id != actor.UserID {
			return domainidentity.Principal{}, apperrors.ErrNotFound
		}
		return actor, nil
	})

	// Even with an explicit allow AccessPolicy, an approval-required environment MUST hold for independent approval.
	held, err := service.InvokeTool(t.Context(), actor, domainaigateway.ToolInvocationRequest{
		ToolName: "delivery.actions.trigger",
		Input:    map[string]any{"applicationId": "app-1", "applicationEnvironmentId": "binding-prod", "action": "deploy"},
	})
	if err != nil {
		t.Fatalf("InvokeTool failed: %v", err)
	}
	if held.Result != "pending_approval" || !held.RequiresApproval || delivery.triggered {
		t.Fatalf("approval-required delivery trigger was not held: %+v triggered=%v", held, delivery.triggered)
	}
	if !boolFromAny(held.RelatedIDs["deliveryEnvironmentApprovalRequired"]) {
		t.Fatalf("expected deliveryEnvironmentApprovalRequired marker in relatedIDs: %+v", held.RelatedIDs)
	}
	approvalID := mustMapFieldAs[string](t, held.RelatedIDs, "approvalRequestId")
	req := repo.approvalRequests[0]

	// 1. Self-approval must be denied even if requester has approve permission.
	if approve, _ := service.ApprovalDecisionAvailability(t.Context(), actor, req); approve {
		t.Fatal("requester self-approval should not be available")
	}
	if _, err := service.ApproveApprovalRequest(t.Context(), actor, approvalID, domainaigateway.ApprovalDecisionInput{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("self-approval should fail with ErrAccessDenied, got %v", err)
	}

	// 2. Approver with only ai.gateway.approvals.manage (missing delivery.application_environments.approve) must be denied.
	gatewayAdmin := domainidentity.Principal{UserID: "gw-admin", UserName: "GW Admin", Roles: []string{"gateway-only-adm"}}
	if approve, reject := service.ApprovalDecisionAvailability(t.Context(), gatewayAdmin, req); approve || reject {
		t.Fatalf("gateway-only admin without delivery approve perm got approve=%v reject=%v", approve, reject)
	}
	if _, err := service.ApproveApprovalRequest(t.Context(), gatewayAdmin, approvalID, domainaigateway.ApprovalDecisionInput{}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("gateway-only admin approval should fail with ErrAccessDenied, got %v", err)
	}

	// 3. Supervisor with both ai.gateway.approvals.manage + delivery.application_environments.approve + matching ApproverRole succeeds and passes ApprovalGranted=true.
	supervisor := domainidentity.Principal{UserID: "lead-1", UserName: "Release Lead", Roles: []string{"release-approver"}}
	if approve, reject := service.ApprovalDecisionAvailability(t.Context(), supervisor, req); !approve || !reject {
		t.Fatalf("authorized release lead got approve=%v reject=%v", approve, reject)
	}
	decision, err := service.ApproveApprovalRequest(t.Context(), supervisor, approvalID, domainaigateway.ApprovalDecisionInput{Comment: "LGTM for prod"})
	if err != nil {
		t.Fatalf("supervisor approval failed: %v", err)
	}
	if decision.Request.Status != "executed" || !delivery.triggered || !delivery.lastActionInput.ApprovalGranted {
		t.Fatalf("approved delivery trigger did not execute with ApprovalGranted=true: status=%s triggered=%v granted=%v", decision.Request.Status, delivery.triggered, delivery.lastActionInput.ApprovalGranted)
	}
}

func TestDeliveryPlansConfirmDoesNotDoubleApproveAtGateway(t *testing.T) {
	repo := &memoryGatewayRepository{}
	delivery := &approvalRequiredDeliveryStub{
		fakeDeliveryService: &fakeDeliveryService{},
		requiresApproval:    true,
	}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"developer": {
			appaccess.PermAIGatewayInvoke,
			appaccess.PermDeliveryApplicationsView,
			appaccess.PermDeliveryBuildsTrigger,
			appaccess.PermDeliveryReleasesTrigger,
			appaccess.PermDeliveryWorkflowsTrigger,
		},
	}}), nil, repo)
	service.SetDeliveryServices(&fakeApplicationService{}, delivery)

	res, err := service.InvokeTool(t.Context(), testPrincipal("developer"), domainaigateway.ToolInvocationRequest{
		ToolName: "delivery.plans.confirm",
		Input:    map[string]any{"planId": "plan-prod-1"},
	})
	if err != nil {
		t.Fatalf("delivery.plans.confirm failed: %v", err)
	}
	if res.Result != "success" || res.RequiresApproval || !delivery.confirmCalled || len(repo.approvalRequests) != 0 {
		t.Fatalf("delivery.plans.confirm should hand off directly to domain DeliveryPlan approval without double-approval: res=%+v confirmCalled=%v approvals=%d", res, delivery.confirmCalled, len(repo.approvalRequests))
	}
}
