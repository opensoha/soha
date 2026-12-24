package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

type stubIdentityService struct {
	current          domainidentity.Principal
	profile          domainidentity.UserProfile
	loginResult      domainidentity.AuthResult
	refreshResult    domainidentity.AuthResult
	loginLogin       string
	loginPassword    string
	logoutAccess     string
	logoutRefresh    string
	streamReq        domainidentity.StreamTicketRequest
	streamTicket     domainidentity.StreamTicket
	providerID       string
	providerReturnTo string
	updateProfile    func(domainidentity.ProfileUpdate) domainidentity.UserProfile
	loginErr         error
	refreshErr       error
	logoutErr        error
	streamErr        error
}

func (s stubIdentityService) ListProviders(context.Context) []domainidentity.Provider {
	return nil
}

func (s stubIdentityService) LoginWithPassword(context.Context, string, string) (domainidentity.AuthResult, error) {
	return s.loginResult, s.loginErr
}

func (s stubIdentityService) RefreshSession(context.Context, string) (domainidentity.AuthResult, error) {
	return s.refreshResult, s.refreshErr
}

func (s stubIdentityService) Logout(context.Context, string, string) error {
	return s.logoutErr
}

func (s stubIdentityService) CurrentPrincipal(context.Context, string) (domainidentity.Principal, error) {
	return s.current, nil
}

func (s stubIdentityService) CurrentProfile(context.Context, domainidentity.Principal) (domainidentity.UserProfile, error) {
	return s.profile, nil
}

func (s stubIdentityService) UpdateCurrentProfile(_ context.Context, _ domainidentity.Principal, input domainidentity.ProfileUpdate) (domainidentity.UserProfile, error) {
	if s.updateProfile != nil {
		return s.updateProfile(input), nil
	}
	return s.profile, nil
}

func (s stubIdentityService) ChangeCurrentPassword(context.Context, domainidentity.Principal, domainidentity.PasswordChange) error {
	return nil
}

func (s stubIdentityService) BeginProviderLogin(context.Context, string, string) (string, error) {
	return "", nil
}

func (s stubIdentityService) BeginProviderLink(context.Context, domainidentity.Principal, string, string) (string, error) {
	return "", nil
}

func (s stubIdentityService) HandleProviderCallback(context.Context, string, string, string) (string, error) {
	return "", nil
}

func (s stubIdentityService) ConsumeOIDCExchange(context.Context, string) (domainidentity.AuthResult, error) {
	return domainidentity.AuthResult{}, nil
}

func (s stubIdentityService) ListActiveSessions(context.Context, domainidentity.Principal, int) ([]domainidentity.SessionRecord, error) {
	return nil, nil
}

func (s stubIdentityService) RevokeSessionByID(context.Context, domainidentity.Principal, string) error {
	return nil
}

func (s stubIdentityService) IssueStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error) {
	return s.streamTicket, s.streamErr
}

type stubAuthBootstrapAccessService struct {
	snapshot domainaccess.PermissionSnapshot
}

func (s stubAuthBootstrapAccessService) PermissionSnapshot(context.Context, domainidentity.Principal) (domainaccess.PermissionSnapshot, error) {
	return s.snapshot, nil
}

type stubAuthBootstrapSettingsService struct {
	branding domainsettings.BrandingSettings
}

type stubSAMLService struct {
	providerID   string
	response     string
	relayState   string
	redirectURL  string
	responseSeen bool
	linkUserID   string
	linkTicket   string
}

func (s *stubSAMLService) CompleteSAMLAccountLink(_ context.Context, _, ticket string, principal domainidentity.Principal) (string, error) {
	s.linkTicket, s.linkUserID = ticket, principal.UserID
	return "/portal/profile?linked=saml", nil
}

func (s *stubSAMLService) HandleSAMLResponse(_ context.Context, providerID, response, relayState string) (string, error) {
	s.providerID = providerID
	s.response = response
	s.relayState = relayState
	s.responseSeen = true
	return s.redirectURL, nil
}

func (*stubSAMLService) SAMLMetadata(context.Context, string) ([]byte, error) {
	return nil, nil
}

func (s stubAuthBootstrapSettingsService) ResolveBrandingSettings(context.Context) (domainsettings.BrandingSettings, error) {
	return s.branding, nil
}

func TestAuthBootstrapReturnsCurrentUserSnapshotAndBranding(t *testing.T) {
	t.Parallel()

	current := domainidentity.Principal{
		UserID:   "u-1",
		UserName: "admin",
		Email:    "admin@example.com",
		Roles:    []string{"admin"},
	}
	snapshot := domainaccess.PermissionSnapshot{
		PermissionKeys: []string{"settings.branding.view"},
		VisibleMenuIDs: []string{"settings"},
		VisibleMenus: []domainaccess.VisibleMenu{
			{ID: "settings", Path: "/settings"},
		},
	}
	branding := domainsettings.BrandingSettings{
		AppTitle:     "Soha Pro",
		SidebarTitle: "SOHA",
	}

	handler := NewAuthHandler(
		stubIdentityService{current: current},
		stubAuthBootstrapAccessService{snapshot: snapshot},
		stubAuthBootstrapSettingsService{branding: branding},
		cfgpkg.AuthConfig{},
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/bootstrap", nil)
	ctx.Set("principal", domainidentity.Principal{UserID: current.UserID})

	handler.Bootstrap(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var payload struct {
		Data authBootstrapResponse `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Data.User.UserID != current.UserID {
		t.Fatalf("user.userId = %q, want %q", payload.Data.User.UserID, current.UserID)
	}
	if payload.Data.CurrentUser.UserName != current.UserName {
		t.Fatalf("currentUser.userName = %q, want %q", payload.Data.CurrentUser.UserName, current.UserName)
	}
	if len(payload.Data.PermissionSnapshot.PermissionKeys) != 1 || payload.Data.PermissionSnapshot.PermissionKeys[0] != "settings.branding.view" {
		t.Fatalf("permissionSnapshot.permissionKeys = %v", payload.Data.PermissionSnapshot.PermissionKeys)
	}
	if payload.Data.Branding.AppTitle != branding.AppTitle {
		t.Fatalf("branding.appTitle = %q, want %q", payload.Data.Branding.AppTitle, branding.AppTitle)
	}
}

type stubIdentityServiceWithUIPrefs struct {
	stubIdentityService
	prefs *domainidentity.UIPreferences
}

func (s stubIdentityServiceWithUIPrefs) CurrentUIPreferences(context.Context, domainidentity.Principal) (*domainidentity.UIPreferences, error) {
	return s.prefs, nil
}

func (s stubIdentityServiceWithUIPrefs) UpdateCurrentUIPreferences(_ context.Context, _ domainidentity.Principal, input domainidentity.UIPreferences) (*domainidentity.UIPreferences, error) {
	copied := input
	return &copied, nil
}

func TestAuthBootstrapAndUIPreferencesHeaders(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	prefs := &domainidentity.UIPreferences{
		ThemeMode:   "dark",
		LocaleCode:  "en_US",
		AccentColor: "#7c3aed",
	}
	handler := NewAuthHandler(
		stubIdentityServiceWithUIPrefs{
			stubIdentityService: stubIdentityService{
				current: domainidentity.Principal{UserID: "u-1", UserName: "alice"},
			},
			prefs: prefs,
		},
		stubAuthBootstrapAccessService{},
		stubAuthBootstrapSettingsService{},
		cfgpkg.AuthConfig{},
	)

	recBoot := httptest.NewRecorder()
	ctxBoot, _ := gin.CreateTestContext(recBoot)
	ctxBoot.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/bootstrap", nil)
	ctxBoot.Set("principal", domainidentity.Principal{UserID: "u-1"})
	handler.Bootstrap(ctxBoot)
	if recBoot.Code != http.StatusOK {
		t.Fatalf("bootstrap status = %d, want 200", recBoot.Code)
	}
	var bootPayload struct {
		Data authBootstrapResponse `json:"data"`
	}
	if err := json.Unmarshal(recBoot.Body.Bytes(), &bootPayload); err != nil {
		t.Fatalf("decode bootstrap: %v", err)
	}
	if bootPayload.Data.UIPreferences == nil || bootPayload.Data.UIPreferences.ThemeMode != "dark" || bootPayload.Data.UIPreferences.LocaleCode != "en_US" {
		t.Fatalf("expected uiPreferences in bootstrap, got %#v", bootPayload.Data.UIPreferences)
	}

	recGet := httptest.NewRecorder()
	ctxGet, _ := gin.CreateTestContext(recGet)
	ctxGet.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile/ui-preferences", nil)
	ctxGet.Set("principal", domainidentity.Principal{UserID: "u-1"})
	handler.UIPreferences(ctxGet)
	if recGet.Code != http.StatusOK || recGet.Header().Get("Cache-Control") != "private, no-store" || recGet.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("GET ui-preferences status=%d headers=%v", recGet.Code, recGet.Header())
	}

	recPut := httptest.NewRecorder()
	ctxPut, _ := gin.CreateTestContext(recPut)
	ctxPut.Request = httptest.NewRequest(http.MethodPut, "/api/v1/auth/profile/ui-preferences", strings.NewReader(`{"themeMode":"light"}`))
	ctxPut.Request.Header.Set("Content-Type", "application/json")
	ctxPut.Set("principal", domainidentity.Principal{UserID: "u-1"})
	handler.UpdateUIPreferences(ctxPut)
	if recPut.Code != http.StatusOK || recPut.Header().Get("Cache-Control") != "private, no-store" || recPut.Header().Get("Pragma") != "no-cache" {
		t.Fatalf("PUT ui-preferences status=%d headers=%v", recPut.Code, recPut.Header())
	}
}

func TestSAMLACSRejectsOversizedFormBeforeServiceCall(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &stubSAMLService{redirectURL: "/"}
	handler := &AuthHandler{saml: service}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Params = gin.Params{{Key: "providerID", Value: "provider-1"}}
	ctx.Request = httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/login/provider-1/acs",
		strings.NewReader("SAMLResponse="+strings.Repeat("a", maxSAMLACSRequestBytes)),
	)
	ctx.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	handler.SAMLACS(ctx)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusRequestEntityTooLarge, recorder.Body.String())
	}
	if service.responseSeen {
		t.Fatal("oversized SAML response reached the application service")
	}
}

func TestSAMLLinkPOSTRedirectsToGETWithProtocolCookie(t *testing.T) {
	const root = "/api/v1/auth/login"
	const callback = root + "/saml/callback?saml_link_ticket=link-ticket"
	stub := &stubSAMLService{redirectURL: callback}
	handler := &AuthHandler{saml: stub}
	router := gin.New()
	router.Use(apiMiddleware.BuildPrincipalMiddleware(cfgpkg.AuthConfig{}, accessTokenParserFunc(
		func(_ context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
			if token != "browser-access" {
				return domainidentity.Principal{}, domainidentity.AccessContext{}, errors.New("unexpected token")
			}
			return domainidentity.Principal{UserID: "initiator"}, domainidentity.AccessContext{TokenKind: "session_access", SessionID: "browser"}, nil
		},
	)))
	router.POST(root+"/:providerID/acs", handler.SAMLACS)
	router.GET(root+"/:providerID/callback", handler.ProviderCallback)
	form := httptest.NewRequest(http.MethodPost, root+"/saml/acs", strings.NewReader("SAMLResponse=response&RelayState=relay"))
	form.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, form)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != callback || !stub.responseSeen || stub.linkTicket != "" {
		t.Fatalf("ACS: status=%d, location=%q, response seen=%t", res.Code, res.Header().Get("Location"), stub.responseSeen)
	}
	res = httptest.NewRecorder()
	router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, callback, nil))
	if res.Code != http.StatusUnauthorized || stub.linkTicket != "" {
		t.Fatalf("unauthenticated SAML link: status=%d, ticket=%q", res.Code, stub.linkTicket)
	}
	get := httptest.NewRequest(http.MethodGet, callback, nil)
	get.AddCookie(&http.Cookie{
		Name:     apiMiddleware.ProtocolAccessCookieName,
		Value:    "browser-access",
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	res = httptest.NewRecorder()
	router.ServeHTTP(res, get)
	if res.Code != http.StatusSeeOther || stub.linkUserID != "initiator" || stub.linkTicket != "link-ticket" ||
		res.Header().Get("Referrer-Policy") != "no-referrer" || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("authenticated SAML completion: status=%d, user=%q, ticket=%q", res.Code, stub.linkUserID, stub.linkTicket)
	}
}

func TestAuthProfileReturnsCurrentUserProfile(t *testing.T) {
	t.Parallel()

	createdAt := time.Date(2026, 1, 15, 8, 30, 0, 0, time.UTC)
	lastLoginAt := time.Date(2026, 6, 3, 2, 20, 0, 0, time.UTC)
	profile := domainidentity.UserProfile{
		UserID:      "u-1",
		Username:    "admin",
		DisplayName: "Admin",
		Email:       "admin@example.com",
		Status:      "active",
		Roles:       []string{"admin"},
		Identities: []domainidentity.LinkedIdentity{
			{
				ID:             "password:u-1",
				ProviderType:   "password",
				ProviderID:     "local",
				ProviderUserID: "admin",
			},
		},
		Sessions: []domainidentity.SessionRecord{
			{
				ID:           "s-1",
				UserID:       "u-1",
				UserName:     "Admin",
				Email:        "admin@example.com",
				ProviderType: "password",
				Status:       "active",
				CreatedAt:    lastLoginAt,
				LastSeenAt:   lastLoginAt,
				ExpiresAt:    lastLoginAt.Add(time.Hour),
			},
		},
		CreatedAt:   &createdAt,
		LastLoginAt: &lastLoginAt,
	}
	handler := NewAuthHandler(
		stubIdentityService{profile: profile},
		nil,
		nil,
		cfgpkg.AuthConfig{},
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/profile", nil)
	ctx.Set("principal", domainidentity.Principal{UserID: profile.UserID, UserName: profile.DisplayName})

	handler.Profile(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var payload struct {
		Data domainidentity.UserProfile `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Data.Username != profile.Username {
		t.Fatalf("username = %q, want %q", payload.Data.Username, profile.Username)
	}
	if len(payload.Data.Identities) != 1 || payload.Data.Identities[0].ProviderType != "password" {
		t.Fatalf("identities = %#v", payload.Data.Identities)
	}
	if len(payload.Data.Sessions) != 1 || payload.Data.Sessions[0].ID != "s-1" {
		t.Fatalf("sessions = %#v", payload.Data.Sessions)
	}
}

func TestAuthUpdateProfilePassesAvatarFields(t *testing.T) {
	t.Parallel()

	var got domainidentity.ProfileUpdate
	handler := NewAuthHandler(
		stubIdentityService{
			updateProfile: func(input domainidentity.ProfileUpdate) domainidentity.UserProfile {
				got = input
				return domainidentity.UserProfile{
					UserID:    "u-1",
					Username:  "opensoha",
					Email:     input.Email,
					AvatarURL: input.AvatarURL,
					AvatarFit: input.AvatarFit,
				}
			},
		},
		nil,
		nil,
		cfgpkg.AuthConfig{},
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPatch, "/api/v1/auth/profile", strings.NewReader(`{
		"displayName":"OpenSoha",
		"email":"opensoha@soha.local",
		"phone":"123",
		"avatarUrl":"data:image/png;base64,abc",
		"avatarFit":"cover"
	}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("principal", domainidentity.Principal{UserID: "u-1"})

	handler.UpdateProfile(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if got.AvatarURL != "data:image/png;base64,abc" || got.AvatarFit != "cover" {
		t.Fatalf("avatar update = %q/%q, want payload values", got.AvatarURL, got.AvatarFit)
	}
	var payload struct {
		Data domainidentity.UserProfile `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Data.AvatarURL != got.AvatarURL {
		t.Fatalf("response avatar = %q, want %q", payload.Data.AvatarURL, got.AvatarURL)
	}
}

func TestLoginOptionsReturnSliderVerificationConfig(t *testing.T) {
	t.Parallel()

	branding := domainsettings.BrandingSettings{Slogan: "山水之间"}
	handler := NewAuthHandler(stubIdentityService{}, nil, stubAuthBootstrapSettingsService{branding: branding}, cfgpkg.AuthConfig{
		LoginVerification: cfgpkg.LoginVerificationConfig{SliderEnabled: true},
		Login:             cfgpkg.LoginOptionsConfig{AutoRedirectSingleProvider: true},
	})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/login-options", nil)

	handler.LoginOptions(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}

	var payload struct {
		Data struct {
			Branding                   domainsettings.BrandingSettings `json:"branding"`
			AutoRedirectSingleProvider bool                            `json:"autoRedirectSingleProvider"`
			Verification               struct {
				SliderEnabled bool `json:"sliderEnabled"`
			} `json:"verification"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !payload.Data.Verification.SliderEnabled {
		t.Fatal("sliderEnabled = false, want true")
	}
	if !payload.Data.AutoRedirectSingleProvider {
		t.Fatal("autoRedirectSingleProvider = false, want true")
	}
	if payload.Data.Branding.Slogan != branding.Slogan {
		t.Fatalf("branding slogan = %q, want %q", payload.Data.Branding.Slogan, branding.Slogan)
	}
}

func TestProviderLoginPassesReturnToAndRedirects(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{})
	returnTo := "/oauth2/authorize?client_id=portal&redirect_uri=/portal"

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/login/oidc-main/start?return_to="+url.QueryEscape(returnTo), nil)
	ctx.Params = gin.Params{{Key: "providerID", Value: "oidc-main"}}

	handler.ProviderLogin(ctx)

	if recorder.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTemporaryRedirect)
	}
	if location := recorder.Header().Get("Location"); location != "/provider-login" {
		t.Fatalf("Location = %q, want /provider-login", location)
	}
	if identity.providerID != "oidc-main" || identity.providerReturnTo != returnTo {
		t.Fatalf("provider login call = (%q, %q), want (oidc-main, %q)", identity.providerID, identity.providerReturnTo, returnTo)
	}
}

type recordingIdentityService struct {
	stubIdentityService
	refreshToken string
}

func (s *recordingIdentityService) LoginWithPassword(_ context.Context, login, password string) (domainidentity.AuthResult, error) {
	s.loginLogin = login
	s.loginPassword = password
	return s.loginResult, s.loginErr
}

func (s *recordingIdentityService) Logout(_ context.Context, accessToken, refreshToken string) error {
	s.logoutAccess = accessToken
	s.logoutRefresh = refreshToken
	return s.logoutErr
}

func (s *recordingIdentityService) RefreshSession(_ context.Context, refreshToken string) (domainidentity.AuthResult, error) {
	s.refreshToken = refreshToken
	return s.refreshResult, s.refreshErr
}

func (s *recordingIdentityService) BeginProviderLogin(_ context.Context, providerID, returnTo string) (string, error) {
	s.providerID = providerID
	s.providerReturnTo = returnTo
	return "/provider-login", nil
}

func (s *recordingIdentityService) BeginProviderLink(_ context.Context, _ domainidentity.Principal, providerID, returnTo string) (string, error) {
	return s.BeginProviderLogin(context.Background(), providerID, returnTo)
}

func (s *recordingIdentityService) IssueStreamTicket(_ context.Context, _ domainidentity.Principal, _ domainidentity.AccessContext, req domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error) {
	s.streamReq = req
	return s.streamTicket, s.streamErr
}

func TestLoginSetsHttpOnlyRefreshCookie(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{
		stubIdentityService: stubIdentityService{
			loginResult: domainidentity.AuthResult{
				User: domainidentity.Principal{
					UserID:   "u-1",
					UserName: "admin",
				},
				Tokens: domainidentity.TokenSet{
					AccessToken:  "access-1",
					RefreshToken: "refresh-1",
					TokenType:    "Bearer",
					ExpiresIn:    3600,
					ExpiresAt:    time.Now().Add(time.Hour),
				},
			},
		},
	}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{
		JWT: cfgpkg.JWTConfig{RefreshTTL: time.Hour},
	})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.Login(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	cookie := responseCookie(recorder, refreshCookieName)
	if cookie == nil {
		t.Fatalf("missing %s cookie", refreshCookieName)
	}
	if cookie.Value != "refresh-1" {
		t.Fatalf("refresh cookie = %q, want refresh-1", cookie.Value)
	}
	if !cookie.HttpOnly {
		t.Fatal("refresh cookie should be HttpOnly")
	}
	if cookie.Path != "/api/v1/auth" {
		t.Fatalf("refresh cookie path = %q, want /api/v1/auth", cookie.Path)
	}
	if cookie.MaxAge != int(time.Hour/time.Second) {
		t.Fatalf("refresh cookie maxAge = %d, want %d", cookie.MaxAge, int(time.Hour/time.Second))
	}
	protocolCookie := responseCookie(recorder, apiMiddleware.ProtocolAccessCookieName)
	if protocolCookie == nil {
		t.Fatalf("missing %s cookie", apiMiddleware.ProtocolAccessCookieName)
	}
	if protocolCookie.Value != "access-1" {
		t.Fatalf("protocol access cookie = %q, want access-1", protocolCookie.Value)
	}
	if !protocolCookie.HttpOnly {
		t.Fatal("protocol access cookie should be HttpOnly")
	}
	if protocolCookie.Path != "/" {
		t.Fatalf("protocol access cookie path = %q, want /", protocolCookie.Path)
	}
	if protocolCookie.MaxAge != 3600 {
		t.Fatalf("protocol access cookie maxAge = %d, want 3600", protocolCookie.MaxAge)
	}
}

func TestLoginMarksAuthCookiesSecureBehindHTTPSProxy(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{stubIdentityService: stubIdentityService{
		loginResult: domainidentity.AuthResult{Tokens: domainidentity.TokenSet{
			AccessToken: "access-1", RefreshToken: "refresh-1", ExpiresIn: 3600,
		}},
	}}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{JWT: cfgpkg.JWTConfig{RefreshTTL: time.Hour}})
	router := gin.New()
	router.Use(apiMiddleware.TrustedRequestTLS([]string{"127.0.0.1/32"}))
	router.POST("/api/v1/auth/login", handler.Login)

	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
	req.RemoteAddr = "127.0.0.1:43210"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(recorder, req)

	for _, name := range []string{apiMiddleware.HostRefreshCookieName, apiMiddleware.HostProtocolAccessCookieName} {
		cookie := responseCookie(recorder, name)
		if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" || cookie.Domain != "" {
			t.Fatalf("%s cookie should be Secure host-only Path=/ behind a trusted HTTPS proxy, got %#v", name, cookie)
		}
	}

	// Untrusted X-Forwarded-Proto must not be trusted.
	untrustedRecorder := httptest.NewRecorder()
	untrustedReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"login":"admin","password":"secret"}`))
	untrustedReq.RemoteAddr = "198.51.100.10:43210"
	untrustedReq.Header.Set("Content-Type", "application/json")
	untrustedReq.Header.Set("X-Forwarded-Proto", "https")
	router.ServeHTTP(untrustedRecorder, untrustedReq)
	if responseCookie(untrustedRecorder, apiMiddleware.HostRefreshCookieName) != nil {
		t.Fatal("untrusted X-Forwarded-Proto must not issue __Host- HTTPS cookies")
	}
}

func TestRefreshUsesRefreshCookieWhenBodyIsEmpty(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{
		stubIdentityService: stubIdentityService{
			refreshResult: domainidentity.AuthResult{
				User: domainidentity.Principal{
					UserID:   "u-1",
					UserName: "admin",
				},
				Tokens: domainidentity.TokenSet{
					AccessToken:  "access-2",
					RefreshToken: "refresh-2",
					TokenType:    "Bearer",
					ExpiresIn:    3600,
					ExpiresAt:    time.Now().Add(time.Hour),
				},
			},
		},
	}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "refresh-1"})

	handler.Refresh(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if identity.refreshToken != "refresh-1" {
		t.Fatalf("refresh token = %q, want refresh-1", identity.refreshToken)
	}
	cookie := responseCookie(recorder, refreshCookieName)
	if cookie == nil {
		t.Fatalf("missing %s cookie", refreshCookieName)
	}
	if cookie.Value != "refresh-2" {
		t.Fatalf("rotated refresh cookie = %q, want refresh-2", cookie.Value)
	}
	if !cookie.HttpOnly {
		t.Fatal("rotated refresh cookie should be HttpOnly")
	}
	protocolCookie := responseCookie(recorder, apiMiddleware.ProtocolAccessCookieName)
	if protocolCookie == nil {
		t.Fatalf("missing %s cookie", apiMiddleware.ProtocolAccessCookieName)
	}
	if protocolCookie.Value != "access-2" {
		t.Fatalf("rotated protocol access cookie = %q, want access-2", protocolCookie.Value)
	}
}

func TestLogoutUsesRefreshCookieAndClearsCookie(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "refresh-1"})
	ctx.Set("access_token", "access-1")

	handler.Logout(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if identity.logoutAccess != "access-1" || identity.logoutRefresh != "refresh-1" {
		t.Fatalf("logout call = (%q, %q)", identity.logoutAccess, identity.logoutRefresh)
	}
	cookie := responseCookie(recorder, refreshCookieName)
	if cookie == nil {
		t.Fatalf("missing %s cookie clear header", refreshCookieName)
	}
	if cookie.MaxAge >= 0 {
		t.Fatalf("clear cookie maxAge = %d, want negative", cookie.MaxAge)
	}
	protocolCookie := responseCookie(recorder, apiMiddleware.ProtocolAccessCookieName)
	if protocolCookie == nil {
		t.Fatalf("missing %s cookie clear header", apiMiddleware.ProtocolAccessCookieName)
	}
	if protocolCookie.MaxAge >= 0 {
		t.Fatalf("protocol clear cookie maxAge = %d, want negative", protocolCookie.MaxAge)
	}
}

func TestRefreshRejectsDuplicateRefreshCookie(t *testing.T) {
	t.Parallel()

	identity := &recordingIdentityService{}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{})
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	ctx.Request.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "attacker-refresh", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	ctx.Request.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "victim-refresh", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})

	handler.Refresh(ctx)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
	if identity.refreshToken != "" {
		t.Fatalf("duplicate cookie should not call RefreshSession, got %q", identity.refreshToken)
	}
}

func TestIssueStreamTicketPassesPrincipalAccessContextAndPath(t *testing.T) {
	t.Parallel()

	expiresAt := time.Now().UTC().Add(time.Minute)
	identity := &recordingIdentityService{
		stubIdentityService: stubIdentityService{
			streamTicket: domainidentity.StreamTicket{
				Ticket:    "ticket-1",
				ExpiresAt: expiresAt,
			},
		},
	}
	handler := NewAuthHandler(identity, nil, nil, cfgpkg.AuthConfig{})

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/auth/stream-ticket", strings.NewReader(`{"path":"/api/v1/virtualization/operations/task-1/stream"}`))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("principal", domainidentity.Principal{UserID: "u-1"})
	ctx.Set("access_context", domainidentity.AccessContext{TokenKind: "session_access", SessionID: "s-1"})

	handler.IssueStreamTicket(ctx)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusCreated)
	}
	if identity.streamReq.Path != "/api/v1/virtualization/operations/task-1/stream" {
		t.Fatalf("stream ticket path = %q", identity.streamReq.Path)
	}
	var payload struct {
		Data domainidentity.StreamTicket `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.Data.Ticket != "ticket-1" {
		t.Fatalf("ticket = %q, want ticket-1", payload.Data.Ticket)
	}
}

type streamTicketParserStub struct {
	ticket string
	path   string
}

func (s *streamTicketParserStub) ParseAccessToken(context.Context, string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	return domainidentity.Principal{}, domainidentity.AccessContext{}, errors.New("unexpected access token")
}

func (s *streamTicketParserStub) ParseStreamTicket(_ context.Context, ticket, path string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	s.ticket = ticket
	s.path = path
	return domainidentity.Principal{UserID: "u-1"}, domainidentity.AccessContext{TokenKind: "stream_ticket", TokenID: ticket}, nil
}

func TestBuildPrincipalMiddlewareAcceptsStreamTicket(t *testing.T) {
	t.Parallel()

	parser := &streamTicketParserStub{}
	middleware := apiMiddleware.BuildPrincipalMiddleware(cfgpkg.AuthConfig{}, parser)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/virtualization/operations/task-1/stream?stream_ticket=ticket-1", nil)

	middleware(ctx)

	if parser.ticket != "ticket-1" || parser.path != "/api/v1/virtualization/operations/task-1/stream" {
		t.Fatalf("stream parser call = (%q, %q)", parser.ticket, parser.path)
	}
	if apiMiddleware.PrincipalFromContext(ctx).UserID != "u-1" {
		t.Fatalf("principal = %#v", apiMiddleware.PrincipalFromContext(ctx))
	}
	if apiMiddleware.AccessContextFromContext(ctx).TokenKind != "stream_ticket" {
		t.Fatalf("access context = %#v", apiMiddleware.AccessContextFromContext(ctx))
	}
}

func responseCookie(recorder *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func TestNormalizeBearerTokenTrimsHeaderPrefix(t *testing.T) {
	t.Parallel()

	value := apiMiddleware.BearerTokenFromContext(func() *gin.Context {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Set("access_token", "token-1")
		return ctx
	}())
	if value != "token-1" {
		t.Fatalf("context token = %q, want token-1", value)
	}
}

func TestBuildPrincipalMiddlewareStripsBearerPrefix(t *testing.T) {
	t.Parallel()

	type parser struct {
		token string
	}
	var parsed parser
	middleware := apiMiddleware.BuildPrincipalMiddleware(
		cfgpkg.AuthConfig{},
		accessTokenParserFunc(func(_ context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
			parsed.token = token
			return domainidentity.Principal{UserID: "u-1"}, domainidentity.AccessContext{}, nil
		}),
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	ctx.Request.Header.Set("Authorization", "Bearer token-1")

	middleware(ctx)

	if parsed.token != "token-1" {
		t.Fatalf("parsed token = %q, want token-1", parsed.token)
	}
	if apiMiddleware.BearerTokenFromContext(ctx) != "token-1" {
		t.Fatalf("context token = %q, want token-1", apiMiddleware.BearerTokenFromContext(ctx))
	}
}

func TestBuildPrincipalMiddlewareAllowsRunnerBearerToken(t *testing.T) {
	t.Parallel()

	called := false
	middleware := apiMiddleware.BuildPrincipalMiddleware(
		cfgpkg.AuthConfig{},
		accessTokenParserFunc(func(_ context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
			called = true
			return domainidentity.Principal{}, domainidentity.AccessContext{}, errors.New("invalid jwt")
		}),
	)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/docker/operations/claim", nil)
	ctx.Request.Header.Set("Authorization", "Bearer runner-token")

	middleware(ctx)

	if !called {
		t.Fatal("parser was not called")
	}
	if recorder.Code == http.StatusUnauthorized {
		t.Fatalf("status = %d, runner token endpoint should continue to handler", recorder.Code)
	}
	if ctx.IsAborted() {
		t.Fatal("runner token endpoint was aborted")
	}
}

type accessTokenParserFunc func(context.Context, string) (domainidentity.Principal, domainidentity.AccessContext, error)

func (f accessTokenParserFunc) ParseAccessToken(ctx context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	return f(ctx, token)
}
