package auth

import "strings"

// IsOutpostIdentityHeader identifies the response headers supported by the v1
// Outpost protocol. Transport, cookie and internal authentication headers are
// deliberately excluded, including when returned by a configured claim mapping.
func IsOutpostIdentityHeader(name string) bool {
	if IsDangerousProxyHeader(name) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "x-auth-request-user", "x-auth-request-name", "x-auth-request-email", "x-auth-request-groups",
		"x-soha-user", "x-soha-name", "x-soha-user-id", "x-soha-email", "x-soha-roles",
		"x-soha-teams", "x-soha-groups", "x-soha-projects", "x-soha-tags",
		"remote-user", "remote-name", "remote-email", "remote-groups",
		"x-forwarded-user", "x-forwarded-email", "x-forwarded-groups":
		return true
	default:
		return false
	}
}

// IsDangerousProxyHeader returns true for hop-by-hop, transport, credential,
// proxy-routing, or internal Soha headers that must never be used as custom
// identity headerMappings targets.
func IsDangerousProxyHeader(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return true
	}
	switch lower {
	case "set-cookie", "cookie", "location", "authorization", "proxy-authorization",
		"host", "transfer-encoding", "content-length", "connection", "upgrade",
		"te", "trailer", "keep-alive", "proxy-authenticate", "www-authenticate",
		"x-forwarded-for", "x-forwarded-host", "x-forwarded-proto", "x-forwarded-uri",
		"x-forwarded-method", "x-real-ip", "x-original-url", "x-original-uri",
		"x-original-method", "x-soha-outpost-token", "x-soha-session-token",
		"x-soha-proxy-session", "x-soha-proxy-decision", "x-soha-proxy-skipped",
		"x-soha-login-url":
		return true
	default:
		return false
	}
}
