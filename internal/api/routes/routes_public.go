package routes

import (
	"net/http"
	"path"
	"time"

	"github.com/gin-gonic/gin"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

const (
	deliveryUploadTicketPath   = "/artifact-uploads/:ticketID"
	deliveryUploadPartPath     = deliveryUploadTicketPath + "/parts/:partNumber"
	deliveryUploadCompletePath = deliveryUploadTicketPath + "/complete"
	deliveryChannelAckPath     = "/channel-publications/:publicationID/ack"
)

func registerPublicRoutes(v1 *gin.RouterGroup, cfg cfgpkg.Config, deps Dependencies) {
	registerOutpostExecutorRoutes(v1, deps)
	registerProxyExecutorRoutes(v1, deps)
	registerRadiusExecutorRoutes(v1, deps)
	registerPublicAppHostingRoutes(v1, deps)
	registerPublicEndpointOnboardingRoutes(v1, deps)
	registerPublicCollaborationRoutes(v1, deps)
	_ = cfg
	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	provider := func(c *gin.Context) string { return c.Param("providerID") }
	attempt := func(c *gin.Context) string { return c.Param("attemptID") }
	handoffRateLimited := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		deps.Auth.AuditBrowserHandoffFailure(c, "rate_limited")
	}
	v1.GET("/healthz", deps.System.Healthz)
	v1.GET("/readyz", deps.System.Readyz)
	v1.GET("/auth/providers", deps.Auth.ListProviders)
	v1.GET("/auth/login-options", deps.Auth.LoginOptions)
	if deps.CLIAuth != nil {
		cli := v1.Group("/auth/cli", limits.Middleware("cli-auth-public", 120, time.Minute, nil))
		cli.GET("/options", deps.CLIAuth.Options)
		cli.POST("/device-authorizations", deps.CLIAuth.Create)
		cli.POST("/device-authorizations/cancel", deps.CLIAuth.Cancel)
		cli.POST("/device-token", deps.CLIAuth.Exchange)
		cli.POST("/password", deps.CLIAuth.Password)
		cli.POST("/refresh", deps.CLIAuth.Refresh)
		cli.POST("/logout", deps.CLIAuth.Logout)
	}
	v1.POST("/auth/login", deps.Auth.Login)
	v1.POST("/auth/refresh", deps.Auth.Refresh)
	v1.POST("/auth/refresh/application-workbench", limits.Middleware("application-workbench-refresh", 120, time.Minute, nil, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
	}), deps.Auth.RefreshApplicationWorkbench)
	v1.GET("/auth/login/:providerID/start", limits.Middleware("federation-start", 60, time.Minute, provider), deps.Auth.ProviderLogin)
	v1.GET("/auth/login/:providerID/callback", limits.Middleware("federation-callback", 60, time.Minute, provider), deps.Auth.ProviderCallback)
	v1.POST("/auth/login/:providerID/acs", limits.Middleware("saml-acs", 60, time.Minute, provider), deps.Auth.SAMLACS)
	v1.GET("/auth/saml/:providerID/metadata", deps.Auth.SAMLMetadata)
	v1.POST("/auth/oidc/exchange", limits.Middleware("oidc-exchange", 30, time.Minute, nil), deps.Auth.OIDCExchange)
	v1.POST("/auth/desktop/attempts", limits.Middleware("desktop-auth-create", 20, time.Minute, nil), deps.Auth.CreateDesktopAuthAttempt)
	v1.GET("/auth/desktop/attempts/:attemptID/start", limits.Middleware("desktop-auth-start", 30, time.Minute, attempt), deps.Auth.StartDesktopAuthAttempt)
	v1.POST("/auth/desktop/attempts/:attemptID/exchange", limits.Middleware("desktop-auth-exchange", 30, time.Minute, attempt), deps.Auth.ExchangeDesktopAuthAttempt)
	v1.GET("/auth/browser-handoffs/:browserHandoffID", limits.Middleware("browser-handoff-inspect", 60, time.Minute, nil, handoffRateLimited), deps.Auth.GetBrowserHandoff)
	v1.POST("/auth/browser-handoffs/:browserHandoffID/complete", limits.Middleware("browser-handoff-complete", 30, time.Minute, nil, handoffRateLimited), deps.Auth.CompleteBrowserHandoff)
	if deps.AgentConnections != nil {
		v1.GET("/kubernetes/agent-installations/:installTicket/manifest.yaml", deps.AgentConnections.DownloadManifest)
		v1.GET("/agent-sessions/connect", deps.AgentConnections.Connect)
	} else {
		v1.GET("/kubernetes/agent-installations/:installTicket/manifest.yaml", agentConnectionUnavailable)
		v1.GET("/agent-sessions/connect", agentConnectionUnavailable)
	}
	if deps.Plugins != nil {
		v1.GET("/plugins/:pluginID/sandbox/sessions/:sessionToken/assets/*assetPath", deps.Plugins.GetSandboxSessionAsset)
	}
	if deps.SystemIntegrations != nil {
		v1.GET("/system-integrations/oauth/gitlab/callback", deps.SystemIntegrations.CompleteGitLabOAuth)
	}
	if deps.DSHRuntime != nil {
		v1.POST("/copilot/dsh/model/v1/chat/completions", deps.DSHRuntime.Model)
		v1.POST("/copilot/dsh/tools", deps.DSHRuntime.Tool)
		v1.GET("/copilot/dsh/personal-stdio", deps.DSHRuntime.PersonalStdio)
		v1.POST("/copilot/dsh/assembly", deps.DSHRuntime.Assembly)
		v1.POST("/copilot/dsh/plugin-tools/authorize", deps.DSHRuntime.AuthorizePluginTool)
		v1.POST("/copilot/dsh/plugin-tools/settle", deps.DSHRuntime.SettlePluginTool)
	}
	registerProviderProtocolRoutes(v1, deps)
	if deps.DirectorySync != nil {
		v1.GET("/integrations/directory/:connectionID/events", deps.DirectorySync.VerifyEventEndpoint)
		v1.POST("/integrations/directory/:connectionID/events", deps.DirectorySync.IngestEvent)
		v1.GET("/scim/v2/ServiceProviderConfig", deps.DirectorySync.SCIMServiceProviderConfig)
		v1.GET("/scim/v2/Users", deps.DirectorySync.SCIMListUsers)
		v1.POST("/scim/v2/Users", deps.DirectorySync.SCIMCreateUser)
		v1.GET("/scim/v2/Users/:resourceID", deps.DirectorySync.SCIMGetUser)
		v1.PATCH("/scim/v2/Users/:resourceID", deps.DirectorySync.SCIMPatchUser)
		v1.DELETE("/scim/v2/Users/:resourceID", deps.DirectorySync.SCIMDeleteUser)
		v1.GET("/scim/v2/Groups", deps.DirectorySync.SCIMListGroups)
		v1.POST("/scim/v2/Groups", deps.DirectorySync.SCIMCreateGroup)
		v1.GET("/scim/v2/Groups/:resourceID", deps.DirectorySync.SCIMGetGroup)
		v1.PATCH("/scim/v2/Groups/:resourceID", deps.DirectorySync.SCIMPatchGroup)
		v1.DELETE("/scim/v2/Groups/:resourceID", deps.DirectorySync.SCIMDeleteGroup)
	}

	if deps.Monitoring != nil {
		monitoring := v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "monitoring"))
		monitoring.POST("/integrations/alerts/webhook", deps.Monitoring.IngestWebhook)
		monitoring.POST("/integrations/alerts/:integrationID/webhook", deps.Monitoring.IngestIntegrationWebhook)
	}
	if deps.DeliveryTriggers != nil {
		triggers := v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "delivery"))
		limitTrigger := limits.Middleware("delivery-trigger-webhook", 120, time.Minute, func(c *gin.Context) string { return c.Param("triggerID") })
		triggers.POST("/delivery/triggers/:triggerID/webhook", limitTrigger, deps.DeliveryTriggers.Webhook)
		triggers.POST("/delivery/triggers/:triggerID/webhooks/:provider", limitTrigger, deps.DeliveryTriggers.ProviderWebhook)
	}
	if deps.Delivery != nil {
		v1.GET("/delivery/execution-tasks/:taskID/runner-status", deps.Delivery.GetExecutionTaskRunnerStatus)
		v1.POST("/delivery/execution-callbacks", deps.Delivery.RecordExecutionCallback)
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "delivery")).POST("/delivery/execution-tasks/claim", deps.Delivery.ClaimExecutionTask)
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "delivery")).POST("/delivery"+deliveryChannelAckPath,
			limits.Middleware("delivery-channel-ack-ip", 300, time.Minute, nil),
			limits.Middleware("delivery-channel-ack", 120, time.Minute, func(c *gin.Context) string { return c.Param("publicationID") }), deps.Delivery.AcknowledgeChannelPublication)
	}
	registerDeliveryUploadRoutes(v1, deps)
	if deps.Docker != nil {
		v1.GET("/docker/agent-installations/:installTicket/install.sh", deps.Docker.DownloadHostAgentInstaller)
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "docker")).POST("/docker/agent-installations/:operationID/enroll", deps.Docker.ExchangeHostAgentEnrollment)
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "docker")).POST("/docker/operations/claim", deps.Docker.ClaimOperation)
		v1.GET("/docker/operations/:id/runner-status", deps.Docker.GetOperationRunnerStatus)
		v1.POST("/docker/operation-callbacks", deps.Docker.RecordOperationCallback)
	}
	if deps.Copilot != nil {
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "ai")).POST("/copilot/agent-runs/claim", deps.Copilot.ClaimAgentRun)
		v1.POST("/copilot/agent-runs/callback", deps.Copilot.RecordAgentRunCallback)
		v1.POST("/copilot/agent-runs/tool-call", deps.Copilot.RecordAgentToolCall)
	}
	if deps.Secrets != nil {
		v1.POST("/runner/secret-leases/:secretLeaseID/redeem", deps.Secrets.RedeemLease)
	}
	if deps.Virtualization != nil {
		agent := v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "virtualization"))
		agent.POST("/virtualization/ssh-sessions/:id/credentials", deps.Virtualization.RedeemVMSSHCredentials)
		agent.POST("/virtualization/ssh-sessions/:id/execution-status", deps.Virtualization.CheckVMSSHCommandAuthorization)
	}
	if deps.AgentProviders != nil {
		apiHandlers.RegisterRunnerAgentProviderRoutes(v1, deps.AgentProviders)
	}
	if deps.Platform != nil {
		v1.Group("", apiMiddleware.RequireModule(deps.ModuleState, "aiGateway")).POST("/connectors/events", deps.Platform.IngestConnectorEvents)
	}
}

func registerDeliveryUploadRoutes(v1 *gin.RouterGroup, deps Dependencies) {
	if deps.DeliveryTesting == nil {
		return
	}
	delivery := v1.Group("/delivery", apiMiddleware.RequireModule(deps.ModuleState, "delivery"))
	delivery.POST("/execution-tasks/:taskID/artifact-upload-tickets", deps.DeliveryTesting.IssueUploadTicket)
	delivery.PUT(deliveryUploadTicketPath, deps.DeliveryTesting.CompleteUploadTicket)
	delivery.PUT(deliveryUploadPartPath, deps.DeliveryTesting.UploadTicketPart)
	delivery.POST(deliveryUploadCompletePath, deps.DeliveryTesting.CompleteChunkedUploadTicket)
}

func deliveryUploadPrincipalMiddleware(basePath string, principal gin.HandlerFunc) gin.HandlerFunc {
	delivery := path.Join(basePath, "delivery")
	return func(c *gin.Context) {
		// These handlers authenticate their own credentials, including the Bearer form.
		switch c.FullPath() {
		case delivery + deliveryUploadTicketPath, delivery + deliveryUploadPartPath:
			if c.Request.Method == http.MethodPut {
				return
			}
		case delivery + deliveryUploadCompletePath, delivery + deliveryChannelAckPath:
			if c.Request.Method == http.MethodPost {
				return
			}
		}
		principal(c)
	}
}
