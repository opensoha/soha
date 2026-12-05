package identityprovider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type captureProxyAudit struct {
	actions []string
}

func (a *captureProxyAudit) Record(_ context.Context, entry domainaudit.Entry) error {
	a.actions = append(a.actions, entry.Action)
	return nil
}

type w5MemoryUsers struct {
	user     domainidentity.User
	roles    []string
	sessions map[string]domainidentity.Session
}

func (m *w5MemoryUsers) GetByID(_ context.Context, _ string) (domainidentity.User, error) {
	return m.user, nil
}
func (m *w5MemoryUsers) GetAuthzState(_ context.Context, _ string) (domainidentity.AuthzState, error) {
	return domainidentity.AuthzState{UserID: m.user.ID, Status: m.user.Status, AuthzVersion: 1}, nil
}
func (m *w5MemoryUsers) ListRoles(_ context.Context, _ string) ([]string, error)    { return m.roles, nil }
func (m *w5MemoryUsers) ListTeams(_ context.Context, _ string) ([]string, error)    { return nil, nil }
func (m *w5MemoryUsers) ListProjects(_ context.Context, _ string) ([]string, error) { return nil, nil }
func (m *w5MemoryUsers) GetAuthSessionByID(_ context.Context, id string) (domainidentity.Session, error) {
	if s, ok := m.sessions[id]; ok {
		return s, nil
	}
	return domainidentity.Session{}, apperrors.ErrNotFound
}
func (m *w5MemoryUsers) RevokeSessionByID(_ context.Context, id string) error {
	if s, ok := m.sessions[id]; ok {
		s.Status = "revoked"
		m.sessions[id] = s
	}
	return nil
}
func (m *w5MemoryUsers) principal() domainidentity.Principal {
	return domainidentity.Principal{
		UserID: m.user.ID, UserName: m.user.DisplayName, Email: m.user.Email, Roles: m.roles,
	}
}

func setupW5ProxyService(t *testing.T, config map[string]any) (*Service, *memoryRepo, *w5MemoryUsers, *captureProxyAudit) {
	t.Helper()
	repo := newMemoryRepo(t)
	repo.provider = domainprovider.Provider{
		ID:            "proxy-w5",
		ApplicationID: "app-w5",
		Name:          "Proxy W5",
		Type:          domainprovider.ProviderTypeProxy,
		Enabled:       true,
		Status:        domainprovider.ProviderStatusEnabled,
		Config:        config,
	}
	repo.app = domainportal.Application{
		ID:         "app-w5",
		Name:       "App W5",
		Status:     domainportal.ApplicationStatusEnabled,
		ProviderID: "proxy-w5",
		LaunchURL:  "https://app.other-domain.test/dashboard",
		Assignments: []domainportal.ApplicationAssignment{
			{SubjectType: "role", SubjectID: "member", Effect: "allow"},
		},
	}
	users := &w5MemoryUsers{
		user: domainidentity.User{
			ID:          "user-w5",
			Username:    "immutable_ada",
			Email:       "ada@example.com",
			DisplayName: "山吹 (Admin Spoof)",
			Status:      "active",
		},
		roles: []string{"member"},
		sessions: map[string]domainidentity.Session{
			"sess-w5": {
				ID:           "sess-w5",
				UserID:       "user-w5",
				Status:       "active",
				AuthzVersion: 1,
				ExpiresAt:    time.Now().UTC().Add(time.Hour),
			},
		},
	}
	audit := &captureProxyAudit{}
	svc := New(repo, users, identityProviderTestPermissions(), audit, "w5-test-encryption-key-32bytes!!")
	svc.SetPublicAccessURL(func() string { return "https://soha.corp.test" })
	return svc, repo, users, audit
}

func TestW5ProxyConfigValidationPSLSkipPathAndDangerousHeaders(t *testing.T) {
	ctx := context.Background()
	svc, _, users, _ := setupW5ProxyService(t, map[string]any{})
	admin := domainidentity.Principal{UserID: users.user.ID, Roles: []string{"admin"}}

	badConfigs := []struct {
		name string
		cfg  map[string]any
	}{
		{name: "reverse_proxy rejected on create", cfg: map[string]any{"mode": domainprovider.ProxyModeReverseProxy, "externalHosts": []string{"app.corp.test"}}},
		{name: "skipAuthPaths root / rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthSingleApp, "externalHosts": []string{"app.corp.test"}, "skipAuthPaths": []string{"/"}}},
		{name: "skipAuthPaths traversal rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthSingleApp, "externalHosts": []string{"app.corp.test"}, "skipAuthPaths": []string{"/public/../admin"}}},
		{name: "dangerous headerMapping Set-Cookie rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthSingleApp, "externalHosts": []string{"app.corp.test"}, "headerMappings": map[string]any{"user": "Set-Cookie"}}},
		{name: "dangerous headerMapping Authorization rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthSingleApp, "externalHosts": []string{"app.corp.test"}, "headerMappings": map[string]any{"email": "Authorization"}}},
		{name: "invalid externalHost URL rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthSingleApp, "externalHosts": []string{"https://evil.test/path"}}},
		{name: "forward_auth_domain missing cookieDomain", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthDomain, "externalHosts": []string{"app.corp.test"}}},
		{name: "cookieDomain public suffix rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthDomain, "cookieDomain": "com", "externalHosts": []string{"app.com"}}},
		{name: "cookieDomain not covering externalHost rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthDomain, "cookieDomain": "corp.test", "externalHosts": []string{"app.other.test"}}},
		{name: "cookieDomain not covering Core AccessURL rejected", cfg: map[string]any{"mode": domainprovider.ProxyModeForwardAuthDomain, "cookieDomain": "other.test", "externalHosts": []string{"app.other.test"}}},
	}

	for _, tc := range badConfigs {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.CreateProvider(ctx, admin, domainprovider.ProviderInput{
				ApplicationID: "app-new", Name: tc.name, Type: domainprovider.ProviderTypeProxy, Enabled: true, Config: tc.cfg,
			})
			if !errors.Is(err, apperrors.ErrInvalidArgument) {
				t.Fatalf("CreateProvider(%s) err = %v, want ErrInvalidArgument", tc.name, err)
			}
		})
	}

	// Valid forward_auth_domain covering both soha.corp.test and app.corp.test succeeds and strips allowPrivateUpstream.
	created, err := svc.CreateProvider(ctx, admin, domainprovider.ProviderInput{
		ApplicationID: "app-ok", Name: "Domain Proxy", Type: domainprovider.ProviderTypeProxy, Enabled: true,
		Config: map[string]any{
			"mode":                 domainprovider.ProxyModeForwardAuthDomain,
			"cookieDomain":         "corp.test",
			"externalHosts":        []string{"app.corp.test"},
			"skipAuthPaths":        []string{"/healthz"},
			"allowPrivateUpstream": true,
		},
	})
	if err != nil {
		t.Fatalf("valid forward_auth_domain CreateProvider err = %v", err)
	}
	if _, leaked := created.Config["allowPrivateUpstream"]; leaked {
		t.Fatal("allowPrivateUpstream was not stripped on write")
	}
}

func TestW5SingleAppCrossDomainTicketAEADCookieIdentityHeadersAndRevocation(t *testing.T) {
	ctx := context.Background()
	svc, _, users, audit := setupW5ProxyService(t, map[string]any{
		"mode":          domainprovider.ProxyModeForwardAuthSingleApp,
		"externalHosts": []string{"app.other-domain.test", "app2.other-domain.test"},
		"skipAuthPaths": []string{"/public"},
	})
	principal := users.principal()
	accessCtx := domainidentity.AccessContext{SessionID: "sess-w5"}

	// Path traversal rejected fail-closed before skipAuthPaths evaluation!
	for _, badPath := range []string{"/public/../admin", "/public/%2e%2e/admin", "/public;v=1/admin", "/public\\admin"} {
		if _, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
			ProviderID:  "proxy-w5",
			RequestHost: "app.other-domain.test",
			RequestPath: badPath,
		}); !errors.Is(err, apperrors.ErrInvalidArgument) {
			t.Fatalf("traversal path %q err = %v, want ErrInvalidArgument", badPath, err)
		}
	}

	// Issue 30s atomic single-use ticket bound to host + state.
	state := "high-entropy-app-domain-state-token-12345"
	issued, err := svc.IssueProxyTicket(ctx, principal, accessCtx, domainprovider.ProxyTicketIssueInput{
		ProviderID: "proxy-w5",
		Host:       "app.other-domain.test",
		ReturnPath: "/secret?tab=1",
		State:      state,
	})
	if err != nil {
		t.Fatalf("IssueProxyTicket() error = %v", err)
	}

	// Wrong host fails exchange (consumes ticket atomically? Wait: check host after consume -> ticket burnt too!).
	issuedBadState, err := svc.IssueProxyTicket(ctx, principal, accessCtx, domainprovider.ProxyTicketIssueInput{
		ProviderID: "proxy-w5", Host: "app.other-domain.test", ReturnPath: "/secret", State: state,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExchangeProxyTicket(ctx, domainprovider.ProxyTicketExchangeInput{
		ProviderID: "proxy-w5", Host: "app.other-domain.test", Ticket: issuedBadState.Ticket, State: "wrong-state", IsHTTPS: true,
	}); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("wrong state exchange err = %v, want ErrUnauthorized", err)
	}

	// Valid exchange produces host-only __Host- AES-256-GCM cookie.
	exchanged, err := svc.ExchangeProxyTicket(ctx, domainprovider.ProxyTicketExchangeInput{
		ProviderID: "proxy-w5",
		Host:       "app.other-domain.test",
		Ticket:     issued.Ticket,
		State:      state,
		IsHTTPS:    true,
	})
	if err != nil {
		t.Fatalf("ExchangeProxyTicket() error = %v", err)
	}
	if !strings.HasPrefix(exchanged.CookieName, "__Host-soha_proxy_") || !strings.HasPrefix(exchanged.CookieValue, "v1.") || exchanged.ReturnPath != "/secret?tab=1" {
		t.Fatalf("unexpected exchanged cookie: %#v", exchanged)
	}

	// Ticket replay rejected!
	if _, err := svc.ExchangeProxyTicket(ctx, domainprovider.ProxyTicketExchangeInput{
		ProviderID: "proxy-w5", Host: "app.other-domain.test", Ticket: issued.Ticket, State: state, IsHTTPS: true,
	}); !errors.Is(err, apperrors.ErrUnauthorized) {
		t.Fatalf("replayed ticket err = %v, want ErrUnauthorized", err)
	}

	// ProxyAuth accepts AEAD cookie on matching host and emits immutable Username + RFC-safe X-Soha-Name, WITHOUT per-allow SQL audit spam!
	audit.actions = nil
	res, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID:       "proxy-w5",
		RequestHost:      "app.other-domain.test",
		RequestPath:      "/secret",
		Method:           "GET",
		OriginalMethod:   "GET",
		HostSessionToken: exchanged.CookieValue,
	})
	if err != nil || res.Decision != domainprovider.ProxyDecisionAllow {
		t.Fatalf("ProxyAuth with AEAD cookie = %#v, err = %v", res, err)
	}
	if res.Headers["X-Soha-User"] != "immutable_ada" {
		t.Fatalf("X-Soha-User = %q, want immutable username immutable_ada", res.Headers["X-Soha-User"])
	}
	if !strings.HasPrefix(res.Headers["X-Soha-Name"], "=?utf-8?b?") {
		t.Fatalf("X-Soha-Name = %q, want RFC-2047 UTF-8 encoded display name", res.Headers["X-Soha-Name"])
	}
	if len(audit.actions) != 0 {
		t.Fatalf("expected zero per-asset proxy.allow audit writes, got %#v", audit.actions)
	}

	// Replaying the AEAD cookie on another host of the SAME provider fails AAD authentication!
	crossHost, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID:       "proxy-w5",
		RequestHost:      "app2.other-domain.test",
		RequestPath:      "/secret",
		HostSessionToken: exchanged.CookieValue,
	})
	if err != nil || crossHost.Decision != domainprovider.ProxyDecisionLogin {
		t.Fatalf("cross-host AEAD cookie replay should require login, got %#v, %v", crossHost, err)
	}

	// Logout revokes JTI in identity_proxy_revoked_jtis -> subsequent ProxyAuth immediately rejects cookie!
	logoutRes, err := svc.RevokeProxySession(ctx, domainprovider.ProxyLogoutInput{
		ProviderID:       "proxy-w5",
		RequestHost:      "app.other-domain.test",
		HostSessionToken: exchanged.CookieValue,
		ReturnTo:         "https://app.other-domain.test/goodbye",
		IsHTTPS:          true,
	})
	if err != nil || !logoutRes.Revoked || logoutRes.RedirectURL != "https://app.other-domain.test/goodbye" {
		t.Fatalf("RevokeProxySession() = %#v, err = %v", logoutRes, err)
	}
	afterLogout, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID:       "proxy-w5",
		RequestHost:      "app.other-domain.test",
		RequestPath:      "/secret",
		HostSessionToken: exchanged.CookieValue,
	})
	if err != nil || afterLogout.Decision != domainprovider.ProxyDecisionLogin {
		t.Fatalf("revoked AEAD cookie was still accepted: %#v, %v", afterLogout, err)
	}
}

func TestW5ProxyCORSPreflightAndNonBrowserDetection(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, _ := setupW5ProxyService(t, map[string]any{
		"mode":          domainprovider.ProxyModeForwardAuthSingleApp,
		"externalHosts": []string{"api.other.test"},
	})

	// OPTIONS preflight denied (401, not 302) by default when allowCorsPreflight is false.
	res, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID: "proxy-w5", RequestHost: "api.other.test", RequestPath: "/v1/items",
		OriginalMethod: "OPTIONS", Origin: "https://spa.other.test", AccessControlRequestMethod: "POST",
	})
	if err != nil || res.Decision != domainprovider.ProxyDecisionLogin || res.BrowserNavigation {
		t.Fatalf("default OPTIONS preflight = %#v, %v", res, err)
	}

	// Enable allowCorsPreflight -> allowed without identity headers.
	repo.provider.Config["allowCorsPreflight"] = true
	res2, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID: "proxy-w5", RequestHost: "api.other.test", RequestPath: "/v1/items",
		OriginalMethod: "OPTIONS", Origin: "https://spa.other.test", AccessControlRequestMethod: "POST",
	})
	if err != nil || res2.Decision != domainprovider.ProxyDecisionAllow || !res2.CORSPreflightAllowed || len(res2.Headers) != 0 {
		t.Fatalf("enabled OPTIONS preflight = %#v, %v", res2, err)
	}

	// XHR GET / POST are marked non-browser so handler returns 401 instead of 302 HTML.
	xhrRes, err := svc.ProxyAuth(ctx, domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID: "proxy-w5", RequestHost: "api.other.test", RequestPath: "/v1/items",
		OriginalMethod: "GET", RequestedWith: "XMLHttpRequest",
	})
	if err != nil || xhrRes.BrowserNavigation {
		t.Fatalf("XHR should not be browser navigation: %#v, %v", xhrRes, err)
	}
}
