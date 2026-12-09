package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apperrors "github.com/opensoha/soha/internal/api/errors"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appdeliverytest "github.com/opensoha/soha/internal/application/deliverytest"
	appexecution "github.com/opensoha/soha/internal/application/execution"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

const maxDeliveryTestingJSONBytes = 256 << 10

type DeliveryTestingPlans interface {
	ListTestPlans(context.Context, domainidentity.Principal, domaintest.TestPlanFilter) ([]domaintest.TestPlan, error)
	GetTestPlan(context.Context, domainidentity.Principal, string) (domaintest.TestPlan, error)
	CreateTestPlan(context.Context, domainidentity.Principal, domaintest.TestPlanInput) (domaintest.TestPlan, error)
	UpdateTestPlan(context.Context, domainidentity.Principal, string, domaintest.TestPlanInput) (domaintest.TestPlan, error)
	DeleteTestPlan(context.Context, domainidentity.Principal, string) error
	PreviewEndpoints(context.Context, domainidentity.Principal, string, string, string) (domaintest.EndpointPreview, error)
}

type DeliveryTestingRuns interface {
	TriggerTestRun(context.Context, domainidentity.Principal, string, domaintest.TriggerTestRunInput) (domaintest.TestRun, error)
	ListTestRuns(context.Context, domainidentity.Principal, domaintest.TestRunFilter) ([]domaintest.TestRun, error)
	GetTestRun(context.Context, domainidentity.Principal, string) (domaintest.TestRun, error)
	SubmitManualResult(context.Context, domainidentity.Principal, string, domaintest.ManualChecklistSubmission) (domaintest.TestRun, error)
	IngestReport(context.Context, domainidentity.Principal, string, domaintest.ReportIngestionInput) (domaintest.TestRun, error)
	PreviewReport(context.Context, domainidentity.Principal, string) ([]byte, string, string, error)
	ListGovernanceMatrix(context.Context, domainidentity.Principal, string, string, string, int) ([]domaintest.GovernanceMatrixEntry, error)
}

type DeliveryTestingUploads interface {
	IssueUploadTicketForTask(context.Context, string, string, string, string, string, int64) (domaintest.ArtifactUploadTicket, error)
	CompleteUploadTicket(context.Context, string, string, io.Reader) (domaintest.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error)
}

type DeliveryTestingHandler struct {
	plans   DeliveryTestingPlans
	runs    DeliveryTestingRuns
	uploads DeliveryTestingUploads
}

func NewDeliveryTestingHandler(service *appdeliverytest.Service) *DeliveryTestingHandler {
	return &DeliveryTestingHandler{plans: service, runs: service, uploads: service}
}

func (h *DeliveryTestingHandler) WithUploads(uploads DeliveryTestingUploads) *DeliveryTestingHandler {
	if uploads != nil {
		h.uploads = uploads
	}
	return h
}

type deliveryTestingPageQuery struct {
	Limit  int `form:"limit" binding:"omitempty,min=1,max=200"`
	Offset int `form:"offset" binding:"min=0"`
}

func (h *DeliveryTestingHandler) ListTestPlans(c *gin.Context) {
	var query struct {
		deliveryTestingPageQuery
		ApplicationID string `form:"applicationId"`
		ServiceID     string `form:"serviceId"`
		TestKind      string `form:"testKind"`
		Enabled       *bool  `form:"enabled"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		writeError(c, fmt.Errorf("%w: invalid test plan filters", apperrors.ErrInvalidArgument))
		return
	}
	items, err := h.plans.ListTestPlans(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domaintest.TestPlanFilter{
		ApplicationID: query.ApplicationID, ServiceID: query.ServiceID, TestKind: query.TestKind, Enabled: query.Enabled,
		Limit: query.Limit, Offset: query.Offset,
	})
	writeDeliveryTestingList(c, items, err)
}

func (h *DeliveryTestingHandler) GetTestPlan(c *gin.Context) {
	item, err := h.plans.GetTestPlan(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testPlanID"))
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) CreateTestPlan(c *gin.Context) {
	var input domaintest.TestPlanInput
	if !bindDeliveryTestingJSON(c, &input, maxDeliveryTestingJSONBytes) {
		return
	}
	item, err := h.plans.CreateTestPlan(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), input)
	writeDeliveryTestingItem(c, http.StatusCreated, item, err)
}

func (h *DeliveryTestingHandler) UpdateTestPlan(c *gin.Context) {
	var input domaintest.TestPlanInput
	if !bindDeliveryTestingJSON(c, &input, maxDeliveryTestingJSONBytes) {
		return
	}
	item, err := h.plans.UpdateTestPlan(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testPlanID"), input)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) DeleteTestPlan(c *gin.Context) {
	if err := h.plans.DeleteTestPlan(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testPlanID")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DeliveryTestingHandler) PreviewEndpoints(c *gin.Context) {
	var input sohaapi.DeliveryTestEndpointPreviewRequest
	if !bindDeliveryTestingJSON(c, &input, maxDeliveryTestingJSONBytes) {
		return
	}
	item, err := h.plans.PreviewEndpoints(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testPlanID"), input.ApplicationEnvironmentID, input.EndpointSelector)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) TriggerTestRun(c *gin.Context) {
	var request sohaapi.DeliveryTestRunTriggerInput
	if !bindDeliveryTestingJSON(c, &request, maxDeliveryTestingJSONBytes) {
		return
	}
	input := domaintest.TriggerTestRunInput{
		ApplicationEnvironmentID: request.ApplicationEnvironmentID, ReleaseBundleID: request.ReleaseBundleID,
		EndpointSelector: request.EndpointSelector, TriggerSource: request.TriggerSource,
	}
	item, err := h.runs.TriggerTestRun(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testPlanID"), input)
	writeDeliveryTestingItem(c, http.StatusCreated, item, err)
}

func (h *DeliveryTestingHandler) ListTestRuns(c *gin.Context) {
	var query struct {
		deliveryTestingPageQuery
		ApplicationID            string `form:"applicationId"`
		ApplicationEnvironmentID string `form:"applicationEnvironmentId"`
		ServiceID                string `form:"serviceId"`
		TestPlanID               string `form:"testPlanId"`
		ReleaseBundleID          string `form:"releaseBundleId"`
		VerdictScope             string `form:"verdictScope"`
		Status                   string `form:"status"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		writeError(c, fmt.Errorf("%w: invalid test run filters", apperrors.ErrInvalidArgument))
		return
	}
	items, err := h.runs.ListTestRuns(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domaintest.TestRunFilter{
		ApplicationID: query.ApplicationID, ApplicationEnvironmentID: query.ApplicationEnvironmentID, ServiceID: query.ServiceID,
		TestPlanID: query.TestPlanID, ReleaseBundleID: query.ReleaseBundleID, VerdictScope: query.VerdictScope,
		Status: query.Status, Limit: query.Limit, Offset: query.Offset,
	})
	writeDeliveryTestingList(c, items, err)
}

func (h *DeliveryTestingHandler) GetTestRun(c *gin.Context) {
	item, err := h.runs.GetTestRun(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testRunID"))
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) SubmitManualResult(c *gin.Context) {
	var input struct {
		Passed           *bool                        `json:"passed"`
		Summary          string                       `json:"summary,omitempty"`
		ChecklistResults []domaintest.ChecklistResult `json:"checklistResults"`
	}
	if !bindDeliveryTestingJSON(c, &input, maxDeliveryTestingJSONBytes) {
		return
	}
	if input.Passed == nil || input.ChecklistResults == nil {
		writeError(c, fmt.Errorf("%w: passed and checklistResults are required", apperrors.ErrInvalidArgument))
		return
	}
	submission := domaintest.ManualChecklistSubmission{Passed: *input.Passed, Summary: input.Summary, ChecklistResults: input.ChecklistResults}
	item, err := h.runs.SubmitManualResult(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testRunID"), submission)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) IngestReport(c *gin.Context) {
	var input domaintest.ReportIngestionInput
	if !bindDeliveryTestingJSON(c, &input, 6*appdeliverytest.MaxTestReportBytes+maxDeliveryTestingJSONBytes) {
		return
	}
	item, err := h.runs.IngestReport(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testRunID"), input)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) PreviewReport(c *gin.Context) {
	contentType, csp := appdeliverytest.SafePreviewHeaders("")
	c.Header("Content-Security-Policy", csp)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Type", contentType)
	body, contentType, csp, err := h.runs.PreviewReport(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("testRunID"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Content-Security-Policy", csp)
	c.Header("Content-Type", contentType)
	c.Data(http.StatusOK, contentType, body)
}

func (h *DeliveryTestingHandler) ListGovernanceMatrix(c *gin.Context) {
	var query struct {
		ApplicationID            string `form:"applicationId"`
		ApplicationEnvironmentID string `form:"applicationEnvironmentId"`
		ReleaseBundleID          string `form:"releaseBundleId"`
		Limit                    int    `form:"limit" binding:"omitempty,min=1,max=100"`
	}
	if err := c.ShouldBindQuery(&query); err != nil {
		writeError(c, fmt.Errorf("%w: invalid test governance filters", apperrors.ErrInvalidArgument))
		return
	}
	items, err := h.runs.ListGovernanceMatrix(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), query.ApplicationID, query.ApplicationEnvironmentID, query.ReleaseBundleID, query.Limit)
	writeDeliveryTestingList(c, items, err)
}

func (h *DeliveryTestingHandler) IssueUploadTicket(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var input sohaapi.DeliveryArtifactUploadTicketRequest
	if !bindDeliveryTestingJSON(c, &input, maxDeliveryTestingJSONBytes) {
		return
	}
	if uploads, ok := h.uploads.(interface {
		IssueUploadTicketWithOptions(context.Context, string, string, appexecution.UploadTicketOptions) (domaindelivery.ArtifactUploadTicket, error)
	}); ok {
		item, err := uploads.IssueUploadTicketWithOptions(c.Request.Context(), c.Param("taskID"), input.CallbackToken, appexecution.UploadTicketOptions{
			ArtifactKind:         input.ArtifactKind,
			RelativePath:         input.RelativePath,
			ContentType:          input.ContentType,
			MaxBytes:             input.MaxBytes,
			StorageIntegrationID: input.StorageIntegrationID,
			UploadMode:           string(input.UploadMode),
			ExpectedPartCount:    input.ExpectedPartCount,
			FileMetadata:         input.FileMetadata,
		})
		writeDeliveryTestingItem(c, http.StatusCreated, item, err)
		return
	}
	item, err := h.uploads.IssueUploadTicketForTask(c.Request.Context(), c.Param("taskID"), input.CallbackToken, input.ArtifactKind, input.RelativePath, input.ContentType, input.MaxBytes)
	writeDeliveryTestingItem(c, http.StatusCreated, item, err)
}

func (h *DeliveryTestingHandler) CompleteUploadTicket(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, ok := uploadTicketToken(c)
	if !ok {
		writeError(c, apperrors.ErrUnauthorized)
		return
	}
	item, _, err := h.uploads.CompleteUploadTicket(c.Request.Context(), c.Param("ticketID"), token, c.Request.Body)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) UploadTicketPart(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, ok := uploadTicketToken(c)
	if !ok {
		writeError(c, apperrors.ErrUnauthorized)
		return
	}
	partNumber, err := strconv.Atoi(c.Param("partNumber"))
	if err != nil || partNumber < 1 || partNumber > 1000 {
		writeError(c, fmt.Errorf("%w: partNumber must be between 1 and 1000", apperrors.ErrInvalidArgument))
		return
	}
	uploads, ok := h.uploads.(interface {
		UploadTicketPart(context.Context, string, string, int, io.Reader) (domaindelivery.ArtifactUploadTicket, error)
	})
	if !ok {
		writeChunkedUploadUnavailable(c)
		return
	}
	item, err := uploads.UploadTicketPart(c.Request.Context(), c.Param("ticketID"), token, partNumber, c.Request.Body)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func (h *DeliveryTestingHandler) CompleteChunkedUploadTicket(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	token, ok := uploadTicketToken(c)
	if !ok {
		writeError(c, apperrors.ErrUnauthorized)
		return
	}
	uploads, ok := h.uploads.(interface {
		CompleteChunkedUploadTicket(context.Context, string, string) (domaindelivery.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error)
	})
	if !ok {
		writeChunkedUploadUnavailable(c)
		return
	}
	item, _, err := uploads.CompleteChunkedUploadTicket(c.Request.Context(), c.Param("ticketID"), token)
	writeDeliveryTestingItem(c, http.StatusOK, item, err)
}

func writeChunkedUploadUnavailable(c *gin.Context) {
	err := apperrors.ErrUnsupportedOperation
	_ = c.Error(err)
	apiresponse.Error(c, http.StatusServiceUnavailable, apperrors.Code(err), apperrors.Message(err, apperrors.RequestLanguage(c.Request)))
}

func uploadTicketToken(c *gin.Context) (string, bool) {
	authorization, valid := apiMiddleware.SingleAuthorizationHeader(c.Request)
	values := c.Request.Header.Values("X-Soha-Upload-Token")
	if !valid || len(values) > 1 || len(values) == 1 && authorization != "" {
		return "", false
	}
	if len(values) == 1 {
		token := strings.TrimSpace(values[0])
		return token, token != ""
	}
	scheme, token, _ := strings.Cut(authorization, " ")
	return strings.TrimSpace(token), strings.EqualFold(scheme, "Bearer") && strings.TrimSpace(token) != ""
}

func bindDeliveryTestingJSON[T any](c *gin.Context, input *T, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	decoder.DisallowUnknownFields()
	var decoded *T
	if err := decoder.Decode(&decoded); err != nil || decoded == nil || decoder.Decode(new(any)) != io.EOF {
		writeError(c, fmt.Errorf("%w: invalid delivery testing payload", apperrors.ErrInvalidArgument))
		return false
	}
	*input = *decoded
	return true
}

func writeDeliveryTestingItem(c *gin.Context, status int, item any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, status, item)
}

func writeDeliveryTestingList[T any](c *gin.Context, items []T, err error) {
	if items == nil {
		items = []T{}
	}
	writeDeliveryTestingItem(c, http.StatusOK, items, err)
}
