package routes

import (
	"github.com/gin-gonic/gin"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

func registerProtectedRoutes(protected *gin.RouterGroup, cfg cfgpkg.Config, deps Dependencies) {
	registerProtectedAuthRoutes(protected, deps)
	registerSystemRoutes(protected, deps)
	registerPlatformRoutes(protected, deps)
	registerMonitoringRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "monitoring")), cfg, deps)
	registerDeliveryRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "delivery")), cfg, deps)
	registerComputeRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "compute")), deps)
	registerVirtualizationRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "virtualization")), deps)
	registerDockerRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "docker")), cfg, deps)
	aiRoutes := protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "ai"))
	registerCopilotRoutes(aiRoutes, cfg, deps)
	if deps.Knowledge != nil {
		apiHandlers.RegisterKnowledgeRoutes(aiRoutes, deps.Knowledge)
	}
	if deps.AgentProviders != nil {
		apiHandlers.RegisterProtectedAgentProviderRoutes(aiRoutes, deps.AgentProviders)
	}
	if deps.Evaluation != nil {
		apiHandlers.RegisterEvaluationRoutes(aiRoutes, deps.Evaluation)
	}
	if deps.AIAdvanced != nil {
		apiHandlers.RegisterAIAdvancedRoutes(aiRoutes, deps.AIAdvanced)
	}
	if deps.AIProduction != nil {
		apiHandlers.RegisterAIProductionRoutes(aiRoutes, deps.AIProduction)
	}
	registerAssistantMeshRoutes(aiRoutes, deps)
	registerOperationalAuditRoutes(protected, deps)
	registerNetworkAccessRoutes(protected, deps)
	registerAccessRoutes(protected, deps)
	registerDirectorySyncRoutes(protected, deps)
	registerProviderPortalRoutes(protected, deps)
	registerSpaceMapRoutes(protected, deps)
	registerAssetRoutes(protected, deps)
	registerAIGatewayRoutes(protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "aiGateway")), deps)
	registerPluginRoutes(protected, deps)
	registerSoftwareRoutes(protected, deps)
	registerProtectedAppHostingRoutes(protected, deps)
	registerCompanionRoutes(protected, deps)
	registerWorkRoutes(aiRoutes, deps)
	registerSettingsRoutes(protected, deps)
	registerSystemIntegrationRoutes(protected, deps)
	registerSecretRoutes(protected, deps)
}

func registerAssistantMeshRoutes(protected gin.IRoutes, deps Dependencies) {
	h := deps.AssistantMesh
	if h == nil {
		return
	}
	const reception = "/copilot/assistant-mesh"
	const assets = reception + "/assets"
	protected.GET(assets, h.List)
	protected.POST(assets, h.Create)
	protected.POST(assets+"/extract", h.Extract)
	protected.GET(assets+"/:assetId", h.Get)
	protected.PUT(assets+"/:assetId", h.Update)
	protected.POST(assets+"/:assetId/actions/:action", h.Act)
	protected.GET(reception+"/profile", h.ReceptionProfile)
	protected.PUT(reception+"/profile", h.SaveReceptionProfile)
	protected.POST(reception+"/assistants/search", h.DiscoverAssistants)
	protected.GET(reception+"/inquiries", h.ListInquiries)
	protected.GET(reception+"/inquiries/:inquiryId", h.GetInquiry)
	protected.POST(reception+"/inquiries", h.AskAssistant)
	protected.POST(reception+"/inquiries/preview", h.PreviewInquiry)
	protected.POST(reception+"/inquiries/:inquiryId/reply", h.ReplyInquiry)
	protected.POST(reception+"/inquiries/:inquiryId/reply-and-publish", h.ShareInquiryReply)
	protected.PUT(reception+"/inquiries/:inquiryId/reuse-feedback", h.SaveInquiryReuseFeedback)
	protected.POST(reception+"/governance/inquiry-audit", h.ReadInquiryAudit)
	protected.GET(reception+"/governance/inheritance", h.ListInheritance)
	protected.POST(reception+"/governance/inheritance", h.TransferInheritance)
	protected.POST(reception+"/governance/inheritance/retire", h.RetireInheritance)
	const delegations = reception + "/delegations"
	protected.GET(delegations, h.ListDelegations)
	protected.POST(delegations, h.CreateDelegation)
	protected.POST(delegations+"/native-device", h.RegisterManagedDevice)
	protected.GET(delegations+"/:id", h.GetDelegation)
	protected.POST(delegations+"/:id/decline", h.DeclineDelegation)
	for _, action := range []string{"approve", "claim", "report", "deliver"} {
		protected.POST(delegations+"/:id/"+action, h.NativeDelegation(action))
	}
}

func registerProtectedAuthRoutes(protected gin.IRoutes, deps Dependencies) {
	if deps.CLIAuth != nil {
		protected.GET("/auth/context", deps.CLIAuth.Context)
		protected.POST("/auth/cli/device-authorizations/inspect", deps.CLIAuth.Inspect)
		protected.POST("/auth/cli/device-authorizations/decision", deps.CLIAuth.Decide)
		protected.GET("/auth/cli/sessions", deps.CLIAuth.ListSessions)
		protected.POST("/auth/cli/sessions/:sessionID/revoke", deps.CLIAuth.RevokeSession)
	}
	protected.GET("/auth/me", deps.Auth.Me)
	protected.POST("/auth/desktop/web/inspect", deps.Auth.InspectDesktopWebConsent)
	protected.POST("/auth/desktop/web/decision", deps.Auth.DecideDesktopWebConsent)
	protected.GET("/auth/profile", deps.Auth.Profile)
	protected.PATCH("/auth/profile", deps.Auth.UpdateProfile)
	protected.GET("/auth/profile/ui-preferences", deps.Auth.UIPreferences)
	protected.PUT("/auth/profile/ui-preferences", deps.Auth.UpdateUIPreferences)
	protected.POST("/auth/profile/password", deps.Auth.ChangePassword)
	protected.POST("/auth/profile/identities/:providerID/link", deps.Auth.ProviderLink)
	protected.GET("/auth/bootstrap", deps.Auth.Bootstrap)
	protected.POST("/auth/logout", deps.Auth.Logout)
	protected.POST("/auth/stream-ticket", deps.Auth.IssueStreamTicket)
	protected.GET("/auth/sessions", deps.Auth.ListSessions)
	protected.POST("/auth/sessions/:sessionID/revoke", deps.Auth.RevokeSession)
	if deps.ProviderPortal != nil {
		protected.POST("/auth/oidc/consent/inspect", deps.ProviderPortal.InspectOIDCConsent)
		protected.POST("/auth/oidc/consent/decision", deps.ProviderPortal.DecideOIDCConsent)
		protected.GET("/auth/profile/authorized-apps", deps.ProviderPortal.ListAuthorizedApps)
		protected.POST("/auth/profile/authorized-apps/:clientID/revoke", deps.ProviderPortal.RevokeAuthorizedApp)
	}
	if deps.MFA != nil {
		protected.POST("/auth/mfa/step-up", deps.MFA.StepUp)
		protected.GET("/identity/mfa/credentials", deps.MFA.ListCredentials)
		protected.DELETE("/identity/mfa/credentials/:mfaCredentialID", deps.MFA.RevokeCredential)
		protected.POST("/identity/mfa/totp/enroll", deps.MFA.BeginTOTPEnrollment)
		protected.POST("/identity/mfa/challenges/:mfaChallengeID/verify", deps.MFA.VerifyChallenge)
		protected.POST("/identity/mfa/recovery-codes/challenge", deps.MFA.BeginRecoveryChallenge)
		protected.POST("/identity/mfa/webauthn/enroll", deps.MFA.BeginWebAuthnEnrollment)
		protected.POST("/identity/mfa/webauthn/authenticate", deps.MFA.BeginWebAuthnAuthentication)
		protected.POST("/identity/mfa/webauthn/challenges/:mfaChallengeID/verify", deps.MFA.VerifyWebAuthnChallenge)
		protected.POST("/identity/mfa/recovery-codes/regenerate", deps.MFA.RegenerateRecoveryCodes)
		protected.POST("/identity/users/:identityUserID/mfa/credentials/:mfaCredentialID/revoke", deps.MFA.AdminRevokeCredential)
		protected.POST("/identity/users/:identityUserID/mfa/reset", deps.MFA.AdminResetUserMFA)
	}
}
