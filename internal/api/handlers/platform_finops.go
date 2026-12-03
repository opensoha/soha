package handlers

import (
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (h *workloadFinOpsHandler) GetWorkloadFinOps(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query["namespace"]) != 1 || query.Get("namespace") == "" {
		writeError(c, apperrors.ErrInvalidArgument)
		return
	}
	principal := apiMiddleware.PrincipalFromContext(c)
	item, err := h.service.GetWorkloadFinOps(c.Request.Context(), principal, c.Param("clusterID"), query.Get("namespace"), c.Param("kind"), c.Param("name"))
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, item)
}
