package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

type captureFederationAuthService struct {
	stubIdentityService
	providers        []domainidentity.Provider
	loginTxHash      string
	callbackTxHash   string
	callbackActorID  string
	callbackCode     string
	callbackProvider string
	callbackState    string
}

func (s *captureFederationAuthService) ListProviders(context.Context) []domainidentity.Provider {
	return s.providers
}

func (s *captureFederationAuthService) BeginProviderLogin(ctx context.Context, _, _ string) (string, error) {
	s.loginTxHash = domainidentity.FederationTxHashFromContext(ctx)
	return "https://idp.example/authorize?state=st-1", nil
}

func (s *captureFederationAuthService) HandleProviderCallback(ctx context.Context, providerID, state, code string) (string, error) {
	s.callbackTxHash = domainidentity.FederationTxHashFromContext(ctx)
	s.callbackActorID = domainidentity.FederationActorUserIDFromContext(ctx)
	s.callbackProvider = providerID
	s.callbackState = state
	s.callbackCode = code
	return "/login/callback?code=exch-1", nil
}

func TestW4ProviderLoginAndCallbackBindBrowserTxCookieAndAcceptDingTalkAuthCode(t *testing.T) {
	svc := &captureFederationAuthService{
		providers: []domainidentity.Provider{
			{ID: "dt-1", Type: "dingtalk", Enabled: true},
			{ID: "saml-1", Type: "saml", Enabled: true},
		},
	}
	handler := NewAuthHandler(svc, nil, nil, cfgpkg.AuthConfig{})
	router := gin.New()
	router.Use(apiMiddleware.TrustedRequestTLS([]string{"127.0.0.1/32"}))
	router.GET("/api/v1/auth/login/:providerID/start", handler.ProviderLogin)
	router.GET("/api/v1/auth/login/:providerID/callback", func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "actor-42"})
		handler.ProviderCallback(c)
	})

	// HTTPS DingTalk login -> __Host-soha_login_tx with SameSite=Lax + no-store/no-referrer.
	startRec := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login/dt-1/start?return_to=/portal", nil)
	startReq.RemoteAddr = "127.0.0.1:12345"
	startReq.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(startRec, startReq)

	if startRec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("ProviderLogin status = %d", startRec.Code)
	}
	if !strings.Contains(startRec.Header().Get("Cache-Control"), "no-store") || startRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing security headers: cache=%q referrer=%q", startRec.Header().Get("Cache-Control"), startRec.Header().Get("Referrer-Policy"))
	}
	txCookie := responseCookie(startRec, hostFederationTxCookieName)
	if txCookie == nil || !txCookie.HttpOnly || !txCookie.Secure || txCookie.Path != "/" || txCookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected OIDC/OAuth2 tx cookie: %#v", txCookie)
	}
	wantSum := sha256.Sum256([]byte(txCookie.Value))
	wantHash := hex.EncodeToString(wantSum[:])
	if svc.loginTxHash != wantHash {
		t.Fatalf("login txHash = %q, want %q", svc.loginTxHash, wantHash)
	}

	// HTTPS SAML login -> SameSite=None so cross-site IdP POST ACS receives the cookie.
	samlRec := httptest.NewRecorder()
	samlReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login/saml-1/start", nil)
	samlReq.RemoteAddr = "127.0.0.1:12345"
	samlReq.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(samlRec, samlReq)
	samlTxCookie := responseCookie(samlRec, hostFederationTxCookieName)
	if samlTxCookie == nil || samlTxCookie.SameSite != http.SameSiteNoneMode || !samlTxCookie.Secure {
		t.Fatalf("unexpected SAML tx cookie: %#v", samlTxCookie)
	}

	// Callback accepts DingTalk ?authCode=, forwards txHash + actorUserID, and clears tx cookie.
	cbRec := httptest.NewRecorder()
	cbReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/login/dt-1/callback?state=st-1&authCode=dt-code-7", nil)
	cbReq.RemoteAddr = "127.0.0.1:12345"
	cbReq.Header.Set("X-Forwarded-Proto", "https")
	cbReq.AddCookie(&http.Cookie{Name: hostFederationTxCookieName, Value: txCookie.Value, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	router.ServeHTTP(cbRec, cbReq)

	if cbRec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("ProviderCallback status = %d body=%s", cbRec.Code, cbRec.Body.String())
	}
	if svc.callbackCode != "dt-code-7" || svc.callbackTxHash != wantHash || svc.callbackActorID != "actor-42" {
		t.Fatalf("callback captured code=%q txHash=%q actor=%q", svc.callbackCode, svc.callbackTxHash, svc.callbackActorID)
	}
	cleared := responseCookie(cbRec, hostFederationTxCookieName)
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected tx cookie to be cleared on callback, got %#v", cleared)
	}
}
