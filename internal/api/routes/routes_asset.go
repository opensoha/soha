package routes

import (
	"time"

	"github.com/gin-gonic/gin"
	apiHandlers "github.com/opensoha/soha/internal/api/handlers"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
)

func registerPublicCollaborationRoutes(v1 *gin.RouterGroup, deps Dependencies) {
	if deps.Collaboration == nil {
		return
	}
	limits := apiMiddleware.NewBoundedRateLimiter(10_000)
	bindingKey := func(c *gin.Context) string { return c.Param("providerId") + ":" + c.Param("bindingId") }
	hooks := v1.Group("/collaboration/webhooks",
		apiMiddleware.RequireModule(deps.ModuleState, "asset"),
		limits.Middleware("collaboration-webhook", 240, time.Minute, bindingKey),
	)
	hooks.GET("/:providerId/:bindingId", deps.Collaboration.ReceiveWebhook)
	hooks.POST("/:providerId/:bindingId", deps.Collaboration.ReceiveWebhook)
}

func registerAssetRoutes(protected *gin.RouterGroup, deps Dependencies) {
	if deps.Asset == nil && deps.Collaboration == nil {
		return
	}
	group := protected.Group("", apiMiddleware.RequireModule(deps.ModuleState, "asset"))
	if h := deps.Asset; h != nil {
		registerAssetLedgerRoutes(group, h)

		// Requests & signoffs
		group.GET("/asset-requests", h.ListRequests)
		group.POST("/asset-requests", h.CreateRequest)
		group.GET("/asset-requests/:requestId", h.GetRequest)
		group.POST("/asset-requests/:requestId/submit", h.SubmitRequest)
		group.POST("/asset-requests/:requestId/approve", h.ApproveRequest)
		group.POST("/asset-requests/:requestId/fulfill", h.FulfillRequest)
		group.POST("/asset-requests/:requestId/signoff", h.SignoffRequest)
		group.POST("/asset-requests/:requestId/cancel", h.CancelRequest)
		group.POST("/asset-requests/:requestId/sync-approval", h.SyncRequestApproval)
		group.POST("/asset-requests/:requestId/resend-signoff", h.ResendSignoff)
		group.GET("/asset-requests/:requestId/receipt.pdf", h.DownloadReceiptPDF)

		// Audits
		group.GET("/asset-audits", h.ListAudits)
		group.POST("/asset-audits", h.CreateAudit)
		group.GET("/asset-audits/:auditId", h.GetAudit)
		group.POST("/asset-audits/:auditId/start", h.StartAudit)
		group.GET("/asset-audits/:auditId/items", h.ListAuditItems)
		group.POST("/asset-audits/:auditId/verify-qr", h.VerifyAuditQR)
		group.POST("/asset-audits/:auditId/verify-room", h.VerifyAuditRoom)
		group.POST("/asset-audits/:auditId/import-rfid", h.ImportAuditRFID)
		group.POST("/asset-audits/:auditId/resolve", h.ResolveAuditItem)
		group.POST("/asset-audits/:auditId/complete", h.CompleteAudit)

		// Contracts
		group.GET("/asset-contracts", h.ListContracts)
		group.POST("/asset-contracts", h.CreateContract)
		group.GET("/asset-contracts/lease-waste-report", h.LeaseWasteReport)
		group.GET("/asset-contracts/:contractId", h.GetContract)
		group.PATCH("/asset-contracts/:contractId", h.UpdateContract)

		// Portal "My Assets"
		group.GET("/portal/my-assets", h.GetMyPortalAssets)
		group.GET("/portal/my-assets/scan", h.ScanMyPortalAsset)
		group.POST("/portal/my-assets/self-confirm", h.SelfConfirmPortalAuditItem)
		group.POST("/portal/my-assets/requests", h.CreateMyPortalAssetRequest)
	}
	if h := deps.Collaboration; h != nil {
		group.GET("/collaboration/providers", h.ListProviders)
		group.GET("/collaboration/feishu-templates", h.ListFeishuTemplates)
		group.GET("/collaboration/bindings", h.ListBindings)
		group.POST("/collaboration/bindings", h.CreateBinding)
		group.GET("/collaboration/bindings/:bindingId", h.GetBinding)
		group.PATCH("/collaboration/bindings/:bindingId", h.UpdateBinding)
		group.DELETE("/collaboration/bindings/:bindingId", h.DeleteBinding)
		group.POST("/collaboration/bindings/:bindingId/health", h.CheckHealth)
		group.POST("/collaboration/bindings/:bindingId/verify-template", h.VerifyTemplate)
		group.GET("/collaboration/asset-approval-rules", h.ListApprovalRules)
		group.PUT("/collaboration/asset-approval-rules", h.UpsertApprovalRule)
	}
}

func registerAssetLedgerRoutes(group gin.IRoutes, h *apiHandlers.AssetHandler) {
	group.GET("/assets/overview", h.Overview)
	group.GET("/assets", h.ListAssets)
	group.POST("/assets", h.CreateAsset)
	group.POST("/assets/import", h.ImportAssets)
	group.GET("/assets/export", h.ExportAssets)
	group.GET("/assets/discovery-pool", h.ListDiscoveryPool)
	group.POST("/assets/discovery-pool/:deviceId/adopt", h.AdoptDiscoveryDevice)
	group.GET("/assets/anomalies", h.ListAnomalies)
	group.GET("/assets/:assetId", h.GetAsset)
	group.PATCH("/assets/:assetId", h.UpdateAsset)
	group.DELETE("/assets/:assetId", h.ArchiveAsset)
	group.GET("/assets/:assetId/events", h.ListEvents)
	group.GET("/assets/:assetId/impact", h.GetImpact)
	group.GET("/assets/:assetId/identifiers", h.ListIdentifiers)
	group.POST("/assets/:assetId/identifiers", h.BindIdentifier)
	group.GET("/assets/:assetId/runtime-links", h.ListRuntimeLinks)
	group.POST("/assets/:assetId/runtime-links", h.UpsertRuntimeLink)
	group.POST("/assets/:assetId/isolate", h.IsolateEndpoint)

	group.GET("/asset-categories", h.ListCategories)
	group.POST("/asset-categories", h.CreateCategory)
	group.PATCH("/asset-categories/:categoryId", h.UpdateCategory)
	group.DELETE("/asset-categories/:categoryId", h.DeleteCategory)
	group.GET("/asset-locations", h.ListLocations)
	group.POST("/asset-locations", h.CreateLocation)
	group.GET("/asset-locations/by-qr/:qrCode", h.GetLocationByQR)
	group.PATCH("/asset-locations/:locationId", h.UpdateLocation)
	group.DELETE("/asset-locations/:locationId", h.DeleteLocation)

	group.GET("/asset-identifiers/stock", h.ListIdentifierStock)
	group.POST("/asset-identifiers/import-stock", h.ImportIdentifierStock)
	group.POST("/asset-identifiers/:identifierId/void", h.VoidIdentifier)
	group.GET("/asset-consumables/stocks", h.ListConsumableStocks)
	group.POST("/asset-consumables/stocks", h.CreateConsumableStock)
	group.POST("/asset-consumables/stocks/:stockId/move", h.MoveConsumableStock)
	group.GET("/asset-consumables/stocks/:stockId/ledger", h.ListConsumableLedger)
}
