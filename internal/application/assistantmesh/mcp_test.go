package assistantmesh

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	gateway "github.com/opensoha/soha/internal/domain/aigateway"
	domain "github.com/opensoha/soha/internal/domain/assistantmesh"
	identity "github.com/opensoha/soha/internal/domain/identity"
	knowledge "github.com/opensoha/soha/internal/domain/knowledge"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type mcpTestStore struct {
	Store
	record domain.Record
}

func (s mcpTestStore) Get(context.Context, string) (domain.Record, error) {
	return s.record, nil
}

type mcpTestUsers struct{}

func (mcpTestUsers) GetByID(_ context.Context, id string) (identity.User, error) {
	return identity.User{ID: id, Status: "active"}, nil
}

type mcpTestGateway struct {
	calls    []gateway.ToolInvocationRequest
	callers  []identity.Principal
	resource string
}

func (m *mcpTestGateway) InvokeTool(_ context.Context, caller identity.Principal, req gateway.ToolInvocationRequest) (gateway.ToolInvocationResult, error) {
	m.calls = append(m.calls, req)
	m.callers = append(m.callers, caller)
	if req.Input["projectId"] != m.resource {
		return gateway.ToolInvocationResult{}, apperrors.ErrAccessDenied
	}
	return gateway.ToolInvocationResult{Output: map[string]any{
		"id": m.resource, "name": "test project", "status": "running", "envContent": "must stay private",
	}}, nil
}

func TestMeshMCPInvokesAsCallerForEachProject(t *testing.T) {
	const projectA = "8a9cca3d-9c7e-437f-ba02-3d9ee4ea323d"
	const projectB = "640fc390-73df-4979-8d97-b8e2bf9a5a79"
	input := domain.AssetInput{Kind: "mcp", Title: "Read project status", Body: "Check the current project status."}
	proposal := mcpProposal{Input: input, Status: "approved", Audience: knowledge.AccessScope{Visibility: "organization"}, Revision: 1}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	target := &mcpTestGateway{resource: projectA}
	service := &MCPService{store: mcpTestStore{record: domain.Record{ID: "proposal", OwnerID: "publisher", Kind: "mcp", Payload: raw}}, gateway: target, users: mcpTestUsers{}}
	caller := identity.Principal{UserID: "caller"}
	req := ActionRequest{ResourceID: projectA, ExpectedDigest: proposal.approvalDigest(), RequestID: "same-request-scope"}
	result, err := service.invoke(context.Background(), caller, "proposal", req)
	if err != nil || result["project"] == nil {
		t.Fatalf("allowed project rejected: %v", err)
	}
	req.ResourceID = projectB
	if _, err := service.invoke(context.Background(), caller, "proposal", req); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("second project must use a separate authorization: %v", err)
	}
	if len(target.calls) != 2 || target.calls[1].Input["projectId"] != projectB || target.callers[1].UserID != caller.UserID || len(target.calls[1].SecretRefs) != 0 {
		t.Fatalf("unexpected invocation context: %+v %+v", target.calls, target.callers)
	}
}

func TestAssistantMeshMCPReviewBindsProposalAudienceAndRound(t *testing.T) {
	f := newFixture(t)
	s := NewMCPService(f.store, f.service.config, f.service.permissions, nil, f.audit, f.service.users)
	author := employee("user-a", "team-1")
	ctx := t.Context()
	asset, err := s.Create(ctx, author, domain.AssetInput{Kind: "mcp", Title: "Read project status", Body: "Read current status."})
	if err != nil {
		t.Fatal(err)
	}
	id, idOK := asset["id"].(string)
	draft, draftOK := asset["draftDigest"].(string)
	if !idOK || !draftOK {
		t.Fatalf("missing asset ID or draft digest: %+v", asset)
	}
	submit := func(scope knowledge.AccessScope) string {
		t.Helper()
		_, err := s.Act(ctx, author, id, "publish", ActionRequest{ExpectedDigest: draft, Audience: scope})
		if err != nil {
			t.Fatal(err)
		}
		rec, err := f.store.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		item, err := decodeMCP(rec)
		if err != nil {
			t.Fatal(err)
		}
		return item.candidateDigest()
	}
	old := submit(knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}})
	if _, err := s.Act(ctx, author, id, "withdraw", ActionRequest{ExpectedDigest: old}); err != nil {
		t.Fatal(err)
	}
	current := submit(knowledge.AccessScope{Visibility: "organization"})
	if _, err := s.Act(ctx, admin(), id, "approve", ActionRequest{ExpectedDigest: old}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale team approval applied to organization: %v", err)
	}
	if _, err := s.Act(ctx, admin(), id, "approve", ActionRequest{ExpectedDigest: current}); err != nil {
		t.Fatal(err)
	}
}

type multiToolTestGateway struct {
	calls   []gateway.ToolInvocationRequest
	callers []identity.Principal
	result  gateway.ToolInvocationResult
	err     error
}

func (m *multiToolTestGateway) InvokeTool(_ context.Context, caller identity.Principal, req gateway.ToolInvocationRequest) (gateway.ToolInvocationResult, error) {
	m.calls = append(m.calls, req)
	m.callers = append(m.callers, caller)
	if m.err != nil {
		return gateway.ToolInvocationResult{}, m.err
	}
	return m.result, nil
}

func TestAssistantMeshMCPPolicyDelegationAndSecurityGuards(t *testing.T) {
	f := newFixture(t)
	gw := &multiToolTestGateway{
		result: gateway.ToolInvocationResult{
			ToolName:  "k8s.namespaces.list",
			RiskLevel: gateway.RiskLevelRead,
			Result:    "success",
			Output:    map[string]any{"items": []string{"default"}, "api_key": "raw-api-key-1234", "note": "Authorization: Bearer secret-token-1234567890"},
		},
	}
	s := NewMCPService(f.store, f.service.config, f.service.permissions, gw, f.audit, f.service.users)
	author := employee("user-a", "team-1")
	caller := employee("user-b", "team-1")

	assertDisallowedMCPToolsRejected(t, s, author)
	id, approved := createAndApproveMCPProposal(t, f, s, author, "k8s.namespaces.list")
	assertMCPInvokeAndRedaction(t, s, gw, caller, id, approved)
	assertMCPFailClosedGuards(t, s, gw, caller, id, approved)
	assertTypedStructOutputRedacted(t, s, gw, caller, id, approved)
	assertInvalidMCPInputsRejected(t, s, author, caller, id, approved)
	assertDirectOnlyToolRejectedForSessionRun(t, f, gw, author, caller)
}

func assertDisallowedMCPToolsRejected(t *testing.T, s *MCPService, author identity.Principal) {
	t.Helper()
	for _, disallowed := range []string{"docker.projects.create", "k8s.pods.exec", "delivery.actions.trigger", "unknown.tool"} {
		if _, err := s.Create(t.Context(), author, domain.AssetInput{Kind: "mcp", Title: "Disallowed", Body: "No writes", ToolName: disallowed}); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("tool %q should be rejected on create, got %v", disallowed, err)
		}
	}
}

func createAndApproveMCPProposal(t *testing.T, f *fixture, s *MCPService, author identity.Principal, toolName string) (string, mcpProposal) {
	t.Helper()
	ctx := t.Context()
	asset, err := s.Create(ctx, author, domain.AssetInput{
		Kind: "mcp", Title: "List cluster namespaces", Body: "Read namespaces via AI Gateway.", ToolName: toolName,
	})
	if err != nil {
		t.Fatalf("create allowlisted mcp proposal: %v", err)
	}
	id, ok := asset["id"].(string)
	if !ok {
		t.Fatalf("missing string id in asset: %+v", asset)
	}
	draftDigest, ok := asset["draftDigest"].(string)
	if !ok {
		t.Fatalf("missing string draftDigest in asset: %+v", asset)
	}
	if _, err := s.Act(ctx, author, id, "publish", ActionRequest{
		ExpectedDigest: draftDigest, Audience: knowledge.AccessScope{Visibility: "teams", Teams: []string{"team-1"}},
	}); err != nil {
		t.Fatalf("publish proposal: %v", err)
	}
	rec, _ := f.store.Get(ctx, id)
	pending, _ := decodeMCP(rec)
	if _, err := s.Act(ctx, admin(), id, "approve", ActionRequest{ExpectedDigest: pending.candidateDigest()}); err != nil {
		t.Fatalf("approve proposal: %v", err)
	}
	rec, _ = f.store.Get(ctx, id)
	approved, _ := decodeMCP(rec)
	return id, approved
}

func assertMCPInvokeAndRedaction(t *testing.T, s *MCPService, gw *multiToolTestGateway, caller identity.Principal, id string, approved mcpProposal) {
	t.Helper()
	ctx := t.Context()
	if _, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(),
		Parameters:     map[string]any{"clusterId": "cluster-1", "extra": "bad"},
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("unknown parameter must fail with invalid argument, got %v", err)
	}

	res, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(),
		Parameters:     map[string]any{"clusterId": "cluster-1"},
		RequestID:      "req-ns-1",
	})
	if err != nil {
		t.Fatalf("invoke allowlisted tool: %v", err)
	}
	if len(gw.calls) != 1 || gw.calls[0].ToolName != "k8s.namespaces.list" || gw.calls[0].Input["clusterId"] != "cluster-1" || gw.callers[0].UserID != caller.UserID || len(gw.calls[0].SecretRefs) != 0 {
		t.Fatalf("unexpected gateway delegation: calls=%+v callers=%+v", gw.calls, gw.callers)
	}
	inv, _ := res["invocation"].(map[string]any)
	summary, _ := inv["outputSummary"].(string)
	if inv["toolName"] != "k8s.namespaces.list" || summary == "" {
		t.Fatalf("missing invocation summary: %+v", res)
	}
	if containsSensitiveToken(summary, "secret-token-1234567890") || containsSensitiveToken(summary, "raw-api-key-1234") {
		t.Fatalf("output summary leaked unredacted secret: %s", summary)
	}
}

func assertMCPFailClosedGuards(t *testing.T, s *MCPService, gw *multiToolTestGateway, caller identity.Principal, id string, approved mcpProposal) {
	t.Helper()
	ctx := t.Context()
	gw.result = gateway.ToolInvocationResult{ToolName: "k8s.namespaces.list", RiskLevel: gateway.RiskLevelRead, RequiresApproval: true, Output: map[string]any{"ok": true}}
	if _, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(), Parameters: map[string]any{"clusterId": "cluster-1"},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("requiresApproval must be rejected fail-closed, got %v", err)
	}

	gw.result = gateway.ToolInvocationResult{ToolName: "k8s.namespaces.list", RiskLevel: gateway.RiskLevelExecute, Output: map[string]any{"ok": true}}
	if _, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(), Parameters: map[string]any{"clusterId": "cluster-1"},
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("non-read risk level must be rejected fail-closed, got %v", err)
	}

	tampered := mcpProposal{
		Input:    domain.AssetInput{Kind: "mcp", Title: "Tampered", Body: "Tampered", ToolName: "k8s.pods.exec"},
		Audience: knowledge.AccessScope{Visibility: "organization"}, Status: "approved", Revision: 1,
	}
	tamperedRaw, _ := json.Marshal(tampered)
	tamperedSvc := &MCPService{
		store:   mcpTestStore{record: domain.Record{ID: "tampered", OwnerID: "publisher", Kind: "mcp", Payload: tamperedRaw}},
		gateway: gw, users: mcpTestUsers{},
	}
	if _, err := tamperedSvc.invoke(ctx, caller, "tampered", ActionRequest{ExpectedDigest: tampered.approvalDigest()}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("tampered disallowed tool must be denied, got %v", err)
	}
}

func assertTypedStructOutputRedacted(t *testing.T, s *MCPService, gw *multiToolTestGateway, caller identity.Principal, id string, approved mcpProposal) {
	t.Helper()
	type nestedCred struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	type typedStructOutput struct {
		Name   string     `json:"name"`
		APIKey string     `json:"apiKey"`
		Creds  nestedCred `json:"creds"`
	}
	gw.result = gateway.ToolInvocationResult{
		ToolName:  "k8s.namespaces.list",
		RiskLevel: gateway.RiskLevelRead,
		Result:    "success",
		//nolint:gosec // synthetic fixture values verifying nested secret-field redaction
		Output: typedStructOutput{Name: "default", APIKey: "struct-apikey-9999", Creds: nestedCred{Token: "struct-token-8888", Password: "struct-password-7777"}},
	}
	structRes, err := s.Act(t.Context(), caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(), Parameters: map[string]any{"clusterId": "cluster-1"},
	})
	if err != nil {
		t.Fatalf("typed struct output invoke failed: %v", err)
	}
	structInv, _ := structRes["invocation"].(map[string]any)
	structSummary, _ := structInv["outputSummary"].(string)
	for _, secret := range []string{"struct-apikey-9999", "struct-token-8888", "struct-password-7777"} {
		if containsSensitiveToken(structSummary, secret) {
			t.Fatalf("typed struct output leaked secret %q: %s", secret, structSummary)
		}
	}
}

func assertInvalidMCPInputsRejected(t *testing.T, s *MCPService, author, caller identity.Principal, id string, approved mcpProposal) {
	t.Helper()
	ctx := t.Context()
	for _, badInput := range []domain.AssetInput{
		{Kind: "mcp", Title: "Smuggled blocker", Body: "ok", BlockerReason: "secret-leak"},
		{Kind: "mcp", Title: "Smuggled status", Body: "ok", WorkStatus: "blocked"},
		{Kind: "mcp", Title: "Smuggled skillRef", Body: "ok", SkillRefSet: true},
	} {
		if _, err := s.Create(ctx, author, badInput); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("smuggled field %+v must be rejected on Create, got %v", badInput, err)
		}
	}
	if _, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(), Parameters: map[string]any{"clusterId": "*"},
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("wildcard clusterId must be rejected, got %v", err)
	}
	if _, err := s.Act(ctx, caller, id, "invoke", ActionRequest{
		ExpectedDigest: approved.approvalDigest(), Parameters: map[string]any{"clusterId": "cluster-1"},
		RequestID: string(make([]byte, 129)),
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("oversized requestId must be rejected, got %v", err)
	}
	if _, err := buildExecutionTasksListInput(ActionRequest{Parameters: map[string]any{"applicationId": "app-1", "environmentId": "env-1"}}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("legacy environmentId param must be rejected, got %v", err)
	}
	if out, err := buildExecutionTasksListInput(ActionRequest{Parameters: map[string]any{"applicationId": "app-1", "applicationEnvironmentId": "env-1"}}); err != nil || out["applicationEnvironmentId"] != "env-1" {
		t.Fatalf("applicationEnvironmentId param should pass: %+v, %v", out, err)
	}
}

func assertDirectOnlyToolRejectedForSessionRun(t *testing.T, f *fixture, gw *multiToolTestGateway, author, caller identity.Principal) {
	t.Helper()
	directOnly := mcpProposal{
		Input:    domain.AssetInput{Kind: "mcp", Title: "Manifest", Body: "Read manifest", ToolName: "gateway.manifest.read"},
		Audience: knowledge.AccessScope{Visibility: "organization"}, Status: "approved", Revision: 1,
	}
	directRaw, _ := json.Marshal(directOnly)
	directSvc := NewMCPService(mcpTestStore{record: domain.Record{ID: "direct-only", OwnerID: author.UserID, Kind: "mcp", Payload: directRaw}}, f.service.config, f.service.permissions, gw, f.audit, f.service.users)
	if _, _, _, err := directSvc.ResolveMCPTool(t.Context(), caller, "direct-only", directOnly.approvalDigest()); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("unversioned direct-only tool must be rejected for session run, got %v", err)
	}
}

func containsSensitiveToken(text, secret string) bool {
	return len(secret) > 0 && len(text) >= len(secret) && func() bool {
		for i := 0; i <= len(text)-len(secret); i++ {
			if text[i:i+len(secret)] == secret {
				return true
			}
		}
		return false
	}()
}
