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
		"developer":        testGatewayApprovalsPermissions(appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger, appaccess.PermDeliveryApplicationEnvApprove),
		"gateway-only-adm": testGatewayApprovalsPermissions(),
		"release-approver": testGatewayApprovalsPermissions(appaccess.PermDeliveryApplicationEnvApprove),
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
	if req.RelatedIDs["deliveryApplicationId"] != "app-1" || req.RelatedIDs["deliveryApplicationEnvironmentId"] != "binding-prod" {
		t.Fatalf("approval is missing its exact delivery target: %+v", req.RelatedIDs)
	}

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
	for _, test := range []struct{ field, value string }{
		{field: "applicationId", value: "other-app"},
		{field: "applicationEnvironmentId", value: "other-env"},
		{field: "ApplicationEnvironmentId", value: "other-env"},
	} {
		t.Run(test.field, func(t *testing.T) {
			changed := req
			changed.ToolInput = mergeAnyMaps(req.ToolInput, map[string]any{test.field: test.value})
			repo.approvalRequests[0] = changed
			if approve, _ := service.ApprovalDecisionAvailability(t.Context(), supervisor, changed); approve {
				t.Fatal("approval was available for a modified delivery target")
			}
			_, err := service.ApproveApprovalRequest(t.Context(), supervisor, approvalID, domainaigateway.ApprovalDecisionInput{})
			if !errors.Is(err, apperrors.ErrAccessDenied) || delivery.triggered || repo.approvalRequests[0].Status != "pending" {
				t.Fatalf("changed approval target: err=%v triggered=%v status=%s", err, delivery.triggered, repo.approvalRequests[0].Status)
			}
		})
	}
	repo.approvalRequests[0] = req
	decision, err := service.ApproveApprovalRequest(t.Context(), supervisor, approvalID, domainaigateway.ApprovalDecisionInput{Comment: "LGTM for prod"})
	if err != nil {
		t.Fatalf("supervisor approval failed: %v", err)
	}
	if decision.Request.Status != "executed" || !delivery.triggered || !delivery.lastActionInput.ApprovalGranted {
		t.Fatalf("approved delivery trigger did not execute with ApprovalGranted=true: status=%s triggered=%v granted=%v", decision.Request.Status, delivery.triggered, delivery.lastActionInput.ApprovalGranted)
	}
}

func TestDeliveryActionRejectsNoncanonicalInputKeys(t *testing.T) {
	repo := &memoryGatewayRepository{}
	delivery := &approvalRequiredDeliveryStub{fakeDeliveryService: &fakeDeliveryService{}, requiresApproval: true}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"developer": {appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger},
	}}), nil, repo)
	service.SetDeliveryServices(&fakeApplicationService{}, delivery)
	for _, test := range []struct {
		name  string
		input map[string]any
	}{
		{name: "application alias", input: map[string]any{"ApplicationId": "app-1", "applicationEnvironmentId": "prod"}},
		{name: "environment alias", input: map[string]any{"applicationId": "app-1", "ApplicationEnvironmentId": "prod"}},
		{name: "conflicting environments", input: map[string]any{"applicationId": "app-1", "applicationEnvironmentId": "dev", "applicationenvironmentid": "prod"}},
		{name: "duplicate application key", input: map[string]any{"applicationId": "app-1", "applicationID": "app-1", "applicationEnvironmentId": "prod"}},
		{name: "non-string application key", input: map[string]any{"applicationId": 42, "applicationEnvironmentId": "prod"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.input["action"] = "build"
			actor := testPrincipal("developer")
			_, err := service.InvokeTool(t.Context(), actor, domainaigateway.ToolInvocationRequest{ToolName: protectedDeliveryTriggerTool, Input: test.input})
			if !errors.Is(err, apperrors.ErrInvalidArgument) || delivery.triggered || len(repo.approvalRequests) != 0 {
				t.Fatalf("noncanonical delivery input: err=%v triggered=%v approvals=%d", err, delivery.triggered, len(repo.approvalRequests))
			}
			if _, _, err := service.invokeDeliveryRuntimeTool(t.Context(), actor, protectedDeliveryTriggerTool, test.input); !errors.Is(err, apperrors.ErrInvalidArgument) || delivery.triggered {
				t.Fatalf("delivery decoder accepted noncanonical input: err=%v triggered=%v", err, delivery.triggered)
			}
		})
	}
}

func TestDeliveryApprovalGrantIsBoundToRequestAndTarget(t *testing.T) {
	grant := withGatewayDeliveryApprovalGranted(t.Context(), "approval-1", deliveryApprovalTarget{applicationID: "app-1", bindingID: "prod"})
	for _, test := range []struct {
		name, requestID, appID, bindingID string
		want                              bool
	}{
		{name: "approved call", requestID: "approval-1", appID: "app-1", bindingID: "prod", want: true},
		{name: "different approval", requestID: "approval-2", appID: "app-1", bindingID: "prod"},
		{name: "different application", requestID: "approval-1", appID: "app-2", bindingID: "prod"},
		{name: "different environment", requestID: "approval-1", appID: "app-1", bindingID: "dev"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := domainaigateway.WithExecutionAuthorization(grant, domainaigateway.ExecutionAuthorization{
				ApprovalID: test.requestID,
				Call: domainaigateway.ToolInvocationRequest{
					ToolName: protectedDeliveryTriggerTool,
					Input:    map[string]any{"applicationId": test.appID, "applicationEnvironmentId": test.bindingID},
				},
			})
			if got := gatewayDeliveryApprovalGranted(ctx); got != test.want {
				t.Fatalf("delivery approval grant = %t, want %t", got, test.want)
			}
		})
	}
}

func TestDeliveryEnvironmentApprovalRejectsServiceAccountSelfApproval(t *testing.T) {
	permissions := testGatewayApprovalsPermissions(appaccess.PermAIGatewayInvoke, appaccess.PermDeliveryBuildsTrigger, appaccess.PermDeliveryReleasesTrigger, appaccess.PermDeliveryApplicationEnvApprove)
	repo := &memoryGatewayRepository{}
	delivery := &approvalRequiredDeliveryStub{fakeDeliveryService: &fakeDeliveryService{}, requiresApproval: true, approverRoles: []string{"release"}}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{"release": permissions}}), nil, repo)
	service.SetDeliveryServices(&fakeApplicationService{}, delivery)
	requester := domainidentity.Principal{UserID: "service_account:release-bot", AccessTokenID: "sat-requester", Roles: []string{"release"}, PermissionKeys: permissions}
	held, err := service.InvokeTool(t.Context(), requester, domainaigateway.ToolInvocationRequest{
		ToolName: protectedDeliveryTriggerTool,
		Input:    map[string]any{"applicationId": "app-1", "applicationEnvironmentId": "prod", "action": "build"},
	})
	if err != nil || held.Result != "pending_approval" || len(repo.approvalRequests) != 1 {
		t.Fatalf("service account invocation = %+v, err = %v", held, err)
	}
	request := repo.approvalRequests[0]
	if request.ActorType != "service_account" || request.ActorID != "release-bot" || request.ActorTokenID != requester.AccessTokenID {
		t.Fatalf("incorrect requester identity: %s/%s", request.ActorType, request.ActorID)
	}
	sameAccount := requester
	sameAccount.AccessTokenID = "sat-approver"
	if approve, reject := service.ApprovalDecisionAvailability(t.Context(), sameAccount, request); approve || !reject {
		t.Fatalf("same account got approve=%t reject=%t", approve, reject)
	}
	_, err = service.ApproveApprovalRequest(t.Context(), sameAccount, request.ID, domainaigateway.ApprovalDecisionInput{})
	if !errors.Is(err, apperrors.ErrAccessDenied) || delivery.triggered || repo.approvalRequests[0].Status != "pending" {
		t.Fatalf("service account self-approval: err=%v triggered=%v status=%s", err, delivery.triggered, repo.approvalRequests[0].Status)
	}
	user := domainidentity.Principal{UserID: "release-bot", Roles: []string{"release"}}
	if approve, _ := service.ApprovalDecisionAvailability(t.Context(), user, request); !approve {
		t.Fatal("a user with the same plain ID is a different actor")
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
