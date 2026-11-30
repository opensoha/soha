package routes

import (
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
)

func registerProviderPortalRoutes(protected gin.IRoutes, deps Dependencies) {
	registerOutpostLifecycleRoutes(protected, deps)
	if deps.PortalInbox != nil {
		protected.GET("/portal/inbox", deps.PortalInbox.List)
		protected.POST("/portal/inbox/:itemId/decide", deps.PortalInbox.Decide)
	}
	if deps.PortalOnboarding != nil {
		protected.GET("/portal/onboarding", deps.PortalOnboarding.GetPortalOnboarding)
		protected.PUT("/portal/onboarding/state", deps.PortalOnboarding.UpdatePortalOnboardingState)
	}
	if deps.ProviderPortal == nil {
		return
	}

	protected.GET("/portal/bootstrap", deps.ProviderPortal.PortalBootstrap)
	protected.GET("/portal/applications", deps.ProviderPortal.ListPortalApplications)
	protected.GET("/portal/applications/:applicationID", deps.ProviderPortal.GetPortalApplication)
	protected.POST("/portal/applications/:applicationID/launch", deps.ProviderPortal.LaunchPortalApplication)
	protected.POST("/portal/applications/:applicationID/favorite", deps.ProviderPortal.SetFavorite)
	protected.DELETE("/portal/applications/:applicationID/favorite", deps.ProviderPortal.DeleteFavorite)
	protected.GET("/portal/recent", deps.ProviderPortal.ListRecent)
	protected.GET("/portal/security", deps.ProviderPortal.SecuritySummary)

	protected.GET("/identity/applications", deps.ProviderPortal.ListIdentityApplications)
	protected.POST("/identity/applications", deps.ProviderPortal.CreateIdentityApplication)
	protected.POST("/identity/applications/onboard", deps.ProviderPortal.OnboardIdentityApplication)
	protected.GET("/identity/applications/:applicationID", deps.ProviderPortal.GetIdentityApplication)
	protected.PUT("/identity/applications/:applicationID", deps.ProviderPortal.UpdateIdentityApplication)
	protected.PATCH("/identity/applications/:applicationID", deps.ProviderPortal.UpdateIdentityApplication)
	protected.DELETE("/identity/applications/:applicationID", deps.ProviderPortal.DeleteIdentityApplication)
	protected.GET("/identity/provider-capabilities", deps.ProviderPortal.ProviderCapabilities)
	protected.GET("/identity/capabilities", deps.ProviderPortal.IdentityRuntimeCapabilities)

	protected.GET("/identity/policies", deps.ProviderPortal.ListIdentityPolicies)
	protected.GET("/identity/policies/:applicationID", deps.ProviderPortal.GetIdentityPolicy)
	protected.PUT("/identity/policies/:applicationID", deps.ProviderPortal.UpdateIdentityPolicy)
	protected.PATCH("/identity/policies/:applicationID", deps.ProviderPortal.UpdateIdentityPolicy)

	protected.GET("/identity/providers", deps.ProviderPortal.ListIdentityProviders)
	protected.POST("/identity/providers", deps.ProviderPortal.CreateIdentityProvider)
	protected.GET("/identity/providers/:providerID", deps.ProviderPortal.GetIdentityProvider)
	protected.GET("/identity/providers/:providerID/setup", deps.ProviderPortal.GetIdentityProviderSetup)
	protected.GET("/identity/providers/:providerID/users/:userID/metadata", deps.ProviderPortal.GetIdentityProviderUserMetadata)
	protected.PUT("/identity/providers/:providerID", deps.ProviderPortal.UpdateIdentityProvider)
	protected.PATCH("/identity/providers/:providerID", deps.ProviderPortal.UpdateIdentityProvider)
	protected.DELETE("/identity/providers/:providerID", deps.ProviderPortal.DeleteIdentityProvider)
	protected.GET("/identity/providers/:providerID/oidc-clients", deps.ProviderPortal.ListOIDCClients)
	protected.POST("/identity/providers/:providerID/oidc-clients", deps.ProviderPortal.CreateOIDCClient)
	protected.GET("/identity/oidc-clients", deps.ProviderPortal.ListOIDCClients)
	protected.POST("/identity/oidc-clients", deps.ProviderPortal.CreateOIDCClient)
	protected.POST("/identity/providers/:providerID/signing-keys/rotate", deps.ProviderPortal.RotateSigningKey)
	protected.POST("/identity/providers/:providerID/saml/certificate/rotate", deps.ProviderPortal.RotateSAMLProviderCertificate)
	protected.POST("/identity/saml/certificates/:certificateID/rotate", deps.ProviderPortal.RotateSAMLCertificate)
	protected.GET("/identity/oidc-clients/:clientID", deps.ProviderPortal.GetOIDCClient)
	protected.POST("/identity/oidc-clients/:clientID/secret/reveal", deps.ProviderPortal.RevealOIDCClientSecret)
	protected.PUT("/identity/oidc-clients/:clientID", deps.ProviderPortal.UpdateOIDCClient)
	protected.PATCH("/identity/oidc-clients/:clientID", deps.ProviderPortal.UpdateOIDCClient)
	protected.DELETE("/identity/oidc-clients/:clientID", deps.ProviderPortal.DeleteOIDCClient)

	protected.GET("/identity/outposts", deps.ProviderPortal.ListOutposts)
	protected.POST("/identity/outposts", deps.ProviderPortal.CreateOutpost)
	protected.GET("/identity/outposts/:outpostID", deps.ProviderPortal.GetOutpost)
	protected.PUT("/identity/outposts/:outpostID", deps.ProviderPortal.UpdateOutpost)
	protected.PATCH("/identity/outposts/:outpostID", deps.ProviderPortal.UpdateOutpost)
	protected.POST("/identity/outposts/:outpostID/token/rotate", deps.ProviderPortal.RotateOutpostToken)
	protected.DELETE("/identity/outposts/:outpostID", deps.ProviderPortal.DeleteOutpost)

	if deps.Platform != nil {
		protected.GET("/identity/audit/events", deps.Platform.ListAuditLogs)
	}
}

func registerProviderProtocolRoutes(public gin.IRoutes, deps Dependencies) {
	if deps.ProviderPortal == nil {
		return
	}

	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	oidcClient := func(c *gin.Context) string {
		if clientID, _, ok := c.Request.BasicAuth(); ok {
			return clientID
		}
		return c.PostForm("client_id")
	}
	outpost := func(c *gin.Context) string { return c.Param("outpostID") }
	provider := func(c *gin.Context) string {
		return firstRouteValue(c.Param("providerID"), c.Query("provider_id"), c.Query("providerID"))
	}

	public.GET("/provider/oidc/.well-known/openid-configuration", deps.ProviderPortal.OIDCDiscovery)
	public.GET("/provider/oidc/authorize", deps.ProviderPortal.OIDCAuthorize)
	public.POST("/provider/oidc/token", limits.Middleware("oidc-token", 60, time.Minute, oidcClient), deps.ProviderPortal.OIDCToken)
	public.GET("/provider/oidc/userinfo", deps.ProviderPortal.OIDCUserInfo)
	public.POST("/provider/oidc/userinfo", deps.ProviderPortal.OIDCUserInfo)
	public.GET("/provider/oidc/jwks", deps.ProviderPortal.OIDCJWKS)
	public.POST("/provider/oidc/introspect", limits.Middleware("oidc-introspect", 120, time.Minute, oidcClient), deps.ProviderPortal.OIDCIntrospect)
	public.POST("/provider/oidc/revoke", limits.Middleware("oidc-revoke", 120, time.Minute, oidcClient), deps.ProviderPortal.OIDCRevoke)
	public.GET("/saml2/idp/:providerID/metadata", deps.ProviderPortal.SAMLMetadata)
	public.GET("/saml2/idp/:providerID/sso", limits.Middleware("saml-sso", 60, time.Minute, provider), deps.ProviderPortal.SAMLSSO)
	public.POST("/saml2/idp/:providerID/sso", limits.Middleware("saml-sso", 60, time.Minute, provider), deps.ProviderPortal.SAMLSSO)
	public.GET("/provider/oidc/logout", deps.ProviderPortal.OIDCEndSession)
	public.POST("/provider/oidc/logout", deps.ProviderPortal.OIDCEndSession)
	public.GET("/provider/proxy/auth", limits.Middleware("proxy-auth", 120, time.Minute, provider), deps.ProviderPortal.ProxyAuth)
	public.POST("/provider/proxy/auth", limits.Middleware("proxy-auth", 120, time.Minute, provider), deps.ProviderPortal.ProxyAuth)
	public.GET("/provider/proxy/start", limits.Middleware("proxy-start", 60, time.Minute, provider), deps.ProviderPortal.ProxyStart)
	public.GET("/provider/proxy/callback", limits.Middleware("proxy-callback", 60, time.Minute, provider), deps.ProviderPortal.ProxyCallback)
	public.POST("/provider/proxy/logout", deps.ProviderPortal.ProxyLogout)
	public.Any("/provider/proxy/reverse/:providerID", deps.ProviderPortal.ProxyReverse)
	public.Any("/provider/proxy/reverse/:providerID/*proxyPath", deps.ProviderPortal.ProxyReverse)
	public.POST("/provider/outposts/claim", limits.Middleware("outpost-claim", 30, time.Minute, nil), deps.ProviderPortal.ClaimOutpost)
	public.POST("/provider/outposts/:outpostID/heartbeat", limits.Middleware("outpost-heartbeat", 300, time.Minute, outpost), deps.ProviderPortal.HeartbeatOutpost)
	public.POST("/provider/outposts/:outpostID/check", limits.Middleware("outpost-check", 300, time.Minute, outpost), deps.ProviderPortal.CheckOutpost)
	public.POST("/provider/outposts/:outpostID/events", limits.Middleware("outpost-events", 300, time.Minute, outpost), deps.ProviderPortal.OutpostEvents)
	public.POST("/identity/outposts/runtime/claim", limits.Middleware("identity-outpost-claim", 30, time.Minute, nil), deps.ProviderPortal.ClaimIdentityOutpostRuntime)
	public.POST("/identity/outposts/:outpostID/heartbeat", limits.Middleware("identity-outpost-heartbeat", 300, time.Minute, outpost), deps.ProviderPortal.HeartbeatIdentityOutpostRuntime)
	public.POST("/identity/outposts/:outpostID/check", limits.Middleware("identity-outpost-check", 300, time.Minute, outpost), deps.ProviderPortal.CheckIdentityOutpostAccess)
	public.POST("/identity/outposts/:outpostID/events", limits.Middleware("identity-outpost-events", 300, time.Minute, outpost), deps.ProviderPortal.RecordIdentityOutpostRuntimeEvents)
}

func registerStandardProviderProtocolRoutes(router *gin.Engine, deps Dependencies) {
	if deps.ProviderPortal == nil {
		return
	}

	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	oidcClient := func(c *gin.Context) string {
		if clientID, _, ok := c.Request.BasicAuth(); ok {
			return clientID
		}
		return c.PostForm("client_id")
	}
	router.GET("/.well-known/openid-configuration", deps.ProviderPortal.OIDCDiscovery)
	router.GET("/oauth2/authorize", deps.ProviderPortal.OIDCAuthorize)
	router.POST("/oauth2/token", limits.Middleware("oidc-token", 60, time.Minute, oidcClient), deps.ProviderPortal.OIDCToken)
	router.GET("/oauth2/userinfo", deps.ProviderPortal.OIDCUserInfo)
	router.POST("/oauth2/userinfo", deps.ProviderPortal.OIDCUserInfo)
	router.GET("/oauth2/jwks", deps.ProviderPortal.OIDCJWKS)
	router.POST("/oauth2/introspect", limits.Middleware("oidc-introspect", 120, time.Minute, oidcClient), deps.ProviderPortal.OIDCIntrospect)
	router.POST("/oauth2/revoke", limits.Middleware("oidc-revoke", 120, time.Minute, oidcClient), deps.ProviderPortal.OIDCRevoke)
	router.GET("/oauth2/logout", deps.ProviderPortal.OIDCEndSession)
	router.POST("/oauth2/logout", deps.ProviderPortal.OIDCEndSession)
	router.GET("/saml2/idp/:providerID/metadata", deps.ProviderPortal.SAMLMetadata)
	router.GET("/saml2/idp/:providerID/sso", limits.Middleware("saml-sso", 60, time.Minute, nil), deps.ProviderPortal.SAMLSSO)
	router.POST("/saml2/idp/:providerID/sso", limits.Middleware("saml-sso", 60, time.Minute, nil), deps.ProviderPortal.SAMLSSO)
}

func firstRouteValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
