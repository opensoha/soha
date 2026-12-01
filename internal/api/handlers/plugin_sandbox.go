package handlers

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const pluginSandboxCSP = "sandbox allow-scripts; default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'none'; object-src 'none'; base-uri 'none'; frame-ancestors 'self'"

type PluginSandboxService interface {
	OpenSandboxAsset(context.Context, domainidentity.Principal, string, string) (io.ReadCloser, string, int64, error)
	CreateSandboxSession(context.Context, domainidentity.Principal, string) (sohaapi.PluginSandboxSession, error)
	OpenSandboxSessionAsset(context.Context, string, string, string) (io.ReadCloser, string, int64, error)
	InvokeAction(context.Context, domainidentity.Principal, string, sohaapi.PluginActionInvokeRequest) (sohaapi.PluginActionInvokeResult, error)
}

func (h *PluginHandler) sandboxService() PluginSandboxService {
	if service, ok := h.lifecycle.(PluginSandboxService); ok {
		return service
	}
	service, _ := h.inventory.(PluginSandboxService)
	return service
}

func (h *PluginHandler) GetSandboxAsset(c *gin.Context) {
	setPluginSandboxAssetHeaders(c)
	service := h.sandboxService()
	if service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	reader, contentType, size, err := service.OpenSandboxAsset(
		c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("pluginID"), strings.TrimPrefix(c.Param("assetPath"), "/"),
	)
	writePluginSandboxAsset(c, reader, contentType, size, err)
}

func (h *PluginHandler) CreateSandboxSession(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	service := h.sandboxService()
	if service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	session, err := service.CreateSandboxSession(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("pluginID"))
	if err != nil {
		writeError(c, err)
		return
	}
	if mounted, ok := strings.CutSuffix(c.FullPath(), "/plugins/:pluginID/sandbox/sessions"); ok {
		if entry, ok := strings.CutPrefix(session.EntryPath, "/api/v1/plugins/"); ok {
			session.EntryPath = mounted + "/plugins/" + entry
		}
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.PluginSandboxSessionEnvelope{Data: session})
}

func (h *PluginHandler) GetSandboxSessionAsset(c *gin.Context) {
	setPluginSandboxAssetHeaders(c)
	service := h.sandboxService()
	if service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	reader, contentType, size, err := service.OpenSandboxSessionAsset(
		c.Request.Context(), c.Param("pluginID"), c.Param("sessionToken"), strings.TrimPrefix(c.Param("assetPath"), "/"),
	)
	writePluginSandboxAsset(c, reader, contentType, size, err)
}

func setPluginSandboxAssetHeaders(c *gin.Context) {
	c.Header("Content-Security-Policy", pluginSandboxCSP)
	c.Header("Access-Control-Allow-Origin", "null")
	c.Header("Access-Control-Allow-Credentials", "")
	c.Header("Vary", "Origin")
	c.Header("Cross-Origin-Resource-Policy", "cross-origin")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "private, no-store")
}

func writePluginSandboxAsset(c *gin.Context, reader io.ReadCloser, contentType string, size int64, err error) {
	if err != nil {
		writeError(c, err)
		return
	}
	defer func() { _ = reader.Close() }()
	c.Header("Content-Type", contentType)
	c.Header("Content-Length", strconv.FormatInt(size, 10))
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, reader)
}

func (h *PluginHandler) InvokeAction(c *gin.Context) {
	service := h.sandboxService()
	if service == nil {
		writeError(c, apperrors.ErrServiceUnavailable)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 80<<10)
	var req sohaapi.PluginActionInvokeRequest
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Version) == "" || req.ActionID == "" {
		writeError(c, apperrors.ErrInvalidArgument)
		return
	}
	result, err := service.InvokeAction(c.Request.Context(), apiMiddleware.PrincipalFromContext(c), c.Param("pluginID"), req)
	if err != nil {
		writeError(c, err)
		return
	}
	apiresponse.JSON(c, http.StatusOK, sohaapi.PluginActionInvokeEnvelope{Data: result})
}
