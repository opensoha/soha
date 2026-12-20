package handlers

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
)

type BuildService interface {
	BuildpacksCapability(context.Context, domainidentity.Principal, string) (sohaapi.BuildpacksCapability, error)
}

type BuildHandler struct {
	service BuildService
}

func NewBuildHandler(service BuildService) *BuildHandler {
	return &BuildHandler{service: service}
}

func (h *BuildHandler) BuildpacksCapability(c *gin.Context) {
	item, err := h.service.BuildpacksCapability(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("applicationID"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
