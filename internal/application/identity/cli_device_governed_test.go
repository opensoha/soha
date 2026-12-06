package identity

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmfa "github.com/opensoha/soha/internal/domain/identitymfa"
	"github.com/opensoha/soha/internal/platform/appconfig"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type memoryCLIStateStore struct {
	*loginMappingUserRepo
	grantsByDevice map[string]domainidentity.CLIGrant
	grantsByHandle map[string]domainidentity.CLIGrant
	grantsByID     map[string]domainidentity.CLIGrant
	refreshes      map[string]domainidentity.CLIRefreshCredential
}

func newMemoryCLIStateStore() *memoryCLIStateStore {
	return &memoryCLIStateStore{
		loginMappingUserRepo: newLoginMappingUserRepo(),
		grantsByDevice:       map[string]domainidentity.CLIGrant{},
		grantsByHandle:       map[string]domainidentity.CLIGrant{},
		grantsByID:           map[string]domainidentity.CLIGrant{},
		refreshes:            map[string]domainidentity.CLIRefreshCredential{},
	}
}

func (s *memoryCLIStateStore) WithinCLITransaction(ctx context.Context, apply func(context.Context) error) error {
	return apply(ctx)
}

func (s *memoryCLIStateStore) CreateCLIGrant(_ context.Context, grant domainidentity.CLIGrant, _, _ int) (bool, error) {
	s.grantsByID[grant.ID] = grant
	s.grantsByDevice[grant.DeviceHash] = grant
	s.grantsByHandle[grant.HandleHash] = grant
	return true, nil
}

func (s *memoryCLIStateStore) GetCLIGrant(_ context.Context, kind, hash string) (domainidentity.CLIGrant, error) {
	if kind == "handle" {
		if grant, ok := s.grantsByHandle[hash]; ok {
			return grant, nil
		}
		return domainidentity.CLIGrant{}, apperrors.ErrNotFound
	}
	if grant, ok := s.grantsByDevice[hash]; ok {
		return grant, nil
	}
	return domainidentity.CLIGrant{}, apperrors.ErrNotFound
}

func (s *memoryCLIStateStore) SaveCLIGrant(_ context.Context, grant domainidentity.CLIGrant) error {
	s.grantsByID[grant.ID] = grant
	s.grantsByDevice[grant.DeviceHash] = grant
	s.grantsByHandle[grant.HandleHash] = grant
	return nil
}

func (s *memoryCLIStateStore) GetCLIRefresh(_ context.Context, hash string) (domainidentity.CLIRefreshCredential, error) {
	if record, ok := s.refreshes[hash]; ok {
		return record, nil
	}
	return domainidentity.CLIRefreshCredential{}, apperrors.ErrNotFound
}

func (s *memoryCLIStateStore) SaveCLIRefresh(_ context.Context, record domainidentity.CLIRefreshCredential) error {
	s.refreshes[record.Hash] = record
	return nil
}

func (s *memoryCLIStateStore) ConsumeCLIBudget(_ context.Context, _ string, _ int, _ time.Duration) (bool, error) {
	return true, nil
}

func (s *memoryCLIStateStore) GetCLIBrowserSession(_ context.Context, id string) (domainidentity.Session, error) {
	session, ok := s.sessionsByID[id]
	if !ok {
		return domainidentity.Session{}, apperrors.ErrNotFound
	}
	return session, nil
}

func (s *memoryCLIStateStore) UpdateCLISession(_ context.Context, id string, expiresAt, lastSeenAt time.Time, authzVersion int64) error {
	session, ok := s.sessionsByID[id]
	if !ok || session.Status != "active" || session.ProviderType != "cli_v2" {
		return apperrors.ErrUnauthorized
	}
	session.ExpiresAt = expiresAt
	session.LastSeenAt = lastSeenAt
	session.AuthzVersion = authzVersion
	s.sessionsByID[id] = session
	return nil
}

func (s *memoryCLIStateStore) ListCLISessionRecords(_ context.Context, userID, _ string, _ int) ([]domainidentity.SessionRecord, error) {
	out := make([]domainidentity.SessionRecord, 0)
	for _, session := range s.sessionsByID {
		if session.UserID != userID || session.ProviderType != "cli_v2" {
			continue
		}
		out = append(out, domainidentity.SessionRecord{
			ID:           session.ID,
			UserID:       session.UserID,
			ProviderType: session.ProviderType,
			Status:       session.Status,
			ExpiresAt:    session.ExpiresAt,
			LastSeenAt:   session.LastSeenAt,
			AccessMode:   session.AccessMode,
			GovernedAI:   domainidentity.CloneGovernedAIBinding(session.GovernedAI),
			Metadata:     session.Metadata,
			CreatedAt:    session.LastSeenAt,
		})
	}
	return out, nil
}

func (s *memoryCLIStateStore) CleanupCLIAuth(context.Context) error { return nil }

func (s *memoryCLIStateStore) ListCredentials(context.Context, string) ([]domainmfa.Credential, error) {
	return nil, nil
}

func (s *memoryCLIStateStore) HasRecentStepUp(context.Context, string, string, time.Time) (bool, error) {
	return true, nil
}

func newGovernedCLIDeviceTestService(t *testing.T, rolePerms []string, validClient, validSkill string) (*Service, *memoryCLIStateStore, domainidentity.Principal, domainidentity.AccessContext) {
	t.Helper()
	store := newMemoryCLIStateStore()
	store.usersByID["user-1"] = domainidentity.User{
		ID:           "user-1",
		Username:     "dev",
		DisplayName:  "Developer",
		Email:        "dev@example.com",
		Status:       "active",
		AuthzVersion: 1,
	}
	if err := store.ReplaceRoleBindings(t.Context(), "user-1", []string{"operator"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	store.sessionsByID["browser-session"] = domainidentity.Session{
		ID:             "browser-session",
		UserID:         "user-1",
		RefreshTokenID: "browser-refresh",
		ProviderType:   "password",
		Status:         "active",
		ExpiresAt:      now.Add(time.Hour),
		LastSeenAt:     now,
		AuthzVersion:   1,
	}
	receiptKey, err := keyring.NewKey("k1", "governed-cli-receipt-test-secret", now, nil)
	if err != nil {
		t.Fatal(err)
	}
	receiptRing, err := keyring.New(receiptKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestServiceWithUserStore(store.loginMappingUserRepo)
	service.cfg.JWT.Secret = "governed-cli-jwt-test-secret"
	service.cfg.CLI = appconfig.CLIAuth{
		Enabled:            true,
		PublicURL:          "https://soha.example",
		DeviceTTL:          10 * time.Minute,
		PollInterval:       5 * time.Second,
		AccessTTL:          15 * time.Minute,
		IdleTTL:            24 * time.Hour,
		AbsoluteTTL:        7 * 24 * time.Hour,
		CreateLimit:        100,
		SourcePendingLimit: 10,
		ActiveGrantLimit:   100,
		SourceAttemptLimit: 100,
		UserAttemptLimit:   100,
	}
	service.cliState = store
	service.cliSessions = store
	service.cliMFA = store
	service.cliReceiptKeys = receiptRing
	service.permissions = appaccess.NewPermissionResolver(&delegatedRolePermissions{keys: rolePerms})
	service.SetGovernedAIBindingValidator(func(_ context.Context, binding *domainidentity.GovernedAIBinding) error {
		if binding == nil || binding.AIClientID != validClient || binding.SkillID != validSkill {
			return apperrors.ErrInvalidArgument
		}
		return nil
	})
	principal := domainidentity.Principal{
		UserID:   "user-1",
		UserName: "Developer",
		Email:    "dev@example.com",
		Roles:    []string{"operator"},
	}
	access := domainidentity.AccessContext{
		TokenKind:   "session_access",
		SubjectType: "user",
		SubjectID:   "user-1",
		SessionID:   "browser-session",
	}
	return service, store, principal, access
}

func pkceChallengeForTest(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func extractHandleFromVerificationURI(t *testing.T, rawURI string) string {
	t.Helper()
	parsed, err := url.Parse(rawURI)
	if err != nil {
		t.Fatalf("parse verificationUri: %v", err)
	}
	values, err := url.ParseQuery(parsed.Fragment)
	if err != nil {
		t.Fatalf("parse verification fragment: %v", err)
	}
	handle := values.Get("handle")
	if handle == "" {
		t.Fatalf("missing handle in verificationUri %q", rawURI)
	}
	return handle
}

func assertGovernedBinding(t *testing.T, label string, binding *domainidentity.GovernedAIBinding) {
	t.Helper()
	if binding == nil || binding.Mode != domainidentity.CredentialAccessModeGatewayOnly || binding.AIClientID != "codex" || binding.SkillID != "soha" {
		t.Fatalf("%s missing governed binding: %+v", label, binding)
	}
}

func assertGovernedCLISessionContinuity(t *testing.T, service *Service, browserPrincipal domainidentity.Principal, browserAccess domainidentity.AccessContext, result domainidentity.AuthResult) {
	t.Helper()
	parsed, parsedAccess, err := service.ParseAccessToken(t.Context(), result.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("ParseAccessToken failed: %v", err)
	}
	assertGovernedBinding(t, "parsed principal", parsed.GovernedAI)

	authCtx, err := service.GetAuthContext(t.Context(), parsed, parsedAccess)
	if err != nil || authCtx.AccessMode != domainidentity.CredentialAccessModeGatewayOnly {
		t.Fatalf("GetAuthContext = (%+v, %v)", authCtx, err)
	}
	assertGovernedBinding(t, "GetAuthContext", authCtx.GovernedAI)

	sessionPage, err := service.ListCLISessions(t.Context(), browserPrincipal, browserAccess, 20, "")
	if err != nil || len(sessionPage.Items) != 1 || sessionPage.Items[0].AccessMode != domainidentity.CredentialAccessModeGatewayOnly {
		t.Fatalf("ListCLISessions = (%+v, %v)", sessionPage, err)
	}
	assertGovernedBinding(t, "ListCLISessions", sessionPage.Items[0].GovernedAI)

	execPrincipal, err := service.CurrentExecutionPrincipal(t.Context(), parsed.UserID, parsed.AccessTokenID)
	if err != nil {
		t.Fatalf("CurrentExecutionPrincipal failed: %v", err)
	}
	assertGovernedBinding(t, "CurrentExecutionPrincipal", execPrincipal.GovernedAI)

	refreshed, err := service.RefreshCLISession(t.Context(), domainidentity.CLIRefreshRequest{
		RefreshToken:     result.Tokens.RefreshToken,
		RefreshRequestID: "22222222-2222-4222-8222-222222222222",
	})
	if err != nil {
		t.Fatalf("RefreshCLISession failed: %v", err)
	}
	assertGovernedBinding(t, "refreshed CLI session", refreshed.User.GovernedAI)
}

func TestGovernedAICLIDeviceFlowEndToEnd(t *testing.T) {
	service, _, browserPrincipal, browserAccess := newGovernedCLIDeviceTestService(
		t, []string{appaccess.PermAIGatewayInvoke, appaccess.PermPlatformPodsExec}, "codex", "soha",
	)
	verifier := strings.Repeat("a", 64)
	binding := &domainidentity.GovernedAIBinding{
		Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: "soha",
	}

	if _, err := service.CreateCLIDeviceAuthorization(t.Context(), domainidentity.CLIDeviceCreate{
		ClientID: "soha-cli", ClientVersion: "0.1.5", DeviceName: "linux-box",
		CodeChallenge: pkceChallengeForTest(verifier), CodeChallengeMethod: "S256",
		AccessMode: domainidentity.CredentialAccessModeGatewayOnly,
		GovernedAI: &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "unknown", SkillID: "soha"},
	}, "127.0.0.1"); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("unknown AI client was accepted: %v", err)
	}
	if _, err := service.CreateCLIDeviceAuthorization(t.Context(), domainidentity.CLIDeviceCreate{
		ClientID: "soha-cli", ClientVersion: "0.1.5", DeviceName: "linux-box",
		CodeChallenge: pkceChallengeForTest(verifier), CodeChallengeMethod: "S256",
		AccessMode: domainidentity.CredentialAccessModeGatewayOnly,
	}, "127.0.0.1"); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("gateway_only without governedAI binding was accepted: %v", err)
	}

	authz, err := service.CreateCLIDeviceAuthorization(t.Context(), domainidentity.CLIDeviceCreate{
		ClientID: "soha-cli", ClientVersion: "0.1.5", DeviceName: "headless-linux",
		CodeChallenge: pkceChallengeForTest(verifier), CodeChallengeMethod: "S256",
		AccessMode: domainidentity.CredentialAccessModeGatewayOnly, GovernedAI: binding,
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateCLIDeviceAuthorization failed: %v", err)
	}
	handle := extractHandleFromVerificationURI(t, authz.VerificationURI)
	confirmation, err := service.InspectCLIDeviceAuthorization(t.Context(), browserPrincipal, browserAccess, "https://soha.example", "127.0.0.1", domainidentity.CLIDeviceInspect{
		VerificationHandle: handle, UserCode: authz.UserCode,
	})
	if err != nil || confirmation.AccessMode != domainidentity.CredentialAccessModeGatewayOnly {
		t.Fatalf("InspectCLIDeviceAuthorization = (%+v, %v)", confirmation, err)
	}
	assertGovernedBinding(t, "confirmation", confirmation.GovernedAI)

	status, err := service.DecideCLIDeviceAuthorization(t.Context(), browserPrincipal, browserAccess, "https://soha.example", "127.0.0.1", domainidentity.CLIDeviceDecision{
		VerificationHandle: handle, UserCode: authz.UserCode, ConfirmationID: confirmation.ConfirmationID, Decision: "approve",
	})
	if err != nil || status.Status != "approved" {
		t.Fatalf("DecideCLIDeviceAuthorization = (%+v, %v)", status, err)
	}
	result, err := service.ExchangeCLIDeviceToken(t.Context(), domainidentity.CLIDeviceTokenRequest{
		DeviceCode: authz.DeviceCode, CodeVerifier: verifier, ClaimRequestID: "11111111-1111-4111-8111-111111111111",
	})
	if err != nil {
		t.Fatalf("ExchangeCLIDeviceToken failed: %v", err)
	}
	assertGovernedBinding(t, "issued CLI auth result", result.User.GovernedAI)
	assertGovernedCLISessionContinuity(t, service, browserPrincipal, browserAccess, result)
}

func TestGovernedAICLIDeviceFlowRequiresGatewayInvokePermission(t *testing.T) {
	service, _, browserPrincipal, browserAccess := newGovernedCLIDeviceTestService(
		t,
		[]string{appaccess.PermPlatformPodsExec},
		"codex",
		"soha",
	)
	verifier := strings.Repeat("b", 64)
	authz, err := service.CreateCLIDeviceAuthorization(t.Context(), domainidentity.CLIDeviceCreate{
		ClientID:            "soha-cli",
		ClientVersion:       "0.1.5",
		DeviceName:          "headless-linux",
		CodeChallenge:       pkceChallengeForTest(verifier),
		CodeChallengeMethod: "S256",
		AccessMode:          domainidentity.CredentialAccessModeGatewayOnly,
		GovernedAI:          &domainidentity.GovernedAIBinding{Mode: domainidentity.CredentialAccessModeGatewayOnly, AIClientID: "codex", SkillID: "soha"},
	}, "127.0.0.1")
	if err != nil {
		t.Fatalf("CreateCLIDeviceAuthorization failed: %v", err)
	}
	handle := extractHandleFromVerificationURI(t, authz.VerificationURI)
	if _, err := service.InspectCLIDeviceAuthorization(t.Context(), browserPrincipal, browserAccess, "https://soha.example", "127.0.0.1", domainidentity.CLIDeviceInspect{
		VerificationHandle: handle,
		UserCode:           authz.UserCode,
	}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("user without ai.gateway.invoke was allowed to inspect governed CLI device grant: %v", err)
	}
}
