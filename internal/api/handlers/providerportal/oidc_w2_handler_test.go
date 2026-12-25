package providerportal

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type w2OIDCStub struct {
	stubProviderPortalIdentityProvider
	reauthCookieService
	tokenFunc      func(context.Context, string, domainprovider.TokenInput) (domainprovider.TokenResponse, error)
	userInfoFunc   func(context.Context, string, string) (domainprovider.UserInfoResponse, error)
	endSessionFunc func(context.Context, string, domainprovider.EndSessionInput) (domainprovider.EndSessionResult, error)
	jwksFunc       func(context.Context) (domainprovider.JWKS, error)
}

type reauthTestUsers struct {
	appidentityprovider.UserRepository
}

type logoutTestUsers struct {
	appidentityprovider.UserRepository
	revoked []string
}

func (u *logoutTestUsers) RevokeSessionByID(_ context.Context, sessionID string) error {
	u.revoked = append(u.revoked, sessionID)
	return nil
}

func (reauthTestUsers) GetAuthSessionByID(_ context.Context, id string) (domainidentity.Session, error) {
	now := time.Now().UTC()
	authenticatedAt := now
	if id == "sess-stale" {
		authenticatedAt = now.Add(-time.Minute)
	}
	return domainidentity.Session{ID: id, UserID: "user-1", Status: "active", ExpiresAt: now.Add(time.Hour), AuthenticatedAt: authenticatedAt}, nil
}

func (reauthTestUsers) GetAuthzState(context.Context, string) (domainidentity.AuthzState, error) {
	return domainidentity.AuthzState{Status: "active"}, nil
}

func (s *w2OIDCStub) Token(ctx context.Context, issuer string, input domainprovider.TokenInput) (domainprovider.TokenResponse, error) {
	if s.tokenFunc != nil {
		return s.tokenFunc(ctx, issuer, input)
	}
	return s.stubProviderPortalIdentityProvider.Token(ctx, issuer, input)
}

func (s *w2OIDCStub) UserInfo(ctx context.Context, issuer, token string) (domainprovider.UserInfoResponse, error) {
	if s.userInfoFunc != nil {
		return s.userInfoFunc(ctx, issuer, token)
	}
	return s.stubProviderPortalIdentityProvider.UserInfo(ctx, issuer, token)
}

func (s *w2OIDCStub) EndSession(ctx context.Context, issuer string, input domainprovider.EndSessionInput) (domainprovider.EndSessionResult, error) {
	if s.endSessionFunc != nil {
		return s.endSessionFunc(ctx, issuer, input)
	}
	return s.stubProviderPortalIdentityProvider.EndSession(ctx, issuer, input)
}

func (s *w2OIDCStub) JWKS(ctx context.Context) (domainprovider.JWKS, error) {
	if s.jwksFunc != nil {
		return s.jwksFunc(ctx)
	}
	return domainprovider.JWKS{Keys: []map[string]any{{"kty": "RSA", "kid": "k1"}}}, nil
}

func newW2OIDCHandlerTestRouter() (*gin.Engine, *domainprovider.TokenInput, *string, *domainprovider.AuthorizeInput) {
	gin.SetMode(gin.TestMode)
	var gotTokenInput domainprovider.TokenInput
	var gotUserInfoToken string
	var gotAuthorizeInput domainprovider.AuthorizeInput
	stub := &w2OIDCStub{
		reauthCookieService: appidentityprovider.New(nil, reauthTestUsers{}, nil, nil, "reauth-test-key"),
		stubProviderPortalIdentityProvider: stubProviderPortalIdentityProvider{
			authorizeFunc: func(_ context.Context, _ string, _ domainidentity.Principal, input domainprovider.AuthorizeInput) (domainprovider.AuthorizeResult, error) {
				gotAuthorizeInput = input
				if input.ResponseMode == "form_post" && input.Scope == "bad" {
					return domainprovider.AuthorizeResult{}, &domainprovider.AuthorizeRedirectError{
						RedirectURI: input.RedirectURI, Code: "invalid_scope", State: input.State,
						ResponseMode: "form_post", Err: apperrors.ErrInvalidArgument,
					}
				}
				if input.Prompt == "login" && !input.ReauthSatisfied {
					return domainprovider.AuthorizeResult{}, &domainprovider.AuthorizeReauthError{Reason: "reauthentication required"}
				}
				return domainprovider.AuthorizeResult{RedirectURI: input.RedirectURI, Code: "code-123", State: input.State}, nil
			},
		},
		tokenFunc: func(_ context.Context, _ string, input domainprovider.TokenInput) (domainprovider.TokenResponse, error) {
			gotTokenInput = input
			if input.BasicAuthMalformed || (input.HasBasicAuth && input.HasPostSecret) {
				return domainprovider.TokenResponse{}, &domainprovider.OAuthError{HTTPStatus: http.StatusBadRequest, Code: "invalid_request", Description: "invalid auth"}
			}
			if input.ClientSecret == "bad" {
				return domainprovider.TokenResponse{}, &domainprovider.OAuthError{HTTPStatus: http.StatusUnauthorized, Code: "invalid_client", Description: "invalid client", WWWAuthenticate: `Basic realm="soha-oidc"`}
			}
			return domainprovider.TokenResponse{AccessToken: "at-1", TokenType: "Bearer", ExpiresIn: 300}, nil
		},
		userInfoFunc: func(_ context.Context, _ string, token string) (domainprovider.UserInfoResponse, error) {
			gotUserInfoToken = token
			if token == "Bearer bad-token" {
				return domainprovider.UserInfoResponse{}, &domainprovider.OAuthError{HTTPStatus: http.StatusUnauthorized, Code: "invalid_token", Description: "bad token", WWWAuthenticate: `Bearer realm="soha-oidc", error="invalid_token"`}
			}
			return domainprovider.UserInfoResponse{Subject: "user-1"}, nil
		},
		endSessionFunc: func(_ context.Context, _ string, input domainprovider.EndSessionInput) (domainprovider.EndSessionResult, error) {
			return domainprovider.EndSessionResult{RedirectURI: input.PostLogoutRedirectURI, State: input.State, ClearCookies: true}, nil
		},
	}

	h := New(Services{OIDC: stub, OIDCLogout: stub, Proxy: stub})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if sid := c.GetHeader("X-Test-Session"); sid != "" {
			c.Set("principal", domainidentity.Principal{UserID: "user-1"})
			c.Set("access_context", domainidentity.AccessContext{TokenKind: "session_access", SessionID: sid})
		}
		c.Next()
	})
	r.GET("/.well-known/openid-configuration", h.OIDCDiscovery)
	r.GET("/oauth2/jwks", h.OIDCJWKS)
	r.GET("/oauth2/authorize", h.OIDCAuthorize)
	r.POST("/oauth2/authorize", h.OIDCAuthorize)
	r.POST("/oauth2/token", h.OIDCToken)
	r.POST("/oauth2/userinfo", h.OIDCUserInfo)
	r.GET("/oauth2/logout", h.OIDCEndSession)
	return r, &gotTokenInput, &gotUserInfoToken, &gotAuthorizeInput
}

func TestW2OIDCHandlerSecurityHeadersAndBasicAuthAndFormPostAndUserInfo(t *testing.T) {
	r, gotTokenInput, gotUserInfoToken, gotAuthorizeInput := newW2OIDCHandlerTestRouter()
	t.Run("discovery_and_jwks_headers", func(t *testing.T) { assertW2OIDCDiscoveryAndJWKS(t, r) })
	t.Run("token_basic_auth_and_cache", func(t *testing.T) { assertW2OIDCTokenBasicAuth(t, r, gotTokenInput) })
	t.Run("authorize_form_post_and_reauth", func(t *testing.T) { assertW2OIDCAuthorizeAndReauth(t, r, gotAuthorizeInput) })
	t.Run("userinfo_and_logout", func(t *testing.T) { assertW2OIDCUserInfoAndLogout(t, r, gotUserInfoToken) })
}

func assertW2OIDCDiscoveryAndJWKS(t *testing.T, r *gin.Engine) {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=300" || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("discovery headers = %#v", rec.Header())
	}
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/oauth2/jwks", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "public, max-age=300" {
		t.Fatalf("jwks headers = %#v", rec.Header())
	}
}

func assertW2OIDCTokenBasicAuth(t *testing.T, r *gin.Engine, gotTokenInput *domainprovider.TokenInput) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader("grant_type=authorization_code&code=c1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("client%2B1:sec%2Bret%3D1")))
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotTokenInput.ClientID != "client+1" || gotTokenInput.ClientSecret != "sec+ret=1" {
		t.Fatalf("unescaped Basic auth = status %d input %+v", rec.Code, *gotTokenInput)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("token cache headers = %#v", rec.Header())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader("grant_type=authorization_code&client_secret=post-sec"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("client-1", "basic-sec")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("dual auth status = %d, want 400", rec.Code)
	}
	assertOIDCErrorCode(t, rec.Body.String(), "invalid_request")

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader("grant_type=authorization_code"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth("client-1", "bad")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Basic ") {
		t.Fatalf("invalid client status=%d www-auth=%q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func assertW2OIDCAuthorizeAndReauth(t *testing.T, r *gin.Engine, gotAuthorizeInput *domainprovider.AuthorizeInput) {
	t.Helper()
	rec := httptest.NewRecorder()
	form := url.Values{"response_type": {"code"}, "client_id": {"c1"}, "redirect_uri": {"https://app.example/cb"}, "scope": {"bad"}, "state": {"st-1"}, "response_mode": {"form_post"}}
	req := httptest.NewRequest(http.MethodPost, "/oauth2/authorize", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Test-Session", "sess-1")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="error" value="invalid_scope"`) || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "nonce-") || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("form_post error status=%d csp=%q body=%q", rec.Code, rec.Header().Get("Content-Security-Policy"), rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/oauth2/authorize?response_type=code&client_id=c1&redirect_uri=https://app.example/cb&scope=openid&prompt=login", nil)
	req.Header.Set("X-Test-Session", "sess-old")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/login?reauth=1&return_to=") {
		t.Fatalf("reauth redirect status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	var reauthCookie *http.Cookie
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "soha_oidc_reauth" {
			reauthCookie = ck
		}
	}
	if reauthCookie == nil {
		t.Fatal("expected soha_oidc_reauth cookie on reauth redirect")
	}
	for _, tc := range []struct {
		name, session, cookie string
	}{
		{"forged signature", "sess-new", reauthCookie.Value + "x"},
		{"altered previous session", "sess-new", strings.Replace(reauthCookie.Value, ".sess-old.", ".different.", 1)},
		{"previous session", "sess-old", reauthCookie.Value},
		{"distinct stale session", "sess-stale", reauthCookie.Value},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/oauth2/authorize?response_type=code&client_id=c1&redirect_uri=https://app.example/cb&scope=openid&prompt=login", nil)
			req.Header.Set("X-Test-Session", tc.session)
			req.AddCookie(&http.Cookie{
				Name:     reauthCookie.Name,
				Value:    tc.cookie,
				Secure:   true,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
			r.ServeHTTP(rec, req)
			if gotAuthorizeInput.ReauthSatisfied || !strings.Contains(rec.Header().Get("Location"), "/login?reauth=1") {
				t.Fatalf("reauthentication bypassed: status=%d, location=%q", rec.Code, rec.Header().Get("Location"))
			}
		})
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/oauth2/authorize?response_type=code&client_id=c1&redirect_uri=https://app.example/cb&scope=openid&prompt=login", nil)
	req.Header.Set("X-Test-Session", "sess-new")
	req.AddCookie(reauthCookie)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "https://app.example/cb?code=code-123") || !gotAuthorizeInput.ReauthSatisfied {
		t.Fatalf("post-reauth authorize status=%d loc=%q reauth=%v", rec.Code, rec.Header().Get("Location"), gotAuthorizeInput.ReauthSatisfied)
	}
}

func assertW2OIDCUserInfoAndLogout(t *testing.T, r *gin.Engine, gotUserInfoToken *string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/oauth2/userinfo", strings.NewReader("access_token=form-token-1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(rec, req)
	wantBearer := "Bearer " + "form-token-1"
	if rec.Code != http.StatusOK || *gotUserInfoToken != wantBearer {
		t.Fatalf("POST userinfo status=%d token=%q", rec.Code, *gotUserInfoToken)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/oauth2/userinfo", strings.NewReader("access_token=bad-token"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer ") {
		t.Fatalf("bad userinfo status=%d www-auth=%q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/oauth2/logout?post_logout_redirect_uri=https://app.example/logout&state=bye", nil)
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("logout status=%d headers=%#v", rec.Code, rec.Header())
	}
	setCookies := strings.Join(rec.Header().Values("Set-Cookie"), "\n")
	if !strings.Contains(setCookies, "soha_refresh_token=;") || !strings.Contains(setCookies, "soha_protocol_access_token=;") || !strings.Contains(setCookies, proxySessionCookieName+"=;") {
		t.Fatalf("logout did not clear cookies: %q", setCookies)
	}
}

func TestOIDCLogoutWithoutHintConfirmsBrowserSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &logoutTestUsers{}
	service := appidentityprovider.New(nil, users, nil, nil, "logout-test-key")
	handler := New(Services{OIDCLogout: service})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		c.Set("access_context", domainidentity.AccessContext{TokenKind: "session_access", SessionID: c.GetHeader("X-Test-Session")})
		c.Next()
	})
	router.GET("/oauth2/logout", handler.OIDCEndSession)
	router.POST("/oauth2/logout", handler.OIDCEndSession)
	request := func(method, path, session, form string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Test-Session", session)
		router.ServeHTTP(rec, req)
		return rec
	}
	const path, session = "/oauth2/logout", "browser-session"
	get := request(http.MethodGet, path, session, "")
	if get.Code != http.StatusOK || get.Header().Get("Content-Type") != "text/html; charset=utf-8" ||
		get.Header().Get("Cache-Control") != "no-store" || len(get.Result().Cookies()) != 0 || len(users.revoked) != 0 {
		t.Fatalf("confirmation GET: status=%d, headers=%v, revoked=%v", get.Code, get.Header(), users.revoked)
	}
	body := get.Body.String()
	_, value, ok := strings.Cut(body, `name="logout_confirmation" value="`)
	token, _, closed := strings.Cut(value, `"`)
	if !ok || !closed || token == "" || !strings.Contains(body, `method="post" action="/oauth2/logout"`) {
		t.Fatal("confirmation page is missing its POST form or token")
	}
	form := url.Values{"logout_confirmation": {token}}.Encode()
	for _, tc := range []struct{ name, session, path, form string }{
		{"missing", session, path, ""},
		{"tampered", session, path, "logout_confirmation=x" + url.QueryEscape(token)},
		{"different browser session", "other-session", path, form},
		{"query token", session, path + "?" + form, ""},
		{"redirect without hint", session, path + "?post_logout_redirect_uri=https://app.example/logout", form},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(http.MethodPost, tc.path, tc.session, tc.form)
			if rec.Code != http.StatusBadRequest || len(rec.Result().Cookies()) != 0 || len(users.revoked) != 0 {
				t.Fatalf("rejected POST: status=%d, cookie writes=%d, revoked=%v", rec.Code, len(rec.Result().Cookies()), users.revoked)
			}
			if tc.name == "redirect without hint" && !strings.Contains(rec.Body.String(), "id_token_hint is required") {
				t.Fatalf("missing redirect validation error: %s", rec.Body)
			}
		})
	}
	post := request(http.MethodPost, path, session, form)
	if post.Code != http.StatusOK || len(post.Result().Cookies()) == 0 || len(users.revoked) != 1 || users.revoked[0] != session {
		t.Fatalf("confirmed POST: status=%d, cookie writes=%d, revoked=%v", post.Code, len(post.Result().Cookies()), users.revoked)
	}
}

type stubLogoutUIPrefsReader struct {
	prefs *domainidentity.UIPreferences
}

func (s stubLogoutUIPrefsReader) CurrentUIPreferences(context.Context, domainidentity.Principal) (*domainidentity.UIPreferences, error) {
	return s.prefs, nil
}

func TestOIDCLogoutConfirmationAppliesUserUIPreferences(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &logoutTestUsers{}
	service := appidentityprovider.New(nil, users, nil, nil, "logout-test-key")
	radius := 14
	handler := New(Services{
		OIDCLogout: service,
		UIPreferences: stubLogoutUIPrefsReader{
			prefs: &domainidentity.UIPreferences{
				ThemeMode:       "dark",
				LocaleCode:      "en_US",
				AccentColor:     "#7c3aed",
				DarkCanvasColor: "#0b1020",
				CornerRadius:    &radius,
			},
		},
	})
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("principal", domainidentity.Principal{UserID: "user-1"})
		c.Set("access_context", domainidentity.AccessContext{TokenKind: "session_access", SessionID: "browser-session"})
		c.Next()
	})
	router.GET("/oauth2/logout", handler.OIDCEndSession)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/oauth2/logout", nil)
	req.Header.Set("Accept-Language", "zh-CN")
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`lang="en-US"`,
		`Sign out of Soha?`,
		`color-scheme:dark`,
		`--bg:#0b1020`,
		`--primary:#7c3aed`,
		`--card-radius:18px`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected logout HTML to contain %q, body=%s", want, body)
		}
	}
	if strings.Contains(body, `@media(prefers-color-scheme:dark)`) {
		t.Fatalf("forced dark mode should not emit prefers-color-scheme media query: %s", body)
	}
}
