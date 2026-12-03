package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	middleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	app "github.com/opensoha/soha/internal/application/networkaccess"
	domain "github.com/opensoha/soha/internal/domain/networkaccess"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type EndpointOnboardingHandler struct {
	service *app.EndpointOnboardingService
}

func NewEndpointOnboardingHandler(service *app.EndpointOnboardingService) *EndpointOnboardingHandler {
	return &EndpointOnboardingHandler{service: service}
}

func (h *EndpointOnboardingHandler) Policy(c *gin.Context) {
	item, err := h.service.Policy(c.Request.Context(), principal(c))
	respondEndpointOnboarding(c, item, err)
}

func (h *EndpointOnboardingHandler) PutPolicy(c *gin.Context) {
	var input struct {
		Mode               sohaapi.EndpointOnboardingPolicyMode `json:"mode"`
		MaxDevicesPerUser  *int                                 `json:"maxDevicesPerUser"`
		AutoApproveTeamIDs []string                             `json:"autoApproveTeamIds"`
	}
	if !bindStrictNetworkJSON(c, &input, "invalid endpoint onboarding policy") {
		return
	}
	if input.MaxDevicesPerUser == nil {
		writeError(c, apperrors.ErrInvalidArgument)
		return
	}
	item, err := h.service.PutPolicy(c.Request.Context(), principal(c), domain.EndpointOnboardingPolicy{
		Mode: string(input.Mode), MaxDevicesPerUser: *input.MaxDevicesPerUser, AutoApproveTeamIDs: input.AutoApproveTeamIDs,
	})
	respondEndpointOnboarding(c, item, err)
}

func (h *EndpointOnboardingHandler) Request(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	origin, err := middleware.RequireTrustedHTTPSOrigin(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var input sohaapi.EndpointOnboardingRequestInput
	if !bindStrictNetworkJSON(c, &input, "invalid endpoint onboarding request") {
		return
	}
	var sid string
	if input.WindowsSid != nil {
		sid = *input.WindowsSid
		if sid == "" {
			writeError(c, apperrors.ErrInvalidArgument)
			return
		}
	}
	item, err := h.service.Request(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), origin, domain.EndpointOnboardingInput{
		DeviceID: input.DeviceID, ServerOrigin: input.ServerOrigin, WindowsSID: sid, UnixUID: input.UnixUID,
		ControlKeyFingerprint: input.ControlKeyFingerprint, IngestKeyFingerprint: input.IngestKeyFingerprint,
		Challenge: input.Challenge, IdempotencyKey: input.IdempotencyKey,
	})
	respondEndpointOnboarding(c, item, err)
}

func (h *EndpointOnboardingHandler) AuthorizeCertificate(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	origin, err := middleware.RequireTrustedHTTPSOrigin(c)
	if err != nil {
		writeError(c, err)
		return
	}
	result, err := h.service.AuthorizeCertificate(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), origin, c.Param("requestID"))
	respondEndpointOnboarding(c, result, err)
}

func (h *EndpointOnboardingHandler) ExchangeCertificate(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	origin, err := middleware.RequireTrustedHTTPSOrigin(c)
	if err != nil {
		writeError(c, err)
		return
	}
	var input sohaapi.EndpointOnboardingCertificateInput
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
	if !bindStrictNetworkJSON(c, &input, "invalid endpoint certificate exchange") {
		return
	}
	result, err := h.service.ExchangeCertificate(c.Request.Context(), c.Param("requestID"), origin, input.Authorization, input.Challenge, input.ControlCSR, input.IngestCSR)
	respondEndpointOnboarding(c, result, err)
}

func (h *EndpointOnboardingHandler) OwnRequest(c *gin.Context) {
	item, err := h.service.OwnRequest(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), c.Param("requestID"))
	respondEndpointOnboarding(c, item, err)
}

func (h *EndpointOnboardingHandler) Handoff(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	origin, err := middleware.RequireTrustedHTTPSOrigin(c)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<10)
	var input sohaapi.EndpointOnboardingHandoffInput
	if !bindStrictNetworkJSON(c, &input, "invalid endpoint onboarding handoff") {
		return
	}
	if err := h.service.Handoff(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), origin, c.Param("requestID"), input.DeviceID, input.Challenge); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *EndpointOnboardingHandler) OwnDevices(c *gin.Context) {
	var query struct {
		Limit int `form:"limit"`
	}
	if !bindNetworkQuery(c, &query) {
		return
	}
	items, err := h.service.OwnDevices(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), query.Limit)
	respondEndpointOnboarding(c, items, err)
}

func (h *EndpointOnboardingHandler) AdminRequests(c *gin.Context) {
	var query struct {
		Limit int `form:"limit"`
	}
	if !bindNetworkQuery(c, &query) {
		return
	}
	items, err := h.service.AdminRequests(c.Request.Context(), principal(c), query.Limit)
	respondEndpointOnboarding(c, items, err)
}

func (h *EndpointOnboardingHandler) Change(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		item, err := h.service.Change(c.Request.Context(), principal(c), middleware.AccessContextFromContext(c), c.Param("requestID"), action)
		respondEndpointOnboarding(c, item, err)
	}
}

func respondEndpointOnboarding(c *gin.Context, data any, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, gin.H{"success": true, "data": data})
}
