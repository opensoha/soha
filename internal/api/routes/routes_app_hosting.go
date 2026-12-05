package routes

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
)

func registerPublicAppHostingRoutes(public gin.IRoutes, deps Dependencies) {
	if deps.AppHosting == nil {
		return
	}
	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	public.GET("/app-hosting/auth/start", limits.Middleware("app-hosting-auth-start", 120, time.Minute, nil), deps.AppHosting.StartBrowserAuth)
	public.POST("/app-hosting/gateway/tickets/exchange", limits.MiddlewareByKey("app-hosting-ticket-exchange", 3000, time.Minute, gatewayBearerRateKey), deps.AppHosting.ExchangeGatewayTicket)
	public.POST("/app-hosting/gateway/access-check", limits.MiddlewareByKey("app-hosting-access-check", 12000, time.Minute, gatewayBearerRateKey), deps.AppHosting.CheckGatewayAccess)
	public.POST("/app-hosting/gateway/sessions/revoke", limits.MiddlewareByKey("app-hosting-session-revoke", 1200, time.Minute, gatewayBearerRateKey), deps.AppHosting.RevokeGatewaySession)
}

func gatewayBearerRateKey(c *gin.Context) string {
	header, valid := apiMiddleware.SingleAuthorizationHeader(c.Request)
	if valid && len(header) >= 7 && strings.EqualFold(header[:7], "Bearer ") {
		if token := strings.TrimSpace(header[7:]); token != "" {
			sum := sha256.Sum256([]byte(token))
			return "gw:" + hex.EncodeToString(sum[:8])
		}
	}
	return "ip:" + c.ClientIP()
}

func registerProtectedAppHostingRoutes(protected gin.IRoutes, deps Dependencies) {
	if deps.AppHosting == nil {
		return
	}
	protected.GET("/app-hosting/settings", deps.AppHosting.GetSettings)
	protected.PUT("/app-hosting/settings", deps.AppHosting.UpdateSettings)
	protected.POST("/app-hosting/settings/gateway-token/rotate", deps.AppHosting.RotateGatewayToken)
	protected.GET("/app-hosting/audience-candidates", deps.AppHosting.ListAudienceCandidates)
	protected.GET("/app-hosting/portal/apps", deps.AppHosting.ListPortalApps)

	protected.GET("/app-hosting/apps", deps.AppHosting.ListApps)
	protected.POST("/app-hosting/apps", deps.AppHosting.CreateApp)
	protected.GET("/app-hosting/apps/:appId", deps.AppHosting.GetApp)
	protected.PATCH("/app-hosting/apps/:appId", deps.AppHosting.UpdateApp)
	protected.PUT("/app-hosting/apps/:appId/visibility", deps.AppHosting.UpdateVisibility)
	protected.POST("/app-hosting/apps/:appId/visibility-approval/withdraw", deps.AppHosting.WithdrawVisibilityApproval)
	protected.PUT("/app-hosting/apps/:appId/maintainers", deps.AppHosting.UpdateMaintainers)
	protected.POST("/app-hosting/apps/:appId/transfer", deps.AppHosting.TransferOwnership)
	protected.POST("/app-hosting/apps/:appId/delete", deps.AppHosting.DeleteApp)
	protected.POST("/app-hosting/apps/:appId/offline", deps.AppHosting.TakeOffline)
	protected.POST("/app-hosting/apps/:appId/online", deps.AppHosting.BringOnline)
	protected.POST("/app-hosting/apps/:appId/suspend", deps.AppHosting.SuspendApp)
	protected.POST("/app-hosting/apps/:appId/unsuspend", deps.AppHosting.UnsuspendApp)

	protected.GET("/app-hosting/approvals", deps.AppHosting.ListVisibilityApprovals)
	protected.POST("/app-hosting/approvals/:approvalId/approve", deps.AppHosting.ApproveVisibilityApproval)
	protected.POST("/app-hosting/approvals/:approvalId/reject", deps.AppHosting.RejectVisibilityApproval)

	protected.POST("/app-hosting/workspace-deployments", deps.AppHosting.DeployFromWorkspace)
	protected.POST("/app-hosting/apps/:appId/deployments/preflight", deps.AppHosting.PreflightDeployment)
	protected.GET("/app-hosting/apps/:appId/revisions", deps.AppHosting.ListRevisions)
	protected.POST("/app-hosting/apps/:appId/revisions", deps.AppHosting.UploadRevision)
	protected.GET("/app-hosting/apps/:appId/revisions/:revisionId", deps.AppHosting.GetRevision)
	protected.POST("/app-hosting/apps/:appId/rollback", deps.AppHosting.Rollback)
	protected.GET("/app-hosting/apps/:appId/runtime-config", deps.AppHosting.GetRuntimeConfig)
	protected.PUT("/app-hosting/apps/:appId/runtime-config", deps.AppHosting.UpdateRuntimeConfig)
	protected.GET("/app-hosting/apps/:appId/runtime-usage", deps.AppHosting.GetRuntimeUsage)
	protected.GET("/app-hosting/apps/:appId/visitor-attributes", deps.AppHosting.GetVisitorAttributes)
	protected.POST("/app-hosting/apps/:appId/visitor-attributes", deps.AppHosting.RequestVisitorAttributes)
	protected.PUT("/app-hosting/apps/:appId/visitor-attributes", deps.AppHosting.DecideVisitorAttributes)
	protected.GET("/app-hosting/apps/:appId/revisions/:revisionId/logs", deps.AppHosting.GetRevisionLogs)
}
