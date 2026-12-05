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

	svc, err := appapphosting.New(
		h.repo,
		h.store,
		h.audience,
		perms,
		h.audit,
		appapphosting.WithCredentialEncryptionKeys(ring1),
		appapphosting.WithCoreAccessURL(func() string { return "https://soha.example.com" }),
		appapphosting.WithSessionValidator(revSessions),
		appapphosting.WithClock(func() time.Time { return h.now }),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Same eTLD+1 must be rejected.
	if _, err := svc.UpdateSettings(ctx, h.admin, sohaapi.AppHostingSettingsUpdateRequest{
		Enabled:              true,
		AppsDomain:           "apps.example.com",
		PublicScheme:         "https",
		StorageIntegrationID: "int_minio_1",
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("same eTLD+1 UpdateSettings err = %v, want ErrInvalidArgument", err)
	}

	// Distinct eTLD+1 succeeds.
	if _, err := svc.UpdateSettings(ctx, h.admin, sohaapi.AppHostingSettingsUpdateRequest{
		Enabled:              true,
		AppsDomain:           "apps.example.net",
		PublicScheme:         "https",
		StorageIntegrationID: "int_minio_1",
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

	// Rotate twice: token1 becomes previous token with 24h overlap while token2 is active.
	rot1, err := svc.RotateGatewayToken(ctx, h.admin, "rot-1")
	if err != nil {
		t.Fatal(err)
	}
	rot2, err := svc.RotateGatewayToken(ctx, h.admin, "rot-2")
	if err != nil {
		t.Fatal(err)
	}

	host := app.DNSLabel + ".apps.example.net"
	// Both rot2 (active) and rot1 (previous within 24h) work.
	dec1, err := svc.CheckGatewayAccess(ctx, rot1.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	})
	if err != nil || dec1.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("previous token within 24h overlap = (%#v, %v), want Allow", dec1, err)
	}
	dec2, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	})
	if err != nil || dec2.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("active token = (%#v, %v), want Allow", dec2, err)
	}

	// After 24h overlap expires, rot1 is rejected while rot2 remains valid.
	h.now = h.now.Add(24*time.Hour + time.Minute)
	if _, err := svc.CheckGatewayAccess(ctx, rot1.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	}); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("expired previous token err = %v, want ErrUnauthorized", err)
	}
	if dec2After, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	}); err != nil || dec2After.Decision != sohaapi.HostedAppAccessDecisionKindAllow {
		t.Fatalf("active token after overlap expiry = (%#v, %v), want Allow", dec2After, err)
	}

	// Independent visitor ID secret survives CredentialEncryptionKeys rotation!
	k2, err := keyring.NewKey("cred-v2", "credential-encryption-secret-v2-32bytes!", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring2, err := keyring.New(k2, []keyring.Key{k1})
	if err != nil {
		t.Fatal(err)
	}
	svcAfterKeyRotate, err := appapphosting.New(
		h.repo, h.store, h.audience, perms, h.audit,
		appapphosting.WithCredentialEncryptionKeys(ring2),
		appapphosting.WithSessionValidator(revSessions),
		appapphosting.WithClock(func() time.Time { return h.now }),
	)
	if err != nil {
		t.Fatal(err)
	}
	decAfterRotate, err := svcAfterKeyRotate.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	})
	if err != nil || decAfterRotate.User == nil || decAfterRotate.User.ID != dec1.User.ID {
		t.Fatalf("pairwise visitor ID drifted across credential key rotation: %#v vs %#v (%v)", decAfterRotate.User, dec1.User, err)
	}

	// Empty gatewayState is rejected at StartBrowserAuth.
	if _, err := svc.StartBrowserAuth(ctx, h.alice, domainapphosting.BrowserAuthStartInput{
		Host:            host,
		SourceSessionID: "sess_alice",
	}); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("empty gatewayState StartBrowserAuth err = %v, want ErrInvalidArgument", err)
	}

	// Unauthenticated probe on Offline app must return Unauthenticated (not Offline).
	if _, err := svc.TakeOffline(ctx, h.alice, app.ID, "maintenance"); err != nil {
		t.Fatal(err)
	}
	unauthOffline, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{Host: host})
	if err != nil || unauthOffline.Decision != sohaapi.HostedAppAccessDecisionKindUnauthenticated {
		t.Fatalf("unauthenticated probe on offline app = (%#v, %v), want Unauthenticated", unauthOffline, err)
	}
	authedOffline, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	})
	if err != nil || authedOffline.Decision != sohaapi.HostedAppAccessDecisionKindOffline {
		t.Fatalf("authenticated access on offline app = (%#v, %v), want Offline", authedOffline, err)
	}

	// RevokeGatewaySession revokes the Core browser session.
	if err := svc.RevokeGatewaySession(ctx, rot2.Token, "sess_alice", "usr_alice"); err != nil {
		t.Fatalf("RevokeGatewaySession err = %v", err)
	}
	if revSessions.revoked["sess_alice"] != "usr_alice" {
		t.Fatalf("expected sess_alice revoked for usr_alice, got %#v", revSessions.revoked)
	}
	afterRevoke, err := svc.CheckGatewayAccess(ctx, rot2.Token, sohaapi.HostedAppGatewayAccessCheckRequest{
		Host: host, UserID: "usr_alice", SessionID: "sess_alice",
	})
	if err != nil || afterRevoke.Decision != sohaapi.HostedAppAccessDecisionKindUnauthenticated {
		t.Fatalf("access after RevokeGatewaySession = (%#v, %v), want Unauthenticated", afterRevoke, err)
	}
}
