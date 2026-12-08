package providerportal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type stubW5ProxyTicketService struct {
	stubProviderPortalIdentityProvider
	issueTicketResult domainprovider.ProxyTicketIssueResult
	exchangeResult    domainprovider.ProxyTicketExchangeResult
	exchangeErr       error
	logoutResult      domainprovider.ProxyLogoutResult
	gotExchange       domainprovider.ProxyTicketExchangeInput
	gotLogout         domainprovider.ProxyLogoutInput
}

func (s *stubW5ProxyTicketService) IssueProxyTicket(_ context.Context, _ domainidentity.Principal, _ domainidentity.AccessContext, _ domainprovider.ProxyTicketIssueInput) (domainprovider.ProxyTicketIssueResult, error) {
	return s.issueTicketResult, nil
}

func (s *stubW5ProxyTicketService) ExchangeProxyTicket(_ context.Context, input domainprovider.ProxyTicketExchangeInput) (domainprovider.ProxyTicketExchangeResult, error) {
	s.gotExchange = input
	return s.exchangeResult, s.exchangeErr
}

func (s *stubW5ProxyTicketService) IssueProxySessionForProvider(ctx context.Context, principal domainidentity.Principal, accessCtx domainidentity.AccessContext, _ string) (domainprovider.ProxySession, error) {
	return s.IssueProxySession(ctx, principal, accessCtx)
}

func (s *stubW5ProxyTicketService) RevokeProxySession(_ context.Context, input domainprovider.ProxyLogoutInput) (domainprovider.ProxyLogoutResult, error) {
	s.gotLogout = input
	return s.logoutResult, nil
}

func TestW5ProxyAuthRejectsConflictingHeadersIgnoresReturnToAndHandlesCORSOptions(t *testing.T) {
	var capturedInput domainprovider.ProxyAuthInput
	stub := &stubW5ProxyTicketService{}
	stub.proxyAuthFunc = func(_ context.Context, _ domainidentity.Principal, input domainprovider.ProxyAuthInput) (domainprovider.ProxyAuthResult, error) {
		capturedInput = input
		return domainprovider.ProxyAuthResult{
			Decision:          domainprovider.ProxyDecisionLogin,
			Reason:            "authentication required",
			LoginURL:          "https://soha.example/api/v1/provider/proxy/start?provider_id=p1",
			BrowserNavigation: input.OriginalMethod == http.MethodGet && input.RequestedWith == "",
		}, nil
	}
	h := New(Services{Proxy: stub})
	router := gin.New()
	router.Use(apiMiddleware.CORS([]string{"https://spa.example"}))
	router.GET("/api/v1/provider/proxy/auth", h.ProxyAuth)
	router.OPTIONS("/api/v1/provider/proxy/auth", h.ProxyAuth)

	// 1) Conflicting X-Original-URL host vs X-Forwarded-Host -> 400 Bad Request.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/auth?provider_id=p1", nil)
	req.Header.Set("X-Original-URL", "https://good.example/admin")
	req.Header.Set("X-Forwarded-Host", "spoofed.example")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("conflicting host headers status = %d, want 400", rec.Code)
	}

	// 2) ?return_to= query parameter is NEVER read as OriginalURL on /provider/proxy/auth.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/auth?provider_id=p1&redirect=true&return_to=https://evil.example/steal", nil)
	req2.Header.Set("X-Forwarded-Host", "app.example")
	req2.Header.Set("X-Forwarded-Uri", "/private")
	router.ServeHTTP(rec2, req2)
	if capturedInput.OriginalURL != "" {
		t.Fatalf("OriginalURL leaked query return_to: %q", capturedInput.OriginalURL)
	}

	// 3) XHR request receives 401 (never 302 HTML redirect even with redirect=true).
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/auth?provider_id=p1&redirect=true", nil)
	req3.Header.Set("X-Forwarded-Host", "app.example")
	req3.Header.Set("X-Forwarded-Uri", "/api/data")
	req3.Header.Set("X-Requested-With", "XMLHttpRequest")
	router.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusUnauthorized || rec3.Header().Get("Location") != "" {
		t.Fatalf("XHR auth response = %d Location=%q, want 401 without Location", rec3.Code, rec3.Header().Get("Location"))
	}

	// 4) OPTIONS preflight is NOT bypassed with 204 by global CORS middleware.
	rec4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodOptions, "/api/v1/provider/proxy/auth?provider_id=p1", nil)
	req4.Header.Set("Origin", "https://spa.example")
	req4.Header.Set("Access-Control-Request-Method", "POST")
	req4.Header.Set("X-Forwarded-Host", "app.example")
	req4.Header.Set("X-Forwarded-Uri", "/api/data")
	router.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusUnauthorized {
		t.Fatalf("OPTIONS preflight bypassed auth: status = %d, want 401", rec4.Code)
	}
}

func TestW5SingleAppStartCallbackAndLogoutHTTPFlow(t *testing.T) {
	stub := &stubW5ProxyTicketService{
		exchangeResult: domainprovider.ProxyTicketExchangeResult{
			CookieName: "__Host-soha_proxy_deadbeef", CookieValue: "v1.sealed-aead-value",
			ExpiresAt: time.Now().UTC().Add(time.Hour), ReturnPath: "/dashboard", ProviderID: "p-single",
		},
		logoutResult: domainprovider.ProxyLogoutResult{
			HostCookieName: "__Host-soha_proxy_deadbeef", RedirectURL: "/goodbye", Revoked: true,
		},
	}
	stub.proxyAuthFunc = func(_ context.Context, _ domainidentity.Principal, _ domainprovider.ProxyAuthInput) (domainprovider.ProxyAuthResult, error) {
		return domainprovider.ProxyAuthResult{
			Decision: domainprovider.ProxyDecisionLogin, ProxyMode: domainprovider.ProxyModeForwardAuthSingleApp,
			Provider: domainprovider.Provider{ID: "p-single"},
		}, nil
	}
	h := New(Services{Proxy: stub})
	router := gin.New()
	router.Use(apiMiddleware.TrustedRequestTLS([]string{"127.0.0.1/32"}))
	router.GET("/api/v1/provider/proxy/app/start", h.ProxyAppStart)
	router.GET("/api/v1/provider/proxy/app/callback", h.ProxyAppCallback)
	router.GET("/api/v1/provider/proxy/logout", h.ProxyLogout)

	stateCookie, state := assertW5AppStartStateCookie(t, router)
	assertW5AppCallbackSessionCookie(t, router, stub, stateCookie, state)
	assertW5AppLogoutRedirect(t, router)
}

func assertW5AppStartStateCookie(t *testing.T, router *gin.Engine) (*http.Cookie, string) {
	t.Helper()
	startRec := httptest.NewRecorder()
	startReq := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/app/start?provider_id=p-single&return_to=/dashboard", nil)
	startReq.RemoteAddr = "127.0.0.1:12345"
	startReq.Header.Set("X-Forwarded-Proto", "https")
	startReq.Header.Set("X-Forwarded-Host", "app.cross.test")
	router.ServeHTTP(startRec, startReq)
	if startRec.Code != http.StatusFound {
		t.Fatalf("ProxyAppStart status = %d", startRec.Code)
	}
	loc, err := url.Parse(startRec.Header().Get("Location"))
	if err != nil || !strings.HasSuffix(loc.Path, "/api/v1/provider/proxy/start") {
		t.Fatalf("unexpected start redirect: %q", startRec.Header().Get("Location"))
	}
	state := loc.Query().Get("state")
	if len(state) < 16 {
		t.Fatalf("missing high-entropy state in %s", loc.String())
	}
	for _, c := range startRec.Result().Cookies() {
		if strings.HasPrefix(c.Name, "__Host-soha_proxy_state_") && c.HttpOnly && c.Secure && c.Domain == "" && c.Value == state {
			return c, state
		}
	}
	t.Fatalf("invalid host-only state cookie in %#v", startRec.Result().Cookies())
	return nil, ""
}

func assertW5AppCallbackSessionCookie(t *testing.T, router *gin.Engine, stub *stubW5ProxyTicketService, stateCookie *http.Cookie, state string) {
	t.Helper()
	callback := func(queryState string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/app/callback?provider_id=p-single&ticket=t-1&state="+url.QueryEscape(queryState), nil)
		req.RemoteAddr = "127.0.0.1:12345"
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "app.cross.test")
		req.AddCookie(stateCookie)
		router.ServeHTTP(rec, req)
		return rec
	}
	assertW5FailedCallbackPreservesState(t, stub, callback, state)
	cbRec := callback(state)
	if cbRec.Code != http.StatusFound || cbRec.Header().Get("Location") != "/dashboard" {
		t.Fatalf("ProxyAppCallback status=%d loc=%q", cbRec.Code, cbRec.Header().Get("Location"))
	}
	if stub.gotExchange.Ticket != "t-1" || stub.gotExchange.Host != "app.cross.test" || !stub.gotExchange.IsHTTPS {
		t.Fatalf("unexpected exchange input: %#v", stub.gotExchange)
	}
	var clearedState, setSession bool
	for _, c := range cbRec.Result().Cookies() {
		if c.Name == stateCookie.Name && c.MaxAge < 0 {
			clearedState = true
		}
		if c.Name == "__Host-soha_proxy_deadbeef" && c.Value == "v1.sealed-aead-value" && c.HttpOnly && c.Secure && c.Domain == "" {
			setSession = true
		}
	}
	if !clearedState || !setSession {
		t.Fatalf("successful exchange: cleared state=%t, set host-only session=%t", clearedState, setSession)
	}
}

func assertW5FailedCallbackPreservesState(t *testing.T, stub *stubW5ProxyTicketService, callback func(string) *httptest.ResponseRecorder, state string) {
	t.Helper()
	badState := callback(state + "x")
	if badState.Code != http.StatusUnauthorized || len(badState.Result().Cookies()) != 0 || stub.gotExchange.Ticket != "" {
		t.Fatalf("bad callback state: status=%d, cookie writes=%d, exchange called=%t", badState.Code, len(badState.Result().Cookies()), stub.gotExchange.Ticket != "")
	}
	stub.exchangeErr = apperrors.ErrUnauthorized
	rejected := callback(state)
	stub.exchangeErr = nil
	if rejected.Code != http.StatusUnauthorized || len(rejected.Result().Cookies()) != 0 {
		t.Fatalf("rejected exchange: status=%d, cookie writes=%d", rejected.Code, len(rejected.Result().Cookies()))
	}
}

func assertW5AppLogoutRedirect(t *testing.T, router *gin.Engine) {
	t.Helper()
	outRec := httptest.NewRecorder()
	outReq := httptest.NewRequest(http.MethodGet, "/api/v1/provider/proxy/logout?provider_id=p-single&rd=/goodbye", nil)
	outReq.RemoteAddr = "127.0.0.1:12345"
	outReq.Header.Set("X-Forwarded-Proto", "https")
	outReq.Header.Set("X-Forwarded-Host", "app.cross.test")
	router.ServeHTTP(outRec, outReq)
	if outRec.Code != http.StatusFound || outRec.Header().Get("Location") != "/goodbye" {
		t.Fatalf("GET ProxyLogout status=%d loc=%q", outRec.Code, outRec.Header().Get("Location"))
	}
}
