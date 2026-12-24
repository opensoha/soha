package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appcompute "github.com/opensoha/soha/internal/application/compute"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type ComputeService interface {
	Capabilities(context.Context, domainidentity.Principal) (sohaapi.ComputeCapabilityManifest, error)
	Overview(context.Context, domainidentity.Principal) (sohaapi.ComputeOverview, error)
	ListAccessSources(context.Context, domainidentity.Principal, appcompute.AccessSourceFilter) (sohaapi.ComputeAccessSourceListEnvelope, error)
	ListProviders(context.Context, domainidentity.Principal, appcompute.ProviderFilter) (sohaapi.ComputeProviderListEnvelope, error)
	ListProviderInstances(context.Context, domainidentity.Principal, appcompute.ProviderInstanceFilter) (sohaapi.ComputeProviderInstanceListEnvelope, error)
	GetProviderInstance(context.Context, domainidentity.Principal, string, string, string) (sohaapi.ComputeProviderInstance, error)
	CheckProviderInstanceHealth(context.Context, domainidentity.Principal, string, string, string, sohaapi.ComputeProviderReadRequest) (sohaapi.ConnectionCheckResult, error)
	DiscoverProviderInstance(context.Context, domainidentity.Principal, string, string, string, string, sohaapi.ComputeProviderDiscoverRequest) (sohaapi.ComputeActionReceipt, error)
	GetResource(context.Context, domainidentity.Principal, string, string, string) (map[string]any, error)
	ListResourceRelations(context.Context, domainidentity.Principal, string, string, string, string, int) (sohaapi.ComputeResourceRelations, error)
	ExecuteResourceAction(context.Context, domainidentity.Principal, string, string, string, string, string, sohaapi.ComputeResourceActionRequest) (sohaapi.ComputeActionReceipt, error)
}

type ComputeHandler struct{ service ComputeService }

func NewComputeHandler(service ComputeService) *ComputeHandler {
	return &ComputeHandler{service: service}
}

func (h *ComputeHandler) Capabilities(c *gin.Context) {
	item, err := h.service.Capabilities(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *ComputeHandler) Overview(c *gin.Context) {
	item, err := h.service.Overview(c.Request.Context(), apiMiddleware.PrincipalFromContext(c))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *ComputeHandler) ListAccessSources(c *gin.Context) {
	if value := strings.TrimSpace(c.Query("sourceType")); value != "" && !sohaapi.ComputeAccessSourceType(value).Valid() {
		writeError(c, invalidComputeFilter("sourceType"))
		return
	}
	result, err := h.service.ListAccessSources(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), appcompute.AccessSourceFilter{SourceType: c.Query("sourceType"), ProviderKey: c.Query("providerKey"), Cursor: c.Query("cursor"), Limit: queryLimit(c, 50)})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, result)
}

func (h *ComputeHandler) ListProviders(c *gin.Context) {
	if value := strings.TrimSpace(c.Query("domain")); value != "" && !sohaapi.ComputeProviderDomain(value).Valid() {
		writeError(c, invalidComputeFilter("domain"))
		return
	}
	if value := strings.TrimSpace(c.Query("source")); value != "" && !sohaapi.ComputeProviderSource(value).Valid() {
		writeError(c, invalidComputeFilter("source"))
		return
	}
	result, err := h.service.ListProviders(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), appcompute.ProviderFilter{Domain: c.Query("domain"), Source: c.Query("source"), Cursor: c.Query("cursor"), Limit: queryLimit(c, 50)})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, result)
}

func (h *ComputeHandler) ListProviderInstances(c *gin.Context) {
	if value := strings.TrimSpace(c.Query("domain")); value != "" && !sohaapi.ComputeProviderDomain(value).Valid() {
		writeError(c, invalidComputeFilter("domain"))
		return
	}
	result, err := h.service.ListProviderInstances(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), appcompute.ProviderInstanceFilter{Domain: c.Query("domain"), ProviderKey: c.Query("providerKey"), Cursor: c.Query("cursor"), Limit: queryLimit(c, 50)})
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, result)
}

func (h *ComputeHandler) GetProviderInstance(c *gin.Context) {
	if !validComputeProviderDomain(c) {
		return
	}
	item, err := h.service.GetProviderInstance(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("providerKey"), c.Param("instanceRef"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *ComputeHandler) CheckProviderInstanceHealth(c *gin.Context) {
	var input sohaapi.ComputeProviderReadRequest
	mutateProviderInstance(c, &input, http.StatusOK, func(_ string) (sohaapi.ConnectionCheckResult, error) {
		return h.service.CheckProviderInstanceHealth(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("providerKey"), c.Param("instanceRef"), input)
	})
}

func (h *ComputeHandler) DiscoverProviderInstance(c *gin.Context) {
	var input sohaapi.ComputeProviderDiscoverRequest
	mutateProviderInstance(c, &input, http.StatusAccepted, func(key string) (sohaapi.ComputeActionReceipt, error) {
		return h.service.DiscoverProviderInstance(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("providerKey"), c.Param("instanceRef"), key, input)
	})
}

func mutateProviderInstance[T any](c *gin.Context, input any, status int, invoke func(string) (T, error)) {
	if !validComputeProviderDomain(c) {
		return
	}
	key, ok := requiredIdempotencyKey(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := c.ShouldBindJSON(input); err != nil {
		writeError(c, invalidComputeFilter("request body"))
		return
	}
	item, err := invoke(key)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, status, item)
}

func (h *ComputeHandler) GetResource(c *gin.Context) {
	if !validComputeResourceIdentity(c) {
		return
	}
	item, err := h.service.GetResource(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("kind"), c.Param("id"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *ComputeHandler) ListResourceRelations(c *gin.Context) {
	if !validComputeResourceIdentity(c) {
		return
	}
	item, err := h.service.ListResourceRelations(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("kind"), c.Param("id"), c.Query("cursor"), queryLimit(c, 50))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}

func (h *ComputeHandler) ExecuteResourceAction(c *gin.Context) {
	if !validComputeResourceIdentity(c) {
		return
	}
	key, ok := requiredIdempotencyKey(c)
	if !ok {
		return
	}
	var input sohaapi.ComputeResourceActionRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := c.ShouldBindJSON(&input); err != nil {
		writeError(c, invalidComputeFilter("request body"))
		return
	}
	item, err := h.service.ExecuteResourceAction(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("domain"), c.Param("kind"), c.Param("id"), c.Param("action"), key, input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}

func validComputeProviderDomain(c *gin.Context) bool {
	if !sohaapi.ComputeProviderDomain(strings.TrimSpace(c.Param("domain"))).Valid() {
		writeError(c, invalidComputeFilter("domain"))
		return false
	}
	return true
}

func validComputeResourceIdentity(c *gin.Context) bool {
	if !sohaapi.ComputeDomain(strings.TrimSpace(c.Param("domain"))).Valid() {
		writeError(c, invalidComputeFilter("domain"))
		return false
	}
	if !sohaapi.ComputeResourceKind(strings.TrimSpace(c.Param("kind"))).Valid() {
		writeError(c, invalidComputeFilter("kind"))
		return false
	}
	return true
}

func invalidComputeFilter(name string) error { return &computeInputError{name: name} }

type computeInputError struct{ name string }

func (e *computeInputError) Error() string { return "invalid compute " + e.name }
func (e *computeInputError) Unwrap() error { return apperrors.ErrInvalidArgument }
