package identity

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	userrepo "github.com/opensoha/soha/internal/repository/user"
)

func TestW7DesktopBrowserHandoffPropagatesOrGuidesMFA(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, repo, principal, _, baseApp := newBrowserHandoffTestService(t)

	mfaApp := baseApp
	mfaApp.ID = "app-mfa"
	mfaApp.Name = "Vault"
	mfaApp.LaunchURL = "https://vault.example.org/login"
	mfaApp.Metadata = map[string]any{
		"accessPolicy": map[string]any{"requireMfa": true},
	}

	// Case 1: Desktop session HAS MFA -> newly minted browser session inherits mfa/amr metadata.
	now := time.Now().UTC()
	authenticatedAt := now.Add(-45 * time.Minute)
	repo.sessionsByID["sess-mfa"] = userrepo.Session{
		ID:              "sess-mfa",
		UserID:          principal.UserID,
		RefreshTokenID:  "ref-mfa",
		ProviderType:    "password",
		Status:          "active",
		ExpiresAt:       now.Add(time.Hour),
		AuthenticatedAt: authenticatedAt,
		AuthzVersion:    1,
		Metadata: map[string]any{
			"mfa":                true,
			"amr":                []any{"mfa", "totp"},
			"mfaAuthenticatedAt": now.Format(time.RFC3339Nano),
		},
	}
	handoff1, err := svc.CreateBrowserHandoff(ctx, principal, domainidentity.AccessContext{
		TokenKind: "session_access", SessionID: "sess-mfa",
	}, mfaApp, "https://soha.example.com")
	if err != nil {
		t.Fatalf("CreateBrowserHandoff(mfa) err = %v", err)
	}
	comp1, authRes1, err := svc.CompleteBrowserHandoff(ctx, handoff1.ID, "https://soha.example.com", "", "")
	if err != nil {
		t.Fatalf("CompleteBrowserHandoff(mfa) err = %v", err)
	}
	if comp1.DestinationURL != "https://vault.example.org/login" {
		t.Fatalf("DestinationURL(mfa) = %q, want original launch URL", comp1.DestinationURL)
	}
	newSess, err := repo.GetAuthSessionByID(ctx, authRes1.Tokens.SessionID)
	if err != nil {
		t.Fatalf("load handed-off browser session err = %v", err)
	}
	if mfaVal, _ := newSess.Metadata["mfa"].(bool); !mfaVal {
		t.Fatalf("expected handed-off browser session to inherit mfa=true, got %#v", newSess.Metadata)
	}
	if !newSess.AuthenticatedAt.Equal(authenticatedAt) ||
		!reflect.DeepEqual(newSess.Metadata["amr"], []any{"mfa", "totp"}) ||
		newSess.Metadata["mfaAuthenticatedAt"] != now.Format(time.RFC3339Nano) {
		t.Fatalf("handoff changed authentication evidence: %v, %#v", newSess.AuthenticatedAt, newSess.Metadata)
	}

	// Case 2: Desktop session does NOT have MFA -> guides DestinationURL to /auth/step-up?return_to=...
	// #nosec G101 -- Test fixture session record, not a real credential.
	repo.sessionsByID["sess-no-mfa"] = userrepo.Session{
		ID:             "sess-no-mfa",
		UserID:         principal.UserID,
		RefreshTokenID: "ref-no-mfa",
		ProviderType:   "password",
		Status:         "active",
		ExpiresAt:      now.Add(time.Hour),
		AuthzVersion:   1,
		Metadata:       map[string]any{},
	}
	handoff2, err := svc.CreateBrowserHandoff(ctx, principal, domainidentity.AccessContext{
		TokenKind: "session_access", SessionID: "sess-no-mfa",
	}, mfaApp, "https://soha.example.com")
	if err != nil {
		t.Fatalf("CreateBrowserHandoff(no-mfa) err = %v", err)
	}
	comp2, _, err := svc.CompleteBrowserHandoff(ctx, handoff2.ID, "https://soha.example.com", "", "")
	if err != nil {
		t.Fatalf("CompleteBrowserHandoff(no-mfa) err = %v", err)
	}
	if !strings.HasPrefix(comp2.DestinationURL, "/auth/step-up?return_to=") {
		t.Fatalf("DestinationURL(no-mfa) = %q, want /auth/step-up?return_to=...", comp2.DestinationURL)
	}
}
