package handlers

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	aperrors "github.com/opensoha/soha/internal/api/errors"
	apiresponse "github.com/opensoha/soha/internal/api/response"
)

func requiredIdempotencyKey(c *gin.Context) (string, bool) {
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if key == "" {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "Idempotency-Key header is required")
		return "", false
	}
	if len(key) < 8 || len(key) > 128 {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "Idempotency-Key must contain between 8 and 128 characters")
		return "", false
	}
	return key, true
}

func parseLimit(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit <= 0 {
		return fallback
	}
	return limit
}

func parseMetricsWindow(c *gin.Context) (int, int) {
	const maxMetricPoints = 1440
	rangeMinutes := min(parseLimit(c.Query("rangeMinutes"), 60), 1440)
	minimumStepSeconds := max(15, (rangeMinutes*60+maxMetricPoints-2)/(maxMetricPoints-1))
	stepSeconds := min(max(parseLimit(c.Query("stepSeconds"), 60), minimumStepSeconds), 3600)
	return rangeMinutes, stepSeconds
}

func parseListNamespaces(c *gin.Context) (string, bool) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || query.Has("namespace") {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", "expected a valid list query using namespaces")
		return "", false
	}
	rawValues := query["namespaces"]
	parsed, errMsg := normalizeNamespaceQueryList(rawValues)
	if errMsg != "" {
		apiresponse.Error(c, http.StatusBadRequest, "invalid_argument", errMsg)
		return "", false
	}
	return strings.Join(parsed, ","), true
}

const maxQueryNamespaces = 32

func normalizeNamespaceQueryList(rawValues []string) ([]string, string) {
	parsed := make([]string, 0, len(rawValues))
	seen := make(map[string]struct{}, len(rawValues))
	length := 0
	for _, raw := range rawValues {
		length += len(raw)
		if length > 2048 || strings.TrimSpace(raw) == "" {
			return nil, "invalid namespaces query parameter"
		}
		for _, part := range strings.Split(raw, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if strings.ContainsAny(trimmed, " \t\r\n") {
				return nil, "invalid namespaces query parameter"
			}
			if _, exists := seen[trimmed]; exists {
				continue
			}
			if len(parsed) >= maxQueryNamespaces {
				return nil, "at most 32 namespaces can be filtered at once"
			}
			seen[trimmed] = struct{}{}
			parsed = append(parsed, trimmed)
		}
	}
	if len(rawValues) > 0 && len(parsed) == 0 {
		return nil, "invalid namespaces query parameter"
	}
	return parsed, ""
}

func parseOffset(value string) int {
	offset, err := strconv.Atoi(value)
	if err != nil || offset < 0 {
		return 0
	}
	return offset
}
func writeError(c *gin.Context, err error) {
	if err == nil {
		err = errors.New("handler returned a nil error")
	}
	_ = c.Error(err)
	status := aperrors.StatusCode(err)
	code := aperrors.Code(err)
	apiresponse.Error(c, status, code, aperrors.Message(err, aperrors.RequestLanguage(c.Request)))
}
