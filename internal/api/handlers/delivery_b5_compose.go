package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (h *DeliveryHandler) ListApplicationServiceComposeRevisions(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.pods.(interface {
		ListServiceComposeRevisions(context.Context, domainidentity.Principal, string, string, string) ([]sohaapi.ComposeDeliveryRevision, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	items, err := service.ListServiceComposeRevisions(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationID"), c.Param("applicationEnvironmentID"), c.Param("serviceID"))
	if err != nil {
		writeError(c, err)
		return
	}
	writeDeliveryList(c, items)
}

func (h *DeliveryHandler) RollbackApplicationServiceCompose(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	service, ok := h.pods.(interface {
		RollbackServiceCompose(context.Context, domainidentity.Principal, string, string, string, sohaapi.ComposeRollbackInput) (sohaapi.ComposeRollbackResult, error)
	})
	if !ok {
		writeError(c, apperrors.ErrUnsupportedOperation)
		return
	}
	var request sohaapi.ComposeRollbackInput
	if !bindDeliveryArtifactJSON(c, &request) {
		return
	}
	item, err := service.RollbackServiceCompose(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationID"), c.Param("applicationEnvironmentID"), c.Param("serviceID"), request)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusAccepted, item)
}
