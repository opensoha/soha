package aigateway

import (
	"context"
	"errors"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type projectCapabilityFixture struct {
	item     domaindocker.Project
	creates  int
	projects map[string]domaindocker.Project
}

func (f *projectCapabilityFixture) CreateProject(_ context.Context, _ domainidentity.Principal, input domaindocker.ProjectInput) (domaindocker.Project, error) {
	f.creates++
	f.item = domaindocker.Project{ID: "project", HostID: input.HostID, Name: input.Name, ComposeContent: input.ComposeContent, EnvContent: input.EnvContent}
	return f.item, nil
}
func (f *projectCapabilityFixture) FindProjectCreation(context.Context, domainidentity.Principal, domaindocker.ProjectInput) (domaindocker.Project, error) {
	if f.creates == 0 {
		return domaindocker.Project{}, apperrors.ErrNotFound
	}
	return f.item, nil
}
func (f *projectCapabilityFixture) GetProject(_ context.Context, _ domainidentity.Principal, id string) (domaindocker.Project, error) {
	if f.projects != nil {
		project, ok := f.projects[id]
		if !ok {
			return domaindocker.Project{}, apperrors.ErrNotFound
		}
		return project, nil
	}
	return f.item, nil
}

func TestAssistantMeshMCPRequiresExplicitProjectGrant(t *testing.T) {
	provider, err := NewDockerProjectCapabilityProvider(&projectCapabilityFixture{projects: map[string]domaindocker.Project{
		"project-a": {ID: "project-a", HostID: "host"}, "project-b": {ID: "project-b", HostID: "host"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	repo := &memoryGatewayRepository{}
	service := newProjectGatewayTestService(repo)
	if err := service.SetCapabilityProviders(provider, BuiltinCapabilityProvider{}); err != nil {
		t.Fatal(err)
	}
	caller := testPrincipal("admin")
	ctx := WithAssistantMeshProjectGrant(t.Context())
	invoke := func(project string, wantAllowed bool) {
		t.Helper()
		result, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
			ToolName: "docker.projects.get", CapabilityVersion: "1", RequestID: "agent:same-run",
			Input: map[string]any{"projectId": project},
		})
		if wantAllowed {
			item, _ := result.Output.(domaindocker.Project)
			if err != nil || item.ID != project {
				t.Fatalf("project %s: allowed grant returned %+v, %v", project, result, err)
			}
		} else if !errors.Is(err, apperrors.ErrAccessDenied) || result.Output != nil {
			t.Fatalf("project %s: missing grant returned %+v, %v", project, result, err)
		}
	}
	invoke("project-a", false)
	repo.toolGrants = []domainaigateway.ToolGrant{{
		ID: "grant", SubjectType: "user", SubjectID: caller.UserID, Effect: "allow", ToolName: "docker.projects.get",
		ResourceScopes: map[string]any{"dockerProject": "*"},
	}}
	invoke("project-a", false)
	repo.toolGrants[0].ResourceScopes["dockerProject"] = "project-a"
	invoke("project-a", true)
	invoke("project-b", false)
	repo.toolGrants = nil
	invoke("project-a", false)
}

func TestAssistantMeshMCPToolGrantRequiresExactReadOnlyToolAndScope(t *testing.T) {
	repo := &memoryGatewayRepository{}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"admin": {
			appaccess.PermAIGatewayInvoke,
			appaccess.PermAIGatewayView,
			appaccess.PermDockerProjectsView,
			appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "create"),
		},
	}}), nil, repo)
	provider, err := NewDockerProjectCapabilityProvider(&projectCapabilityFixture{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetCapabilityProviders(provider, BuiltinCapabilityProvider{}); err != nil {
		t.Fatal(err)
	}
	caller := testPrincipal("admin")

	// Missing grant fails closed for gateway.manifest.read.
	ctx := WithAssistantMeshToolGrant(t.Context(), "gateway.manifest.read")
	if _, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "gateway.manifest.read", RequestID: "mesh-1", Input: map[string]any{},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("missing grant must deny, got %v", err)
	}

	// Wildcard tool grant must NOT authorize Assistant Mesh tool invocation.
	repo.toolGrants = []domainaigateway.ToolGrant{{
		ID: "wild", SubjectType: "user", SubjectID: caller.UserID, Effect: "allow", ToolName: "*",
	}}
	if _, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "gateway.manifest.read", RequestID: "mesh-2", Input: map[string]any{},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("wildcard tool grant must deny, got %v", err)
	}

	// Explicit exact-tool allow grant succeeds for read-only tool.
	repo.toolGrants = []domainaigateway.ToolGrant{{
		ID: "exact-read", SubjectType: "user", SubjectID: caller.UserID, Effect: "allow", ToolName: "gateway.manifest.read",
	}}
	if res, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "gateway.manifest.read", RequestID: "mesh-3", Input: map[string]any{},
	}); err != nil || res.Output == nil {
		t.Fatalf("explicit read-only grant should succeed: %+v, %v", res, err)
	}

	// Tool escalation to another tool fails closed even if granted.
	repo.toolGrants = append(repo.toolGrants, domainaigateway.ToolGrant{
		ID: "create-grant", SubjectType: "user", SubjectID: caller.UserID, Effect: "allow", ToolName: "docker.projects.create",
	})
	if _, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "docker.projects.create", CapabilityVersion: "1", RequestID: "mesh-4",
		Input: map[string]any{"hostId": "host", "name": "api", "composeContent": "services:\n  api:\n    image: nginx\n", "idempotencyKey": "k1"},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("tool escalation must deny, got %v", err)
	}

	// Mutating / approval-required tool is denied even when bound in WithAssistantMeshToolGrant.
	writeCtx := WithAssistantMeshToolGrant(t.Context(), "docker.projects.create")
	if _, err := service.InvokeTool(writeCtx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "docker.projects.create", CapabilityVersion: "1", RequestID: "mesh-5",
		Input: map[string]any{"hostId": "host", "name": "api", "composeContent": "services:\n  api:\n    image: nginx\n", "idempotencyKey": "k2"},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("approval-required write tool must be denied, got %v", err)
	}

	// Policy-forced approval on a read-only tool cannot be bypassed via holdToolInvocation.
	repo.accessPolicies = []domainaigateway.AccessPolicy{{
		ID: "require-approval", Enabled: true, SubjectType: "user", SubjectID: caller.UserID, Effect: "allow",
		ToolPatterns: []string{"gateway.manifest.read"}, ApprovalPolicy: map[string]any{"strategy": "require_approval"},
	}}
	if _, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "gateway.manifest.read", RequestID: "mesh-6", Input: map[string]any{},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("policy-forced approval must be denied without bypassing hold, got %v", err)
	}

	// Case-mismatched tool grant and wildcard namespace/cluster scope grants must be denied.
	repo.accessPolicies = nil
	repo.toolGrants = []domainaigateway.ToolGrant{{
		ID: "upper-grant", SubjectType: "user", SubjectID: caller.UserID, Effect: "allow", ToolName: "GATEWAY.MANIFEST.READ",
	}}
	if _, err := service.InvokeTool(ctx, caller, domainaigateway.ToolInvocationRequest{
		ToolName: "gateway.manifest.read", RequestID: "mesh-7", Input: map[string]any{},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("case-mismatched tool grant must be denied, got %v", err)
	}

	if assistantMeshExplicitScopeMatch(map[string]any{"clusterId": "*"}, map[string]string{"clusterId": "*"}) {
		t.Fatal("literal wildcard requested scope must be rejected")
	}
	if assistantMeshExplicitScopeMatch(map[string]any{"clusterId": "c1", "namespace": "*"}, map[string]string{"clusterId": "c1", "namespace": "default"}) {
		t.Fatal("wildcard namespace scope grant must be rejected")
	}
	if !assistantMeshExplicitScopeMatch(map[string]any{"clusterId": "c1", "namespace": "default"}, map[string]string{"clusterId": "c1", "namespace": "default"}) {
		t.Fatal("exact clusterId and namespace scope grant must be allowed")
	}
}

func TestDockerProjectCapabilityApprovalAndRecovery(t *testing.T) {
	fixture := &projectCapabilityFixture{}
	provider, err := NewDockerProjectCapabilityProvider(fixture)
	if err != nil {
		t.Fatal(err)
	}
	repo := &memoryGatewayRepository{}
	service := newProjectGatewayTestService(repo)
	service.SetCapabilityProviders(provider)
	principal := testPrincipal("admin")
	call := domainaigateway.ToolInvocationRequest{ToolName: "docker.projects.create", CapabilityVersion: "1", Input: map[string]any{"hostId": "host", "name": "api", "composeContent": "services:\n  api:\n    image: old\n", "idempotencyKey": "stable-project-creation"}}
	held, err := service.InvokeTool(context.Background(), principal, call)
	if err != nil || !held.RequiresApproval || fixture.creates != 0 {
		t.Fatalf("approval escaped: %+v %v", held, err)
	}
	approved, err := service.ApproveApprovalRequest(context.Background(), principal, repo.approvalRequests[0].ID, domainaigateway.ApprovalDecisionInput{})
	if err != nil || approved.Invocation == nil || fixture.creates != 1 {
		t.Fatalf("creation missing: %+v %v", approved, err)
	}
	recreated := newProjectGatewayTestService(repo)
	recreated.SetCapabilityProviders(provider)
	recovered, err := recreated.recoverCapabilityCall(context.Background(), principal, call)
	if err != nil || recovered == nil || fixture.creates != 1 {
		t.Fatalf("creation recovery: %+v %v", recovered, err)
	}
	projectProvider, ok := provider.(*dockerProjectCapabilityProvider)
	if !ok {
		t.Fatalf("provider type = %T, want *dockerProjectCapabilityProvider", provider)
	}
	visible, _, err := projectProvider.InvokeTool(context.Background(), principal, provider.Tools()[1], map[string]any{"projectId": "project"})
	project, ok := visible.(domaindocker.Project)
	if err != nil || !ok || project.ComposeContent != "" {
		t.Fatalf("project config exposed: %+v %v", visible, err)
	}
}

func newProjectGatewayTestService(repo *memoryGatewayRepository) *Service {
	return newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{"admin": {appaccess.PermAIGatewayManage, appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView, appaccess.PermDockerProjectsView, appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "create")}}}), nil, repo)
}

func TestDockerProjectPlanBindsCreationDeploymentAndAssessment(t *testing.T) {
	provider, err := NewDockerProjectCapabilityProvider(&projectCapabilityFixture{})
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{"admin": {
		appaccess.PermAIGatewayView, appaccess.PermAIGatewayInvoke,
		appaccess.ManagedActionPermission(appaccess.PermDockerProjectsManage, "create"),
		appaccess.PermDockerProjectsView, appaccess.PermDockerProjectsDeploy,
		appaccess.PermDockerTemplatesView, appaccess.PermDockerServicesView, appaccess.PermDockerOperationsView,
	}}}), nil)
	service.SetCapabilityProviders(provider, BuiltinCapabilityProvider{})
	projectBinding := sohaapi.CapabilityInputBinding{InputPath: "/projectId", StepID: "project", OutputPath: "/id"}
	input := domainaigateway.CapabilityTaskInput{IdempotencyKey: "compose-goal", Plan: domainaigateway.CapabilityPlan{
		Goal: "Create and deploy a Compose project and assess its runtime", VerificationSteps: []string{"assess"},
		Steps: []domainaigateway.CapabilityPlanStep{
			{ID: "project", Call: sohaapi.CapabilityCall{ToolName: "docker.projects.create", CapabilityVersion: "1", Input: map[string]any{"hostId": "host", "name": "api", "composeContent": "services:\n  api:\n    image: nginx\n", "idempotencyKey": "create-project"}}},
			{ID: "preflight", DependsOn: []string{"project"}, Bindings: []sohaapi.CapabilityInputBinding{projectBinding}, Call: sohaapi.CapabilityCall{ToolName: "docker.projects.deploy.plan", CapabilityVersion: "1", Input: map[string]any{}}},
			{ID: "deploy", DependsOn: []string{"project", "preflight"}, Bindings: []sohaapi.CapabilityInputBinding{projectBinding}, Call: sohaapi.CapabilityCall{ToolName: "docker.projects.deploy.trigger", CapabilityVersion: "1", Input: map[string]any{"idempotencyKey": "deploy-project"}}},
			{ID: "receipt", DependsOn: []string{"deploy"}, Bindings: []sohaapi.CapabilityInputBinding{{InputPath: "/operationId", StepID: "deploy", OutputPath: "/id"}}, Call: sohaapi.CapabilityCall{ToolName: "docker.operations.get", CapabilityVersion: "1", Input: map[string]any{}}},
			{ID: "assess", DependsOn: []string{"project", "deploy", "receipt"}, Bindings: []sohaapi.CapabilityInputBinding{projectBinding, {InputPath: "/afterOperationId", StepID: "deploy", OutputPath: "/id"}}, Call: sohaapi.CapabilityCall{ToolName: "docker.projects.runtime.assess", CapabilityVersion: "1", Input: map[string]any{"expectedServices": []string{"api"}}}},
		},
	}}
	validation, err := service.ValidateCapabilityPlan(context.Background(), testPrincipal("admin"), input)
	if err != nil || !validation.Valid {
		t.Fatalf("registered Docker capabilities cannot compose: %+v %v", validation, err)
	}
	completed := map[string]domainaigateway.ToolInvocationResult{"project": {Result: "success", Output: map[string]any{"id": "created-project"}}}
	resolved, err := service.ResolveCapabilityStep(input.Plan.Steps[2], input.Plan, completed)
	if err != nil || resolved.Input["projectId"] != "created-project" {
		t.Fatalf("created project identity did not reach deployment: %+v %v", resolved, err)
	}
}
