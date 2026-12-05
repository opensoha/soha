package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	runnerpkg "github.com/opensoha/soha/agent/internal/agent/runner"
	apiresponse "github.com/opensoha/soha/agent/internal/api/response"
	contractauth "github.com/opensoha/soha/contracts/auth"
)

type outpostRuntimeController interface {
	CheckOutpostAccess(ctx context.Context, request runnerpkg.ForwardAuthRequest) (runnerpkg.ForwardAuthResult, error)
	OutpostStatus() runnerpkg.OutpostStatus
}

const proxySessionCookieName = "soha_proxy_session"
const outpostAuthHeaderName = "X-Soha-Outpost-Token"

func registerOutpostRoutes(router *gin.Engine, cfg cfgpkg.Config, runtime RuntimeTaskController) {
	if !cfg.ControlPlane.Outpost.Enabled {
		return
	}
	controller, ok := runtime.(outpostRuntimeController)
	if !ok {
		return
	}
	route := router.Group(cfg.HTTP.BasePath + "/outpost")
	route.Use(outpostAuthMiddleware(cfg.Auth.BearerToken))
	handler := outpostForwardAuthHandler(controller)
	route.GET("/forward-auth", handler)
	route.POST("/forward-auth", handler)
	route.HEAD("/forward-auth", handler)
	route.OPTIONS("/forward-auth", handler)
}

func outpostForwardAuthHandler(controller outpostRuntimeController) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
		c.Header("Referrer-Policy", "no-referrer")

		req, ok := parseOutpostForwardAuthRequest(c)
		if !ok {
			apiresponse.Error(c, http.StatusBadRequest, "invalid_request", "forward-auth request is invalid")
			return
		}
		result, checkErr := controller.CheckOutpostAccess(c.Request.Context(), req)
		for name, value := range result.Headers {
			c.Header(name, value)
		}
		if result.RedirectURL != "" && result.Decision == "redirect" {
			if !outpostBrowserNavigation(c, req.Method) {
				c.Status(http.StatusUnauthorized)
				return
			}
			c.Header("Location", result.RedirectURL)
			if c.Query("mode") == "nginx" {
				c.Header("X-Soha-Login-URL", result.RedirectURL)
				result.StatusCode = http.StatusUnauthorized
			}
		}
		if checkErr != nil && result.StatusCode == 0 {
			result.StatusCode = http.StatusServiceUnavailable
		}
		if result.StatusCode == 0 {
			result.StatusCode = http.StatusForbidden
		}
		c.Status(result.StatusCode)
	}
}

func parseOutpostForwardAuthRequest(c *gin.Context) (runnerpkg.ForwardAuthRequest, bool) {
	origURL := strings.TrimSpace(firstHeader(c, "X-Original-URL", "X-Original-Uri"))
	fwdURI := strings.TrimSpace(c.GetHeader("X-Forwarded-Uri"))
	fwdHost := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))

	if origURL != "" && (fwdHost != "" || fwdURI != "") {
		if !outpostHeadersConsistent(origURL, fwdHost, fwdURI) {
			return runnerpkg.ForwardAuthRequest{}, false
		}
	}
	rawTarget := firstNonEmptyString(fwdURI, origURL)
	parsed, err := url.ParseRequestURI(rawTarget)
	if err != nil {
		return runnerpkg.ForwardAuthRequest{}, false
	}
	host := fwdHost
	if host == "" && parsed.IsAbs() {
		host = parsed.Host
	}
	if host == "" {
		host = c.Request.Host
	}
	if !parsed.IsAbs() {
		proto := firstHeader(c, "X-Forwarded-Proto")
		if proto == "" {
			proto = "https"
		}
		if proto != "http" && proto != "https" {
			return runnerpkg.ForwardAuthRequest{}, false
		}
		parsed.Scheme, parsed.Host = proto, host
	}
	rawPath := parsed.RawPath
	if rawPath == "" {
		rawPath = parsed.Path
	}
	cleanPath, err := contractauth.CanonicalizeProxyPath(rawPath)
	if err != nil {
		return runnerpkg.ForwardAuthRequest{}, false
	}
	method := firstHeader(c, "X-Original-Method", "X-Forwarded-Method")
	if method == "" {
		method = c.Request.Method
	}
	cookies, duplicate := extractUniqueProxyCookies(c.Request)
	if duplicate {
		cookies = nil
	}
	sessionToken := firstNonEmptyString(c.GetHeader("X-Soha-Session-Token"), cookies[proxySessionCookieName])
	return runnerpkg.ForwardAuthRequest{
		Method:       method,
		OriginalURL:  parsed.String(),
		RequestHost:  host,
		RequestPath:  cleanPath,
		SessionToken: sessionToken,
		Cookies:      cookies,
		SourceIP:     c.ClientIP(),
	}, true
}

func outpostHeadersConsistent(origURL, fwdHost, fwdURI string) bool {
	parsedOrig, err := url.Parse(origURL)
	if err != nil {
		return false
	}
	if parsedOrig.IsAbs() && fwdHost != "" {
		oh, _ := contractauth.SplitProxyHostPort(parsedOrig.Host)
		fh, _ := contractauth.SplitProxyHostPort(fwdHost)
		if oh != "" && fh != "" && !strings.EqualFold(oh, fh) {
			return false
		}
	}
	if fwdURI != "" {
		op := parsedOrig.Path
		if op == "" {
			op = "/"
		}
		fp := fwdURI
		if idx := strings.IndexAny(fp, "?#"); idx >= 0 {
			fp = fp[:idx]
		}
		if fp == "" {
			fp = "/"
		}
		if op != fp {
			return false
		}
	}
	return true
}

func extractUniqueProxyCookies(r *http.Request) (map[string]string, bool) {
	if r == nil {
		return nil, false
	}
	out := make(map[string]string)
	for _, cookie := range r.Cookies() {
		if cookie == nil {
			continue
		}
		if cookie.Name != proxySessionCookieName &&
			!strings.HasPrefix(cookie.Name, "soha_proxy_") &&
			!strings.HasPrefix(cookie.Name, "__Host-soha_proxy_") {
			continue
		}
		if _, exists := out[cookie.Name]; exists {
			return nil, true
		}
		out[cookie.Name] = strings.TrimSpace(cookie.Value)
	}
	return out, false
}

func outpostBrowserNavigation(c *gin.Context, method string) bool {
	m := strings.ToUpper(strings.TrimSpace(method))
	if m != "" && m != http.MethodGet && m != http.MethodHead {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Requested-With")), "XMLHttpRequest") {
		return false
	}
	secFetch := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Mode")))
	if secFetch != "" && secFetch != "navigate" {
		return false
	}
	accept := strings.ToLower(strings.TrimSpace(c.GetHeader("Accept")))
	if accept != "" && strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html") && !strings.Contains(accept, "*/*") {
		return false
	}
	return true
}

func outpostAuthMiddleware(token string) gin.HandlerFunc {
	expected := strings.TrimSpace(token)
	bearer := authMiddleware(token)
	return func(c *gin.Context) {
		values := c.Request.Header.Values(outpostAuthHeaderName)
		if expected != "" && len(values) == 1 && secureTokenEqual(strings.TrimSpace(values[0]), expected) {
			c.Request.Header.Del(outpostAuthHeaderName)
			c.Next()
			return
		}
		bearer(c)
	}
}

func firstHeader(c *gin.Context, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(c.GetHeader(name)); value != "" {
			return value
		}
	}
	return ""
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
