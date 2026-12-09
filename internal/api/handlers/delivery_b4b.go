package handlers

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type deliveryVMDeploymentService interface {
	ListVMDeployments(context.Context, domainidentity.Principal, domaindelivery.VMDeploymentFilter) ([]domaindelivery.VMDeployment, error)
	CreateVMDeployment(context.Context, domainidentity.Principal, domaindelivery.VMDeployInput) (domaindelivery.VMDeployment, error)
	GetVMDeployment(context.Context, domainidentity.Principal, string) (domaindelivery.VMDeployment, error)
	ReprobeVMDeployment(context.Context, domainidentity.Principal, string, domaindelivery.VMReprobeInput) (domaindelivery.VMDeployment, error)
	RetryFailedVMDeployment(context.Context, domainidentity.Principal, string, domaindelivery.VMRetryFailedInput) (domaindelivery.VMDeployment, error)
	CreateVMRollbackDeployment(context.Context, domainidentity.Principal, string, domaindelivery.VMRollbackInput) (domaindelivery.VMDeployment, error)
	CancelVMDeployment(context.Context, domainidentity.Principal, string, domaindelivery.VMCancelInput) (domaindelivery.VMDeployment, error)
}

func (h *DeliveryHandler) GetApplicationServiceVMRuntime(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.pods.(interface {
		GetServiceVMRuntime(context.Context, domainidentity.Principal, string, string, string) (domaindelivery.VMRuntime, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.GetServiceVMRuntime(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationID"), c.Param("applicationEnvironmentID"), c.Param("serviceID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ListVMDeployments(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	limit, ok := parseNonNegativeDeliveryQuery(c, "limit", 0)
	if !ok {
		return
	}
	if _, supplied := c.GetQueryArray("limit"); supplied && (limit < 1 || limit > 200) {
		writeError(c, fmt.Errorf("%w: limit must be between 1 and 200", apperrors.ErrInvalidArgument))
		return
	}
	offset, ok := parseNonNegativeDeliveryQuery(c, "offset", 0)
	if !ok {
		return
	}
	if raw, supplied := c.GetQueryArray("offset"); supplied && strings.TrimSpace(raw[0]) == "" {
		writeError(c, fmt.Errorf("%w: offset must be a non-negative integer", apperrors.ErrInvalidArgument))
		return
	}
	status := c.Query("status")
	if _, supplied := c.GetQueryArray("status"); supplied && !validVMDeploymentStatus(status) {
		writeError(c, fmt.Errorf("%w: invalid VM deployment status", apperrors.ErrInvalidArgument))
		return
	}
	items, err := service.ListVMDeployments(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domaindelivery.VMDeploymentFilter{
		ApplicationID: c.Query("applicationId"), ApplicationEnvironmentID: c.Query("applicationEnvironmentId"),
		ServiceID: c.Query("serviceId"), Status: status, Limit: limit, Offset: offset,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func validVMDeploymentStatus(status string) bool {
	switch status {
	case domaindelivery.VMDeployStatusQueued, domaindelivery.VMDeployStatusRunning, domaindelivery.VMDeployStatusCompleted,
		domaindelivery.VMDeployStatusPartialSuccess, domaindelivery.VMDeployStatusFailed, domaindelivery.VMDeployStatusCancelRequested,
		domaindelivery.VMDeployStatusCanceled, domaindelivery.VMDeployStatusUnknown:
		return true
	default:
		return false
	}
}

func (h *DeliveryHandler) CreateVMDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request struct {
		sohaapi.DeliveryVMDeployRequest
		StopOnWaveFailure jsontext.Value `json:"stopOnWaveFailure,omitempty"`
	}
	if !bindDeliveryArtifactJSON(c, &request) {
		return
	}
	if strings.TrimSpace(request.ApplicationID) == "" || strings.TrimSpace(request.ApplicationEnvironmentID) == "" || strings.TrimSpace(request.ReleaseBundleID) == "" {
		writeError(c, fmt.Errorf("%w: applicationId, applicationEnvironmentId and releaseBundleId are required", apperrors.ErrInvalidArgument))
		return
	}
	var stopOnWaveFailure *bool
	if request.StopOnWaveFailure != nil {
		if err := jsonv2.Unmarshal(request.StopOnWaveFailure, &stopOnWaveFailure); err != nil || stopOnWaveFailure == nil {
			writeError(c, fmt.Errorf("%w: stopOnWaveFailure must be a boolean", apperrors.ErrInvalidArgument))
			return
		}
	}
	item, err := service.CreateVMDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), domaindelivery.VMDeployInput{
		ApplicationID: request.ApplicationID, ApplicationEnvironmentID: request.ApplicationEnvironmentID,
		ServiceID: request.ServiceID, TargetID: request.TargetID, ReleaseBundleID: request.ReleaseBundleID,
		ArtifactFilePath: request.ArtifactFilePath, ExpectedCommandRevision: request.ExpectedCommandRevision,
		VMIDs: request.VMIDs, WaveSize: request.WaveSize, StopOnWaveFailure: stopOnWaveFailure,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) GetVMDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	item, err := service.GetVMDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("deploymentID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) ReprobeVMDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryVMReprobeRequest
	if _, ok := readChannelPublicationJSON(c, &request, true); !ok {
		return
	}
	item, err := service.ReprobeVMDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("deploymentID"), domaindelivery.VMReprobeInput(request))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *DeliveryHandler) RetryFailedVMDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryVMRetryFailedRequest
	if _, ok := readChannelPublicationJSON(c, &request, true); !ok {
		return
	}
	item, err := service.RetryFailedVMDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("deploymentID"), domaindelivery.VMRetryFailedInput{
		VMIDs: request.VMIDs, ExpectedCommandRevision: request.ExpectedCommandRevision,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) CreateVMRollbackDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryVMRollbackRequest
	if _, ok := readChannelPublicationJSON(c, &request, true); !ok {
		return
	}
	item, err := service.CreateVMRollbackDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("deploymentID"), domaindelivery.VMRollbackInput{
		ReleaseBundleID: request.ReleaseBundleID, VMIDs: request.VMIDs, Reason: request.Reason,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusCreated, item)
}

func (h *DeliveryHandler) CancelVMDeployment(c *gin.Context) {
	service, ok := h.releases.(deliveryVMDeploymentService)
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.DeliveryVMCancelRequest
	if _, ok := readChannelPublicationJSON(c, &request, true); !ok {
		return
	}
	item, err := service.CancelVMDeployment(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("deploymentID"), domaindelivery.VMCancelInput{
		VMIDs: request.VMIDs, Reason: request.Reason,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
