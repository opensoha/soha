package providerportal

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
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apierrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	appportal "github.com/opensoha/soha/internal/application/providerportal"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type PortalReader interface {
	PortalBootstrap(context.Context, domainidentity.Principal) (domainportal.PortalBootstrap, error)
	ListPortalApplications(context.Context, domainidentity.Principal) ([]domainportal.Application, error)
	GetPortalApplication(context.Context, domainidentity.Principal, string) (domainportal.Application, error)
}

type PortalInteractor interface {
	Launch(context.Context, domainidentity.Principal, string) (domainportal.LaunchDecision, error)
	SetFavorite(context.Context, domainidentity.Principal, string) (domainportal.Application, error)
	DeleteFavorite(context.Context, domainidentity.Principal, string) error
}

type BrowserHandoffIssuer interface {
	CreateBrowserHandoff(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainportal.Application, string) (domainportal.BrowserHandoff, error)
	AuditBrowserHandoffFailure(context.Context, domainidentity.Principal, string, string)
}

type ApplicationService interface {
	ListApplications(context.Context, domainidentity.Principal, domainportal.ApplicationFilter) ([]domainportal.Application, error)
	GetApplication(context.Context, domainidentity.Principal, string) (domainportal.Application, error)
	CreateApplication(context.Context, domainidentity.Principal, domainportal.ApplicationInput) (domainportal.Application, error)
	UpdateApplication(context.Context, domainidentity.Principal, string, domainportal.ApplicationInput) (domainportal.Application, error)
	DeleteApplication(context.Context, domainidentity.Principal, string) error
	ProviderCapabilities() []domainportal.ProviderCapability
	IdentityRuntimeCapabilities() domainportal.IdentityRuntimeCapability
}

type PolicyService interface {
	ListPolicies(context.Context, domainidentity.Principal, domainportal.ApplicationFilter) ([]domainportal.ApplicationPolicy, error)
	GetPolicy(context.Context, domainidentity.Principal, string) (domainportal.ApplicationPolicy, error)
	UpdatePolicy(context.Context, domainidentity.Principal, string, domainportal.ApplicationPolicyInput) (domainportal.ApplicationPolicy, error)
}

type OIDCService interface {
	Discovery(string) domainprovider.DiscoveryDocument
	JWKS(context.Context) (domainprovider.JWKS, error)
	Authorize(context.Context, string, domainidentity.Principal, domainprovider.AuthorizeInput) (domainprovider.AuthorizeResult, error)
	Token(context.Context, string, domainprovider.TokenInput) (domainprovider.TokenResponse, error)
	Introspect(context.Context, string, string, domainprovider.ClientAuthInput) (domainprovider.IntrospectionResponse, error)
	Revoke(context.Context, string, string, domainprovider.ClientAuthInput) error
	UserInfo(context.Context, string, string) (domainprovider.UserInfoResponse, error)
}

type OIDCLogoutService interface {
	EndSession(context.Context, string, domainprovider.EndSessionInput) (domainprovider.EndSessionResult, error)
}

type OIDCConsentService interface {
	InspectOIDCConsent(context.Context, domainidentity.Principal, string) (domainprovider.OIDCConsentView, error)
	DecideOIDCConsent(context.Context, domainidentity.Principal, domainprovider.OIDCConsentDecisionInput) (domainprovider.OIDCConsentDecisionResult, error)
	ListUserOIDCGrants(context.Context, domainidentity.Principal) ([]domainprovider.OIDCAuthorizedAppView, error)
	RevokeUserOIDCGrant(context.Context, string, domainidentity.Principal, string) error
}

type oidcLogoutConfirmationService interface {
	IssueOIDCLogoutConfirmation(sessionID string) string
	VerifyOIDCLogoutConfirmation(sessionID, token string) bool
}

type SAMLService interface {
	SAMLProviderMetadata(context.Context, string, string) ([]byte, error)
	PrepareSAMLSSOLogin(context.Context, string, string, appidentityprovider.SAMLRequestInput) (string, error)
	ResumeSAMLSSO(context.Context, string, string) (appidentityprovider.SAMLRequestInput, error)
	SAMLSSO(context.Context, string, string, string, domainidentity.Principal, appidentityprovider.SAMLRequestInput) (appidentityprovider.SAMLSSOResult, error)
	RotateSAMLCertificate(context.Context, domainidentity.Principal, string, sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error)
	RotateSAMLProviderCertificate(context.Context, domainidentity.Principal, string, sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error)
}

type samlBoundFlowService interface {
	PrepareSAMLSSOLoginBound(context.Context, string, string, string, appidentityprovider.SAMLRequestInput) (appidentityprovider.SAMLPrepareResult, error)
	ResumeSAMLSSOBound(context.Context, string, string, string) (appidentityprovider.SAMLRequestInput, error)
}

type samlCertificateAdminService interface {
	ListSAMLProviderCertificates(context.Context, domainidentity.Principal, string) ([]domainprovider.SAMLCertificateInfo, error)
	StageSAMLProviderCertificate(context.Context, domainidentity.Principal, string) (domainprovider.SAMLCertificateInfo, error)
	PromoteSAMLProviderCertificate(context.Context, domainidentity.Principal, string, string, sohaapi.SAMLCertificateRotateRequest) (sohaapi.SAMLCertificateRotation, error)
}

type ProxyService interface {
	ProxyAuth(context.Context, domainidentity.Principal, domainprovider.ProxyAuthInput) (domainprovider.ProxyAuthResult, error)
	ProxyCookieDomain(context.Context, domainprovider.ProxyAuthInput) (string, error)
	IssueProxySession(context.Context, domainidentity.Principal, domainidentity.AccessContext) (domainprovider.ProxySession, error)
}

type ProviderService interface {
	ListProviders(context.Context, domainidentity.Principal, domainprovider.ProviderFilter) ([]domainprovider.Provider, error)
	GetProvider(context.Context, domainidentity.Principal, string) (domainprovider.Provider, error)
	CreateProvider(context.Context, domainidentity.Principal, domainprovider.ProviderInput) (domainprovider.Provider, error)
	UpdateProvider(context.Context, domainidentity.Principal, string, domainprovider.ProviderInput) (domainprovider.Provider, error)
	DeleteProvider(context.Context, domainidentity.Principal, string) error
	GetProviderSetup(context.Context, domainidentity.Principal, string, string) (sohaapi.IdentityProviderSetup, error)
	GetProviderUserMetadata(context.Context, domainidentity.Principal, string, string, string) (sohaapi.IdentityProviderUserMetadata, error)
}

type OutpostService interface {
	ListOutposts(context.Context, domainidentity.Principal, domainprovider.OutpostFilter) ([]domainprovider.Outpost, error)
	GetOutpost(context.Context, domainidentity.Principal, string) (domainprovider.Outpost, error)
	CreateOutpost(context.Context, domainidentity.Principal, domainprovider.OutpostInput) (domainprovider.Outpost, error)
	UpdateOutpost(context.Context, domainidentity.Principal, string, domainprovider.OutpostInput) (domainprovider.Outpost, error)
	RotateOutpostToken(context.Context, domainidentity.Principal, string) (domainprovider.Outpost, error)
	DeleteOutpost(context.Context, domainidentity.Principal, string) error
}

type OutpostContractRuntimeService interface {
	ClaimIdentityOutpostRuntime(context.Context, string, sohaapi.IdentityOutpostClaimRequest) (*sohaapi.IdentityOutpostRuntimeConfig, error)
	HeartbeatIdentityOutpostRuntime(context.Context, string, string, sohaapi.IdentityOutpostHeartbeatRequest) (sohaapi.IdentityOutpostHeartbeat, error)
	CheckIdentityOutpostAccess(context.Context, string, string, sohaapi.IdentityOutpostAccessCheckRequest) (sohaapi.IdentityOutpostAccessCheck, error)
	RecordIdentityOutpostRuntimeEvents(context.Context, string, string, sohaapi.IdentityOutpostEventBatchRequest) (sohaapi.OperationStatus, error)
}

type OIDCClientService interface {
	ListOIDCClients(context.Context, domainidentity.Principal, string) ([]domainprovider.OIDCClient, error)
	GetOIDCClient(context.Context, domainidentity.Principal, string) (domainprovider.OIDCClient, error)
	RevealOIDCClientSecret(context.Context, domainidentity.Principal, string) (domainprovider.OIDCClientSecretReveal, error)
	CreateOIDCClient(context.Context, domainidentity.Principal, string, domainprovider.OIDCClientInput) (domainprovider.OIDCClientCreated, error)
	UpdateOIDCClient(context.Context, domainidentity.Principal, string, domainprovider.OIDCClientInput) (domainprovider.OIDCClient, error)
	DeleteOIDCClient(context.Context, domainidentity.Principal, string) error
	RotateSigningKey(context.Context, domainidentity.Principal, string) (domainprovider.SigningKey, error)
}

type Services struct {
	PortalReader           PortalReader
	PortalInteractor       PortalInteractor
	BrowserHandoffs        BrowserHandoffIssuer
	Applications           ApplicationService
	ApplicationOnboarding  ApplicationOnboardingService
	Policies               PolicyService
	Providers              ProviderService
	Outposts               OutpostService
	OIDCClients            OIDCClientService
	OIDC                   OIDCService
	OIDCLogout             OIDCLogoutService
	UIPreferences          UIPreferencesReader
	SAML                   SAMLService
	Proxy                  ProxyService
	OutpostContractRuntime OutpostContractRuntimeService
	AccessURL              interface{ AccessURL() string }
}

type Handler struct {
	portalHandler
	applicationHandler
	applicationOnboardingHandler
	policyHandler
	providerHandler
	outpostHandler
	oidcClientHandler
	oidcHandler
	samlHandler
	proxyHandler
	outpostContractRuntimeHandler
}

type portalHandler struct {
	reader          PortalReader
	interactor      PortalInteractor
	browserHandoffs BrowserHandoffIssuer
	handoffLimits   *apiMiddleware.BoundedRateLimiter
	accessURL       interface{ AccessURL() string }
}

type applicationHandler struct {
	service ApplicationService
}

type policyHandler struct {
	service PolicyService
}

type providerHandler struct {
	service   ProviderService
	accessURL interface{ AccessURL() string }
}

type outpostHandler struct {
	service OutpostService
}

type oidcClientHandler struct {
	service OIDCClientService
}

type UIPreferencesReader interface {
	CurrentUIPreferences(context.Context, domainidentity.Principal) (*domainidentity.UIPreferences, error)
}

type oidcHandler struct {
	service   OIDCService
	logout    OIDCLogoutService
	consent   OIDCConsentService
	uiPrefs   UIPreferencesReader
	accessURL interface{ AccessURL() string }
	reauth    reauthCookieService
}

type samlHandler struct {
	service   SAMLService
	accessURL interface{ AccessURL() string }
	reauth    reauthCookieService
}

type reauthCookieService interface {
	SignReauthCookie(flow, payload string) []byte
	VerifyReauthCookie(ctx context.Context, flow, payload string, signature []byte, userID, sessionID string, issuedAt time.Time) bool
}

type proxyHandler struct {
	service   ProxyService
	accessURL interface{ AccessURL() string }
}

type outpostContractRuntimeHandler struct{ service OutpostContractRuntimeService }

const (
	proxySessionCookieName    = "soha_proxy_session"
	oidcReauthCookieName      = "soha_oidc_reauth"
	hostOIDCReauthCookieName  = "__Host-soha_oidc_reauth"
	samlTxCookieName          = "soha_saml_tx"
	hostSamlTxCookieName      = "__Host-soha_saml_tx"
	samlReauthCookieName      = "soha_saml_reauth"
	hostSamlReauthCookieName  = "__Host-soha_saml_reauth"
	maxSAMLSSORequestBodySize = 2 << 20
	maxOIDCAuthorizeBodySize  = 64 << 10
)

func New(services Services) *Handler {
	oidcReauth, _ := services.OIDC.(reauthCookieService)
	oidcConsent, _ := services.OIDC.(OIDCConsentService)
	samlReauth, _ := services.SAML.(reauthCookieService)
	return &Handler{
		portalHandler: portalHandler{
			reader:          services.PortalReader,
			interactor:      services.PortalInteractor,
			browserHandoffs: services.BrowserHandoffs,
			handoffLimits:   apiMiddleware.NewBoundedRateLimiter(10_000),
			accessURL:       services.AccessURL,
		},
		applicationHandler:            applicationHandler{service: services.Applications},
		applicationOnboardingHandler:  applicationOnboardingHandler{service: services.ApplicationOnboarding},
		policyHandler:                 policyHandler{service: services.Policies},
		providerHandler:               providerHandler{service: services.Providers, accessURL: services.AccessURL},
		outpostHandler:                outpostHandler{service: services.Outposts},
		oidcClientHandler:             oidcClientHandler{service: services.OIDCClients},
		oidcHandler:                   oidcHandler{service: services.OIDC, logout: services.OIDCLogout, consent: oidcConsent, uiPrefs: services.UIPreferences, accessURL: services.AccessURL, reauth: oidcReauth},
		samlHandler:                   samlHandler{service: services.SAML, accessURL: services.AccessURL, reauth: samlReauth},
		proxyHandler:                  proxyHandler{service: services.Proxy, accessURL: services.AccessURL},
		outpostContractRuntimeHandler: outpostContractRuntimeHandler{service: services.OutpostContractRuntime},
	}
}

func (h *portalHandler) PortalBootstrap(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.reader.PortalBootstrap(portalAccessContext(c), principal)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *portalHandler) ListPortalApplications(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.reader.ListPortalApplications(portalAccessContext(c), principal)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *portalHandler) GetPortalApplication(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.reader.GetPortalApplication(portalAccessContext(c), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

type twoPhasePortalLauncher interface {
	AuthorizeLaunch(context.Context, domainidentity.Principal, string) (domainportal.LaunchDecision, error)
	CompleteLaunch(context.Context, domainidentity.Principal, domainportal.LaunchDecision)
	RecordDeniedLaunch(context.Context, domainidentity.Principal, domainportal.Application, string)
}

func (h *portalHandler) LaunchPortalApplication(c *gin.Context) {
	surface, ok := portalLaunchSurface(c)
	if !ok {
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	ctx := portalAccessContext(c)
	if surface != string(sohaapi.Desktop) {
		item, err := h.interactor.Launch(ctx, principal, c.Param("applicationID"))
		if err != nil {
			writeError(c, err)
			return
		}
		apiresponse.Item(c, http.StatusOK, item)
		return
	}
	if h.browserHandoffs == nil {
		writeError(c, fmt.Errorf("%w: browser handoff is not enabled", apperrors.ErrUnsupportedOperation))
		return
	}
	access := apiMiddleware.AccessContextFromContext(c)
	allowed, retryAfter := h.handoffLimits.Allow("browser-handoff-create|"+principal.UserID+"|"+access.SessionID, 20, time.Minute)
	if !allowed {
		c.Header("Retry-After", strconv.Itoa(retryAfter))
		h.browserHandoffs.AuditBrowserHandoffFailure(c.Request.Context(), principal, c.Param("applicationID"), "rate_limited")
		apiresponse.Error(c, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	audience := issuerFromRequest(c, h.accessURL)

	// Authorize launch BEFORE creating handoff, and record "allow" launch + audit
	// ONLY AFTER desktop handoff creation succeeds.
	twoPhase, hasTwoPhase := h.interactor.(twoPhasePortalLauncher)
	var item domainportal.LaunchDecision
	var err error
	if hasTwoPhase {
		item, err = twoPhase.AuthorizeLaunch(ctx, principal, c.Param("applicationID"))
	} else {
		item, err = h.interactor.Launch(ctx, principal, c.Param("applicationID"))
	}
	if err != nil {
		writeError(c, err)
		return
	}
	handoff, err := h.browserHandoffs.CreateBrowserHandoff(c.Request.Context(), principal, access, item.Application, audience)
	if err != nil {
		if hasTwoPhase {
			twoPhase.RecordDeniedLaunch(ctx, principal, item.Application, "desktop_handoff_failed")
		}
		writeError(c, err)
		return
	}
	item.LaunchURL = "/auth/browser-handoff/" + url.PathEscape(handoff.ID)
	item.Application.LaunchURL = item.LaunchURL
	item.HandoffExpiresAt = &handoff.ExpiresAt
	if hasTwoPhase {
		twoPhase.CompleteLaunch(ctx, principal, item)
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func portalLaunchSurface(c *gin.Context) (string, bool) {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return string(sohaapi.Web), true
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	var request sohaapi.PortalLaunchRequest
	err := decoder.Decode(&request)
	if err == nil {
		err = decoder.Decode(&struct{}{})
		if errors.Is(err, io.EOF) && request.Surface == "" {
			return string(sohaapi.Web), true
		}
		if errors.Is(err, io.EOF) && request.Surface.Valid() {
			return string(request.Surface), true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		apiresponse.Error(c, http.StatusRequestEntityTooLarge, "payload_too_large", "portal launch payload exceeds the request limit")
		return "", false
	}
	apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid portal launch payload")
	return "", false
}

func (h *portalHandler) SetFavorite(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.interactor.SetFavorite(portalAccessContext(c), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *portalHandler) DeleteFavorite(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.interactor.DeleteFavorite(c.Request.Context(), principal, c.Param("applicationID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *applicationHandler) ListIdentityApplications(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.service.ListApplications(c.Request.Context(), principal, domainportal.ApplicationFilter{
		Query:  c.Query("q"),
		Status: c.Query("status"),
		Limit:  parseLimit(c.Query("limit"), 0),
		Offset: parseOffset(c.Query("offset")),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *applicationHandler) GetIdentityApplication(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetApplication(c.Request.Context(), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *applicationHandler) CreateIdentityApplication(c *gin.Context) {
	var req domainportal.ApplicationInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid identity application payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.CreateApplication(c.Request.Context(), principal, req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *applicationHandler) UpdateIdentityApplication(c *gin.Context) {
	var req domainportal.ApplicationInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid identity application payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.UpdateApplication(c.Request.Context(), principal, c.Param("applicationID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *applicationHandler) DeleteIdentityApplication(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.service.DeleteApplication(c.Request.Context(), principal, c.Param("applicationID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *policyHandler) ListIdentityPolicies(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.service.ListPolicies(c.Request.Context(), principal, domainportal.ApplicationFilter{
		Query:  c.Query("q"),
		Status: c.Query("status"),
		Limit:  parseLimit(c.Query("limit"), 0),
		Offset: parseOffset(c.Query("offset")),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *policyHandler) GetIdentityPolicy(c *gin.Context) {
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetPolicy(c.Request.Context(), principal, c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *policyHandler) UpdateIdentityPolicy(c *gin.Context) {
	var req domainportal.ApplicationPolicyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid identity policy payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.UpdatePolicy(c.Request.Context(), principal, c.Param("applicationID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *applicationHandler) ProviderCapabilities(c *gin.Context) {
	apiresponse.Items(c, http.StatusOK, h.service.ProviderCapabilities())
}

func (h *applicationHandler) IdentityRuntimeCapabilities(c *gin.Context) {
	apiresponse.Item(c, http.StatusOK, h.service.IdentityRuntimeCapabilities())
}

func (h *providerHandler) ListIdentityProviders(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.service.ListProviders(c.Request.Context(), principal, domainprovider.ProviderFilter{
		ApplicationID: c.Query("applicationId"),
		Type:          c.Query("type"),
		Status:        c.Query("status"),
		Limit:         parseLimit(c.Query("limit"), 0),
		Offset:        parseOffset(c.Query("offset")),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *providerHandler) GetIdentityProvider(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetProvider(c.Request.Context(), principal, c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *providerHandler) CreateIdentityProvider(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.ProviderInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid identity provider payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.CreateProvider(c.Request.Context(), principal, req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *providerHandler) UpdateIdentityProvider(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.ProviderInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid identity provider payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.UpdateProvider(c.Request.Context(), principal, c.Param("providerID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *providerHandler) DeleteIdentityProvider(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.service.DeleteProvider(c.Request.Context(), principal, c.Param("providerID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *outpostHandler) ListOutposts(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.service.ListOutposts(c.Request.Context(), principal, domainprovider.OutpostFilter{
		Mode:   c.Query("mode"),
		Limit:  parseLimit(c.Query("limit"), 0),
		Offset: parseOffset(c.Query("offset")),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *outpostHandler) GetOutpost(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetOutpost(c.Request.Context(), principal, c.Param("outpostID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *outpostHandler) CreateOutpost(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.OutpostInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid outpost payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.CreateOutpost(c.Request.Context(), principal, req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *outpostHandler) UpdateOutpost(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.OutpostInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid outpost payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.UpdateOutpost(c.Request.Context(), principal, c.Param("outpostID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *outpostHandler) DeleteOutpost(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.service.DeleteOutpost(c.Request.Context(), principal, c.Param("outpostID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *outpostHandler) RotateOutpostToken(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.RotateOutpostToken(c.Request.Context(), principal, c.Param("outpostID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcClientHandler) ListOIDCClients(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	items, err := h.service.ListOIDCClients(c.Request.Context(), principal, c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *oidcClientHandler) GetOIDCClient(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetOIDCClient(c.Request.Context(), principal, c.Param("clientID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcClientHandler) RevealOIDCClientSecret(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.RevealOIDCClientSecret(c.Request.Context(), principal, c.Param("clientID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcClientHandler) CreateOIDCClient(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.OIDCClientInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid oidc client payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	providerID := strings.TrimSpace(c.Param("providerID"))
	item, err := h.service.CreateOIDCClient(c.Request.Context(), principal, providerID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	if item.ClientSecret != "" {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *oidcClientHandler) UpdateOIDCClient(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var req domainprovider.OIDCClientInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid oidc client payload")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.UpdateOIDCClient(c.Request.Context(), principal, c.Param("clientID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcClientHandler) DeleteOIDCClient(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	if err := h.service.DeleteOIDCClient(c.Request.Context(), principal, c.Param("clientID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *oidcClientHandler) RotateSigningKey(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: identity provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.RotateSigningKey(c.Request.Context(), principal, c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcHandler) OIDCDiscovery(c *gin.Context) {
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	setOIDCPublicCacheHeaders(c)
	c.JSON(http.StatusOK, h.service.Discovery(issuerFromRequest(c, h.accessURL)))
}

func (h *samlHandler) SAMLMetadata(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: SAML provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	metadata, err := h.service.SAMLProviderMetadata(c.Request.Context(), issuerFromRequest(c, h.accessURL), c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "application/samlmetadata+xml; charset=utf-8", metadata)
}

func (h *samlHandler) SAMLSSO(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: SAML provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	setOIDCNoStoreHeaders(c, true)
	input, ok := parseSAMLSSORequestInput(c)
	if !ok {
		return
	}
	providerID := c.Param("providerID")
	issuer := issuerFromRequest(c, h.accessURL)
	principal := apiMiddleware.PrincipalFromContext(c)
	resumeToken := c.Query("resume")
	if principal.UserID == "" {
		h.handleUnauthenticatedSAMLSSO(c, issuer, providerID, resumeToken, input)
		return
	}
	if resumeToken != "" {
		var err error
		input, err = h.resumeSAMLSSOInput(c, providerID, resumeToken)
		if err != nil {
			writeError(c, err)
			return
		}
	}
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	input.ReauthSatisfied = consumeReauthCookie(c, h.reauth, samlReauthCookieName, hostSamlReauthCookieName, "/saml2/idp", accessCtx.SessionID)
	result, err := h.service.SAMLSSO(portalAccessContext(c), issuer, providerID, accessCtx.SessionID, principal, input)
	if err != nil {
		var forceAuthnErr *domainprovider.SAMLForceAuthnError
		if errors.As(err, &forceAuthnErr) {
			h.redirectSAMLForceAuthn(c, issuer, providerID, accessCtx.SessionID, input)
			return
		}
		if errors.Is(err, apperrors.ErrMFARequired) {
			h.redirectSAMLStepUp(c, issuer, providerID, input)
			return
		}
		writeError(c, err)
		return
	}
	writeSAMLPostHTMLResponse(c, result)
}

func parseSAMLSSORequestInput(c *gin.Context) (appidentityprovider.SAMLRequestInput, bool) {
	encoded := c.Query("SAMLRequest")
	relayState := c.Query("RelayState")
	if c.Request.Method == http.MethodPost {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSAMLSSORequestBodySize)
		if err := c.Request.ParseForm(); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				apiresponse.Error(c, http.StatusRequestEntityTooLarge, "payload_too_large", "SAML request exceeds the request limit")
				return appidentityprovider.SAMLRequestInput{}, false
			}
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid SAML request form")
			return appidentityprovider.SAMLRequestInput{}, false
		}
		encoded, relayState = c.PostForm("SAMLRequest"), c.PostForm("RelayState")
	}
	return appidentityprovider.SAMLRequestInput{
		Method: c.Request.Method, Encoded: encoded, RelayState: relayState,
		RawQuery: c.Request.URL.RawQuery,
	}, true
}

func (h *samlHandler) handleUnauthenticatedSAMLSSO(c *gin.Context, issuer, providerID, resumeToken string, input appidentityprovider.SAMLRequestInput) {
	if resumeToken == "" {
		prepared, err := h.prepareSAMLWithTxCookie(c, issuer, providerID, input)
		if err != nil {
			writeError(c, err)
			return
		}
		if prepared.PassiveResult != nil {
			writeSAMLPostHTMLResponse(c, *prepared.PassiveResult)
			return
		}
		resumeToken = prepared.ResumeToken
	}
	returnTo := "/saml2/idp/" + url.PathEscape(providerID) + "/sso?resume=" + url.QueryEscape(resumeToken)
	c.Redirect(http.StatusFound, "/login?return_to="+url.QueryEscape(returnTo))
}

func (h *samlHandler) redirectSAMLForceAuthn(c *gin.Context, issuer, providerID, sessionID string, input appidentityprovider.SAMLRequestInput) {
	prepared, err := h.prepareSAMLWithTxCookie(c, issuer, providerID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	setReauthCookie(c, h.reauth, samlReauthCookieName, hostSamlReauthCookieName, "/saml2/idp", sessionID)
	returnTo := "/saml2/idp/" + url.PathEscape(providerID) + "/sso?resume=" + url.QueryEscape(prepared.ResumeToken)
	c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/login")+"?reauth=1&return_to="+url.QueryEscape(returnTo))
}

func (h *samlHandler) redirectSAMLStepUp(c *gin.Context, issuer, providerID string, input appidentityprovider.SAMLRequestInput) {
	prepared, err := h.prepareSAMLWithTxCookie(c, issuer, providerID, input)
	if err != nil {
		writeError(c, err)
		return
	}
	if prepared.PassiveResult != nil {
		writeSAMLPostHTMLResponse(c, *prepared.PassiveResult)
		return
	}
	returnTo := "/saml2/idp/" + url.PathEscape(providerID) + "/sso?resume=" + url.QueryEscape(prepared.ResumeToken)
	c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/auth/step-up")+"?return_to="+url.QueryEscape(returnTo))
}

func (h *samlHandler) prepareSAMLWithTxCookie(c *gin.Context, issuer, providerID string, input appidentityprovider.SAMLRequestInput) (appidentityprovider.SAMLPrepareResult, error) {
	if bound, ok := h.service.(samlBoundFlowService); ok {
		txBytes := make([]byte, 32)
		if _, err := rand.Read(txBytes); err != nil {
			return appidentityprovider.SAMLPrepareResult{}, fmt.Errorf("generate SAML transaction cookie: %w", err)
		}
		txToken := base64.RawURLEncoding.EncodeToString(txBytes)
		txSum := sha256.Sum256([]byte(txToken))
		prepared, err := bound.PrepareSAMLSSOLoginBound(c.Request.Context(), issuer, providerID, hex.EncodeToString(txSum[:]), input)
		if err != nil {
			return appidentityprovider.SAMLPrepareResult{}, err
		}
		if prepared.PassiveResult == nil {
			setSAMLTxCookie(c, txToken)
		}
		return prepared, nil
	}
	token, err := h.service.PrepareSAMLSSOLogin(c.Request.Context(), issuer, providerID, input)
	return appidentityprovider.SAMLPrepareResult{ResumeToken: token}, err
}

func (h *samlHandler) resumeSAMLSSOInput(c *gin.Context, providerID, resumeToken string) (appidentityprovider.SAMLRequestInput, error) {
	if bound, ok := h.service.(samlBoundFlowService); ok {
		txToken := consumeSAMLTxCookie(c)
		txHash := ""
		if txToken != "" {
			sum := sha256.Sum256([]byte(txToken))
			txHash = hex.EncodeToString(sum[:])
		}
		return bound.ResumeSAMLSSOBound(c.Request.Context(), providerID, resumeToken, txHash)
	}
	return h.service.ResumeSAMLSSO(c.Request.Context(), providerID, resumeToken)
}

func setSAMLTxCookie(c *gin.Context, value string) {
	isHTTPS := requestIsHTTPS(c)
	name, path := samlTxCookieName, "/saml2/idp"
	if isHTTPS {
		name, path = hostSamlTxCookieName, "/"
	}
	// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   600,
		Secure:   isHTTPS,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func consumeSAMLTxCookie(c *gin.Context) string {
	isHTTPS := requestIsHTTPS(c)
	name, path := samlTxCookieName, "/saml2/idp"
	if isHTTPS {
		name, path = hostSamlTxCookieName, "/"
	}
	val, found, err := apiMiddleware.SingleCookieValue(c.Request, name)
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
	if err != nil || !found {
		return ""
	}
	return val
}

func writeSAMLPostHTMLResponse(c *gin.Context, result appidentityprovider.SAMLSSOResult) {
	c.Header("Cache-Control", "no-cache, no-store")
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Frame-Options", "DENY")
	c.Header("X-Content-Type-Options", "nosniff")
	if result.CSPNonce != "" {
		formAction := "'self'"
		if result.ACSOrigin != "" {
			formAction = result.ACSOrigin
		}
		c.Header("Content-Security-Policy", fmt.Sprintf("default-src 'none'; script-src 'nonce-%s'; form-action %s; frame-ancestors 'none'", result.CSPNonce, formAction))
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", result.HTML)
}

func (h *samlHandler) ListSAMLProviderCertificates(c *gin.Context) {
	admin, ok := h.service.(samlCertificateAdminService)
	if !ok {
		writeError(c, fmt.Errorf("%w: SAML certificate listing is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	items, err := admin.ListSAMLProviderCertificates(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *samlHandler) StageSAMLProviderCertificate(c *gin.Context) {
	admin, ok := h.service.(samlCertificateAdminService)
	if !ok {
		writeError(c, fmt.Errorf("%w: SAML certificate staging is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	item, err := admin.StageSAMLProviderCertificate(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("providerID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *samlHandler) PromoteSAMLProviderCertificate(c *gin.Context) {
	admin, ok := h.service.(samlCertificateAdminService)
	if !ok {
		writeError(c, fmt.Errorf("%w: SAML certificate promotion is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var payload struct {
		CertificateID  string `json:"certificateId"`
		OverlapSeconds int    `json:"overlapSeconds"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&payload); err != nil {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid SAML certificate promotion payload")
			return
		}
	}
	item, err := admin.PromoteSAMLProviderCertificate(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("providerID"), payload.CertificateID, sohaapi.SAMLCertificateRotateRequest{OverlapSeconds: payload.OverlapSeconds})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *samlHandler) RotateSAMLCertificate(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: SAML provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var request sohaapi.SAMLCertificateRotateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid SAML certificate rotation payload")
		return
	}
	item, err := h.service.RotateSAMLCertificate(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("certificateID"), request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *samlHandler) RotateSAMLProviderCertificate(c *gin.Context) {
	if h.service == nil {
		writeError(c, fmt.Errorf("%w: SAML provider service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	var request sohaapi.SAMLCertificateRotateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid SAML certificate rotation payload")
		return
	}
	item, err := h.service.RotateSAMLProviderCertificate(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("providerID"), request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcHandler) OIDCAuthorize(c *gin.Context) {
	setOIDCNoStoreHeaders(c, true)
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	params, returnURI, ok := oidcAuthorizeParams(c)
	if !ok {
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	reauthSatisfied := consumeReauthCookie(c, h.reauth, oidcReauthCookieName, hostOIDCReauthCookieName, "/oauth2/authorize", accessCtx.SessionID)
	result, err := h.service.Authorize(c.Request.Context(), issuerFromRequest(c, h.accessURL), principal, domainprovider.AuthorizeInput{
		ResponseType:        params.Get("response_type"),
		ClientID:            params.Get("client_id"),
		RedirectURI:         params.Get("redirect_uri"),
		Scope:               params.Get("scope"),
		State:               params.Get("state"),
		Prompt:              params.Get("prompt"),
		MaxAge:              params.Get("max_age"),
		ResponseMode:        params.Get("response_mode"),
		Nonce:               params.Get("nonce"),
		CodeChallenge:       params.Get("code_challenge"),
		CodeChallengeMethod: params.Get("code_challenge_method"),
		PlatformSessionID:   accessCtx.SessionID,
		ReauthSatisfied:     reauthSatisfied,
	})
	if err != nil {
		var redirectErr *domainprovider.AuthorizeRedirectError
		if errors.As(err, &redirectErr) {
			writeOIDCAuthorizeErrorRedirect(c, redirectErr)
			return
		}
		var reauthErr *domainprovider.AuthorizeReauthError
		if errors.As(err, &reauthErr) {
			setReauthCookie(c, h.reauth, oidcReauthCookieName, hostOIDCReauthCookieName, "/oauth2/authorize", accessCtx.SessionID)
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/login")+"?reauth=1&return_to="+url.QueryEscape(returnURI))
			return
		}
		var consentErr *domainprovider.AuthorizeConsentError
		if errors.As(err, &consentErr) {
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/oauth2/consent")+"#token="+url.QueryEscape(consentErr.ConsentToken))
			return
		}
		if errors.Is(err, apperrors.ErrMFARequired) {
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/auth/step-up")+"?return_to="+url.QueryEscape(returnURI))
			return
		}
		if errors.Is(err, apperrors.ErrUnauthorized) {
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/login")+"?return_to="+url.QueryEscape(returnURI))
			return
		}
		writeOIDCServiceError(c, apierrors.StatusCode(err), "invalid_request", err)
		return
	}
	if result.ResponseMode == "form_post" {
		writeOIDCFormPost(c, result.RedirectURI, map[string]string{
			"code":  result.Code,
			"state": result.State,
		})
		return
	}
	target, err := url.Parse(result.RedirectURI)
	if err != nil {
		writeOIDCError(c, http.StatusBadRequest, "invalid_request", "redirect_uri is invalid")
		return
	}
	values := target.Query()
	values.Set("code", result.Code)
	if result.State != "" {
		values.Set("state", result.State)
	}
	target.RawQuery = values.Encode()
	c.Redirect(http.StatusFound, target.String())
}

func requireInteractiveOIDCSession(c *gin.Context) (domainidentity.AccessContext, bool) {
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	if accessCtx.TokenKind != "session_access" || strings.TrimSpace(accessCtx.SessionID) == "" || (accessCtx.SubjectType != "" && accessCtx.SubjectType != "user") {
		writeError(c, fmt.Errorf("%w: interactive browser session required", apperrors.ErrAccessDenied))
		return domainidentity.AccessContext{}, false
	}
	return accessCtx, true
}

func (h *oidcHandler) InspectOIDCConsent(c *gin.Context) {
	setOIDCNoStoreHeaders(c, true)
	if h.consent == nil {
		writeError(c, fmt.Errorf("%w: oidc consent service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	if _, ok := requireInteractiveOIDCSession(c); !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var req struct {
		ConsentToken string `json:"consentToken"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid consent inspect payload")
		return
	}
	item, err := h.consent.InspectOIDCConsent(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req.ConsentToken)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcHandler) DecideOIDCConsent(c *gin.Context) {
	setOIDCNoStoreHeaders(c, true)
	if h.consent == nil {
		writeError(c, fmt.Errorf("%w: oidc consent service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	accessCtx, ok := requireInteractiveOIDCSession(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var req domainprovider.OIDCConsentDecisionInput
	if err := c.ShouldBindJSON(&req); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid consent decision payload")
		return
	}
	req.PlatformSessionID = strings.TrimSpace(accessCtx.SessionID)
	item, err := h.consent.DecideOIDCConsent(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *oidcHandler) ListAuthorizedApps(c *gin.Context) {
	if h.consent == nil {
		writeError(c, fmt.Errorf("%w: oidc consent service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	if _, ok := requireInteractiveOIDCSession(c); !ok {
		return
	}
	items, err := h.consent.ListUserOIDCGrants(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Items(c, http.StatusOK, items)
}

func (h *oidcHandler) RevokeAuthorizedApp(c *gin.Context) {
	if h.consent == nil {
		writeError(c, fmt.Errorf("%w: oidc consent service is not configured", apperrors.ErrUnsupportedOperation))
		return
	}
	if _, ok := requireInteractiveOIDCSession(c); !ok {
		return
	}
	if err := h.consent.RevokeUserOIDCGrant(c.Request.Context(), issuerFromRequest(c, h.accessURL), apiMiddleware.PrincipalFromContext(c), c.Param("clientID")); err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, map[string]any{"revoked": true})
}

func oidcAuthorizeParams(c *gin.Context) (url.Values, string, bool) {
	if c.Request.Method != http.MethodPost {
		return c.Request.URL.Query(), c.Request.URL.RequestURI(), true
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxOIDCAuthorizeBodySize)
	if err := c.Request.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeOIDCError(c, http.StatusRequestEntityTooLarge, "invalid_request", "authorization request exceeds size limit")
			return nil, "", false
		}
		writeOIDCError(c, http.StatusBadRequest, "invalid_request", "invalid authorization request form")
		return nil, "", false
	}
	params := c.Request.PostForm
	returnURI := c.Request.URL.Path
	if encoded := params.Encode(); encoded != "" {
		returnURI += "?" + encoded
	}
	return params, returnURI, true
}

func setReauthCookie(c *gin.Context, signer reauthCookieService, plainName, hostName, plainPath, sessionID string) {
	if signer == nil {
		return
	}
	ts := strconv.FormatInt(time.Now().UnixMicro(), 10)
	signature := signer.SignReauthCookie(plainName, ts+"|"+sessionID)
	if len(signature) == 0 {
		return
	}
	isHTTPS := requestIsHTTPS(c)
	name, path := plainName, plainPath
	if isHTTPS {
		name, path = hostName, "/"
	}
	val := ts + "." + sessionID + "." + base64.RawURLEncoding.EncodeToString(signature)
	// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    val,
		Path:     path,
		MaxAge:   300,
		Secure:   isHTTPS,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func consumeReauthCookie(c *gin.Context, signer reauthCookieService, plainName, hostName, plainPath, currentSessionID string) bool {
	if signer == nil || currentSessionID == "" {
		return false
	}
	isHTTPS := requestIsHTTPS(c)
	name, path := plainName, plainPath
	if isHTTPS {
		name, path = hostName, "/"
	}
	raw, found, err := apiMiddleware.SingleCookieValue(c.Request, name)
	if err != nil || !found || raw == "" {
		return false
	}
	parts := strings.SplitN(raw, ".", 3)
	if len(parts) != 3 || parts[1] == currentSessionID {
		return false
	}
	timestamp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return false
	}
	issuedAt := time.UnixMicro(timestamp)
	age := time.Since(issuedAt)
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	userID := apiMiddleware.PrincipalFromContext(c).UserID
	if err != nil || age < 0 || age > 5*time.Minute ||
		!signer.VerifyReauthCookie(c.Request.Context(), plainName, parts[0]+"|"+parts[1], signature, userID, currentSessionID, issuedAt) {
		return false
	}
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
	return true
}

func setOIDCNoStoreHeaders(c *gin.Context, includeReferrer bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	if includeReferrer {
		c.Header("Referrer-Policy", "no-referrer")
	}
}

func setOIDCPublicCacheHeaders(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=300")
	if c.Writer.Header().Get("Access-Control-Allow-Origin") == "" {
		c.Header("Access-Control-Allow-Origin", "*")
	}
}

func randomCSPNonce() string {
	buf := make([]byte, 16)
	_, _ = rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func formActionOrigin(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "'none'"
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host)
}

func writeOIDCFormPost(c *gin.Context, action string, fields map[string]string) {
	nonce := randomCSPNonce()
	c.Header("X-Frame-Options", "DENY")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; form-action "+formActionOrigin(action)+"; frame-ancestors 'none'")
	var inputs strings.Builder
	for _, key := range []string{"code", "error", "error_description", "state"} {
		if val := fields[key]; val != "" {
			inputs.WriteString(`<input type="hidden" name="` + html.EscapeString(key) + `" value="` + html.EscapeString(val) + `">`)
		}
	}
	body := `<!doctype html><html><body><form method="post" action="` + html.EscapeString(action) + `">` +
		inputs.String() +
		`<noscript><button type="submit">Continue</button></noscript></form><script nonce="` + nonce + `">document.forms[0].submit()</script></body></html>`
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
}

func (h *oidcHandler) OIDCToken(c *gin.Context) {
	setOIDCNoStoreHeaders(c, false)
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	clientAuth := oidcClientAuthInputFromRequest(c)
	result, err := h.service.Token(c.Request.Context(), issuerFromRequest(c, h.accessURL), domainprovider.TokenInput{
		GrantType:          c.PostForm("grant_type"),
		Code:               c.PostForm("code"),
		RedirectURI:        c.PostForm("redirect_uri"),
		ClientID:           clientAuth.ClientID,
		ClientSecret:       clientAuth.ClientSecret,
		CodeVerifier:       c.PostForm("code_verifier"),
		RefreshToken:       c.PostForm("refresh_token"),
		Scope:              c.PostForm("scope"),
		Authenticated:      strings.TrimSpace(clientAuth.ClientSecret) != "",
		HasBasicAuth:       clientAuth.HasBasicAuth,
		HasPostSecret:      clientAuth.HasPostSecret,
		BasicAuthMalformed: clientAuth.BasicAuthMalformed,
	})
	if err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), oauthErrorCode(err), err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *oidcHandler) OIDCUserInfo(c *gin.Context) {
	setOIDCNoStoreHeaders(c, false)
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	token := strings.TrimSpace(c.GetHeader("Authorization"))
	if token == "" && c.Request.Method == http.MethodPost {
		if formToken := strings.TrimSpace(c.PostForm("access_token")); formToken != "" {
			token = "Bearer " + formToken
		}
	}
	item, err := h.service.UserInfo(c.Request.Context(), issuerFromRequest(c, h.accessURL), token)
	if err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), "invalid_token", err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *oidcHandler) OIDCIntrospect(c *gin.Context) {
	setOIDCNoStoreHeaders(c, false)
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	item, err := h.service.Introspect(c.Request.Context(), issuerFromRequest(c, h.accessURL), c.PostForm("token"), oidcClientAuthInputFromRequest(c))
	if err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), oauthClientAuthErrorCode(err), err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func (h *oidcHandler) OIDCRevoke(c *gin.Context) {
	setOIDCNoStoreHeaders(c, false)
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	if err := h.service.Revoke(c.Request.Context(), issuerFromRequest(c, h.accessURL), c.PostForm("token"), oidcClientAuthInputFromRequest(c)); err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), oauthClientAuthErrorCode(err), err)
		return
	}
	c.Status(http.StatusOK)
}

func (h *oidcHandler) OIDCEndSession(c *gin.Context) {
	setOIDCNoStoreHeaders(c, true)
	if h.logout == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	input := domainprovider.EndSessionInput{
		IDTokenHint:           firstNonEmpty(c.PostForm("id_token_hint"), c.Query("id_token_hint")),
		PostLogoutRedirectURI: firstNonEmpty(c.PostForm("post_logout_redirect_uri"), c.Query("post_logout_redirect_uri")),
		State:                 firstNonEmpty(c.PostForm("state"), c.Query("state")),
		CurrentUserID:         principal.UserID,
		CurrentSessionID:      accessCtx.SessionID,
	}
	if input.IDTokenHint == "" && input.PostLogoutRedirectURI == "" && input.CurrentSessionID != "" {
		if !h.confirmOIDCLogout(c, principal, input.CurrentSessionID) {
			return
		}
	}
	result, err := h.logout.EndSession(c.Request.Context(), issuerFromRequest(c, h.accessURL), input)
	if err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), "invalid_request", err)
		return
	}
	if result.ClearCookies {
		apiMiddleware.ClearCoreAuthCookies(c)
		clearProxySessionCookie(c, "")
	}
	if result.RedirectURI == "" {
		c.Status(http.StatusOK)
		return
	}
	target, err := url.Parse(result.RedirectURI)
	if err != nil {
		writeOIDCError(c, http.StatusBadRequest, "invalid_request", "post_logout_redirect_uri is invalid")
		return
	}
	if result.State != "" {
		values := target.Query()
		values.Set("state", result.State)
		target.RawQuery = values.Encode()
	}
	c.Redirect(http.StatusFound, target.String())
}

func strictHexColor(raw, fallback string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	if len(value) != 7 || value[0] != '#' {
		return fallback
	}
	for i := 1; i < 7; i++ {
		c := value[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return fallback
		}
	}
	return value
}

func buildOIDCLogoutThemeCSS(uiPrefs *domainidentity.UIPreferences) string {
	type palette struct {
		colorScheme  string
		bg           string
		paper        string
		border       string
		hairline     string
		ink          string
		text         string
		muted        string
		subtle       string
		primary      string
		primaryHover string
		sky1         string
		sky2         string
		sky3         string
		badgeBg      string
		badgeBorder  string
		shadow       string
		skyAlpha     string
	}
	light := palette{
		colorScheme: "light", bg: "#f4f4f4", paper: "#ffffff", border: "#e5e5e5", hairline: "rgba(29,29,31,.065)",
		ink: "#000000", text: "#444444", muted: "#666666", subtle: "#76767d",
		primary: "#1677ff", primaryHover: "#4096ff", sky1: "#1677ff", sky2: "#4096ff", sky3: "#38bdf8",
		badgeBg: "color-mix(in srgb,var(--primary) 8%,transparent)", badgeBorder: "color-mix(in srgb,var(--primary) 18%,transparent)",
		shadow: "0 12px 42px rgba(15,23,42,.14),0 1px 4px rgba(15,23,42,.06)", skyAlpha: "12%",
	}
	dark := palette{
		colorScheme: "dark", bg: "#000000", paper: "#0a0a0a", border: "#2e2e2e", hairline: "rgba(148,163,184,.10)",
		ink: "#ededed", text: "#c2cad5", muted: "#a0a9b6", subtle: "#7c8594",
		primary: "#1668dc", primaryHover: "#3c89e8", sky1: "#1677ff", sky2: "#4096ff", sky3: "#38bdf8",
		badgeBg: "color-mix(in srgb,var(--primary) 16%,transparent)", badgeBorder: "color-mix(in srgb,var(--primary) 28%,transparent)",
		shadow: "0 16px 48px rgba(0,0,0,.58)", skyAlpha: "20%",
	}
	cardRadius, btnRadius := 14, 8
	mode := "system"
	if uiPrefs != nil {
		if uiPrefs.ThemeMode == "light" || uiPrefs.ThemeMode == "dark" || uiPrefs.ThemeMode == "system" {
			mode = uiPrefs.ThemeMode
		}
		if accent := strictHexColor(uiPrefs.AccentColor, ""); accent != "" {
			light.primary, light.primaryHover = accent, accent
			dark.primary, dark.primaryHover = accent, accent
			light.sky1, light.sky2 = accent, accent
			dark.sky1, dark.sky2 = accent, accent
		}
		light.bg = strictHexColor(uiPrefs.LightCanvasColor, light.bg)
		dark.bg = strictHexColor(uiPrefs.DarkCanvasColor, dark.bg)
		if uiPrefs.ThemeColors != nil {
			lc := uiPrefs.ThemeColors.Light
			light.paper = strictHexColor(lc.Surface, light.paper)
			light.border = strictHexColor(lc.Border, light.border)
			light.ink = strictHexColor(lc.Ink, light.ink)
			light.text = strictHexColor(lc.Text, light.text)
			light.muted = strictHexColor(lc.Muted, light.muted)
			light.sky1 = strictHexColor(lc.Sky1, light.sky1)
			light.sky2 = strictHexColor(lc.Sky2, light.sky2)
			light.sky3 = strictHexColor(lc.Sky3, light.sky3)
			dc := uiPrefs.ThemeColors.Dark
			dark.paper = strictHexColor(dc.Surface, dark.paper)
			dark.border = strictHexColor(dc.Border, dark.border)
			dark.ink = strictHexColor(dc.Ink, dark.ink)
			dark.text = strictHexColor(dc.Text, dark.text)
			dark.muted = strictHexColor(dc.Muted, dark.muted)
			dark.sky1 = strictHexColor(dc.Sky1, dark.sky1)
			dark.sky2 = strictHexColor(dc.Sky2, dark.sky2)
			dark.sky3 = strictHexColor(dc.Sky3, dark.sky3)
		}
		if uiPrefs.CornerRadius != nil && *uiPrefs.CornerRadius >= 4 && *uiPrefs.CornerRadius <= 20 {
			r := *uiPrefs.CornerRadius
			cardRadius = r + 4
			btnRadius = (r*8 + 5) / 10
			if btnRadius < 4 {
				btnRadius = 4
			}
		}
	}
	vars := func(p palette) string {
		return fmt.Sprintf(
			`color-scheme:%s;--bg:%s;--paper:%s;--border:%s;--hairline:%s;--ink:%s;--text:%s;--muted:%s;--subtle:%s;--primary:%s;--primary-hover:%s;--sky1:%s;--sky2:%s;--sky3:%s;--badge-bg:%s;--badge-border:%s;--shadow:%s;--sky-alpha:%s;--card-radius:%dpx;--btn-radius:%dpx`,
			p.colorScheme, p.bg, p.paper, p.border, p.hairline, p.ink, p.text, p.muted, p.subtle,
			p.primary, p.primaryHover, p.sky1, p.sky2, p.sky3, p.badgeBg, p.badgeBorder, p.shadow, p.skyAlpha, cardRadius, btnRadius,
		)
	}
	switch mode {
	case "dark":
		return `:root{` + vars(dark) + `}`
	case "light":
		return `:root{` + vars(light) + `}`
	default:
		return `:root{` + vars(light) + `}@media(prefers-color-scheme:dark){:root{` + vars(dark) + `}}`
	}
}

func (h *oidcHandler) confirmOIDCLogout(c *gin.Context, principal domainidentity.Principal, sessionID string) bool {
	const tokenField = "logout_confirmation"
	confirmation, ok := h.logout.(oidcLogoutConfirmationService)
	if !ok {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc logout confirmation is not configured")
		return false
	}
	if c.Request.Method == http.MethodGet {
		token := confirmation.IssueOIDCLogoutConfirmation(sessionID)
		if token == "" {
			writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc logout confirmation is unavailable")
			return false
		}
		var uiPrefs *domainidentity.UIPreferences
		if h.uiPrefs != nil && strings.TrimSpace(principal.UserID) != "" {
			uiPrefs, _ = h.uiPrefs.CurrentUIPreferences(c.Request.Context(), principal)
		}
		isEn := strings.HasPrefix(strings.ToLower(strings.TrimSpace(strings.Split(c.GetHeader("Accept-Language"), ",")[0])), "en")
		if uiPrefs != nil {
			if uiPrefs.LocaleCode == "en_US" {
				isEn = true
			} else if uiPrefs.LocaleCode == "zh_CN" {
				isEn = false
			}
		}
		langAttr, title, heading, desc, submitLabel, footer, copyright := "zh-CN", "确认退出登录", "确认退出 Soha 登录？", "确认后将退出当前浏览器中的 Soha 登录会话。", "确认退出登录", "Soha 统一身份认证 · OAuth 2.0 / OIDC", "© 2026 OpenSoha 版权所有，由项目贡献者设计与开发。"
		if isEn {
			langAttr, title, heading, desc, submitLabel, footer, copyright = "en-US", "Confirm sign out", "Sign out of Soha?", "Confirming will end your current Soha session in this browser.", "Sign out", "Soha Identity · OAuth 2.0 / OIDC", "© 2026 OpenSoha. Designed and built by project contributors."
		}
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		body := `<!doctype html><html lang="` + langAttr + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` +
			html.EscapeString(title) + ` · Soha</title><style>` +
			buildOIDCLogoutThemeCSS(uiPrefs) +
			`*{box-sizing:border-box}html,body{height:100%;margin:0}body{display:grid;grid-template-rows:minmax(24px,1fr) auto minmax(24px,1fr);justify-items:center;row-gap:12px;min-height:100dvh;padding:20px clamp(16px,4vw,36px);background-color:var(--bg);background-image:radial-gradient(ellipse 65% 55% at 18% 20%,color-mix(in srgb,var(--sky1) var(--sky-alpha),transparent),transparent 70%),radial-gradient(ellipse 60% 50% at 84% 28%,color-mix(in srgb,var(--sky2) var(--sky-alpha),transparent),transparent 70%),radial-gradient(ellipse 55% 45% at 52% 88%,color-mix(in srgb,var(--sky3) var(--sky-alpha),transparent),transparent 72%);color:var(--text);font-family:-apple-system,BlinkMacSystemFont,"PingFang SC","Hiragino Sans GB","Microsoft YaHei","Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}` +
			`main{grid-row:2;width:min(100%,448px)}.card{display:grid;gap:18px;padding:32px;border-radius:var(--card-radius);border:1px solid var(--border);background:var(--paper);box-shadow:var(--shadow);text-align:center}` +
			`.brand{display:flex;justify-content:center}.tile{width:48px;height:48px;border-radius:12px;background:var(--badge-bg);border:1px solid var(--badge-border);display:flex;align-items:center;justify-content:center}.tile svg{width:30px;height:30px;display:block}` +
			`h1{margin:0;font-size:22px;font-weight:700;line-height:1.35;letter-spacing:-.02em;color:var(--ink)}p{margin:8px 0 0;font-size:13.5px;line-height:1.65;color:var(--muted)}` +
			`button{width:100%;height:44px;border:0;border-radius:var(--btn-radius);background:var(--primary);color:#fff;font-size:14px;font-weight:600;cursor:pointer}button:hover{filter:brightness(1.08)}` +
			`footer{padding-top:12px;border-top:1px solid var(--hairline);font-size:12px;color:var(--subtle)}.cp{grid-row:3;align-self:end;font-size:12px;color:var(--text);text-align:center}` +
			`</style></head><body><main><section class="card"><div class="brand"><span class="tile"><svg viewBox="0 0 400 400" aria-hidden="true"><g fill="var(--primary)"><path d="M52.00 114.55 L200.00 29.10 L348.00 114.55 L264.00 163.05 L264.00 200.00 L230.00 180.37 L230.00 143.42 L280.00 114.55 L200.00 68.36 L120.00 114.55 L170.00 143.42 L170.00 256.58 L120.00 285.45 L200.00 331.64 L280.00 285.45 L230.00 256.58 L264.00 236.95 L314.00 265.82 L314.00 171.13 L348.00 151.50 L348.00 285.45 L200.00 370.90 L52.00 285.45 L136.00 236.95 L136.00 163.05 L86.00 134.18 L86.00 228.87 L52.00 248.50 Z"/><path d="M200.00 180.00 L217.32 190.00 L217.32 210.00 L200.00 220.00 L182.68 210.00 L182.68 190.00 Z"/></g></svg></span></div>` +
			`<div><h1>` + html.EscapeString(heading) + `</h1><p>` + html.EscapeString(desc) + `</p></div>` +
			`<form method="post" action="/oauth2/logout"><input type="hidden" name="` + tokenField + `" value="` + html.EscapeString(token) + `"><button type="submit">` + html.EscapeString(submitLabel) + `</button></form>` +
			`<footer>` + html.EscapeString(footer) + `</footer></section></main><div class="cp">` + html.EscapeString(copyright) + `</div></body></html>`
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(body))
		return false
	}
	if c.Request.Method != http.MethodPost || !confirmation.VerifyOIDCLogoutConfirmation(sessionID, c.PostForm(tokenField)) {
		writeOIDCError(c, http.StatusBadRequest, "invalid_request", "invalid or expired logout confirmation")
		return false
	}
	return true
}

func (h *oidcHandler) OIDCJWKS(c *gin.Context) {
	if h.service == nil {
		writeOIDCError(c, http.StatusServiceUnavailable, "server_error", "oidc provider service is not configured")
		return
	}
	items, err := h.service.JWKS(c.Request.Context())
	if err != nil {
		writeOIDCServiceError(c, apierrors.StatusCode(err), "server_error", err)
		return
	}
	setOIDCPublicCacheHeaders(c)
	c.JSON(http.StatusOK, items)
}

func (h *proxyHandler) ProxyAuth(c *gin.Context) {
	if h.service == nil {
		writeProxyError(c, http.StatusServiceUnavailable, "proxy provider service is not configured")
		return
	}
	input, err := parseStrictProxyAuthInput(c)
	if err != nil {
		writeError(c, err)
		return
	}
	result, err := h.service.ProxyAuth(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), input)
	if err != nil {
		writeError(c, err)
		return
	}
	writeProxyAuthResult(c, result)
}

func (h *proxyHandler) ProxyStart(c *gin.Context) {
	if h.service == nil {
		writeProxyError(c, http.StatusServiceUnavailable, "proxy provider service is not configured")
		return
	}
	setProxyNoStoreHeaders(c)
	target := proxyReturnTo(c)
	explicitHost := strings.TrimSpace(c.Query("host"))
	state := strings.TrimSpace(c.Query("state"))
	input := proxyAuthInputForReturnTo(c, target)
	if explicitHost != "" {
		input.ForwardedHost = explicitHost
	}
	result, err := h.service.ProxyAuth(c.Request.Context(), domainidentity.Principal{}, input)
	if err != nil {
		writeError(c, err)
		return
	}
	if result.Decision == domainprovider.ProxyDecisionAllow {
		c.Redirect(http.StatusFound, firstNonEmpty(result.OriginalURL, target, "/portal"))
		return
	}
	if result.Decision == domainprovider.ProxyDecisionDeny {
		if result.Reason == "mfa_required" {
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/auth/step-up")+"?return_to="+url.QueryEscape(c.Request.URL.RequestURI()))
			return
		}
		writeProxyAuthResult(c, result)
		return
	}
	providerID := firstNonEmpty(result.Provider.ID, c.Query("provider_id"), c.Query("providerID"))
	if result.ProxyMode == domainprovider.ProxyModeForwardAuthSingleApp && state == "" {
		appHost, appScheme, appReturnPath := extractHostSchemeAndPath(firstNonEmpty(result.OriginalURL, target), explicitHost)
		if appHost != "" {
			appStartURL := appScheme + "://" + appHost + "/_soha/auth/start?provider_id=" + url.QueryEscape(providerID) + "&return_to=" + url.QueryEscape(appReturnPath)
			c.Redirect(http.StatusFound, appStartURL)
			return
		}
	}
	callback := "/api/v1/provider/proxy/callback?return_to=" + url.QueryEscape(target)
	if providerID != "" {
		callback += "&provider_id=" + url.QueryEscape(providerID)
	}
	if explicitHost != "" {
		callback += "&host=" + url.QueryEscape(explicitHost)
	}
	if state != "" {
		callback += "&state=" + url.QueryEscape(state)
	}
	c.Redirect(http.StatusFound, "/login?return_to="+url.QueryEscape(callback))
}

func (h *proxyHandler) ProxyCallback(c *gin.Context) {
	if h.service == nil {
		writeProxyError(c, http.StatusServiceUnavailable, "proxy provider service is not configured")
		return
	}
	setProxyNoStoreHeaders(c)
	principal := apiMiddleware.PrincipalFromContext(c)
	if strings.TrimSpace(principal.UserID) == "" {
		c.Redirect(http.StatusFound, "/login?return_to="+url.QueryEscape(c.Request.URL.RequestURI()))
		return
	}
	target := proxyReturnTo(c)
	explicitHost := strings.TrimSpace(c.Query("host"))
	state := strings.TrimSpace(c.Query("state"))
	input := proxyAuthInputForReturnTo(c, target)
	if explicitHost != "" {
		input.ForwardedHost = explicitHost
	}
	result, err := h.service.ProxyAuth(c.Request.Context(), principal, input)
	if err != nil {
		writeError(c, err)
		return
	}
	if result.Decision != domainprovider.ProxyDecisionAllow {
		if result.Decision == domainprovider.ProxyDecisionDeny && result.Reason == "mfa_required" {
			c.Redirect(http.StatusFound, appRoutePath(h.accessURL, "/auth/step-up")+"?return_to="+url.QueryEscape(c.Request.URL.RequestURI()))
			return
		}
		writeProxyAuthResult(c, result)
		return
	}
	providerID := firstNonEmpty(result.Provider.ID, c.Query("provider_id"), c.Query("providerID"))
	if result.ProxyMode == domainprovider.ProxyModeForwardAuthSingleApp && state != "" {
		if ticketSvc := h.ticketService(); ticketSvc != nil {
			appHost, appScheme, appReturnPath := extractHostSchemeAndPath(firstNonEmpty(result.OriginalURL, target), explicitHost)
			issued, ticketErr := ticketSvc.IssueProxyTicket(c.Request.Context(), principal, apiMiddleware.AccessContextFromContext(c), domainprovider.ProxyTicketIssueInput{
				ProviderID: providerID,
				Host:       appHost,
				ReturnPath: appReturnPath,
				State:      state,
				SourceIP:   c.ClientIP(),
			})
			if ticketErr != nil {
				writeError(c, ticketErr)
				return
			}
			c.Redirect(http.StatusFound, buildAppCallbackTarget(issued.Host, appScheme, issued.ProviderID, issued.Ticket, state))
			return
		}
	}
	var session domainprovider.ProxySession
	if ticketSvc := h.ticketService(); ticketSvc != nil && providerID != "" {
		session, err = ticketSvc.IssueProxySessionForProvider(c.Request.Context(), principal, apiMiddleware.AccessContextFromContext(c), providerID)
	} else {
		session, err = h.service.IssueProxySession(c.Request.Context(), principal, apiMiddleware.AccessContextFromContext(c))
	}
	if err != nil {
		writeError(c, err)
		return
	}
	setProxySessionCookie(c, session, result.CookieDomain)
	c.Redirect(http.StatusFound, firstNonEmpty(result.OriginalURL, target, "/portal"))
}

func (h *proxyHandler) ProxyLogout(c *gin.Context) {
	h.handleProxyLogout(c, false)
}

func proxyAuthInputFromRequest(c *gin.Context) domainprovider.ProxyAuthInput {
	input, err := parseStrictProxyAuthInput(c)
	if err != nil {
		return domainprovider.ProxyAuthInput{
			ProviderID:       firstNonEmpty(c.Query("provider_id"), c.Query("providerID")),
			OriginalURL:      firstNonEmpty(c.GetHeader("X-Original-URL"), c.GetHeader("X-Original-Uri")),
			ForwardedHost:    c.GetHeader("X-Forwarded-Host"),
			ForwardedProto:   c.GetHeader("X-Forwarded-Proto"),
			ForwardedURI:     c.GetHeader("X-Forwarded-Uri"),
			RequestHost:      c.Request.Host,
			RequestPath:      c.Request.URL.RequestURI(),
			Method:           c.Request.Method,
			OriginalMethod:   firstNonEmpty(c.GetHeader("X-Original-Method"), c.GetHeader("X-Forwarded-Method"), c.Request.Method),
			Redirect:         proxyRedirectRequested(c),
			SessionToken:     proxySessionTokenFromRequest(c),
			HostSessionToken: proxyHostSessionTokenFromRequest(c, firstNonEmpty(c.Query("provider_id"), c.Query("providerID"))),
			SourceIP:         c.ClientIP(),
			MFAAuthenticated: accessContextMFA(apiMiddleware.AccessContextFromContext(c)),
		}
	}
	return input
}

func proxyAuthInputForReturnTo(c *gin.Context, target string) domainprovider.ProxyAuthInput {
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	return domainprovider.ProxyAuthInput{
		ProviderID:       firstNonEmpty(c.Query("provider_id"), c.Query("providerID")),
		OriginalURL:      strings.TrimSpace(target),
		ForwardedHost:    c.GetHeader("X-Forwarded-Host"),
		ForwardedProto:   c.GetHeader("X-Forwarded-Proto"),
		ForwardedURI:     c.GetHeader("X-Forwarded-Uri"),
		RequestHost:      c.Request.Host,
		RequestPath:      c.Request.URL.RequestURI(),
		Method:           c.Request.Method,
		Redirect:         proxyRedirectRequested(c),
		SessionToken:     proxySessionTokenFromRequest(c),
		SourceIP:         c.ClientIP(),
		MFAAuthenticated: accessContextMFA(accessCtx),
	}
}

func appRoutePath(accessURL interface{ AccessURL() string }, routePath string) string {
	if accessURL == nil {
		return routePath
	}
	raw := strings.TrimSpace(accessURL.AccessURL())
	if raw == "" {
		return routePath
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return routePath
	}
	basePath := strings.TrimRight(strings.TrimSpace(parsed.Path), "/")
	if basePath == "" || basePath == "/" {
		return routePath
	}
	if !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	return basePath + routePath
}

func accessContextMFA(accessCtx domainidentity.AccessContext) bool {
	if value, ok := accessCtx.Metadata["mfa"].(bool); ok && value {
		return true
	}
	if value, ok := accessCtx.Metadata["mfaAuthenticated"].(bool); ok && value {
		return true
	}
	switch values := accessCtx.Metadata["amr"].(type) {
	case []string:
		for _, value := range values {
			if strings.EqualFold(value, "mfa") {
				return true
			}
		}
	case []any:
		for _, item := range values {
			if value, ok := item.(string); ok && strings.EqualFold(value, "mfa") {
				return true
			}
		}
	}
	return false
}

func portalAccessContext(c *gin.Context) context.Context {
	return appportal.WithAccessPolicyContext(c.Request.Context(), domainportal.AccessPolicyContext{
		SourceIP:         c.ClientIP(),
		MFAAuthenticated: accessContextMFA(apiMiddleware.AccessContextFromContext(c)),
	})
}

func proxySessionTokenFromRequest(c *gin.Context) string {
	value, found, err := apiMiddleware.SingleCookieValue(c.Request, proxySessionCookieName)
	if err != nil {
		return ""
	}
	if found {
		return value
	}
	return strings.TrimSpace(c.GetHeader("X-Soha-Proxy-Session"))
}

func outpostTokenFromRequest(c *gin.Context, bodyValue string) string {
	if token := bearerTokenValue(c.GetHeader("Authorization")); token != "" {
		return token
	}
	return strings.TrimSpace(bodyValue)
}

func bearerTokenValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 7 && strings.EqualFold(value[:7], "Bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return ""
}

func oidcClientAuthInputFromRequest(c *gin.Context) domainprovider.ClientAuthInput {
	postSecret := c.PostForm("client_secret")
	hasPostSecret := strings.TrimSpace(postSecret) != ""
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if len(authHeader) >= 6 && strings.EqualFold(authHeader[:6], "Basic ") {
		basicClientID, basicSecret, ok := parseBasicAuth(authHeader)
		if !ok {
			return domainprovider.ClientAuthInput{
				HasBasicAuth:       true,
				HasPostSecret:      hasPostSecret,
				BasicAuthMalformed: true,
			}
		}
		return domainprovider.ClientAuthInput{
			ClientID:      basicClientID,
			ClientSecret:  basicSecret,
			HasBasicAuth:  true,
			HasPostSecret: hasPostSecret,
		}
	}
	return domainprovider.ClientAuthInput{
		ClientID:      c.PostForm("client_id"),
		ClientSecret:  postSecret,
		HasPostSecret: hasPostSecret,
	}
}

func bindOptionalJSON(c *gin.Context, out any) error {
	if c.Request == nil || c.Request.Body == nil || c.Request.ContentLength == 0 {
		return nil
	}
	return c.ShouldBindJSON(out)
}

func setProxySessionCookie(c *gin.Context, session domainprovider.ProxySession, cookieDomain string) {
	token := strings.TrimSpace(session.Token)
	if token == "" {
		return
	}
	maxAge := int(time.Until(session.ExpiresAt) / time.Second)
	if maxAge <= 0 {
		return
	}
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(proxySessionCookieName, token, maxAge, "/", strings.TrimSpace(cookieDomain), requestIsHTTPS(c), true)
}

func clearProxySessionCookie(c *gin.Context, cookieDomain string) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(proxySessionCookieName, "", -1, "/", strings.TrimSpace(cookieDomain), requestIsHTTPS(c), true)
}

func requestIsHTTPS(c *gin.Context) bool {
	return apiMiddleware.IsTrustedHTTPS(c)
}

func writeProxyAuthResult(c *gin.Context, result domainprovider.ProxyAuthResult) {
	setProxyNoStoreHeaders(c)
	switch result.Decision {
	case domainprovider.ProxyDecisionAllow:
		if result.CORSPreflightAllowed {
			c.Header("X-Soha-Proxy-Decision", domainprovider.ProxyDecisionAllow)
			c.Header("X-Soha-Proxy-Skipped", "true")
			c.Status(http.StatusNoContent)
			return
		}
		for key, value := range result.Headers {
			if strings.TrimSpace(key) != "" && strings.TrimSpace(value) != "" {
				c.Header(key, value)
			}
		}
		c.Header("X-Soha-Proxy-Decision", domainprovider.ProxyDecisionAllow)
		if result.Skipped {
			c.Header("X-Soha-Proxy-Skipped", "true")
		}
		c.String(http.StatusOK, "OK")
	case domainprovider.ProxyDecisionLogin:
		c.Header("X-Soha-Proxy-Decision", domainprovider.ProxyDecisionLogin)
		if !result.BrowserNavigation {
			c.String(http.StatusUnauthorized, firstNonEmpty(result.Reason, "authentication required"))
			return
		}
		loginURL := firstNonEmpty(result.LoginURL, "/login")
		c.Header("Location", loginURL)
		c.Header("X-Soha-Login-URL", loginURL)
		if proxyRedirectRequested(c) {
			c.Redirect(http.StatusFound, loginURL)
			return
		}
		c.String(http.StatusUnauthorized, result.Reason)
	case domainprovider.ProxyDecisionDeny:
		c.Header("X-Soha-Proxy-Decision", domainprovider.ProxyDecisionDeny)
		c.String(http.StatusForbidden, firstNonEmpty(result.Reason, "access denied"))
	default:
		writeProxyError(c, http.StatusInternalServerError, "unsupported proxy decision")
	}
}

func writeProxyError(c *gin.Context, status int, message string) {
	if status <= 0 {
		status = http.StatusInternalServerError
	}
	c.Header("X-Soha-Proxy-Decision", "error")
	c.String(status, message)
}

func proxyReturnTo(c *gin.Context) string {
	target := firstNonEmpty(
		c.Query("return_to"),
		c.Query("returnTo"),
		c.Query("rd"),
		c.GetHeader("X-Original-URL"),
		c.GetHeader("X-Original-Uri"),
	)
	if target == "" {
		proto := firstNonEmpty(c.GetHeader("X-Forwarded-Proto"), "https")
		host := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
		uri := firstNonEmpty(c.GetHeader("X-Forwarded-Uri"), "/")
		if host != "" {
			target = proto + "://" + host + uri
		}
	}
	if target == "" || strings.Contains(target, "\\") || strings.HasPrefix(target, "//") {
		return "/portal"
	}
	parsed, err := url.Parse(target)
	if err != nil || parsed.User != nil || parsed.Fragment != "" {
		return "/portal"
	}
	if parsed.IsAbs() {
		if parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "/portal"
		}
	} else if !strings.HasPrefix(parsed.Path, "/") {
		return "/portal"
	}
	return target
}

func proxyRedirectRequested(c *gin.Context) bool {
	switch strings.ToLower(strings.TrimSpace(c.Query("redirect"))) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func issuerFromRequest(c *gin.Context, configured interface{ AccessURL() string }) string {
	if configured != nil {
		if value := strings.TrimSpace(configured.AccessURL()); value != "" {
			return strings.TrimRight(value, "/")
		}
	}
	if origin, _, err := apiMiddleware.TrustedRequestOrigin(c); err == nil && origin != "" {
		return strings.TrimRight(origin, "/")
	}
	proto := "http"
	if apiMiddleware.IsTrustedHTTPS(c) {
		proto = "https"
	}
	return strings.TrimRight(proto+"://"+c.Request.Host, "/")
}

func parseBasicAuth(header string) (string, string, bool) {
	header = strings.TrimSpace(header)
	if len(header) < 6 || !strings.EqualFold(header[:6], "Basic ") {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(header[6:]))
	if err != nil {
		return "", "", false
	}
	rawUser, rawPassword, ok := strings.Cut(string(raw), ":")
	if !ok {
		return "", "", false
	}
	// RFC 6749 §2.3.1: client_id and client_secret are application/x-www-form-urlencoded inside HTTP Basic.
	user, err := url.QueryUnescape(rawUser)
	if err != nil {
		return "", "", false
	}
	password, err := url.QueryUnescape(rawPassword)
	if err != nil {
		return "", "", false
	}
	return user, password, true
}

func oauthErrorCode(err error) string {
	switch {
	case errors.Is(err, apperrors.ErrUnauthorized):
		return "invalid_grant"
	case errors.Is(err, apperrors.ErrInvalidArgument):
		return "invalid_request"
	case errors.Is(err, apperrors.ErrAccessDenied):
		return "access_denied"
	default:
		return "server_error"
	}
}

func oauthClientAuthErrorCode(err error) string {
	if errors.Is(err, apperrors.ErrUnauthorized) {
		return "invalid_client"
	}
	return oauthErrorCode(err)
}

func writeOIDCAuthorizeErrorRedirect(c *gin.Context, redirectErr *domainprovider.AuthorizeRedirectError) {
	_ = c.Error(redirectErr)
	target, err := url.Parse(redirectErr.RedirectURI)
	if err != nil || !target.IsAbs() || target.Fragment != "" {
		writeOIDCError(c, http.StatusBadRequest, "invalid_request", "redirect_uri is invalid")
		return
	}
	code := strings.TrimSpace(redirectErr.Code)
	if code == "" {
		code = oauthAuthorizeErrorCode(redirectErr)
	}
	description := apierrors.Message(redirectErr, apierrors.RequestLanguage(c.Request))
	if redirectErr.ResponseMode == "form_post" {
		writeOIDCFormPost(c, redirectErr.RedirectURI, map[string]string{
			"error":             code,
			"error_description": description,
			"state":             redirectErr.State,
		})
		return
	}
	values := target.Query()
	values.Set("error", code)
	if description != "" {
		values.Set("error_description", description)
	}
	if redirectErr.State != "" {
		values.Set("state", redirectErr.State)
	}
	target.RawQuery = values.Encode()
	c.Redirect(http.StatusFound, target.String())
}

func oauthAuthorizeErrorCode(err error) string {
	switch {
	case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrUnauthorized):
		return "access_denied"
	case errors.Is(err, apperrors.ErrInvalidArgument):
		return "invalid_request"
	default:
		return "server_error"
	}
}

func writeOIDCError(c *gin.Context, status int, code, description string) {
	if status <= 0 || status == http.StatusOK {
		status = http.StatusBadRequest
	}
	c.JSON(status, gin.H{
		"error":             code,
		"error_description": description,
	})
}

func writeOIDCServiceError(c *gin.Context, status int, code string, err error) {
	_ = c.Error(err)
	var oauthErr *domainprovider.OAuthError
	if errors.As(err, &oauthErr) {
		if oauthErr.WWWAuthenticate != "" {
			c.Header("WWW-Authenticate", oauthErr.WWWAuthenticate)
		}
		errStatus := oauthErr.HTTPStatus
		if errStatus <= 0 {
			errStatus = status
		}
		errCode := oauthErr.Code
		if errCode == "" {
			errCode = code
		}
		desc := oauthErr.Description
		if desc == "" {
			desc = apierrors.Message(err, apierrors.RequestLanguage(c.Request))
		}
		writeOIDCError(c, errStatus, errCode, desc)
		return
	}
	writeOIDCError(c, status, code, apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}

func parseLimit(value string, fallback int) int {
	limit, err := strconv.Atoi(value)
	if value == "" || err != nil || limit <= 0 {
		return fallback
	}
	return limit
}

func parseOffset(value string) int {
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 {
		return 0
	}
	return offset
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func writeError(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("handler returned a nil error")
	}
	_ = c.Error(err)
	apiresponse.Error(c, apierrors.StatusCode(err), apierrors.Code(err), apierrors.Message(err, apierrors.RequestLanguage(c.Request)))
}
