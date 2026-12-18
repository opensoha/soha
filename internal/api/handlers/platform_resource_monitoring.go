package handlers

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/gin-gonic/gin"
	cr "github.com/opensoha/soha/contracts/resource"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func (h *nodeResourceHandler) GetNodeMetrics(c *gin.Context) {
	input, err := parseNodeMetricsQuery(c)
	if err != nil {
		writeError(c, err)
		return
	}
	view, err := h.reader.GetNodeMetrics(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("clusterID"), input)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.Item(c, http.StatusOK, view)
}
func parseNodeMetricsQuery(c *gin.Context) (cr.NodeMetricsQuery, error) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return cr.NodeMetricsQuery{}, apperrors.ErrInvalidArgument
	}
	input := cr.NodeMetricsQuery{Node: query.Get("node"), From: query.Get("from"), To: query.Get("to")}
	for key, values := range query {
		if len(values) != 1 {
			return input, apperrors.ErrInvalidArgument
		}
		switch key {
		case "node", "from", "to", "rangeMinutes", "stepSeconds":
		default:
			return input, apperrors.ErrInvalidArgument
		}
	}
	for key, target := range map[string]*int{"rangeMinutes": &input.RangeMinutes, "stepSeconds": &input.StepSeconds} {
		if query.Has(key) {
			parsed, err := strconv.Atoi(query.Get(key))
			if err != nil {
				return input, apperrors.ErrInvalidArgument
			}
			*target = parsed
		}
	}
	return input, nil
}
