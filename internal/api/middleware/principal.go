package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	apiresponse "github.com/opensoha/soha/internal/api/response"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
)

const (
	principalKey     = "principal"
	accessTokenKey   = "access_token"
	accessContextKey = "access_context"
)

type accessTokenSource string

const (
	accessTokenSourceHeader         accessTokenSource = "header"
	accessTokenSourceProtocolCookie accessTokenSource = "protocol_cookie"
	accessTokenSourceAPIKey         accessTokenSource = "api_key"
)

type requestAccessToken struct {
	value  string
	source accessTokenSource
}

type AccessTokenParser interface {
	ParseAccessToken(context.Context, string) (domainidentity.Principal, domainidentity.AccessContext, error)
}

type StreamTicketParser interface {
	ParseStreamTicket(context.Context, string, string) (domainidentity.Principal, domainidentity.AccessContext, error)
}

func BuildPrincipalMiddleware(cfg cfgpkg.AuthConfig, parser AccessTokenParser, configuredBasePath ...string) gin.HandlerFunc {
	basePath := "/api/v1"
	if len(configuredBasePath) > 0 {
		basePath = "/" + strings.Trim(configuredBasePath[0], "/")
		if basePath == "/" {
			basePath = ""
		}
	}
	return func(c *gin.Context) {
		// These exact internal callbacks authenticate their service credential in the
		// owning handler, independently from user sessions and PATs.
		if isDSHServiceCallback(c.Request, basePath) {
			c.Next()
			return
		}

		token, validHeader := accessTokenFromRequest(c, basePath)
		if !validHeader {
			_ = c.Error(errors.New("request contains multiple authorization headers"))
			apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid authentication token")
			c.Abort()
			return
		}
		if token.value != "" {
			principal, accessCtx, err := parser.ParseAccessToken(c.Request.Context(), token.value)
			if err != nil {
				if token.source == accessTokenSourceProtocolCookie {
					c.Next()
					return
				}
				if allowsExternalBearerToken(c.Request.URL.Path, basePath) {
					c.Next()
					return
				}
				_ = c.Error(err)
				// This marker is emitted before any protected handler runs. Clients may
				// safely renew authentication and replay the original request once.
				c.Header("WWW-Authenticate", `Bearer realm="soha", error="invalid_token"`)
				apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid authentication token")
				c.Abort()
				return
			}
			if !allowGovernedAIRequest(c, principal, basePath) {
				return
			}
			c.Set(principalKey, principal)
			c.Set(accessTokenKey, token.value)
			c.Set(accessContextKey, accessCtx)
			c.Next()
			return
		}
		if ticket := strings.TrimSpace(c.Query("stream_ticket")); ticket != "" {
			streamParser, ok := parser.(StreamTicketParser)
			if !ok {
				apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "stream ticket parser is not configured")
				c.Abort()
				return
			}
			requestTarget := c.Request.URL.Path
			if c.Request.URL.Query().Has("expectedUid") {
				requestTarget = c.Request.URL.RequestURI()
			}
			principal, accessCtx, err := streamParser.ParseStreamTicket(c.Request.Context(), ticket, requestTarget)
			if err != nil {
				_ = c.Error(err)
				apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "invalid stream ticket")
				c.Abort()
				return
			}
			if !allowGovernedAIRequest(c, principal, basePath) {
				return
			}
			c.Set(principalKey, principal)
			c.Set(accessTokenKey, ticket)
			c.Set(accessContextKey, accessCtx)
			c.Next()
			return
		}

		if cfg.EnableDevAuth {
			principal := domainidentity.Principal{
				UserID:   cfg.DevPrincipal.UserID,
				UserName: cfg.DevPrincipal.Name,
				Email:    cfg.DevPrincipal.Email,
				Roles:    append([]string(nil), cfg.DevPrincipal.Roles...),
			}
			c.Set(principalKey, principal)
		}
		c.Next()
	}
}

func isDSHServiceCallback(r *http.Request, basePath string) bool {
	if r.Method == http.MethodGet {
		return r.URL.Path == basePath+"/copilot/dsh/personal-stdio"
	}
	if r.Method != http.MethodPost {
		return false
	}
	switch strings.TrimPrefix(r.URL.Path, basePath) {
	case "/copilot/dsh/model/v1/chat/completions", "/copilot/dsh/tools", "/copilot/dsh/assembly", "/copilot/dsh/plugin-tools/authorize", "/copilot/dsh/plugin-tools/settle":
		return strings.HasPrefix(r.URL.Path, basePath+"/")
	default:
		return false
	}
}

func accessTokenFromRequest(c *gin.Context, basePath string) (requestAccessToken, bool) {
	authorization, valid := SingleAuthorizationHeader(c.Request)
	if !valid {
		return requestAccessToken{}, false
	}
	token := bearerToken(authorization)
	if token != "" {
		return requestAccessToken{value: token, source: accessTokenSourceHeader}, true
	}
	if allowsProtocolAccessCookie(c.Request.Method, c.Request.URL.Path, basePath) {
		value, found, err := SingleProtocolAccessCookie(c)
		if err != nil {
			return requestAccessToken{}, false
		}
		if found && value != "" {
			return requestAccessToken{value: value, source: accessTokenSourceProtocolCookie}, true
		}
	}
	if isAIGatewayLLMRelayPath(c.Request.URL.Path) {
		apiKey, valid := singleHeaderValue(c.Request, "x-api-key")
		if !valid {
			return requestAccessToken{}, false
		}
		if token = apiKey; token != "" {
			return requestAccessToken{value: token, source: accessTokenSourceAPIKey}, true
		}
	}
	return requestAccessToken{}, true
}

func SingleAuthorizationHeader(request *http.Request) (string, bool) {
	return singleHeaderValue(request, "Authorization")
}

func singleHeaderValue(request *http.Request, name string) (string, bool) {
	if request == nil {
		return "", true
	}
	values := request.Header.Values(name)
	if len(values) > 1 {
		return "", false
	}
	if len(values) == 0 {
		return "", true
	}
	return strings.TrimSpace(values[0]), true
}

func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		principal := PrincipalFromContext(c)
		if principal.UserID == "" {
			apiresponse.Error(c, http.StatusUnauthorized, "unauthorized", "authentication required")
			c.Abort()
			return
		}
		c.Next()
	}
}

func PrincipalFromContext(c *gin.Context) domainidentity.Principal {
	principal, _ := c.Get(principalKey)
	value, _ := principal.(domainidentity.Principal)
	return value
}

func BearerTokenFromContext(c *gin.Context) string {
	token, _ := c.Get(accessTokenKey)
	value, _ := token.(string)
	return value
}

func AccessContextFromContext(c *gin.Context) domainidentity.AccessContext {
	accessCtx, _ := c.Get(accessContextKey)
	value, _ := accessCtx.(domainidentity.AccessContext)
	return value
}

func bearerToken(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 7 && strings.EqualFold(value[:7], "Bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return ""
}

func isAIGatewayLLMRelayPath(path string) bool {
	path = strings.TrimSpace(path)
	return strings.HasPrefix(path, "/api/v1/ai-gateway/llm/")
}

func allowsProtocolAccessCookie(method, path, basePath string) bool {
	path = strings.TrimSpace(path)
	switch path {
	case "/oauth2/authorize", "/oauth2/logout":
		return method == http.MethodGet || method == http.MethodPost
	case basePath + "/provider/proxy/start", basePath + "/provider/proxy/callback", basePath + "/app-hosting/auth/start":
		return method == http.MethodGet
	default:
		if isSAMLIDPSSOPath(path) {
			return method == http.MethodGet || method == http.MethodPost
		}
		if isLoginProviderCallbackPath(path, basePath) {
			return method == http.MethodGet
		}
		if isLoginProviderACSPath(path, basePath) {
			return method == http.MethodPost
		}
		return false
	}
}

func isLoginProviderCallbackPath(path, basePath string) bool {
	prefix := basePath + "/auth/login/"
	const suffix = "/callback"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return false
	}
	providerID := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	return providerID != "" && !strings.Contains(providerID, "/")
}

func isLoginProviderACSPath(path, basePath string) bool {
	prefix := basePath + "/auth/login/"
	const suffix = "/acs"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return false
	}
	providerID := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	return providerID != "" && !strings.Contains(providerID, "/")
}

func isSAMLIDPSSOPath(path string) bool {
	const prefix = "/saml2/idp/"
	const suffix = "/sso"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return false
	}
	providerID := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	return providerID != "" && !strings.Contains(providerID, "/")
}

var externalBearerTokenSuffixes = [...]string{
	"/app-hosting/gateway/tickets/exchange",
	"/app-hosting/gateway/access-check",
	"/app-hosting/gateway/sessions/revoke",
	"/network/radius-deployment-executor/claim",
	"/network/radius-deployment-executor/status",
	"/network/radius-deployment-executor/callback",
	"/network/proxy-deployment-executor/claim",
	"/network/proxy-deployment-executor/status",
	"/network/proxy-deployment-executor/callback",
	"/identity/outpost-runtime-executor/claim",
	"/identity/outpost-runtime-executor/status",
	"/identity/outpost-runtime-executor/callback",
	"/agent-sessions/connect",
	"/integrations/alerts/webhook",
	"/delivery/execution-callbacks",
	"/delivery/execution-tasks/claim",
	"/docker/operations/claim",
	"/docker/operation-callbacks",
	"/copilot/agent-runs/claim",
	"/copilot/agent-runs/callback",
	"/copilot/agent-runs/tool-call",
	"/ai/agent-providers/registry-snapshot",
	"/ai/agent-providers/registry-acks",
	"/connectors/events",
}

var externalBearerTokenNestedSuffixes = [...]struct {
	segment string
	suffix  string
}{
	{segment: "/delivery/execution-tasks/", suffix: "/runner-status"},
	{segment: "/docker/operations/", suffix: "/runner-status"},
	{segment: "/runner/secret-leases/", suffix: "/redeem"},
	{segment: "/virtualization/ssh-sessions/", suffix: "/credentials"},
	{segment: "/virtualization/ssh-sessions/", suffix: "/execution-status"},
}

func allowsExternalBearerToken(path, basePath string) bool {
	path = strings.TrimSpace(path)
	for _, suffix := range externalBearerTokenSuffixes {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	for _, match := range externalBearerTokenNestedSuffixes {
		if strings.Contains(path, match.segment) && strings.HasSuffix(path, match.suffix) {
			return true
		}
	}
	return isIdentityOutpostRuntimePath(path) ||
		path == "/oauth2/userinfo" ||
		path == basePath+"/provider/proxy/auth" ||
		path == basePath+"/provider/proxy/logout" ||
		strings.HasPrefix(path, basePath+"/provider/proxy/app/")
}

func isIdentityOutpostRuntimePath(path string) bool {
	const marker = "/identity/outposts/"
	index := strings.LastIndex(path, marker)
	if index < 0 {
		return false
	}
	parts := strings.Split(path[index+len(marker):], "/")
	if len(parts) != 2 || parts[0] == "" {
		return false
	}
	if parts[0] == "runtime" && parts[1] == "claim" {
		return true
	}
	switch parts[1] {
	case "heartbeat", "check", "events":
		return true
	default:
		return false
	}
}
