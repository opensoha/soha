package settings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
)

func TestW4LoginProviderSecretEncryptionMatchingModeAndFrontendRedirectValidation(t *testing.T) {
	ctx := context.Background()
	store := &captureSettingsStore{}
	svc := New(store, appaccess.NewPermissionResolver(settingsPermissionReader{}), nil, nil)
	key, err := keyring.NewKey("k1", "test-credential-encryption-secret-32bytes!", time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := keyring.New(key, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetCredentialEncryptionKeys(ring)
	svc.SetAccessURL(func() string { return "https://soha.example" })

	admin := domainidentity.Principal{UserID: "admin-1", Roles: []string{"admin"}}
	base := domainsettings.LoginProviderSettings{
		ID: "oidc-corp", Name: "Corp OIDC", Type: "oidc", Enabled: true,
		ClientID: "cid", ClientSecret: "super-secret-value",
		Issuer: "https://idp.example", RedirectURL: "https://soha.example/api/v1/auth/login/oidc-corp/callback",
		FrontendRedirectURL: "/login/callback",
		UserMatchingMode:    domainsettings.UserMatchingModeEmailVerifiedLink,
		AllowedSyncRoles:    []string{"viewer"},
		AgentID:             "100001",
	}

	// Reject external untrusted FrontendRedirectURL.
	badRedirect := base
	badRedirect.FrontendRedirectURL = "https://evil.example/steal"
	if _, err := svc.UpdateLoginProvidersSettings(ctx, admin, []domainsettings.LoginProviderSettings{badRedirect}, "", true); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("external FrontendRedirectURL err = %v, want ErrInvalidArgument", err)
	}

	// Reject protocol-relative FrontendRedirectURL.
	protoRel := base
	protoRel.FrontendRedirectURL = "//evil.example/cb"
	if _, err := svc.UpdateLoginProvidersSettings(ctx, admin, []domainsettings.LoginProviderSettings{protoRel}, "", true); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("protocol-relative FrontendRedirectURL err = %v, want ErrInvalidArgument", err)
	}

	// Reject invalid UserMatchingMode.
	badMode := base
	badMode.UserMatchingMode = "email_anything"
	if _, err := svc.UpdateLoginProvidersSettings(ctx, admin, []domainsettings.LoginProviderSettings{badMode}, "", true); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("invalid UserMatchingMode err = %v, want ErrInvalidArgument", err)
	}

	// Same-origin AccessURL FrontendRedirectURL succeeds and encrypts ClientSecret at rest.
	sameOrigin := base
	sameOrigin.FrontendRedirectURL = "https://soha.example/login/callback"
	updated, err := svc.UpdateLoginProvidersSettings(ctx, admin, []domainsettings.LoginProviderSettings{sameOrigin}, "", true)
	if err != nil {
		t.Fatalf("UpdateLoginProvidersSettings() error = %v", err)
	}
	if len(updated.Providers) != 1 || !updated.Providers[0].HasClientSecret {
		t.Fatalf("admin response should set HasClientSecret=true, got %#v", updated.Providers)
	}
	encoded, err := json.Marshal(updated.Providers[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "super-secret-value") || !strings.Contains(string(encoded), `"hasClientSecret":true`) {
		t.Fatalf("JSON serialization leaked secret or omitted hasClientSecret: %s", encoded)
	}

	rawStored := store.values[domainsettings.IdentityLoginProvidersSettingKey].value
	rawList, _ := rawStored["providers"].([]map[string]any)
	storedSecret, _ := rawList[0]["clientSecret"].(string)
	if !secretcrypto.Encrypted(storedSecret) {
		t.Fatalf("stored clientSecret is not encrypted at rest: %q", storedSecret)
	}

	// Runtime resolver transparently decrypts the stored secret.
	resolved, err := svc.ResolveLoginProvider(ctx, "oidc-corp")
	if err != nil {
		t.Fatalf("ResolveLoginProvider() error = %v", err)
	}
	if resolved.ClientSecret != "super-secret-value" || resolved.UserMatchingMode != domainsettings.UserMatchingModeEmailVerifiedLink || resolved.AgentID != "100001" {
		t.Fatalf("resolved provider mismatch: %#v", resolved)
	}

	// Legacy plaintext secret in storage still loads transparently.
	rawList[0]["clientSecret"] = "legacy-plaintext-secret"
	legacyResolved, err := svc.ResolveLoginProvider(ctx, "oidc-corp")
	if err != nil || legacyResolved.ClientSecret != "legacy-plaintext-secret" {
		t.Fatalf("legacy plaintext read = %#v, err = %v", legacyResolved.ClientSecret, err)
	}
}
