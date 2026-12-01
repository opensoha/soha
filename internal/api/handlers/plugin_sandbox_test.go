package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type pluginSandboxHandlerStub struct {
	PluginInventoryService
	assetPath string
	request   sohaapi.PluginActionInvokeRequest
}

const sandboxHandlerTestToken = "example-session-token"

func (s *pluginSandboxHandlerStub) OpenSandboxAsset(_ context.Context, _ domainidentity.Principal, _, path string) (io.ReadCloser, string, int64, error) {
	s.assetPath = path
	if path == "index.html" {
		const body = "<!doctype html><title>Sandbox</title>"
		return io.NopCloser(strings.NewReader(body)), "text/html; charset=utf-8", int64(len(body)), nil
	}
	return io.NopCloser(strings.NewReader("asset")), "text/javascript; charset=utf-8", 5, nil
}

func (s *pluginSandboxHandlerStub) CreateSandboxSession(_ context.Context, _ domainidentity.Principal, pluginID string) (sohaapi.PluginSandboxSession, error) {
	return sohaapi.PluginSandboxSession{
		PluginID: pluginID, Version: "2.0.0", ExpiresAt: time.Unix(1800000000, 0).UTC(),
		EntryPath: "/api/v1/plugins/" + pluginID + "/sandbox/sessions/" + sandboxHandlerTestToken + "/assets/index.html",
	}, nil
}

func (s *pluginSandboxHandlerStub) OpenSandboxSessionAsset(ctx context.Context, pluginID, token, path string) (io.ReadCloser, string, int64, error) {
	if token != sandboxHandlerTestToken {
		return nil, "", 0, apperrors.ErrUnauthorized
	}
	if path == "stale.js" {
		return nil, "", 0, apperrors.NewBusiness(apperrors.ErrConflict, "stale_version", "Plugin version changed.", "插件当前启用版本已变更。")
	}
	return s.OpenSandboxAsset(ctx, domainidentity.Principal{}, pluginID, path)
}

func (s *pluginSandboxHandlerStub) InvokeAction(_ context.Context, _ domainidentity.Principal, pluginID string, req sohaapi.PluginActionInvokeRequest) (sohaapi.PluginActionInvokeResult, error) {
	s.request = req
	if req.Version != "2.0.0" {
		return sohaapi.PluginActionInvokeResult{}, apperrors.NewBusiness(apperrors.ErrConflict, "stale_version",
			"Plugin active version has changed; reopen the page.", "插件当前启用版本已变更，请重新打开页面。")
	}
	return sohaapi.PluginActionInvokeResult{PluginID: pluginID, Version: req.Version, ActionID: req.ActionID}, nil
}

func TestPluginSandboxHandlerStreamsAssetWithIsolationHeaders(t *testing.T) {
	stub := &pluginSandboxHandlerStub{}
	handler := NewPluginHandlerWithServices(nil, stub, nil, nil)
	router := gin.New()
	router.Use(apiMiddleware.CORS([]string{"null"}))
	router.GET("/plugins/:pluginID/sandbox/assets/*assetPath", handler.GetSandboxAsset)
	router.GET("/plugins/:pluginID/sandbox/sessions/:sessionToken/assets/*assetPath", handler.GetSandboxSessionAsset)
	for _, path := range []string{
		"/plugins/example.plugin/sandbox/assets/sdk/index.js",
		"/plugins/example.plugin/sandbox/sessions/" + sandboxHandlerTestToken + "/assets/sdk/index.js",
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Origin", "null")
		router.ServeHTTP(recorder, request)

		require.Equal(t, http.StatusOK, recorder.Code)
		require.Equal(t, "sdk/index.js", stub.assetPath)
		require.Equal(t, "asset", recorder.Body.String())
		require.Equal(t, "5", recorder.Header().Get("Content-Length"))
		require.Equal(t, "text/javascript; charset=utf-8", recorder.Header().Get("Content-Type"))
		require.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
		require.Equal(t, "nosniff", recorder.Header().Get("X-Content-Type-Options"))
		require.Equal(t, "no-referrer", recorder.Header().Get("Referrer-Policy"))
		require.Equal(t, "null", recorder.Header().Get("Access-Control-Allow-Origin"))
		require.Equal(t, "Origin", recorder.Header().Get("Vary"))
		require.Equal(t, "cross-origin", recorder.Header().Get("Cross-Origin-Resource-Policy"))
		require.Empty(t, recorder.Header().Get("Access-Control-Allow-Credentials"))
		require.Equal(t,
			"sandbox allow-scripts; default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; connect-src 'none'; object-src 'none'; base-uri 'none'; frame-ancestors 'self'",
			recorder.Header().Get("Content-Security-Policy"))
	}
}

func TestPluginSandboxHandlerCreatesSessionAndMapsAssetErrors(t *testing.T) {
	handler := NewPluginHandlerWithServices(nil, &pluginSandboxHandlerStub{}, nil, nil)
	router := gin.New()
	router.POST("/api/v1/plugins/:pluginID/sandbox/sessions", handler.CreateSandboxSession)
	router.GET("/api/v1/plugins/:pluginID/sandbox/sessions/:sessionToken/assets/*assetPath", handler.GetSandboxSessionAsset)
	path := "/api/v1/plugins/example.plugin/sandbox/sessions"
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}")))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
	var envelope sohaapi.PluginSandboxSessionEnvelope
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.Equal(t, "example.plugin", envelope.Data.PluginID)
	require.Equal(t, "2.0.0", envelope.Data.Version)
	require.Equal(t, path+"/"+sandboxHandlerTestToken+"/assets/index.html", envelope.Data.EntryPath)
	require.False(t, envelope.Data.ExpiresAt.IsZero())

	for _, tc := range []struct {
		path, code string
		status     int
	}{
		{"/invalid-session-token/assets/index.html", "unauthorized", http.StatusUnauthorized},
		{"/" + sandboxHandlerTestToken + "/assets/stale.js", "stale_version", http.StatusConflict},
	} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path+tc.path, nil))
		require.Equal(t, tc.status, recorder.Code)
		require.Contains(t, recorder.Body.String(), `"code":"`+tc.code+`"`)
		require.Equal(t, "private, no-store", recorder.Header().Get("Cache-Control"))
	}
}

func TestPluginSandboxHandlerSessionEntryPathUsesMountedBasePath(t *testing.T) {
	const base = "/console/api/v1"
	stub := &pluginSandboxHandlerStub{}
	handler := NewPluginHandlerWithServices(nil, stub, nil, nil)
	router := gin.New()
	router.POST(base+"/plugins/:pluginID/sandbox/sessions", handler.CreateSandboxSession)
	router.GET(base+"/plugins/:pluginID/sandbox/sessions/:sessionToken/assets/*assetPath", handler.GetSandboxSessionAsset)
	path := base + "/plugins/example.plugin/sandbox/sessions"
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var envelope sohaapi.PluginSandboxSessionEnvelope
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
	require.Equal(t, path+"/"+sandboxHandlerTestToken+"/assets/index.html", envelope.Data.EntryPath)

	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, envelope.Data.EntryPath, nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "index.html", stub.assetPath)
	require.Equal(t, "text/html; charset=utf-8", recorder.Header().Get("Content-Type"))
	require.Equal(t, "<!doctype html><title>Sandbox</title>", recorder.Body.String())
}

func TestPluginSandboxHandlerInvokesActionAndReturnsStaleVersion(t *testing.T) {
	stub := &pluginSandboxHandlerStub{}
	handler := NewPluginHandlerWithServices(nil, stub, nil, nil)
	router := gin.New()
	router.POST("/plugins/:pluginID/actions", handler.InvokeAction)
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"success", `{"actionId":"storage.probe","version":"2.0.0","connectionId":"a"}`, http.StatusOK},
		{"stale", `{"actionId":"storage.probe","version":"1.0.0"}`, http.StatusConflict},
		{"missing version", `{"actionId":"storage.probe"}`, http.StatusBadRequest},
		{"oversize", `{"actionId":"storage.probe","version":"` + strings.Repeat("x", 80<<10) + `"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/plugins/example.plugin/actions", strings.NewReader(tc.body)))
			require.Equal(t, tc.status, recorder.Code)
			if tc.status == http.StatusOK {
				var envelope sohaapi.PluginActionInvokeEnvelope
				require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &envelope))
				require.Equal(t, "example.plugin", envelope.Data.PluginID)
				require.Equal(t, "storage.probe", envelope.Data.ActionID)
				require.Equal(t, "a", stub.request.ConnectionID)
			}
			if tc.status == http.StatusConflict {
				require.Contains(t, recorder.Body.String(), `"code":"stale_version"`)
			}
		})
	}
}
