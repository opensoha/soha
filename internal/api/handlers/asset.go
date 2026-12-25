package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appasset "github.com/opensoha/soha/internal/application/asset"
	domainasset "github.com/opensoha/soha/internal/domain/asset"
)

type AssetHandler struct {
	service *appasset.Service
}

func NewAssetHandler(service *appasset.Service) *AssetHandler {
	return &AssetHandler{service: service}
}

func (h *AssetHandler) Overview(c *gin.Context) {
	stats, err := h.service.Overview(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": stats})
}

func (h *AssetHandler) ListAssets(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("pageSize"))
	items, total, err := h.service.ListAssets(c.Request.Context(), principal(c), domainasset.AssetFilter{
		Search: c.Query("search"), CategoryID: c.Query("categoryId"), LocationID: c.Query("locationId"),
		HolderUserID: c.Query("holderUserId"), TrackingMode: c.Query("trackingMode"),
		OwnershipType: c.Query("ownershipType"), UsageStatus: c.Query("usageStatus"),
		HealthStatus: c.Query("healthStatus"), LifecycleStatus: c.Query("lifecycleStatus"),
		Page: page, PageSize: pageSize,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 25
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "pageSize": pageSize})
}

func (h *AssetHandler) GetAsset(c *gin.Context) {
	item, err := h.service.GetAsset(c.Request.Context(), principal(c), c.Param("assetId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CreateAsset(c *gin.Context) {
	var body struct {
		domainasset.Asset
		SerialNumber string `json:"serialNumber"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	created, err := h.service.CreateAsset(c.Request.Context(), principal(c), body.Asset, body.SerialNumber)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": created})
}

func (h *AssetHandler) UpdateAsset(c *gin.Context) {
	var body domainasset.Asset
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	updated, err := h.service.UpdateAsset(c.Request.Context(), principal(c), c.Param("assetId"), body, body.Version)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": updated})
}

func (h *AssetHandler) ArchiveAsset(c *gin.Context) {
	if err := h.service.ArchiveAsset(c.Request.Context(), principal(c), c.Param("assetId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AssetHandler) ImportAssets(c *gin.Context) {
	var body struct {
		Rows []domainasset.Asset `json:"rows"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	res, err := h.service.BatchImportAssets(c.Request.Context(), principal(c), body.Rows)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *AssetHandler) ExportAssets(c *gin.Context) {
	data, err := h.service.ExportAssetsCSV(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="soha-assets.csv"`)
	c.Data(http.StatusOK, "text/csv; charset=utf-8", data)
}

func (h *AssetHandler) ListEvents(c *gin.Context) {
	items, err := h.service.ListAssetEvents(c.Request.Context(), principal(c), c.Param("assetId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) GetImpact(c *gin.Context) {
	res, err := h.service.GetImpactAnalysis(c.Request.Context(), principal(c), c.Param("assetId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *AssetHandler) ListIdentifiers(c *gin.Context) {
	items, err := h.service.ListAssetIdentifiers(c.Request.Context(), principal(c), c.Param("assetId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) BindIdentifier(c *gin.Context) {
	var body struct {
		Kind        string `json:"kind"`
		Value       string `json:"value"`
		PrintedCode string `json:"printedCode"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.BindIdentifier(c.Request.Context(), principal(c), c.Param("assetId"), body.Kind, body.Value, body.PrintedCode)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) ListIdentifierStock(c *gin.Context) {
	items, err := h.service.ListIdentifierStock(c.Request.Context(), principal(c), c.Query("kind"), c.Query("batchId"), c.Query("status"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) ImportIdentifierStock(c *gin.Context) {
	var body struct {
		BatchID string                   `json:"batchId"`
		Items   []domainasset.Identifier `json:"items"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	res, err := h.service.ImportIdentifierStock(c.Request.Context(), principal(c), body.BatchID, body.Items)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *AssetHandler) VoidIdentifier(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	item, err := h.service.VoidIdentifier(c.Request.Context(), principal(c), c.Param("identifierId"), body.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ListRuntimeLinks(c *gin.Context) {
	items, err := h.service.ListRuntimeLinks(c.Request.Context(), principal(c), c.Param("assetId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) UpsertRuntimeLink(c *gin.Context) {
	var body domainasset.RuntimeLink
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	body.AssetID = c.Param("assetId")
	item, err := h.service.UpsertRuntimeLink(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ListDiscoveryPool(c *gin.Context) {
	items, err := h.service.ListDiscoveryPool(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) AdoptDiscoveryDevice(c *gin.Context) {
	var body domainasset.Asset
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.AdoptDiscoveryDevice(c.Request.Context(), principal(c), c.Param("deviceId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) ListAnomalies(c *gin.Context) {
	items, err := h.service.ListAnomalies(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) IsolateEndpoint(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	res, err := h.service.IsolateAssetEndpoint(c.Request.Context(), principal(c), c.Param("assetId"), body.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// --- Categories & Locations ---

func (h *AssetHandler) ListCategories(c *gin.Context) {
	items, err := h.service.ListCategories(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) CreateCategory(c *gin.Context) {
	var body domainasset.Category
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateCategory(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) UpdateCategory(c *gin.Context) {
	var body domainasset.Category
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.UpdateCategory(c.Request.Context(), principal(c), c.Param("categoryId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) DeleteCategory(c *gin.Context) {
	if err := h.service.DeleteCategory(c.Request.Context(), principal(c), c.Param("categoryId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *AssetHandler) ListLocations(c *gin.Context) {
	items, err := h.service.ListLocations(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) GetLocationByQR(c *gin.Context) {
	loc, assets, err := h.service.GetLocationByQR(c.Request.Context(), principal(c), c.Param("qrCode"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"location": loc, "assets": assets})
}

func (h *AssetHandler) CreateLocation(c *gin.Context) {
	var body domainasset.Location
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateLocation(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) UpdateLocation(c *gin.Context) {
	var body domainasset.Location
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.UpdateLocation(c.Request.Context(), principal(c), c.Param("locationId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) DeleteLocation(c *gin.Context) {
	if err := h.service.DeleteLocation(c.Request.Context(), principal(c), c.Param("locationId")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Consumables ---

func (h *AssetHandler) ListConsumableStocks(c *gin.Context) {
	items, err := h.service.ListConsumableStocks(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) CreateConsumableStock(c *gin.Context) {
	var body domainasset.ConsumableStock
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateConsumableStock(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) MoveConsumableStock(c *gin.Context) {
	var body appasset.ConsumableMoveInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	body.StockID = c.Param("stockId")
	item, err := h.service.MoveConsumableStock(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ListConsumableLedger(c *gin.Context) {
	items, err := h.service.ListConsumableLedger(c.Request.Context(), principal(c), c.Param("stockId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// --- Requests & Signoff ---

func (h *AssetHandler) ListRequests(c *gin.Context) {
	items, err := h.service.ListRequests(c.Request.Context(), principal(c), c.Query("status"), c.Query("requestKind"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) GetRequest(c *gin.Context) {
	item, err := h.service.GetRequest(c.Request.Context(), principal(c), c.Param("requestId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CreateRequest(c *gin.Context) {
	var body appasset.CreateRequestInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateRequest(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) SubmitRequest(c *gin.Context) {
	item, err := h.service.SubmitRequest(c.Request.Context(), principal(c), c.Param("requestId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ApproveRequest(c *gin.Context) {
	var body struct {
		Decision string `json:"decision"`
		Comment  string `json:"comment"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.ApproveRequest(c.Request.Context(), principal(c), c.Param("requestId"), body.Decision, body.Comment)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) FulfillRequest(c *gin.Context) {
	var body appasset.FulfillRequestInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.FulfillRequest(c.Request.Context(), principal(c), c.Param("requestId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) SignoffRequest(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	var body appasset.SignoffSubmitInput
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	body.SignedIP = c.ClientIP()
	body.SignedUserAgent = c.Request.UserAgent()
	item, err := h.service.SignoffRequest(c.Request.Context(), principal(c), c.Param("requestId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CancelRequest(c *gin.Context) {
	var body struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&body)
	item, err := h.service.CancelRequest(c.Request.Context(), principal(c), c.Param("requestId"), body.Reason)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) SyncRequestApproval(c *gin.Context) {
	item, err := h.service.SyncRequestApproval(c.Request.Context(), principal(c), c.Param("requestId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ResendSignoff(c *gin.Context) {
	item, err := h.service.ResendSignoff(c.Request.Context(), principal(c), c.Param("requestId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) DownloadReceiptPDF(c *gin.Context) {
	pdfBytes, err := h.service.GetRequestReceiptPDF(c.Request.Context(), principal(c), c.Param("requestId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Content-Disposition", `inline; filename="receipt.pdf"`)
	c.Data(http.StatusOK, "application/pdf", pdfBytes)
}

// --- Audits ---

func (h *AssetHandler) ListAudits(c *gin.Context) {
	items, err := h.service.ListAudits(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) GetAudit(c *gin.Context) {
	item, err := h.service.GetAudit(c.Request.Context(), principal(c), c.Param("auditId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CreateAudit(c *gin.Context) {
	var body domainasset.Audit
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateAudit(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) StartAudit(c *gin.Context) {
	item, err := h.service.StartAudit(c.Request.Context(), principal(c), c.Param("auditId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) ListAuditItems(c *gin.Context) {
	mineOnly := c.Query("mineOnly") == "true"
	items, err := h.service.ListAuditItems(c.Request.Context(), principal(c), c.Param("auditId"), c.Query("auditTrack"), c.Query("resultStatus"), mineOnly)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) VerifyAuditQR(c *gin.Context) {
	var body struct {
		Code         string `json:"code"`
		LocationID   string `json:"locationId"`
		VerifyMethod string `json:"verifyMethod"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.VerifyAuditQR(c.Request.Context(), principal(c), c.Param("auditId"), body.Code, body.LocationID, body.VerifyMethod)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) VerifyAuditRoom(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var body struct {
		LocationQRCode      string   `json:"locationQrCode"`
		ConfirmedAssetIDs   []string `json:"confirmedAssetIds"`
		MissingAssetIDs     []string `json:"missingAssetIds"`
		PanoramaPhotoBase64 string   `json:"panoramaPhotoBase64"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	items, err := h.service.VerifyAuditRoom(c.Request.Context(), principal(c), c.Param("auditId"), body.LocationQRCode, body.ConfirmedAssetIDs, body.MissingAssetIDs, body.PanoramaPhotoBase64)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) ImportAuditRFID(c *gin.Context) {
	var body struct {
		EPCs       []string `json:"epcs"`
		LocationID string   `json:"locationId"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	res, err := h.service.ImportAuditRFID(c.Request.Context(), principal(c), c.Param("auditId"), body.EPCs, body.LocationID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *AssetHandler) ResolveAuditItem(c *gin.Context) {
	var body struct {
		ItemID         string `json:"itemId"`
		ResultStatus   string `json:"resultStatus"`
		ResolutionNote string `json:"resolutionNote"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.ResolveAuditItem(c.Request.Context(), principal(c), c.Param("auditId"), body.ItemID, body.ResultStatus, body.ResolutionNote)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CompleteAudit(c *gin.Context) {
	item, err := h.service.CompleteAudit(c.Request.Context(), principal(c), c.Param("auditId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

// --- Contracts & Waste Report ---

func (h *AssetHandler) ListContracts(c *gin.Context) {
	items, err := h.service.ListContracts(c.Request.Context(), principal(c), c.Query("contractKind"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *AssetHandler) GetContract(c *gin.Context) {
	item, err := h.service.GetContract(c.Request.Context(), principal(c), c.Param("contractId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CreateContract(c *gin.Context) {
	var body domainasset.Contract
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.CreateContract(c.Request.Context(), principal(c), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}

func (h *AssetHandler) UpdateContract(c *gin.Context) {
	var body domainasset.Contract
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.UpdateContract(c.Request.Context(), principal(c), c.Param("contractId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) LeaseWasteReport(c *gin.Context) {
	days, _ := strconv.Atoi(c.Query("offlineDays"))
	res, err := h.service.LeaseWasteReport(c.Request.Context(), principal(c), days)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

// --- Portal "My Assets" ---

func (h *AssetHandler) ScanMyPortalAsset(c *gin.Context) {
	item, err := h.service.ScanAssetForEmployee(c.Request.Context(), principal(c), c.Query("code"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) GetMyPortalAssets(c *gin.Context) {
	res, err := h.service.GetMyPortalAssets(c.Request.Context(), principal(c))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": res})
}

func (h *AssetHandler) SelfConfirmPortalAuditItem(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var body struct {
		AuditItemID  string `json:"auditItemId"`
		ResultStatus string `json:"resultStatus"`
		Note         string `json:"note"`
		PhotoBase64  string `json:"photoBase64"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	item, err := h.service.SelfConfirmAuditItem(c.Request.Context(), principal(c), body.AuditItemID, body.ResultStatus, body.Note, body.PhotoBase64)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": item})
}

func (h *AssetHandler) CreateMyPortalAssetRequest(c *gin.Context) {
	var body struct {
		appasset.CreateRequestInput
		SubmitImmediately *bool `json:"submitImmediately"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "invalid asset payload")
		return
	}
	p := principal(c)
	input := body.CreateRequestInput
	input.TargetUserID = p.UserID
	if body.SubmitImmediately == nil {
		input.SubmitImmediately = true
	} else {
		input.SubmitImmediately = *body.SubmitImmediately
	}
	item, err := h.service.CreateRequest(c.Request.Context(), p, input)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"data": item})
}
