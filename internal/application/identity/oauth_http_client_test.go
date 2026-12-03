package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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
		httpClient: &http.Client{Timeout: 35 * time.Millisecond},
		ephemeralTokens: stubOIDCEphemeralStore{
			token: domainidentity.EphemeralToken{
				Payload: map[string]any{"providerId": "oidc-test", "nonce": "nonce-1"},
			},
		},
		settings: stubOIDCSettingsReader{provider: loginProvider},
	}

	_, err := svc.handleOIDCCallback(context.Background(), "oidc-test", "state-1", "code-1")
	if err == nil || !strings.Contains(err.Error(), "exchange oidc code") {
		t.Fatalf("expected OIDC token exchange timeout error, got %v", err)
	}

	oauthCtx := svc.withOAuthHTTPClient(context.Background())
	_, oidcProvider, _, _, err := svc.oidcRuntimeWithProvider(oauthCtx, loginProvider)
	if err != nil {
		t.Fatalf("oidcRuntimeWithProvider failed: %v", err)
	}
	start := time.Now()
	_ = enrichOIDCProfile(oauthCtx, oidcProvider, &oauth2.Token{AccessToken: "tok"}, loginProvider, oidcProfile{Sub: "sub-1"})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("enrichOIDCProfile did not respect bounded client timeout; took %s", elapsed)
	}
}
