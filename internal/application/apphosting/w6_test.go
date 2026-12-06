package apphosting_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	appapphosting "github.com/opensoha/soha/internal/application/apphosting"
	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type revokableSessionValidator struct {
	*stubSessionValidator
	revoked map[string]string
}

func (v *revokableSessionValidator) RevokeBrowserSession(_ context.Context, sessionID, expectedUserID string) error {
	if v.revoked == nil {
		v.revoked = make(map[string]string)
	}
	v.revoked[sessionID] = expectedUserID
	v.Set(sessionID, expectedUserID, false, time.Now().UTC().Add(-time.Minute))
	return nil
}

func newW6TestService(t *testing.T, h *testHarness, ring keyring.Ring, revSessions *revokableSessionValidator, perms *stubPermissions) *appapphosting.Service {
	t.Helper()
	svc, err := appapphosting.New(
		h.repo, h.store, h.audience, perms, h.audit,
		appapphosting.WithCredentialEncryptionKeys(ring),
		appapphosting.WithCoreAccessURL(func() string { return "https://soha.example.com" }),
		appapphosting.WithSessionValidator(revSessions),
		appapphosting.WithClock(func() time.Time { return h.now }),
	)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestW6CrossETLDPlusOneSettingsIsolationAndGatewayTokenOverlap(t *testing.T) {
	h := newTestHarness(t)
	ctx := t.Context()

	k1, err := keyring.NewKey("cred-v1", "credential-encryption-secret-v1-32bytes!", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring1, err := keyring.New(k1, nil)
	if err != nil {
		t.Fatal(err)
	}
	revSessions := &revokableSessionValidator{stubSessionValidator: h.sessions}
	perms := &stubPermissions{
		grants: map[string][]string{
			"usr_admin": {appaccess.PermAppHostingAdminManage, appaccess.PermAppHostingAdminView},
			"usr_alice": {appaccess.PermAppHostingAppsPublish, appaccess.PermAppHostingAppsView},
		},
	}
	svc := newW6TestService(t, h, ring1, revSessions, perms)

	if _, err := svc.UpdateSettings(ctx, h.admin, sohaapi.AppHostingSettingsUpdateRequest{
		Enabled: true, AppsDomain: "apps.example.com", PublicScheme: "https", StorageIntegrationID: "int_minio_1",
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("same eTLD+1 UpdateSettings err = %v, want ErrInvalidArgument", err)
	}
	if _, err := svc.UpdateSettings(ctx, h.admin, sohaapi.AppHostingSettingsUpdateRequest{
		Enabled: true, AppsDomain: "apps.example.net", PublicScheme: "https", StorageIntegrationID: "int_minio_1",
	}); err != nil {
		t.Fatalf("distinct eTLD+1 UpdateSettings err = %v", err)
	}

	app, _, err := svc.CreateApp(ctx, h.alice, sohaapi.CreateHostedAppRequest{Name: "Overlap App"})
	if err != nil {
		t.Fatal(err)
	}
	bundle := makeTarGz(t, []tarEntrySpec{{name: "index.html", body: "<html>ok</html>"}})
	if _, err := svc.UploadRevision(ctx, h.alice, app.ID, domainapphosting.UploadRevisionInput{}, bytes.NewReader(bundle)); err != nil {
		t.Fatal(err)
	}

	host := app.DNSLabel + ".apps.example.net"
	rot2, visitorID := assertW6GatewayTokenOverlap(t, ctx, h, svc, host)
	assertW6VisitorIDSurvivesKeyRotation(t, ctx, h, k1, revSessions, perms, rot2, host, visitorID)
	assertW6OfflineProbeAndGatewayRevocation(t, ctx, h, svc, revSessions, rot2, app.ID, host)
}

func assertW6GatewayTokenOverlap(t *testing.T, ctx context.Context, h *testHarness, svc *appapphosting.Service, host string) (string, string) {
	t.Helper()
	rot1, err := svc.RotateGatewayToken(ctx, h.admin, "rot-1")
	if err != nil {
		t.Fatal(err)
	}
	rot2, err := svc.RotateGatewayToken(ctx, h.admin, "rot-2")
	if err != nil {
		t.Fatal(err)
	}
	dec1, err := svc.CheckGatewayAccess(ctx, rot1.Token, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"})
	if err != nil || dec1.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("previous token within 24h overlap = (%#v, %v), want Allow", dec1, err)
	}
	dec2, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"})
	if err != nil || dec2.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("active token = (%#v, %v), want Allow", dec2, err)
	}
	h.now = h.now.Add(24*time.Hour + time.Minute)
	if _, err := svc.CheckGatewayAccess(ctx, rot1.Token, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"}); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("expired previous token err = %v, want ErrUnauthorized", err)
	}
	if dec2After, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"}); err != nil || dec2After.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("active token after overlap expiry = (%#v, %v), want Allow", dec2After, err)
	}
	return rot2.Token, dec1.User.ID
}

func assertW6VisitorIDSurvivesKeyRotation(t *testing.T, ctx context.Context, h *testHarness, k1 keyring.Key, revSessions *revokableSessionValidator, perms *stubPermissions, activeToken, host, wantVisitorID string) {
	t.Helper()
	k2, err := keyring.NewKey("cred-v2", "credential-encryption-secret-v2-32bytes!", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring2, err := keyring.New(k2, []keyring.Key{k1})
	if err != nil {
		t.Fatal(err)
	}
	svcAfter := newW6TestService(t, h, ring2, revSessions, perms)
	decAfter, err := svcAfter.CheckGatewayAccess(ctx, activeToken, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"})
	if err != nil || decAfter.User == nil || decAfter.User.ID != wantVisitorID {
		t.Fatalf("pairwise visitor ID drifted across credential key rotation: %#v vs %q (%v)", decAfter.User, wantVisitorID, err)
	}
}

func assertW6OfflineProbeAndGatewayRevocation(t *testing.T, ctx context.Context, h *testHarness, svc *appapphosting.Service, revSessions *revokableSessionValidator, activeToken, appID, host string) {
	t.Helper()
	if _, err := svc.StartBrowserAuth(ctx, h.alice, domainapphosting.BrowserAuthStartInput{Host: host, SourceSessionID: "sess_alice"}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("empty gatewayState StartBrowserAuth err = %v, want ErrInvalidArgument", err)
	}
	if _, err := svc.TakeOffline(ctx, h.alice, appID, "maintenance"); err != nil {
		t.Fatal(err)
	}
	if unauth, err := svc.CheckGatewayAccess(ctx, activeToken, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host}); err != nil || unauth.Decision != sohaapi.HostedAppAccessDecisionKindUnauthenticated {
		t.Fatalf("unauthenticated probe on offline app = (%#v, %v), want Unauthenticated", unauth, err)
	}
	if authed, err := svc.CheckGatewayAccess(ctx, activeToken, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"}); err != nil || authed.Decision != sohaapi.HostedAppAccessDecisionKindOffline {
		t.Fatalf("authenticated access on offline app = (%#v, %v), want Offline", authed, err)
	}
	if err := svc.RevokeGatewaySession(ctx, activeToken, "sess_alice", "usr_alice"); err != nil {
		t.Fatalf("RevokeGatewaySession err = %v", err)
	}
	if revSessions.revoked["sess_alice"] != "usr_alice" {
		t.Fatalf("expected sess_alice revoked for usr_alice, got %#v", revSessions.revoked)
	}
	if afterRevoke, err := svc.CheckGatewayAccess(ctx, activeToken, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host, UserID: "usr_alice", SessionID: "sess_alice"}); err != nil || afterRevoke.Decision != sohaapi.HostedAppAccessDecisionKindUnauthenticated {
		t.Fatalf("access after RevokeGatewaySession = (%#v, %v), want Unauthenticated", afterRevoke, err)
	}
}
