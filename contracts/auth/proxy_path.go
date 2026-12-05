package auth

import (
	"errors"
	"net"
	"net/url"
	"path"
	"strings"
)

var (
	ErrInvalidProxyPath     = errors.New("invalid proxy request path")
	ErrInvalidProxySkipPath = errors.New("invalid proxy skip_auth_paths entry")
	ErrInvalidProxyHost     = errors.New("invalid proxy host")
)

// CanonicalizeProxyPath validates and normalizes a raw request path or URL path
// before prefix/skip-path evaluation. Ambiguous path traversal encodings,
// backslashes, matrix parameters, control characters, and dot-segments are
// rejected fail-closed so reverse proxies and Core/Outpost cannot disagree.
func CanonicalizeProxyPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "/", nil
	}
	if strings.ContainsAny(trimmed, "\x00\r\n\\;") {
		return "", ErrInvalidProxyPath
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidProxyPath
		}
	}
	pathPart := trimmed
	if idx := strings.IndexAny(pathPart, "?#"); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	if pathPart == "" {
		return "/", nil
	}
	lower := strings.ToLower(pathPart)
	if strings.Contains(lower, "%2e") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") || strings.Contains(lower, "%00") || strings.Contains(lower, "%3b") {
		return "", ErrInvalidProxyPath
	}
	decoded, err := url.PathUnescape(pathPart)
	if err != nil {
		return "", ErrInvalidProxyPath
	}
	if strings.ContainsAny(decoded, "\x00\r\n\\;") {
		return "", ErrInvalidProxyPath
	}
	if !strings.HasPrefix(decoded, "/") {
		decoded = "/" + decoded
	}
	for _, seg := range strings.Split(decoded, "/") {
		if seg == "." || seg == ".." {
			return "", ErrInvalidProxyPath
		}
	}
	cleaned := path.Clean(decoded)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	return cleaned, nil
}

// ValidateProxySkipPath validates a configured skipAuthPaths entry. Empty or
// root ("/") entries are rejected so a provider cannot accidentally bypass
// authentication for an entire application.
func ValidateProxySkipPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
		return "", ErrInvalidProxySkipPath
	}
	canonical, err := CanonicalizeProxyPath(trimmed)
	if err != nil {
		return "", ErrInvalidProxySkipPath
	}
	canonical = strings.TrimRight(canonical, "/")
	if canonical == "" || canonical == "/" {
		return "", ErrInvalidProxySkipPath
	}
	return canonical, nil
}

// ValidateProxyPathPrefix validates a configured protected pathPrefix.
func ValidateProxyPathPrefix(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return "/", nil
	}
	if !strings.HasPrefix(trimmed, "/") {
		return "", ErrInvalidProxyPath
	}
	canonical, err := CanonicalizeProxyPath(trimmed)
	if err != nil {
		return "", ErrInvalidProxyPath
	}
	if canonical != "/" {
		canonical = strings.TrimRight(canonical, "/")
	}
	return canonical, nil
}

// ProxyPathHasPrefix evaluates a segment-boundary prefix match on already
// canonicalized paths (e.g. /api does not match /apiv2).
func ProxyPathHasPrefix(canonicalPath, canonicalPrefix string) bool {
	if canonicalPath == "" || canonicalPrefix == "" {
		return false
	}
	if canonicalPrefix == "/" {
		return true
	}
	prefix := strings.TrimRight(canonicalPrefix, "/")
	if prefix == "" {
		return true
	}
	return canonicalPath == prefix || strings.HasPrefix(canonicalPath, prefix+"/")
}

// SplitProxyHostPort splits host and optional port, properly supporting IPv6
// literals like "[::1]:8443" and "[2001:db8::1]".
func SplitProxyHostPort(raw string) (string, string) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", ""
	}
	if strings.Contains(trimmed, "://") {
		if parsed, err := url.Parse(trimmed); err == nil && parsed.Host != "" {
			trimmed = strings.ToLower(strings.TrimSpace(parsed.Host))
		}
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil {
		return strings.TrimSuffix(strings.Trim(host, "[]"), "."), port
	}
	trimmed = strings.Trim(trimmed, "[]")
	return strings.TrimSuffix(trimmed, "."), ""
}

// NormalizeProxyHost validates and normalizes a configured or request host
// (preserving explicit port if present, rejecting scheme/path/whitespace).
func NormalizeProxyHost(raw string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n/?#@\\") {
		return "", ErrInvalidProxyHost
	}
	if strings.HasPrefix(trimmed, "[") {
		if host, port, err := net.SplitHostPort(trimmed); err == nil {
			if net.ParseIP(host) == nil {
				return "", ErrInvalidProxyHost
			}
			return net.JoinHostPort(host, port), nil
		}
		if strings.HasSuffix(trimmed, "]") {
			inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")
			if net.ParseIP(inner) == nil {
				return "", ErrInvalidProxyHost
			}
			return "[" + inner + "]", nil
		}
		return "", ErrInvalidProxyHost
	}
	if ip := net.ParseIP(trimmed); ip != nil {
		if ip.To4() == nil {
			return "[" + ip.String() + "]", nil
		}
		return ip.String(), nil
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil {
		host = strings.TrimSuffix(host, ".")
		if host == "" || port == "" || strings.Contains(host, ":") {
			return "", ErrInvalidProxyHost
		}
		return host + ":" + port, nil
	}
	trimmed = strings.TrimSuffix(trimmed, ".")
	if trimmed == "" || strings.Contains(trimmed, ":") {
		return "", ErrInvalidProxyHost
	}
	return trimmed, nil
}
