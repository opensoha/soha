package identity

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"golang.org/x/oauth2"
)

type stubOIDCEphemeralStore struct {
	token domainidentity.EphemeralToken
}

func (s stubOIDCEphemeralStore) CreateEphemeralToken(context.Context, domainidentity.EphemeralToken) error {
	return nil
}

func (s stubOIDCEphemeralStore) GetEphemeralToken(context.Context, string, string) (domainidentity.EphemeralToken, error) {
	return s.token, nil
}

func (s stubOIDCEphemeralStore) ConsumeEphemeralToken(context.Context, string, string) (domainidentity.EphemeralToken, error) {
	return s.token, nil
}

type stubOIDCSettingsReader struct {
	provider domainsettings.LoginProviderSettings
}

func TestFederationHTTPTransportRequiresHTTPS(t *testing.T) {
	for _, target := range []string{"http://example.test/profile", "http://127.0.0.1/profile", "http://[::1]/profile"} {
		t.Run(target, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := newSafeOAuthHTTPClient().Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "must use HTTPS") {
				t.Fatalf("production transport did not reject plaintext before dialing: %v", err)
			}
		})
	}
}

type userInfoTestTransport func(*http.Request) (*http.Response, error)

func (f userInfoTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestOIDCUserInfoRequiresExactNonemptySubject(t *testing.T) {
	const issuer = "https://issuer.example"
	for _, tc := range []struct {
		name, claims string
		accept       bool
	}{
		{"missing", `{"email":"upstream@example.com","email_verified":true}`, false},
		{"blank", `{"sub":" ","email":"upstream@example.com","email_verified":true}`, false},
		{"different", `{"sub":"subject ","email":"upstream@example.com","email_verified":true}`, false},
		{"exact", `{"sub":"subject","email":"upstream@example.com","email_verified":true}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := userInfoTestTransport(func(req *http.Request) (*http.Response, error) {
				body := tc.claims
				if req.URL.Path == "/.well-known/openid-configuration" {
					body = `{"issuer":"https://issuer.example","userinfo_endpoint":"https://issuer.example/userinfo"}`
				}
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(body)),
				}, nil
			})
			svc := &Service{httpClient: &http.Client{Transport: transport}}
			ctx := svc.withOAuthHTTPClient(t.Context())
			provider, err := oidc.NewProvider(ctx, issuer)
			if err != nil {
				t.Fatal(err)
			}
			profile := enrichOIDCProfile(ctx, provider, &oauth2.Token{AccessToken: "test-token"}, domainsettings.LoginProviderSettings{}, oidcProfile{Sub: "subject"})
			if tc.accept && (profile.Email != "upstream@example.com" || !profile.EmailVerified) {
				t.Fatalf("matching UserInfo claims were ignored: %#v", profile)
			}
			if !tc.accept && (profile.Email != "" || profile.EmailVerified || len(profile.Raw) != 0) {
				t.Fatalf("UserInfo claims with an invalid subject were accepted: %#v", profile)
			}
		})
	}
}

func (s stubOIDCSettingsReader) ResolveLoginProviders(context.Context) ([]domainsettings.LoginProviderSettings, string, error) {
	return []domainsettings.LoginProviderSettings{s.provider}, "database", nil
}

func (s stubOIDCSettingsReader) ResolveLoginProvider(context.Context, string) (domainsettings.LoginProviderSettings, error) {
	return s.provider, nil
}

func (s stubOIDCSettingsReader) LocalPasswordLoginEnabled(context.Context) (bool, error) {
	return true, nil
}

func TestOAuthHTTPClientEnforcesBoundedTimeout(t *testing.T) {
	t.Parallel()

	t.Run("default fallback client uses bounded timeout", func(t *testing.T) {
		t.Parallel()
		var zero Service
		client := zero.oauthHTTPClient()
		if client == nil || client.Timeout != defaultOAuthHTTPTimeout {
			t.Fatalf("expected default timeout %s, got %+v", defaultOAuthHTTPTimeout, client)
		}
	})

	t.Run("stalled provider endpoints time out via configured HTTPClient", func(t *testing.T) {
		t.Parallel()
		unblock := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			<-unblock
			w.WriteHeader(http.StatusOK)
		}))
		defer func() {
			close(unblock)
			server.Close()
		}()

		svc := &Service{httpClient: &http.Client{Timeout: 30 * time.Millisecond}}
		provider := domainsettings.LoginProviderSettings{
			ID:           "feishu-test",
			Type:         "feishu",
			ClientID:     "app-id",
			ClientSecret: "secret",
			TokenURL:     server.URL + "/token",
			UserInfoURL:  server.URL + "/userinfo",
		}
		if _, err := svc.exchangeFeishuCode(context.Background(), provider, "auth-code"); err == nil {
			t.Fatal("expected stalled Feishu token exchange to time out")
		}
		if _, err := svc.fetchOAuth2Profile(context.Background(), provider, &oauth2.Token{AccessToken: "tok"}); err == nil {
			t.Fatal("expected stalled OAuth2 profile fetch to time out")
		}
	})
}

func TestOIDCCallbackPropagatesBoundedHTTPClient(t *testing.T) {
	t.Parallel()
	unblock := make(chan struct{})
	var issuerURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 issuerURL,
				"authorization_endpoint": issuerURL + "/authorize",
				"token_endpoint":         issuerURL + "/token",
				"userinfo_endpoint":      issuerURL + "/userinfo",
				"jwks_uri":               issuerURL + "/jwks",
			})
			return
		}
		<-unblock
		w.WriteHeader(http.StatusOK)
	}))
	issuerURL = server.URL
	defer func() {
		close(unblock)
		server.Close()
	}()

	loginProvider := domainsettings.LoginProviderSettings{
		ID:           "oidc-test",
		Type:         "oidc",
		Name:         "OIDC Test",
		Enabled:      true,
		Issuer:       issuerURL,
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		RedirectURL:  "https://console.example.invalid/callback",
	}
	svc := &Service{
		httpClient:    &http.Client{Timeout: 5 * time.Second},
		providerCache: newOIDCProviderCache(),
		ephemeralTokens: stubOIDCEphemeralStore{
			token: domainidentity.EphemeralToken{
				Payload: map[string]any{"providerId": "oidc-test", "nonce": "nonce-1"},
			},
		},
		settings: stubOIDCSettingsReader{provider: loginProvider},
	}
	if _, _, _, err := svc.oidcRuntimeWithProvider(t.Context(), loginProvider); err != nil {
		t.Fatalf("oidc discovery failed before testing the callback timeout: %v", err)
	}
	svc.httpClient = &http.Client{Timeout: 35 * time.Millisecond}

	_, err := svc.handleOIDCCallback(context.Background(), "oidc-test", "state-1", "code-1")
	if err == nil || !strings.Contains(err.Error(), "exchange oidc code") {
		t.Fatalf("expected OIDC token exchange timeout error, got %v", err)
	}

	oauthCtx := svc.withOAuthHTTPClient(context.Background())
	oidcProvider, _, _, err := svc.oidcRuntimeWithProvider(oauthCtx, loginProvider)
	if err != nil {
		t.Fatalf("oidcRuntimeWithProvider failed: %v", err)
	}
	start := time.Now()
	_ = enrichOIDCProfile(oauthCtx, oidcProvider, &oauth2.Token{AccessToken: "tok"}, loginProvider, oidcProfile{Sub: "sub-1"})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("enrichOIDCProfile did not respect bounded client timeout; took %s", elapsed)
	}
}
