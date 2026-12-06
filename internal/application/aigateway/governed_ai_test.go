package aigateway

import (
	"context"
	"errors"
	"strings"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestGovernedAICannotSpoofCallerAtApplicationBoundary(t *testing.T) {
	principal := domainidentity.Principal{UserID: "user", GovernedAI: &domainidentity.GovernedAIBinding{Mode: "gateway_only", AIClientID: "codex", SkillID: "k8s-sre"}}
	// No provider is configured: denial must precede any provider or persistence access.
	service := &Service{}
	for _, caller := range [][2]string{{"", ""}, {"other", "k8s-sre"}, {"codex", "other"}} {
		client, skill := caller[0], caller[1]
		_, err := service.InvokeTool(t.Context(), principal, domainaigateway.ToolInvocationRequest{AIClientID: client, SkillID: skill})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("tool call was not rejected: %v", err)
		}
		_, err = service.ReadResource(t.Context(), principal, domainaigateway.ResourceReadRequest{AIClientID: client, SkillID: skill})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("resource read was not rejected: %v", err)
		}
		_, err = service.GetPrompt(t.Context(), principal, domainaigateway.PromptGetRequest{AIClientID: client, SkillID: skill})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("prompt read was not rejected: %v", err)
		}
		_, err = service.ValidateCapabilityPlan(t.Context(), principal, domainaigateway.CapabilityTaskInput{AIClientID: client, SkillID: skill})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("plan was not rejected: %v", err)
		}
		_, err = service.authorizeCapabilityCall(t.Context(), principal, domainaigateway.ToolInvocationRequest{AIClientID: client, SkillID: skill})
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("recovered call was not rejected: %v", err)
		}
	}
	if err := authorizeGovernedAI(principal, "codex", "k8s-sre"); err != nil {
		t.Fatal(err)
	}
	if err := authorizeGovernedAI(domainidentity.Principal{}, "", ""); err != nil {
		t.Fatal("ordinary identity behavior changed")
	}
}

func TestGovernedAIBindingRequiresCurrentRegisteredReferences(t *testing.T) {
	repo := &memoryGatewayRepository{aiClients: map[string]domainaigateway.AIClient{"codex": {ID: "codex", Status: "active"}}}
	service := contractTestService(repo, nil)
	provider := customTestCapabilityProvider()
	service.SetCapabilityProviders(provider)
	principal := testPrincipal("developer")
	for _, entry := range []struct {
		client, skill string
		valid         bool
	}{{"codex", "custom-skill", true}, {"missing", "custom-skill", false}, {"codex", "missing", false}} {
		binding := &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: entry.client, SkillID: entry.skill}
		created, err := service.CreatePersonalAccessToken(t.Context(), principal, domainaigateway.PersonalAccessTokenInput{
			Name:       "governed-test",
			AccessMode: domainidentity.CredentialAccessModeGatewayOnly,
			GovernedAI: binding,
		})
		if entry.valid && (err != nil || created.Value == "") {
			t.Fatalf("registered binding rejected: %v", err)
		}
		if entry.valid && (!strings.HasPrefix(created.Value, domainaigateway.PersonalAccessTokenPrefix) || !strings.HasPrefix(created.Token.TokenPrefix, domainaigateway.PersonalAccessTokenPrefix) || created.Token.AccessMode != domainidentity.CredentialAccessModeGatewayOnly || created.Token.GovernedAI == nil || created.Token.GovernedAI.AIClientID != entry.client || created.Token.GovernedAI.SkillID != entry.skill) {
			t.Fatalf("governed credential did not keep unified PAT prefix and typed binding: %+v", created.Token)
		}
		if !entry.valid && (!errors.Is(err, apperrors.ErrInvalidArgument) || created.Value != "") {
			t.Fatalf("unknown binding minted a credential: %v", err)
		}
	}
	// Legacy metadata.governedAI is explicitly rejected.
	if created, err := service.CreatePersonalAccessToken(t.Context(), principal, domainaigateway.PersonalAccessTokenInput{
		Name:     "legacy-metadata",
		Metadata: map[string]any{"governedAI": map[string]any{"mode": "gateway_only", "aiClientId": "codex", "skillId": "custom-skill"}},
	}); !errors.Is(err, apperrors.ErrInvalidArgument) || created.Value != "" {
		t.Fatalf("legacy metadata.governedAI was accepted: %v", err)
	}
	principal.GovernedAI = &domainidentity.GovernedAIBinding{Mode: "gateway_only", AIClientID: "codex", SkillID: "custom-skill"}
	if err := service.authorizeGovernedAICaller(t.Context(), principal, "codex", "custom-skill"); err != nil {
		t.Fatal(err)
	}
	repo.aiClients["codex"] = domainaigateway.AIClient{ID: "codex", Status: "disabled"}
	if _, err := service.Capabilities(t.Context(), principal, domainaigateway.ManifestRequest{AIClientID: "codex", SkillID: "custom-skill"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("disabled client retained discovery: %v", err)
	}
	if _, err := service.authorizeCapabilityCall(t.Context(), principal, domainaigateway.ToolInvocationRequest{AIClientID: "codex", SkillID: "custom-skill"}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("disabled client retained asynchronous execution: %v", err)
	}
}

func TestGovernedAISkillCeilingCannotBeWidenedByMissingBindings(t *testing.T) {
	repo := &memoryGatewayRepository{aiClients: map[string]domainaigateway.AIClient{"codex": {ID: "codex", Status: "active"}}}
	service := contractTestService(repo, nil)
	provider := customTestCapabilityProvider()
	calls := 0
	provider.invoke = func(context.Context, domainidentity.Principal, domainaigateway.ToolCapability, map[string]any) (any, map[string]any, error) {
		calls++
		return map[string]any{"ok": true}, nil, nil
	}
	service.SetCapabilityProviders(provider)
	principal := testPrincipal("developer")
	principal.GovernedAI = &domainidentity.GovernedAIBinding{Mode: "gateway_only", AIClientID: "codex", SkillID: "custom-skill"}
	manifest, err := service.Capabilities(t.Context(), principal, domainaigateway.ManifestRequest{AIClientID: "codex", SkillID: "custom-skill"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range manifest.Tools {
		if tool.Name != "custom.echo" {
			t.Fatalf("catalog escaped bound skill: %s", tool.Name)
		}
	}
	if len(manifest.Tools) != 1 {
		t.Fatal("bound catalog lost its authorized capability")
	}
	_, err = service.InvokeTool(t.Context(), principal, domainaigateway.ToolInvocationRequest{ToolName: "custom.blocked", AIClientID: "codex", SkillID: "custom-skill", Input: map[string]any{}})
	if !errors.Is(err, apperrors.ErrAccessDenied) || calls != 0 {
		t.Fatalf("out-of-skill call executed without configured bindings: %v calls=%d", err, calls)
	}
	_, err = service.InvokeTool(t.Context(), principal, domainaigateway.ToolInvocationRequest{ToolName: "custom.echo", AIClientID: "codex", SkillID: "custom-skill", Input: map[string]any{}})
	if err != nil || calls != 1 {
		t.Fatalf("bound capability was not executable: %v calls=%d", err, calls)
	}
	// Ordinary identities continue to use the existing role/grant policy.
	principal.GovernedAI = nil
	principal.PermissionKeys = []string{appaccess.PermAIGatewayInvoke, appaccess.PermAIGatewayView}
	if _, err := service.InvokeTool(t.Context(), principal, domainaigateway.ToolInvocationRequest{ToolName: "custom.blocked", Input: map[string]any{}}); err != nil || calls != 2 {
		t.Fatalf("ordinary credential behavior changed: %v", err)
	}
}

func assertGovernedCredentialLifecycle(t *testing.T, governed bool) {
	t.Helper()
	repo := &memoryGatewayRepository{
		aiClients:       map[string]domainaigateway.AIClient{"codex": {ID: "codex", Status: "active"}},
		serviceAccounts: map[string]domainaigateway.ServiceAccount{"ci": {ID: "ci", Name: "CI", Status: "active", RoleIDs: []string{"developer"}}},
	}
	service := contractTestService(repo, nil)
	if err := service.SetCapabilityProviders(customTestCapabilityProvider()); err != nil {
		t.Fatalf("SetCapabilityProviders: %v", err)
	}
	accessMode := domainidentity.CredentialAccessModeStandard
	var binding *domainidentity.GovernedAIBinding
	if governed {
		accessMode = domainidentity.CredentialAccessModeGatewayOnly
		binding = &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: "custom-skill"}
	}
	personal, err := service.CreatePersonalAccessToken(t.Context(), testPrincipal("developer"), domainaigateway.PersonalAccessTokenInput{Name: "PAT", AccessMode: accessMode, GovernedAI: binding})
	if err != nil || !strings.HasPrefix(personal.Value, domainaigateway.PersonalAccessTokenPrefix) || personal.Token.AccessMode != accessMode {
		t.Fatalf("invalid PAT issuance: %+v %v", personal.Token, err)
	}
	account, err := service.CreateServiceAccountToken(t.Context(), testPrincipal("admin"), "ci", domainaigateway.ServiceAccountTokenInput{Name: "SAT", AccessMode: accessMode, GovernedAI: binding})
	if err != nil || !strings.HasPrefix(account.Value, domainaigateway.ServiceAccountTokenPrefix) || account.Token.AccessMode != accessMode {
		t.Fatalf("invalid SAT issuance: %+v %v", account.Token, err)
	}
	assertRotatedTokenPreservesMode(t, service, repo, personal.Token.ID, account.Token.ID, accessMode, governed)
}

func assertRotatedTokenPreservesMode(t *testing.T, service *Service, repo *memoryGatewayRepository, patID, satID, accessMode string, governed bool) {
	t.Helper()
	rotatedPersonal, err := service.RotatePersonalAccessToken(t.Context(), testPrincipal("developer"), patID, domainaigateway.TokenRotationInput{})
	if err != nil || !strings.HasPrefix(rotatedPersonal.Value, domainaigateway.PersonalAccessTokenPrefix) || rotatedPersonal.Token.AccessMode != accessMode || repo.personalTokens[0].RevokedAt == nil {
		t.Fatalf("PAT rotation lost prefix, mode, or revocation: %+v %v", rotatedPersonal.Token, err)
	}
	if governed && (rotatedPersonal.Token.GovernedAI == nil || rotatedPersonal.Token.GovernedAI.AIClientID != "codex" || rotatedPersonal.Token.GovernedAI.SkillID != "custom-skill") {
		t.Fatalf("PAT rotation lost governedAI binding: %+v", rotatedPersonal.Token)
	}
	rotatedAccount, err := service.RotateServiceAccountToken(t.Context(), testPrincipal("admin"), satID, domainaigateway.TokenRotationInput{})
	if err != nil || !strings.HasPrefix(rotatedAccount.Value, domainaigateway.ServiceAccountTokenPrefix) || rotatedAccount.Token.AccessMode != accessMode || repo.serviceAccountTokens[0].RevokedAt == nil {
		t.Fatalf("SAT rotation lost prefix, mode, or revocation: %+v %v", rotatedAccount.Token, err)
	}
	if governed && (rotatedAccount.Token.GovernedAI == nil || rotatedAccount.Token.GovernedAI.AIClientID != "codex" || rotatedAccount.Token.GovernedAI.SkillID != "custom-skill") {
		t.Fatalf("SAT rotation lost governedAI binding: %+v", rotatedAccount.Token)
	}
}

func TestUnifiedCredentialCreateAndRotationPreserveTypedBindingAndPrefixes(t *testing.T) {
	for _, governed := range []bool{false, true} {
		t.Run(map[bool]string{false: "standard", true: "gateway_only"}[governed], func(t *testing.T) {
			assertGovernedCredentialLifecycle(t, governed)
		})
	}
	service := contractTestService(&memoryGatewayRepository{}, nil)
	if created, err := service.CreatePersonalAccessToken(t.Context(), testPrincipal("developer"), domainaigateway.PersonalAccessTokenInput{Name: "invalid", AccessMode: domainidentity.CredentialAccessModeGatewayOnly}); !errors.Is(err, apperrors.ErrInvalidArgument) || created.Value != "" {
		t.Fatal("gateway_only PAT without governedAI binding was minted")
	}
	if created, err := service.CreateServiceAccountToken(t.Context(), testPrincipal("admin"), "ci", domainaigateway.ServiceAccountTokenInput{Name: "invalid", AccessMode: domainidentity.CredentialAccessModeStandard, GovernedAI: &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: "custom-skill"}}); !errors.Is(err, apperrors.ErrInvalidArgument) || created.Value != "" {
		t.Fatal("standard SAT with governedAI binding was minted")
	}
}

func TestGovernedSkillDeniesBeforeDomainScopeLookup(t *testing.T) {
	repo := &memoryGatewayRepository{aiClients: map[string]domainaigateway.AIClient{"codex": {ID: "codex", Status: "active"}}}
	// No Docker service: resolving the project would fail before the skill gate.
	service := contractTestService(repo, nil)
	principal := testPrincipal("developer")
	principal.GovernedAI = &domainidentity.GovernedAIBinding{Mode: "gateway_only", AIClientID: "codex", SkillID: "compute-sre"}
	call := domainaigateway.ToolInvocationRequest{ToolName: "docker.projects.deploy.trigger", CapabilityVersion: "1", AIClientID: "codex", SkillID: "compute-sre", Input: map[string]any{"projectId": "unavailable", "idempotencyKey": "fixed-attempt"}}
	for _, approval := range []bool{false, true} {
		if _, err := service.invokeTool(t.Context(), principal, call, approval); !errors.Is(err, apperrors.ErrAccessDenied) {
			t.Fatalf("outside-skill call reached domain lookup: %v", err)
		}
	}
	if _, err := service.authorizeCapabilityCall(t.Context(), principal, call); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("outside-skill asynchronous call reached domain lookup: %v", err)
	}
}
