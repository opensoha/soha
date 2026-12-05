package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	ProtocolAccessCookieName     = "soha_protocol_access_token"
	HostProtocolAccessCookieName = "__Host-soha_protocol_access_token"
	RefreshCookieName            = "soha_refresh_token"
	HostRefreshCookieName        = "__Host-soha_refresh_token"
)

var ErrDuplicateCookie = errors.New("multiple cookies with the same name")

// SingleCookieValue reads a named cookie and fails closed when the request
// carries multiple cookies with the same name (RFC 6265 path-precedence tossing).
func SingleCookieValue(r *http.Request, name string) (string, bool, error) {
	if r == nil || strings.TrimSpace(name) == "" {
		return "", false, nil
	}
	var value string
	found := false
	for _, cookie := range r.Cookies() {
		if cookie == nil || cookie.Name != name {
			continue
		}
		if found {
			return "", true, ErrDuplicateCookie
		}
		found = true
		value = strings.TrimSpace(cookie.Value)
	}
	return value, found, nil
}

func ProtocolAccessCookieNameForHTTPS(isHTTPS bool) string {
	if isHTTPS {
		return HostProtocolAccessCookieName
	}
	return ProtocolAccessCookieName
}

func RefreshCookieNameForHTTPS(isHTTPS bool) string {
	if isHTTPS {
		return HostRefreshCookieName
	}
	return RefreshCookieName
}

func RefreshCookiePathForHTTPS(isHTTPS bool) string {
	if isHTTPS {
		return "/"
	}
	return "/api/v1/auth"
}

func SingleProtocolAccessCookie(c *gin.Context) (string, bool, error) {
	if c == nil {
		return "", false, nil
	}
	return SingleCookieValue(c.Request, ProtocolAccessCookieNameForHTTPS(IsTrustedHTTPS(c)))
}

func SingleRefreshCookie(c *gin.Context) (string, bool, error) {
	if c == nil {
		return "", false, nil
	}
	return SingleCookieValue(c.Request, RefreshCookieNameForHTTPS(IsTrustedHTTPS(c)))
}

func SetRefreshCookie(c *gin.Context, refreshToken string, maxAge int) {
	refreshToken = strings.TrimSpace(refreshToken)
	if c == nil || refreshToken == "" || maxAge <= 0 {
		return
	}
	isHTTPS := IsTrustedHTTPS(c)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(RefreshCookieNameForHTTPS(isHTTPS), refreshToken, maxAge, RefreshCookiePathForHTTPS(isHTTPS), "", isHTTPS, true)
}

func SetProtocolAccessCookie(c *gin.Context, accessToken string, maxAge int) {
	accessToken = strings.TrimSpace(accessToken)
	if c == nil || accessToken == "" || maxAge <= 0 {
		return
	}
	isHTTPS := IsTrustedHTTPS(c)
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(ProtocolAccessCookieNameForHTTPS(isHTTPS), accessToken, maxAge, "/", "", isHTTPS, true)
}

func ClearRefreshCookie(c *gin.Context) {
	if c == nil {
		return
	}
	isHTTPS := IsTrustedHTTPS(c)
	c.SetSameSite(http.SameSiteLaxMode)
	if isHTTPS {
		c.SetCookie(HostRefreshCookieName, "", -1, "/", "", true, true)
	}
	c.SetCookie(RefreshCookieName, "", -1, "/api/v1/auth", "", isHTTPS, true)
}

func ClearProtocolAccessCookie(c *gin.Context) {
	if c == nil {
		return
	}
	isHTTPS := IsTrustedHTTPS(c)
	c.SetSameSite(http.SameSiteLaxMode)
	if isHTTPS {
		c.SetCookie(HostProtocolAccessCookieName, "", -1, "/", "", true, true)
	}
	c.SetCookie(ProtocolAccessCookieName, "", -1, "/", "", isHTTPS, true)
}

func ClearCoreAuthCookies(c *gin.Context) {
	ClearRefreshCookie(c)
	ClearProtocolAccessCookie(c)
}
