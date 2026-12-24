package handlers

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainwork "github.com/opensoha/soha/internal/domain/work"
)

const (
	maxWorkJSONBytes   int64 = 256 << 10
	maxWorkOutboxBytes int64 = 4 << 20
)

func bindWorkJSON(c *gin.Context, limit int64, dst any, errMsg string) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	if err := c.ShouldBindJSON(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			apiresponse.Error(c, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds size limit")
			return false
		}
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", errMsg)
		return false
	}
	return true
}

type WorkService interface {
	RegisterDevice(context.Context, domainidentity.Principal, domainwork.DeviceRegisterRequest) (domainwork.Device, bool, error)
	GetPolicy(context.Context, domainidentity.Principal, string, string) (domainwork.Policy, error)
	IngestOutbox(context.Context, domainidentity.Principal, domainwork.OutboxIngestRequest) (domainwork.OutboxIngestResult, error)
	ReconcileSync(context.Context, domainidentity.Principal, domainwork.SyncReconcileRequest) (domainwork.SyncReconcileResult, error)
	CreateArtifactUploadTicket(context.Context, domainidentity.Principal, domainwork.ArtifactUploadTicketRequest) (domainwork.ArtifactUploadTicket, error)
	GetUsageSummary(context.Context, domainidentity.Principal) (domainwork.UsageSummary, error)
	SubmitFeedback(context.Context, domainidentity.Principal, domainwork.FeedbackRequest) (domainwork.FeedbackReceipt, error)
	ListCatalogAssets(context.Context, domainidentity.Principal, domainwork.CatalogFilter) ([]domainwork.CatalogAsset, error)
	PublishCatalogAsset(context.Context, domainidentity.Principal, domainwork.CatalogAssetPublishRequest) (domainwork.CatalogAsset, error)
	CloneCatalogAsset(context.Context, domainidentity.Principal, string) (domainwork.CatalogAssetCloneResult, error)
	ListProjectThreads(context.Context, domainidentity.Principal, string) ([]domainwork.ProjectThread, error)
	CreateProjectThread(context.Context, domainidentity.Principal, string, domainwork.ProjectThreadCreateRequest) (domainwork.ProjectThread, error)
	ResolveProjectThread(context.Context, domainidentity.Principal, string, string, domainwork.ProjectThreadResolveRequest) (domainwork.ProjectThread, error)
	ListMemories(context.Context, domainidentity.Principal, string, string) ([]domainwork.MemoryItem, error)
	UpsertMemory(context.Context, domainidentity.Principal, domainwork.MemoryUpsertRequest) (domainwork.MemoryItem, error)
	DeleteMemory(context.Context, domainidentity.Principal, string) (domainwork.DeleteAck, error)
	ListMaterials(context.Context, domainidentity.Principal, domainwork.MaterialFilter) ([]domainwork.MaterialItem, error)
	SetMaterialFavorite(context.Context, domainidentity.Principal, string, domainwork.MaterialFavoriteRequest) (domainwork.MaterialItem, error)
	GetAdminOverview(context.Context, domainidentity.Principal) (domainwork.AdminOverview, error)
	ListAdminSessions(context.Context, domainidentity.Principal, domainwork.AdminSessionFilter) ([]domainwork.AdminSessionSummary, error)
	GetAdminSessionDetail(context.Context, domainidentity.Principal, string) (domainwork.AdminSessionDetail, error)
	UpdateSessionTags(context.Context, domainidentity.Principal, string, domainwork.SessionTagsUpdateRequest) (domainwork.AdminSessionSummary, error)
	ExtractSessionSkill(context.Context, domainidentity.Principal, string, domainwork.SessionExtractSkillRequest) (domainwork.ExtractionRecord, error)
	PromoteSessionDataset(context.Context, domainidentity.Principal, string, domainwork.SessionPromoteDatasetRequest) (domainwork.ExtractionRecord, error)
	GetMySeatStatus(context.Context, domainidentity.Principal) (domainwork.SeatMeStatus, error)
	AcceptInvite(context.Context, domainidentity.Principal, string) (domainwork.SeatMeStatus, error)
	ListAdminSeats(context.Context, domainidentity.Principal) (domainwork.AdminSeatsOverview, error)
	UpsertAdminSeat(context.Context, domainidentity.Principal, domainwork.SeatGrantRequest) (domainwork.Seat, error)
	RevokeAdminSeat(context.Context, domainidentity.Principal, string) (domainwork.Seat, error)
	UpdateSeatSettings(context.Context, domainidentity.Principal, domainwork.SeatSettingsUpdateRequest) (domainwork.SeatSettings, error)
	ListAdminInvites(context.Context, domainidentity.Principal) ([]domainwork.Invite, error)
	CreateAdminInvite(context.Context, domainidentity.Principal, domainwork.InviteCreateRequest) (domainwork.Invite, error)
	RevokeAdminInvite(context.Context, domainidentity.Principal, string) (domainwork.Invite, error)
}

type WorkHandler struct {
	service WorkService
}

func NewWorkHandler(service WorkService) *WorkHandler {
	return &WorkHandler{service: service}
}

func (h *WorkHandler) RegisterDevice(c *gin.Context) {
	var req domainwork.DeviceRegisterRequest
	if !bindWorkJSON(c, maxWorkJSONBytes, &req, "invalid work device registration payload") {
		return
	}
	dev, created, err := h.service.RegisterDevice(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	apiresponse.Item(c, status, dev)
}

func (h *WorkHandler) GetPolicy(c *gin.Context) {
	policy, err := h.service.GetPolicy(
		c.Request.Context(),
		apiMiddleware.PrincipalFromContext(c),
		c.Query("deviceId"),
		c.Query("appVersion"),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, policy)
}

func (h *WorkHandler) IngestOutbox(c *gin.Context) {
	var req domainwork.OutboxIngestRequest
	if !bindWorkJSON(c, maxWorkOutboxBytes, &req, "invalid work outbox payload") {
		return
	}
	res, err := h.service.IngestOutbox(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, res)
}

func (h *WorkHandler) ReconcileSync(c *gin.Context) {
	var req domainwork.SyncReconcileRequest
	if !bindWorkJSON(c, maxWorkJSONBytes, &req, "invalid work reconcile payload") {
		return
	}
	res, err := h.service.ReconcileSync(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, res)
}

func (h *WorkHandler) CreateArtifactUploadTicket(c *gin.Context) {
	var req domainwork.ArtifactUploadTicketRequest
	if !bindWorkJSON(c, maxWorkJSONBytes, &req, "invalid work artifact upload ticket payload") {
		return
	}
	ticket, err := h.service.CreateArtifactUploadTicket(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, ticket)
}

func (h *WorkHandler) GetUsageSummary(c *gin.Context) {
	summary, err := h.service.GetUsageSummary(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, summary)
}

func (h *WorkHandler) SubmitFeedback(c *gin.Context) {
	var req domainwork.FeedbackRequest
	if !bindWorkJSON(c, maxWorkJSONBytes, &req, "invalid work feedback payload") {
		return
	}
	receipt, err := h.service.SubmitFeedback(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, receipt)
}
