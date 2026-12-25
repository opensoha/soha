package routes

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
)

func registerWorkRoutes(protected gin.IRoutes, deps Dependencies) {
	if deps.Work == nil {
		return
	}
	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	inviteRateLimited := func(c *gin.Context) {
		apiresponse.Error(c, http.StatusTooManyRequests, "rate_limited", "too many invite redemption attempts")
	}
	protected.POST("/work/devices/register", deps.Work.RegisterDevice)
	protected.GET("/work/policy", deps.Work.GetPolicy)
	protected.POST("/work/sync/outbox", deps.Work.IngestOutbox)
	protected.POST("/work/sync/reconcile", deps.Work.ReconcileSync)
	protected.POST("/work/artifacts/upload-ticket", deps.Work.CreateArtifactUploadTicket)
	protected.GET("/work/usage/summary", deps.Work.GetUsageSummary)
	protected.POST("/work/feedback", deps.Work.SubmitFeedback)
	protected.GET("/work/catalog/assets", deps.Work.ListCatalogAssets)
	protected.POST("/work/catalog/assets", deps.Work.PublishCatalogAsset)
	protected.POST("/work/catalog/assets/:assetID/clone", deps.Work.CloneCatalogAsset)
	protected.GET("/work/projects/:projectID/threads", deps.Work.ListProjectThreads)
	protected.POST("/work/projects/:projectID/threads", deps.Work.CreateProjectThread)
	protected.POST("/work/projects/:projectID/threads/:threadID/resolve", deps.Work.ResolveProjectThread)
	protected.GET("/work/memories", deps.Work.ListMemories)
	protected.POST("/work/memories", deps.Work.UpsertMemory)
	protected.DELETE("/work/memories/:memoryID", deps.Work.DeleteMemory)
	protected.GET("/work/materials", deps.Work.ListMaterials)
	protected.POST("/work/materials/:artifactID/favorite", deps.Work.SetMaterialFavorite)
	protected.GET("/work/admin/overview", deps.Work.GetAdminOverview)
	protected.GET("/work/admin/sessions", deps.Work.ListAdminSessions)
	protected.GET("/work/admin/sessions/:sessionID", deps.Work.GetAdminSessionDetail)
	protected.POST("/work/admin/sessions/:sessionID/tags", deps.Work.UpdateSessionTags)
	protected.POST("/work/admin/sessions/:sessionID/extract-skill", deps.Work.ExtractSessionSkill)
	protected.POST("/work/admin/sessions/:sessionID/promote-dataset", deps.Work.PromoteSessionDataset)
	protected.GET("/work/seats/me", deps.Work.GetMySeatStatus)
	protected.POST("/work/invites/:code/accept", limits.Middleware("work-invite-accept", 10, time.Minute, nil, inviteRateLimited), deps.Work.AcceptInvite)
	protected.GET("/work/admin/seats", deps.Work.ListAdminSeats)
	protected.POST("/work/admin/seats", deps.Work.UpsertAdminSeat)
	protected.DELETE("/work/admin/seats/:userID", deps.Work.RevokeAdminSeat)
	protected.PATCH("/work/admin/seats/settings", deps.Work.UpdateSeatSettings)
	protected.GET("/work/admin/invites", deps.Work.ListAdminInvites)
	protected.POST("/work/admin/invites", deps.Work.CreateAdminInvite)
	protected.POST("/work/admin/invites/:inviteID/revoke", deps.Work.RevokeAdminInvite)
}
