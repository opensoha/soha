package appgateway

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const (
	dynamicRecheckInterval     = 2 * time.Second
	dynamicRecheckTimeout      = 1 * time.Second
	dynamicMaxConnLifetime     = 30 * time.Minute
	maxDynamicRequestBodyBytes = 32 << 20
	visitorEmailHeaderCap      = 320
	visitorDeptHeaderCap       = 256
	visitorDisplayNameCap      = 256
)

var (
	runtimeRevisionPattern = regexp.MustCompile(`^rev_[0-9a-f]{32}$`)
	runtimeServicePattern  = regexp.MustCompile(`^soha-app-[0-9a-f]{32}$`)
)

func newRuntimeTransport() *http.Transport {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		transport = &http.Transport{}
	}
	cloned := transport.Clone()
	cloned.Proxy = nil
	cloned.ResponseHeaderTimeout = 30 * time.Second
	cloned.MaxConnsPerHost = 128
	cloned.MaxIdleConnsPerHost = 32
	cloned.IdleConnTimeout = 60 * time.Second
	return cloned
}

func runtimeTarget(decision sohaapi.HostedAppGatewayAccessDecision, namespace, clusterDomain string) (*url.URL, error) {
	if namespace == "" {
		return nil, errors.New("dynamic runtime namespace is not configured")
	}
	if !runtimeRevisionPattern.MatchString(decision.ActiveRevisionID) {
		return nil, errors.New("active revision ID is not routable")
	}
	service := "soha-app-" + strings.TrimPrefix(decision.ActiveRevisionID, "rev_")
	if decision.RuntimeService != service || !runtimeServicePattern.MatchString(decision.RuntimeService) {
		return nil, errors.New("runtime service does not match the active revision")
	}
	return &url.URL{
		Scheme: "http",
		Host:   service + "." + namespace + ".svc." + clusterDomain,
	}, nil
}

func (s *Server) serveDynamicApp(w http.ResponseWriter, r *http.Request, host validatedHost, cookies []*http.Cookie, session *sessionClaims, decision sohaapi.HostedAppGatewayAccessDecision) {
	if decision.AppStatus == sohaapi.HostedAppStatusOffline {
		writePlatformStatus(w, r, http.StatusServiceUnavailable, "APP_OFFLINE", "应用已下线或暂停访问", "当前应用已下线或暂停访问。")
		return
	}
	if decision.AppStatus == sohaapi.HostedAppStatusSuspendedByAdmin {
		writePlatformStatus(w, r, http.StatusForbidden, "FORBIDDEN", "无权访问该应用", "当前应用已被管理员暂停访问。")
		return
	}
	if !dynamicFetchSiteAllowed(r) || !exactPublicOriginAllowed(r, s.cfg.PublicScheme, host) {
		writePlatformStatus(w, r, http.StatusForbidden, "FORBIDDEN", "无权访问该应用", "跨站请求已被拒绝。")
		return
	}
	if decision.User == nil || strings.TrimSpace(decision.User.ID) == "" || strings.TrimSpace(decision.User.DisplayName) == "" || containsControlChar(decision.User.ID) || containsControlChar(decision.User.DisplayName) {
		writeDynamicUnavailable(w, r)
		return
	}
	target, err := runtimeTarget(decision, s.cfg.RuntimeNamespace, s.cfg.RuntimeClusterDomain)
	if err != nil || s.runtimeTransport == nil {
		writeDynamicUnavailable(w, r)
		return
	}

	// Clear the default 60s route write deadline for long-lived dynamic streams
	// (SSE/WebSocket) while enforcing a bounded overall connection lifetime.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	if r.Body != nil && strings.TrimSpace(r.Header.Get("Upgrade")) == "" {
		r.Body = http.MaxBytesReader(w, r.Body, maxDynamicRequestBodyBytes)
	}

	ctx, cancel := context.WithTimeout(r.Context(), dynamicMaxConnLifetime)
	defer cancel()
	unsub := s.watcherHub.subscribe(host, session, decision, cancel)
	defer unsub()

	proxy := s.newDynamicProxy(target, host, decision, cookies)
	proxy.ServeHTTP(w, r.WithContext(ctx))
}

func writeDynamicUnavailable(w http.ResponseWriter, r *http.Request) {
	writePlatformStatus(w, r, http.StatusServiceUnavailable, "GATEWAY_UNAVAILABLE", "托管网关服务暂不可用", "动态应用暂时不可用，请稍后重试。")
}

func (s *Server) newDynamicProxy(target *url.URL, host validatedHost, decision sohaapi.HostedAppGatewayAccessDecision, cookies []*http.Cookie) *httputil.ReverseProxy {
	isHTTPS := s.isSecureCookie()
	return &httputil.ReverseProxy{
		Transport: s.runtimeTransport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			out := pr.Out
			out.URL.Scheme = target.Scheme
			out.URL.Host = target.Host
			out.URL.User = nil
			out.URL.Opaque = ""
			out.URL.Fragment = ""
			out.Host = target.Host
			out.Header = dynamicUpstreamHeaders(pr.Out.Header, cookies)
			out.Header.Set("X-Soha-User-ID", decision.User.ID)
			out.Header.Set("X-Soha-User", decision.User.ID)
			if encoded := encodeHeaderDisplayName(decision.User.DisplayName); encoded != "" {
				out.Header.Set("X-Soha-User-Display-Name", encoded)
			}
			if value := forwardedVisitorHeaderValue(decision.User.Email, visitorEmailHeaderCap); value != "" {
				out.Header.Set("X-Soha-User-Email", value)
			}
			if value := forwardedVisitorHeaderValue(decision.User.Department, visitorDeptHeaderCap); value != "" {
				out.Header.Set("X-Soha-User-Department", value)
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			filterDynamicResponse(resp, isHTTPS)
			sanitizeDynamicLocation(resp, target.Host, s.cfg.PublicScheme, host.Authority)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, _ error) {
			writeDynamicUnavailable(w, r)
		},
	}
}

func encodeHeaderDisplayName(raw string) string {
	clean := forwardedVisitorHeaderValue(raw, visitorDisplayNameCap)
	if clean == "" {
		return ""
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] >= 0x80 {
			return mime.BEncoding.Encode("utf-8", clean)
		}
	}
	return clean
}

// forwardedVisitorHeaderValue returns "" for values that must not be forwarded.
func forwardedVisitorHeaderValue(value string, limit int) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > limit || !utf8.ValidString(value) {
		return ""
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return value
}

func dynamicUpstreamHeaders(in http.Header, cookies []*http.Cookie) http.Header {
	out := SanitizeUpstreamHeaders(in)
	for _, name := range []string{"Authorizer", "X-Authorizer", "Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Prefix", "X-Real-IP"} {
		out.Del(name)
	}
	pairs := make([]string, 0, len(cookies))
	for _, cookie := range cookies {
		if cookie == nil || isReservedCookieName(cookie.Name) {
			continue
		}
		//nolint:gosec // G124 applies to response cookies. Only serialize request name and value.
		pair := http.Cookie{Name: cookie.Name, Value: cookie.Value, Quoted: cookie.Quoted}
		pairs = append(pairs, pair.String())
	}
	out.Del("Cookie")
	if len(pairs) > 0 {
		out.Set("Cookie", strings.Join(pairs, "; "))
	}
	return out
}

func filterDynamicResponse(resp *http.Response, isHTTPS bool) {
	stripUpstreamCORSHeaders(resp.Header)
	resp.Header.Set("Cache-Control", "private, no-store")
	resp.Header.Set("X-Content-Type-Options", "nosniff")
	resp.Header.Set("Referrer-Policy", "same-origin")
	resp.Header.Set("X-Frame-Options", "SAMEORIGIN")
	resp.Header.Set("Cross-Origin-Resource-Policy", "same-origin")
	resp.Header.Set("Content-Security-Policy", enforceFrameAncestorsSelf(resp.Header.Get("Content-Security-Policy")))
	if isHTTPS {
		resp.Header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	rawCookies := resp.Header.Values("Set-Cookie")
	if len(rawCookies) == 0 {
		return
	}
	resp.Header.Del("Set-Cookie")
	for _, raw := range rawCookies {
		cookie, err := http.ParseSetCookie(raw)
		if err != nil || cookie == nil || isReservedCookieName(cookie.Name) {
			continue
		}
		cookie.Domain = ""
		resp.Header.Add("Set-Cookie", cookie.String())
	}
}

func stripUpstreamCORSHeaders(header http.Header) {
	for key := range header {
		lower := strings.ToLower(key)
		if strings.HasPrefix(lower, "access-control-allow-") || strings.HasPrefix(lower, "access-control-expose-") {
			header.Del(key)
		}
	}
}

func enforceFrameAncestorsSelf(existing string) string {
	trimmed := strings.TrimSpace(existing)
	if trimmed == "" {
		return "frame-ancestors 'self'"
	}
	parts := strings.Split(trimmed, ";")
	out := make([]string, 0, len(parts)+1)
	replaced := false
	for _, part := range parts {
		directive := strings.TrimSpace(part)
		if directive == "" {
			continue
		}
		lower := strings.ToLower(directive)
		if lower == "frame-ancestors" || strings.HasPrefix(lower, "frame-ancestors ") || strings.HasPrefix(lower, "frame-ancestors\t") {
			if !replaced {
				out = append(out, "frame-ancestors 'self'")
				replaced = true
			}
			continue
		}
		out = append(out, directive)
	}
	if !replaced {
		out = append(out, "frame-ancestors 'self'")
	}
	return strings.Join(out, "; ")
}

func sanitizeDynamicLocation(resp *http.Response, targetHost, publicScheme, publicAuthority string) {
	rawLocation := strings.TrimSpace(resp.Header.Get("Location"))
	if rawLocation == "" {
		return
	}
	location, err := url.Parse(rawLocation)
	if err != nil {
		resp.Header.Del("Location")
		return
	}
	switch strings.ToLower(location.Scheme) {
	case "javascript", "data", "vbscript":
		resp.Header.Del("Location")
		return
	}
	if location.Host != "" {
		if location.User == nil && strings.EqualFold(location.Host, targetHost) {
			location.Scheme = publicScheme
			location.Host = publicAuthority
			resp.Header.Set("Location", location.String())
			return
		}
		lowerHost := strings.ToLower(location.Hostname())
		if strings.Contains(lowerHost, ".svc.") || strings.HasSuffix(lowerHost, ".svc") || strings.HasSuffix(lowerHost, ".cluster.local") || strings.EqualFold(location.Host, targetHost) {
			resp.Header.Del("Location")
		}
	}
}

func isReservedCookieName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "soha_app_session", "_soha_app_session", "__host-soha_app_session", "__secure-soha_app_session",
		"soha_app_oauth_state", "_soha_app_oauth_state", "__host-soha_app_oauth_state", "__secure-soha_app_oauth_state",
		"soha_refresh_token", "soha_protocol_access_token", "soha_proxy_session":
		return true
	}
	for _, prefix := range []string{"soha_", "_soha_", "__host-soha_", "__secure-soha_"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func dynamicFetchSiteAllowed(r *http.Request) bool {
	if r == nil {
		return false
	}
	values := r.Header.Values("Sec-Fetch-Site")
	if len(values) == 0 {
		return true
	}
	if len(values) > 1 {
		return false
	}
	site := strings.ToLower(strings.TrimSpace(values[0]))
	if site != "cross-site" {
		return true
	}
	mode := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode")))
	return mode == "navigate" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

func exactPublicOriginAllowed(r *http.Request, scheme string, host validatedHost) bool {
	if r == nil || !requiresExactPublicOrigin(r) {
		return true
	}
	originValues := r.Header.Values("Origin")
	if len(originValues) != 1 {
		return false
	}
	return originMatchesExpected(originValues[0], scheme, host)
}

func requiresExactPublicOrigin(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
		return true
	}
	return strings.TrimSpace(r.Header.Get("Upgrade")) != ""
}

func validateRuntimeNamespace(raw string) (string, error) {
	namespace := strings.TrimSpace(raw)
	if namespace == "" {
		return "", nil
	}
	if !isValidDNSLabel(namespace) {
		return "", fmt.Errorf("invalid runtime namespace %q", raw)
	}
	return namespace, nil
}

func validateRuntimeClusterDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	domain = strings.TrimSuffix(domain, ".")
	if domain == "" {
		return "", nil
	}
	if len(domain) > 253 || strings.ContainsAny(domain, ":/\\?#@ \t\r\n*") {
		return "", fmt.Errorf("invalid runtime cluster domain %q", raw)
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("invalid runtime cluster domain %q", raw)
	}
	for _, label := range labels {
		if !isValidDNSLabel(label) {
			return "", fmt.Errorf("invalid runtime cluster domain %q", raw)
		}
	}
	return domain, nil
}
