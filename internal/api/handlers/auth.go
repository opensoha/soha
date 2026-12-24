package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/internal/api/dto"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type IdentityAuthService interface {
	ListProviders(context.Context) []domainidentity.Provider
	LoginWithPassword(context.Context, string, string) (domainidentity.AuthResult, error)
	RefreshSession(context.Context, string) (domainidentity.AuthResult, error)
	Logout(context.Context, string, string) error
	CurrentPrincipal(context.Context, string) (domainidentity.Principal, error)
}

type IdentityProfileService interface {
	CurrentProfile(context.Context, domainidentity.Principal) (domainidentity.UserProfile, error)
	UpdateCurrentProfile(context.Context, domainidentity.Principal, domainidentity.ProfileUpdate) (domainidentity.UserProfile, error)
	ChangeCurrentPassword(context.Context, domainidentity.Principal, domainidentity.PasswordChange) error
}

type identityUIPreferencesService interface {
	CurrentUIPreferences(context.Context, domainidentity.Principal) (*domainidentity.UIPreferences, error)
	UpdateCurrentUIPreferences(context.Context, domainidentity.Principal, domainidentity.UIPreferences) (*domainidentity.UIPreferences, error)
}

type IdentityFederationService interface {
	BeginProviderLogin(context.Context, string, string) (string, error)
	BeginProviderLink(context.Context, domainidentity.Principal, string, string) (string, error)
	HandleProviderCallback(context.Context, string, string, string) (string, error)
	ConsumeOIDCExchange(context.Context, string) (domainidentity.AuthResult, error)
}

type IdentitySAMLService interface {
	HandleSAMLResponse(context.Context, string, string, string) (string, error)
	SAMLMetadata(context.Context, string) ([]byte, error)
}

type identitySAMLPostFormService interface {
	ConsumeSAMLPostLoginForm(context.Context, string, string) (domainidentity.SAMLPostLoginForm, error)
}

type identitySAMLLinkService interface {
	CompleteSAMLAccountLink(context.Context, string, string, domainidentity.Principal) (string, error)
}

type IdentityDesktopAuthService interface {
	CreateDesktopAuthAttempt(context.Context, domainidentity.DesktopAuthAttemptCreate) (domainidentity.DesktopAuthAttempt, error)
	BeginDesktopAuthAttempt(context.Context, string) (string, error)
	ConsumeDesktopAuthAttempt(context.Context, string, string, string) (domainidentity.AuthResult, error)
}

type identityDesktopAuthOriginService interface {
	BeginDesktopAuthAttemptWithOrigin(context.Context, string, string) (string, error)
}

type identityDesktopWebConsentService interface {
	InspectDesktopWebConsent(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, string, domainidentity.DesktopWebConsentInspect) (domainidentity.DesktopWebConsentView, error)
	DecideDesktopWebConsent(context.Context, domainidentity.Principal, domainidentity.AccessContext, string, string, domainidentity.DesktopWebConsentDecision) (domainidentity.DesktopWebConsentDecisionResult, error)
}

type IdentityBrowserHandoffService interface {
	GetBrowserHandoff(context.Context, string) (domainportal.BrowserHandoff, error)
	CompleteBrowserHandoff(context.Context, string, string, string, string) (domainportal.BrowserHandoffCompletion, domainidentity.AuthResult, error)
	AuditBrowserHandoffFailure(context.Context, domainidentity.Principal, string, string)
}

type IdentitySessionService interface {
	ListActiveSessions(context.Context, domainidentity.Principal, int) ([]domainidentity.SessionRecord, error)
	RevokeSessionByID(context.Context, domainidentity.Principal, string) error
}

type IdentityStreamTicketService interface {
	IssueStreamTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error)
}

type IdentityService interface {
	IdentityAuthService
	IdentityProfileService
	IdentityFederationService
	IdentitySessionService
	IdentityStreamTicketService
}

type AuthBootstrapAccessService interface {
	PermissionSnapshot(context.Context, domainidentity.Principal) (domainaccess.PermissionSnapshot, error)
}

type AuthBootstrapSettingsService interface {
	ResolveBrandingSettings(context.Context) (domainsettings.BrandingSettings, error)
}

type authBootstrapResponse struct {
	User               domainidentity.Principal        `json:"user"`
	CurrentUser        domainidentity.Principal        `json:"currentUser"`
	PermissionSnapshot domainaccess.PermissionSnapshot `json:"permissionSnapshot"`
	Branding           domainsettings.BrandingSettings `json:"branding"`
	UIPreferences      *domainidentity.UIPreferences   `json:"uiPreferences,omitempty"`
}

const (
	refreshCookieName          = apiMiddleware.RefreshCookieName
	federationTxCookieName     = "soha_login_tx"
	hostFederationTxCookieName = "__Host-soha_login_tx"
	maxDesktopAuthRequestBytes = 8 << 10
	maxSAMLACSRequestBytes     = 2 << 20
)

type AuthHandler struct {
	auth                IdentityAuthService
	profile             IdentityProfileService
	federation          IdentityFederationService
	desktop             IdentityDesktopAuthService
	browserHandoffs     IdentityBrowserHandoffService
	saml                IdentitySAMLService
	sessions            IdentitySessionService
	streamTickets       IdentityStreamTicketService
	access              AuthBootstrapAccessService
	workbench           AuthApplicationWorkbenchServices
	settings            AuthBootstrapSettingsService
	loginOptions        dto.LoginOptionsResponse
	refreshCookieMaxAge int
	authCfgReader       func() cfgpkg.AuthConfig
}

func (h *AuthHandler) WithRuntimeAuthConfig(reader func() cfgpkg.AuthConfig) *AuthHandler {
	h.authCfgReader = reader
	return h
}

func NewAuthHandler(identity IdentityService, access AuthBootstrapAccessService, settings AuthBootstrapSettingsService, authCfg cfgpkg.AuthConfig) *AuthHandler {
	return NewAuthHandlerWithServices(identity, identity, identity, identity, identity, access, settings, authCfg)
}

func NewAuthHandlerWithServices(auth IdentityAuthService, profile IdentityProfileService, federation IdentityFederationService, sessions IdentitySessionService, streamTickets IdentityStreamTicketService, access AuthBootstrapAccessService, settings AuthBootstrapSettingsService, authCfg cfgpkg.AuthConfig) *AuthHandler {
	refreshCookieMaxAge := int(authCfg.JWT.RefreshTTL / time.Second)
	if refreshCookieMaxAge <= 0 {
		refreshCookieMaxAge = int((7 * 24 * time.Hour) / time.Second)
	}
	return &AuthHandler{
		auth:                auth,
		profile:             profile,
		federation:          federation,
		desktop:             desktopAuthService(federation),
		browserHandoffs:     browserHandoffService(auth),
		saml:                samlService(federation),
		sessions:            sessions,
		streamTickets:       streamTickets,
		access:              access,
		settings:            settings,
		refreshCookieMaxAge: refreshCookieMaxAge,
		loginOptions: dto.LoginOptionsResponse{
			Verification: dto.LoginVerificationOptions{
				SliderEnabled: authCfg.LoginVerification.SliderEnabled,
			},
			AutoRedirectSingleProvider: authCfg.Login.AutoRedirectSingleProvider,
		},
	}
}

func samlService(federation IdentityFederationService) IdentitySAMLService {
	service, _ := federation.(IdentitySAMLService)
	return service
}

func desktopAuthService(federation IdentityFederationService) IdentityDesktopAuthService {
	service, _ := federation.(IdentityDesktopAuthService)
	return service
}

func browserHandoffService(auth IdentityAuthService) IdentityBrowserHandoffService {
	service, _ := auth.(IdentityBrowserHandoffService)
	return service
}

func (h *AuthHandler) setRefreshCookie(c *gin.Context, result domainidentity.AuthResult) {
	maxAge := h.refreshCookieMaxAge
	if h.authCfgReader != nil {
		if ttl := int(h.authCfgReader().JWT.RefreshTTL / time.Second); ttl > 0 {
			maxAge = ttl
		}
	}
	apiMiddleware.SetRefreshCookie(c, result.Tokens.RefreshToken, maxAge)
}

func (h *AuthHandler) setProtocolAccessCookie(c *gin.Context, result domainidentity.AuthResult) {
	maxAge := int(result.Tokens.ExpiresIn)
	if maxAge <= 0 && !result.Tokens.ExpiresAt.IsZero() {
		maxAge = int(time.Until(result.Tokens.ExpiresAt) / time.Second)
	}
	apiMiddleware.SetProtocolAccessCookie(c, result.Tokens.AccessToken, maxAge)
}

func (h *AuthHandler) setAuthCookies(c *gin.Context, result domainidentity.AuthResult) {
	h.setRefreshCookie(c, result)
	h.setProtocolAccessCookie(c, result)
}

func (h *AuthHandler) clearAuthCookies(c *gin.Context) {
	apiMiddleware.ClearCoreAuthCookies(c)
}

func refreshTokenFromRequest(c *gin.Context, bodyValue string) (string, error) {
	refreshToken := strings.TrimSpace(bodyValue)
	if refreshToken != "" {
		return refreshToken, nil
	}
	cookieValue, found, err := apiMiddleware.SingleRefreshCookie(c)
	if err != nil {
		return "", fmt.Errorf("%w: duplicate refresh cookie", apperrors.ErrUnauthorized)
	}
	if found {
		return cookieValue, nil
	}
	return "", nil
}

func (h *AuthHandler) ListProviders(c *gin.Context) {
	apiresponse.Items(c, http.StatusOK, h.auth.ListProviders(c.Request.Context()))
}

func (h *AuthHandler) LoginOptions(c *gin.Context) {
	options := h.loginOptions
	if h.authCfgReader != nil {
		runtimeAuth := h.authCfgReader()
		options.Verification.SliderEnabled = runtimeAuth.LoginVerification.SliderEnabled
		options.AutoRedirectSingleProvider = runtimeAuth.Login.AutoRedirectSingleProvider
	}
	options.LocalPasswordLoginEnabled = slices.ContainsFunc(h.auth.ListProviders(c.Request.Context()), func(provider domainidentity.Provider) bool {
		return provider.Type == "password" && provider.Enabled
	})
	if h.settings != nil {
		if branding, err := h.settings.ResolveBrandingSettings(c.Request.Context()); err == nil {
			options.Branding = &branding
		}
	}
	apiresponse.Item(c, http.StatusOK, options)
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req dto.PasswordLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid login payload")
		return
	}
	result, err := h.auth.LoginWithPassword(c.Request.Context(), req.Login, req.Password)
	if err != nil {
		writeError(c, err)
		return
	}
	h.setAuthCookies(c, result)
	apiresponse.Item(c, http.StatusOK, result)
}

func (h *AuthHandler) Refresh(c *gin.Context) {
	var req dto.RefreshRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid refresh payload")
		return
	}
	refreshToken, err := refreshTokenFromRequest(c, req.RefreshToken)
	if err != nil {
		writeError(c, err)
		return
	}
	result, ok := h.refreshSession(c, refreshToken)
	if ok {
		apiresponse.Item(c, http.StatusOK, result)
	}
}

func (h *AuthHandler) refreshSession(c *gin.Context, refreshToken string) (domainidentity.AuthResult, bool) {
	if refreshToken == "" {
		apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "refresh token is required")
		return domainidentity.AuthResult{}, false
	}
	result, err := h.auth.RefreshSession(c.Request.Context(), refreshToken)
	if err != nil {
		writeError(c, err)
		return domainidentity.AuthResult{}, false
	}
	h.setAuthCookies(c, result)
	return result, true
}

func (h *AuthHandler) Logout(c *gin.Context) {
	var req dto.LogoutRequest
	_ = c.ShouldBindJSON(&req)
	refreshToken, err := refreshTokenFromRequest(c, req.RefreshToken)
	if err != nil {
		writeError(c, err)
		return
	}
	if err := h.auth.Logout(c.Request.Context(), apiMiddleware.BearerTokenFromContext(c), refreshToken); err != nil {
		writeError(c, err)
		return
	}
	h.clearAuthCookies(c)
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}

func (h *AuthHandler) Me(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	current, err := h.auth.CurrentPrincipal(c.Request.Context(), principal.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, current)
}

func (h *AuthHandler) Profile(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	profile, err := h.profile.CurrentProfile(c.Request.Context(), principal)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, profile)
}

func (h *AuthHandler) UpdateProfile(c *gin.Context) {
	var req dto.UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid profile payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	profile, err := h.profile.UpdateCurrentProfile(c.Request.Context(), principal, domainidentity.ProfileUpdate{
		DisplayName: req.DisplayName,
		Email:       req.Email,
		Phone:       req.Phone,
		AvatarURL:   req.AvatarURL,
		AvatarFit:   req.AvatarFit,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, profile)
}

func (h *AuthHandler) UIPreferences(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("Pragma", "no-cache")
	svc, ok := h.profile.(identityUIPreferencesService)
	if !ok {
		apiresponse.Item(c, http.StatusOK, nil)
		return
	}
	prefs, err := svc.CurrentUIPreferences(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, prefs)
}

func (h *AuthHandler) UpdateUIPreferences(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	c.Header("Pragma", "no-cache")
	svc, ok := h.profile.(identityUIPreferencesService)
	if !ok {
		writeError(c, fmt.Errorf("%w: ui preferences sync is unavailable", apperrors.ErrUnsupportedOperation))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var req domainidentity.UIPreferences
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid ui preferences payload")
		return
	}
	prefs, err := svc.UpdateCurrentUIPreferences(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, prefs)
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req dto.ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid password payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	if err := h.profile.ChangeCurrentPassword(c.Request.Context(), principal, domainidentity.PasswordChange{
		CurrentPassword:  req.CurrentPassword,
		NewPassword:      req.NewPassword,
		CurrentSessionID: accessCtx.SessionID,
	}); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}

func (h *AuthHandler) Bootstrap(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	current, err := h.auth.CurrentPrincipal(c.Request.Context(), principal.UserID)
	if err != nil {
		writeError(c, err)
		return
	}

	snapshot := domainaccess.PermissionSnapshot{
		PermissionKeys: []string{},
		VisibleMenuIDs: []string{},
		VisibleMenus:   []domainaccess.VisibleMenu{},
	}
	if h.access != nil {
		snapshot, err = h.access.PermissionSnapshot(c.Request.Context(), current)
		if err != nil {
			writeError(c, err)
			return
		}
	}

	branding := domainsettings.BrandingSettings{}
	if h.settings != nil {
		branding, err = h.settings.ResolveBrandingSettings(c.Request.Context())
		if err != nil {
			writeError(c, err)
			return
		}
	}

	var uiPrefs *domainidentity.UIPreferences
	if svc, ok := h.profile.(identityUIPreferencesService); ok {
		uiPrefs, _ = svc.CurrentUIPreferences(c.Request.Context(), current)
	}

	apiresponse.Item(c, http.StatusOK, authBootstrapResponse{
		User:               current,
		CurrentUser:        current,
		PermissionSnapshot: snapshot,
		Branding:           branding,
		UIPreferences:      uiPrefs,
	})
}

func (h *AuthHandler) IssueStreamTicket(c *gin.Context) {
	var req domainidentity.StreamTicketRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid stream ticket payload")
		return
	}
	item, err := h.streamTickets.IssueStreamTicket(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		apiMiddleware.AccessContextFromContext(c),
		req,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *AuthHandler) OIDCExchange(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	var req dto.OIDCExchangeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid oidc exchange payload")
		return
	}
	result, err := h.federation.ConsumeOIDCExchange(c.Request.Context(), req.Code)
	if err != nil {
		writeError(c, err)
		return
	}
	h.setAuthCookies(c, result)
	apiresponse.Item(c, http.StatusOK, result)
}

func (h *AuthHandler) CreateDesktopAuthAttempt(c *gin.Context) {
	if h.desktop == nil {
		writeError(c, fmt.Errorf("%w: desktop authentication is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	origin, err := authRequestOrigin(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var req dto.DesktopAuthAttemptCreateRequest
	if !bindDesktopAuthJSON(c, &req) {
		return
	}
	attempt, err := h.desktop.CreateDesktopAuthAttempt(c.Request.Context(), domainidentity.DesktopAuthAttemptCreate{
		ProviderID: req.ProviderID, ClientID: req.ClientID, DeviceName: req.DeviceName, ClientVersion: req.ClientVersion,
		RedirectURI: req.RedirectURI, CodeChallenge: req.CodeChallenge, CodeChallengeMethod: req.CodeChallengeMethod,
		PermissionKeys: req.PermissionKeys, AccessMode: req.AccessMode, GovernedAI: req.GovernedAI,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	attempt.AuthorizationURL = origin + "/api/v1/auth/desktop/attempts/" + url.PathEscape(attempt.AttemptID) + "/start"
	apiresponse.Item(c, http.StatusCreated, attempt)
}

func (h *AuthHandler) StartDesktopAuthAttempt(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if h.desktop == nil {
		writeError(c, fmt.Errorf("%w: desktop authentication is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	txCtx, err := h.issueFederationTxContext(c, false)
	if err != nil {
		writeError(c, err)
		return
	}
	var loginURL string
	if originSvc, ok := h.desktop.(identityDesktopAuthOriginService); ok {
		fallbackOrigin, _ := authRequestOrigin(c)
		loginURL, err = originSvc.BeginDesktopAuthAttemptWithOrigin(txCtx, c.Param("attemptID"), fallbackOrigin)
	} else {
		loginURL, err = h.desktop.BeginDesktopAuthAttempt(txCtx, c.Param("attemptID"))
	}
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusTemporaryRedirect, loginURL)
}

func (h *AuthHandler) InspectDesktopWebConsent(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	consentSvc, ok := h.desktop.(identityDesktopWebConsentService)
	if !ok {
		writeError(c, fmt.Errorf("%w: desktop web consent is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	var req dto.DesktopWebConsentInspectRequest
	if !bindDesktopAuthJSON(c, &req) {
		return
	}
	fallbackOrigin, _ := authRequestOrigin(c)
	view, err := consentSvc.InspectDesktopWebConsent(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		apiMiddleware.AccessContextFromContext(c),
		browserHandoffRequestOrigin(c),
		fallbackOrigin,
		domainidentity.DesktopWebConsentInspect{ConsentToken: req.ConsentToken},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, view)
}

func (h *AuthHandler) DecideDesktopWebConsent(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	consentSvc, ok := h.desktop.(identityDesktopWebConsentService)
	if !ok {
		writeError(c, fmt.Errorf("%w: desktop web consent is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	var req dto.DesktopWebConsentDecisionRequest
	if !bindDesktopAuthJSON(c, &req) {
		return
	}
	fallbackOrigin, _ := authRequestOrigin(c)
	result, err := consentSvc.DecideDesktopWebConsent(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		apiMiddleware.AccessContextFromContext(c),
		browserHandoffRequestOrigin(c),
		fallbackOrigin,
		domainidentity.DesktopWebConsentDecision{ConsentToken: req.ConsentToken, Decision: req.Decision},
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, result)
}

func (h *AuthHandler) ExchangeDesktopAuthAttempt(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if h.desktop == nil {
		writeError(c, fmt.Errorf("%w: desktop authentication is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	var req dto.DesktopAuthAttemptExchangeRequest
	if !bindDesktopAuthJSON(c, &req) {
		return
	}
	result, err := h.desktop.ConsumeDesktopAuthAttempt(c.Request.Context(), c.Param("attemptID"), req.Code, req.CodeVerifier)
	if err != nil {
		writeError(c, err)
		return
	}
	// Native desktop clients consume tokens directly from JSON; do not plant stray browser cookies.
	apiresponse.Item(c, http.StatusOK, result)
}

func (h *AuthHandler) GetBrowserHandoff(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if h.browserHandoffs == nil {
		writeError(c, fmt.Errorf("%w: browser handoff is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	handoff, err := h.browserHandoffs.GetBrowserHandoff(c.Request.Context(), c.Param("browserHandoffID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, handoff)
}

func (h *AuthHandler) CompleteBrowserHandoff(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if h.browserHandoffs == nil {
		writeError(c, fmt.Errorf("%w: browser handoff is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	accessToken, _, err := apiMiddleware.SingleProtocolAccessCookie(c)
	if err != nil {
		writeError(c, fmt.Errorf("%w: duplicate authentication cookie", apperrors.ErrUnauthorized))
		return
	}
	refreshToken, _, err := apiMiddleware.SingleRefreshCookie(c)
	if err != nil {
		writeError(c, fmt.Errorf("%w: duplicate authentication cookie", apperrors.ErrUnauthorized))
		return
	}
	completion, result, err := h.browserHandoffs.CompleteBrowserHandoff(
		c.Request.Context(), c.Param("browserHandoffID"), browserHandoffRequestOrigin(c), accessToken, refreshToken,
	)
	if err != nil {
		writeError(c, err)
		return
	}
	h.setAuthCookies(c, result)
	apiresponse.Item(c, http.StatusOK, completion)
}

func browserHandoffRequestOrigin(c *gin.Context) string {
	origins := c.Request.Header.Values("Origin")
	if len(origins) != 1 {
		return ""
	}
	return strings.TrimSpace(origins[0])
}

func setBrowserHandoffResponseHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
}

func (h *AuthHandler) AuditBrowserHandoffFailure(c *gin.Context, reason string) {
	if h.browserHandoffs != nil {
		h.browserHandoffs.AuditBrowserHandoffFailure(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), "", reason)
	}
}

func bindDesktopAuthJSON(c *gin.Context, destination any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxDesktopAuthRequestBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	err := decoder.Decode(destination)
	if err == nil {
		err = decoder.Decode(&struct{}{})
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		apiresponse.Error(c, http.StatusRequestEntityTooLarge, "payload_too_large", "desktop authentication payload exceeds the request limit")
		return false
	}
	apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid desktop authentication payload")
	return false
}

func authRequestOrigin(c *gin.Context) (string, error) {
	origin, _, err := apiMiddleware.TrustedRequestOrigin(c)
	return origin, err
}

func (h *AuthHandler) ProviderLogin(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if postToken := strings.TrimSpace(c.Query("post_token")); postToken != "" {
		h.renderSAMLPostBindingForm(c, c.Param("providerID"), postToken)
		return
	}
	providerID := c.Param("providerID")
	txCtx, err := h.issueFederationTxContext(c, h.isSAMLProvider(c.Request.Context(), providerID))
	if err != nil {
		writeError(c, err)
		return
	}
	loginURL, err := h.federation.BeginProviderLogin(txCtx, providerID, c.Query("return_to"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusTemporaryRedirect, loginURL)
}

func (h *AuthHandler) renderSAMLPostBindingForm(c *gin.Context, providerID, postToken string) {
	postSvc, ok := h.federation.(identitySAMLPostFormService)
	if !ok {
		writeError(c, fmt.Errorf("%w: saml post binding runtime is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	form, err := postSvc.ConsumeSAMLPostLoginForm(c.Request.Context(), providerID, postToken)
	if err != nil {
		writeError(c, err)
		return
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		writeError(c, fmt.Errorf("generate CSP nonce: %w", err))
		return
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	actionOrigin := "'self'"
	if parsed, parseErr := url.Parse(form.ActionURL); parseErr == nil && parsed.Scheme != "" && parsed.Host != "" {
		actionOrigin = parsed.Scheme + "://" + parsed.Host
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><meta charset="utf-8"><title>Redirecting to Identity Provider...</title></head><body><form method="post" action="`)
	b.WriteString(html.EscapeString(form.ActionURL))
	b.WriteString(`"><input type="hidden" name="SAMLRequest" value="`)
	b.WriteString(html.EscapeString(form.EncodedRequest))
	b.WriteString(`">`)
	if form.RelayState != "" {
		b.WriteString(`<input type="hidden" name="RelayState" value="`)
		b.WriteString(html.EscapeString(form.RelayState))
		b.WriteString(`">`)
	}
	b.WriteString(`<noscript><button type="submit">Continue</button></noscript></form><script nonce="`)
	b.WriteString(html.EscapeString(nonce))
	b.WriteString(`">document.forms[0].submit();</script></body></html>`)
	c.Header("Cache-Control", "no-cache, no-store")
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", fmt.Sprintf("default-src 'none'; script-src 'nonce-%s'; form-action %s; frame-ancestors 'none'", nonce, actionOrigin))
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(b.String()))
}

func (h *AuthHandler) ProviderLink(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	providerID := c.Param("providerID")
	txCtx, err := h.issueFederationTxContext(c, h.isSAMLProvider(c.Request.Context(), providerID))
	if err != nil {
		writeError(c, err)
		return
	}
	loginURL, err := h.federation.BeginProviderLink(txCtx, apiMiddleware.PrincipalFromContext(c), providerID, c.Query("return_to"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, gin.H{"url": loginURL})
}

func (h *AuthHandler) ProviderCallback(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if tickets, ok := c.Request.URL.Query()["saml_link_ticket"]; ok {
		h.completeSAMLAccountLink(c, tickets)
		return
	}
	ctx := consumeFederationTxContext(c)
	code := firstNonEmpty(c.Query("code"), c.Query("authCode"))
	redirectURL, err := h.federation.HandleProviderCallback(ctx, c.Param("providerID"), c.Query("state"), code)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusTemporaryRedirect, redirectURL)
}

func (h *AuthHandler) completeSAMLAccountLink(c *gin.Context, tickets []string) {
	service, ok := h.saml.(identitySAMLLinkService)
	if !ok {
		writeError(c, fmt.Errorf("%w: SAML account linking is unavailable", apperrors.ErrUnsupportedOperation))
		return
	}
	if len(tickets) != 1 || strings.TrimSpace(tickets[0]) == "" {
		writeError(c, fmt.Errorf("%w: invalid SAML link ticket", apperrors.ErrInvalidArgument))
		return
	}
	access := apiMiddleware.AccessContextFromContext(c)
	principal := apiMiddleware.PrincipalFromContext(c)
	if access.TokenKind != "session_access" || access.SessionID == "" || principal.UserID == "" {
		writeError(c, fmt.Errorf("%w: sign in to complete SAML account linking", apperrors.ErrUnauthorized))
		return
	}
	redirect, err := service.CompleteSAMLAccountLink(c.Request.Context(), c.Param("providerID"), tickets[0], principal)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, redirect)
}

func (h *AuthHandler) SAMLACS(c *gin.Context) {
	setBrowserHandoffResponseHeaders(c)
	if h.saml == nil {
		writeError(c, fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSAMLACSRequestBytes)
	if err := c.Request.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			apiresponse.Error(c, http.StatusRequestEntityTooLarge, "payload_too_large", "SAML response exceeds the request limit")
			return
		}
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid SAML response form")
		return
	}
	ctx := consumeFederationTxContext(c)
	redirectURL, err := h.saml.HandleSAMLResponse(ctx, c.Param("providerID"), c.PostForm("SAMLResponse"), c.PostForm("RelayState"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, redirectURL)
}

func (h *AuthHandler) isSAMLProvider(ctx context.Context, providerID string) bool {
	if h.auth == nil || strings.TrimSpace(providerID) == "" {
		return false
	}
	for _, item := range h.auth.ListProviders(ctx) {
		if item.ID == providerID && strings.EqualFold(item.Type, "saml") {
			return true
		}
	}
	return false
}

func (h *AuthHandler) issueFederationTxContext(c *gin.Context, crossSitePost bool) (context.Context, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate login transaction token: %w", err)
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	isHTTPS := apiMiddleware.IsTrustedHTTPS(c)
	name, path := federationTxCookieName, "/api/v1/auth/login"
	if isHTTPS {
		name, path = hostFederationTxCookieName, "/"
	}
	sameSite := http.SameSiteLaxMode
	if crossSitePost && isHTTPS {
		sameSite = http.SameSiteNoneMode
	}
	// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    raw,
		Path:     path,
		MaxAge:   600,
		Secure:   isHTTPS,
		HttpOnly: true,
		SameSite: sameSite,
	})
	sum := sha256.Sum256([]byte(raw))
	return domainidentity.WithFederationTxHash(c.Request.Context(), hex.EncodeToString(sum[:])), nil
}

func consumeFederationTxContext(c *gin.Context) context.Context {
	isHTTPS := apiMiddleware.IsTrustedHTTPS(c)
	name, path := federationTxCookieName, "/api/v1/auth/login"
	if isHTTPS {
		name, path = hostFederationTxCookieName, "/"
	}
	raw, found, err := apiMiddleware.SingleCookieValue(c.Request, name)
	if found {
		// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
		http.SetCookie(c.Writer, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     path,
			MaxAge:   -1,
			Secure:   isHTTPS,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
	}
	ctx := c.Request.Context()
	if err == nil && found && raw != "" {
		sum := sha256.Sum256([]byte(raw))
		ctx = domainidentity.WithFederationTxHash(ctx, hex.EncodeToString(sum[:]))
	}
	if principal := apiMiddleware.PrincipalFromContext(c); strings.TrimSpace(principal.UserID) != "" {
		ctx = domainidentity.WithFederationActorUserID(ctx, principal.UserID)
	}
	return ctx
}

func (h *AuthHandler) SAMLMetadata(c *gin.Context) {
	if h.saml == nil {
		writeError(c, fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	metadata, err := h.saml.SAMLMetadata(c.Request.Context(), c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/samlmetadata+xml; charset=utf-8", metadata)
}

func (h *AuthHandler) ListSessions(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	limit := 100
	items, err := h.sessions.ListActiveSessions(c.Request.Context(), principal, limit)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *AuthHandler) RevokeSession(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.sessions.RevokeSessionByID(c.Request.Context(), principal, c.Param("sessionID")); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, gin.H{"status": "ok"})
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
