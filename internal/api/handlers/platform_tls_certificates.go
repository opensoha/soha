package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	cr "github.com/opensoha/soha/contracts/resource"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	appresource "github.com/opensoha/soha/internal/application/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (h *networkOverviewResourceHandler) ListTLSCertificates(c *gin.Context) {
	window, windowErr := strconv.Atoi(c.DefaultQuery("windowDays", "30"))
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "25"))
	if windowErr != nil || limitErr != nil {
		writeError(c, fmt.Errorf("%w: invalid TLS certificate window or page", apperrors.ErrInvalidArgument))
		return
	}
	namespace, ok := parseListNamespaces(c)
	if !ok {
		return
	}
	page, err := h.service.ListTLSCertificates(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), appresource.TLSCertificateQuery{
		ClusterID: c.Param("clusterID"), Namespace: namespace, SourceKind: c.Query("sourceKind"), SourceName: c.Query("sourceName"),
		State: c.Query("state"), Cursor: c.Query("cursor"), WindowDays: window, Limit: limit,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.JSON(c, http.StatusOK, page)
}

func (h *networkOverviewResourceHandler) RetryTLSCertificate(c *gin.Context) {
	request := cr.TLSCertificateRetryRequest{Namespace: c.Param("namespace"), Name: c.Param("name")}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request.TLSCertificateRetryInput); err != nil || decoder.Decode(new(any)) != io.EOF {
		request.TLSCertificateRetryInput = cr.TLSCertificateRetryInput{}
	}
	result, err := h.service.RetryTLSCertificate(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("clusterID"), request)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	apiresponse.Item(c, http.StatusOK, result)
}
