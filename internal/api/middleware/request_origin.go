package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const trustedRequestHTTPSContextKey = "soha.middleware.trusted_request_https"

type trustedProxySet struct {
	cidrs []*net.IPNet
}

// RequestOrigin preserves the existing authentication origin behavior. Endpoint
// onboarding credentials must use TrustedRequestOrigin or RequireTrustedHTTPSOrigin.
func RequestOrigin(c *gin.Context) (string, error) {
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https") {
		scheme = "https"
	}
	return requestOrigin(c, scheme)
}

// TrustedRequestTLS records whether the request is known to be HTTPS. Forwarded
// scheme headers are accepted only from a direct socket peer in trustedProxies;
// forwarded client addresses are never used to establish proxy identity.
func TrustedRequestTLS(trustedProxies []string) gin.HandlerFunc {
	trusted := parseTrustedProxySet(trustedProxies)
	return func(c *gin.Context) {
		secure := c.Request != nil && c.Request.TLS != nil
		if !secure && c.Request != nil && trusted.containsRemoteAddr(c.Request.RemoteAddr) && singleForwardedHTTPS(c.Request.Header) {
			secure = true
		}
		c.Set(trustedRequestHTTPSContextKey, secure)
		c.Next()
	}
}

// TrustedRequestOrigin returns the normalized request origin together with
// whether direct TLS or a validated trusted-proxy indication established it.
func TrustedRequestOrigin(c *gin.Context) (string, bool, error) {
	secure := trustedRequestHTTPS(c)
	scheme := "http"
	if secure {
		scheme = "https"
	}
	origin, err := requestOrigin(c, scheme)
	return origin, secure, err
}

// RequireTrustedHTTPSOrigin fails closed unless the request origin is supported
// by direct TLS or a validated indication from a configured trusted proxy peer.
func RequireTrustedHTTPSOrigin(c *gin.Context) (string, error) {
	origin, secure, err := TrustedRequestOrigin(c)
	if err != nil {
		return "", err
	}
	if !secure {
		return "", fmt.Errorf("%w: HTTPS is required", apperrors.ErrAccessDenied)
	}
	return origin, nil
}

func requestOrigin(c *gin.Context, scheme string) (string, error) {
	origin, err := url.Parse(scheme + "://" + strings.TrimSpace(c.Request.Host))
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return "", fmt.Errorf("%w: request origin is invalid", apperrors.ErrInvalidArgument)
	}
	return strings.ToLower(origin.Scheme) + "://" + strings.ToLower(origin.Host), nil
}

// IsTrustedHTTPS reports whether direct TLS or a validated trusted proxy header
// established HTTPS for this request.
func IsTrustedHTTPS(c *gin.Context) bool {
	return trustedRequestHTTPS(c)
}

func trustedRequestHTTPS(c *gin.Context) bool {
	if c == nil {
		return false
	}
	if c.Request != nil && c.Request.TLS != nil {
		return true
	}
	value, ok := c.Get(trustedRequestHTTPSContextKey)
	if !ok {
		return false
	}
	secure, _ := value.(bool)
	return secure
}

func singleForwardedHTTPS(header http.Header) bool {
	values := header.Values("X-Forwarded-Proto")
	return len(values) == 1 && strings.EqualFold(strings.TrimSpace(values[0]), "https")
}

func parseTrustedProxySet(entries []string) trustedProxySet {
	if len(entries) == 0 {
		return trustedProxySet{}
	}
	cidrs := make([]*net.IPNet, 0, len(entries))
	for _, entry := range entries {
		value := entry
		if !strings.Contains(value, "/") {
			ip := net.ParseIP(value)
			if ip == nil {
				return trustedProxySet{}
			}
			switch {
			case ip.To4() != nil:
				value += "/32"
			default:
				value += "/128"
			}
		}
		_, cidr, err := net.ParseCIDR(value)
		if err != nil {
			return trustedProxySet{}
		}
		cidrs = append(cidrs, cidr)
	}
	return trustedProxySet{cidrs: cidrs}
}

func (s trustedProxySet) containsRemoteAddr(remoteAddr string) bool {
	if len(s.cidrs) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		return false
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	for _, cidr := range s.cidrs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}
