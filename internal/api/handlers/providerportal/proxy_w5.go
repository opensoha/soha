package providerportal

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	contractauth "github.com/opensoha/soha/contracts/auth"
	apiMiddleware "github.com/opensoha/soha/internal/api/middleware"
	appidentityprovider "github.com/opensoha/soha/internal/application/identityprovider"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type proxyTicketFlowService interface {
	IssueProxyTicket(context.Context, domainidentity.Principal, domainidentity.AccessContext, domainprovider.ProxyTicketIssueInput) (domainprovider.ProxyTicketIssueResult, error)
	ExchangeProxyTicket(context.Context, domainprovider.ProxyTicketExchangeInput) (domainprovider.ProxyTicketExchangeResult, error)
	IssueProxySessionForProvider(context.Context, domainidentity.Principal, domainidentity.AccessContext, string) (domainprovider.ProxySession, error)
	RevokeProxySession(context.Context, domainprovider.ProxyLogoutInput) (domainprovider.ProxyLogoutResult, error)
}

func (h *proxyHandler) ticketService() proxyTicketFlowService {
	svc, _ := h.service.(proxyTicketFlowService)
	return svc
}

// parseStrictProxyAuthInput parses ForwardAuth headers for /provider/proxy/auth.
// Unlike ProxyStart/ProxyCallback, it NEVER reads ?return_to= and rejects
// conflicting X-Original-URL vs X-Forwarded-Host/X-Forwarded-Uri headers with 400.
func parseStrictProxyAuthInput(c *gin.Context) (domainprovider.ProxyAuthInput, error) {
	mode := strings.ToLower(strings.TrimSpace(c.Query("mode")))
	origURL := strings.TrimSpace(firstNonEmpty(c.GetHeader("X-Original-URL"), c.GetHeader("X-Original-Uri")))
	fwdHost := strings.TrimSpace(c.GetHeader("X-Forwarded-Host"))
	fwdProto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
	fwdURI := strings.TrimSpace(c.GetHeader("X-Forwarded-Uri"))

	if mode == "nginx" || mode == "auth-request" {
		if origURL == "" {
			return domainprovider.ProxyAuthInput{}, fmt.Errorf("%w: X-Original-URL or X-Original-Uri is required in nginx mode", apperrors.ErrInvalidArgument)
		}
	}
	if err := validateNoConflictingProxyHeaders(origURL, fwdHost, fwdURI); err != nil {
		return domainprovider.ProxyAuthInput{}, err
	}

	providerID := firstNonEmpty(c.Query("provider_id"), c.Query("providerID"))
	accessCtx := apiMiddleware.AccessContextFromContext(c)
	return domainprovider.ProxyAuthInput{
		ProviderID:                 providerID,
		OriginalURL:                origURL,
		ForwardedHost:              fwdHost,
		ForwardedProto:             fwdProto,
		ForwardedURI:               fwdURI,
		RequestHost:                c.Request.Host,
		RequestPath:                c.Request.URL.RequestURI(),
		Method:                     c.Request.Method,
		OriginalMethod:             firstNonEmpty(c.GetHeader("X-Original-Method"), c.GetHeader("X-Forwarded-Method"), c.Request.Method),
		Accept:                     c.GetHeader("Accept"),
		SecFetchMode:               c.GetHeader("Sec-Fetch-Mode"),
		RequestedWith:              c.GetHeader("X-Requested-With"),
		Origin:                     c.GetHeader("Origin"),
		AccessControlRequestMethod: c.GetHeader("Access-Control-Request-Method"),
		ProxyModeHeader:            mode,
		Redirect:                   proxyRedirectRequested(c),
		SessionToken:               proxySessionTokenFromRequest(c),
		HostSessionToken:           proxyHostSessionTokenFromRequest(c, providerID),
		SourceIP:                   c.ClientIP(),
		MFAAuthenticated:           accessContextMFA(accessCtx),
	}, nil
}

func validateNoConflictingProxyHeaders(origURL, fwdHost, fwdURI string) error {
	if origURL == "" || (fwdHost == "" && fwdURI == "") {
		return nil
	}
	parsedOrig, err := url.Parse(origURL)
	if err != nil {
		return fmt.Errorf("%w: invalid X-Original-URL header", apperrors.ErrInvalidArgument)
	}
	if parsedOrig.IsAbs() && fwdHost != "" {
		origHost, _ := contractauth.SplitProxyHostPort(parsedOrig.Host)
		fHost, _ := contractauth.SplitProxyHostPort(fwdHost)
		if origHost != "" && fHost != "" && !strings.EqualFold(origHost, fHost) {
			return fmt.Errorf("%w: conflicting X-Original-URL host and X-Forwarded-Host", apperrors.ErrInvalidArgument)
		}
	}
	if fwdURI != "" {
		origPath := parsedOrig.Path
		if origPath == "" {
			origPath = "/"
		}
		fwdPath := fwdURI
		if idx := strings.IndexAny(fwdPath, "?#"); idx >= 0 {
			fwdPath = fwdPath[:idx]
		}
		if fwdPath == "" {
			fwdPath = "/"
		}
		if origPath != fwdPath {
			return fmt.Errorf("%w: conflicting X-Original-URL path and X-Forwarded-Uri", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func proxyHostSessionTokenFromRequest(c *gin.Context, providerID string) string {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" || c == nil || c.Request == nil {
		return ""
	}
	isHTTPS := requestIsHTTPS(c)
	if isHTTPS {
		if val, found, err := apiMiddleware.SingleCookieValue(c.Request, appidentityprovider.ProxyHostCookieName(providerID, true)); err == nil && found && val != "" {
			return val
		}
	}
	if val, found, err := apiMiddleware.SingleCookieValue(c.Request, appidentityprovider.ProxyHostCookieName(providerID, false)); err == nil && found && val != "" {
		return val
	}
	return ""
}

func setHostOnlyProxyCookie(c *gin.Context, name, value string, maxAge int) {
	value = strings.TrimSpace(value)
	if c == nil || strings.TrimSpace(name) == "" || value == "" || maxAge <= 0 {
		return
	}
	// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   requestIsHTTPS(c),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearHostOnlyProxyCookie(c *gin.Context, name string) {
	if c == nil || strings.TrimSpace(name) == "" {
		return
	}
	// #nosec G124 -- Secure follows TrustedRequestTLS so local HTTP dev works while HTTPS enforces Secure and __Host-.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		Secure:   requestIsHTTPS(c),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *proxyHandler) ProxyAppStart(c *gin.Context) {
	if h.service == nil {
		writeProxyError(c, http.StatusServiceUnavailable, "proxy provider service is not configured")
		return
	}
	setProxyNoStoreHeaders(c)
	providerID := firstNonEmpty(c.Query("provider_id"), c.Query("providerID"))
	host := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
	returnTo := firstNonEmpty(c.Query("return_to"), c.Query("rd"), "/")
	if !strings.HasPrefix(returnTo, "/") || strings.HasPrefix(returnTo, "//") {
		if parsed, err := url.Parse(returnTo); err == nil && parsed.IsAbs() {
			returnTo = firstNonEmpty(parsed.RequestURI(), "/")
		} else {
			returnTo = "/"
		}
	}
	if _, err := contractauth.CanonicalizeProxyPath(returnTo); err != nil {
		writeProxyError(c, http.StatusBadRequest, "invalid return_to path")
		return
	}
	// Verify provider & host match before minting state cookie.
	res, err := h.service.ProxyAuth(c.Request.Context(), domainidentity.Principal{}, domainprovider.ProxyAuthInput{
		ProviderID:     providerID,
		ForwardedHost:  host,
		ForwardedProto: firstNonEmpty(c.GetHeader("X-Forwarded-Proto"), schemeFromRequest(c)),
		ForwardedURI:   returnTo,
		RequestHost:    c.Request.Host,
		RequestPath:    returnTo,
		Method:         http.MethodGet,
		OriginalMethod: http.MethodGet,
		SourceIP:       c.ClientIP(),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	effectiveProviderID := firstNonEmpty(res.Provider.ID, providerID)
	rawStateBytes := make([]byte, 32)
	if _, err := rand.Read(rawStateBytes); err != nil {
		writeProxyError(c, http.StatusInternalServerError, "failed to generate proxy auth state")
		return
	}
	state := base64.RawURLEncoding.EncodeToString(rawStateBytes)
	stateCookieName := appidentityprovider.ProxyStateCookieName(effectiveProviderID, requestIsHTTPS(c))
	setHostOnlyProxyCookie(c, stateCookieName, state, 300)

	coreOrigin := issuerFromRequest(c, h.accessURL)
	startURL := strings.TrimRight(coreOrigin, "/") + "/api/v1/provider/proxy/start?provider_id=" + url.QueryEscape(effectiveProviderID) +
		"&host=" + url.QueryEscape(host) +
		"&state=" + url.QueryEscape(state) +
		"&return_to=" + url.QueryEscape(returnTo)
	c.Redirect(http.StatusFound, startURL)
}

func (h *proxyHandler) ProxyAppCallback(c *gin.Context) {
	ticketSvc := h.ticketService()
	if h.service == nil || ticketSvc == nil {
		writeProxyError(c, http.StatusServiceUnavailable, "proxy ticket exchange is not configured")
		return
	}
	setProxyNoStoreHeaders(c)
	providerID := firstNonEmpty(c.Query("provider_id"), c.Query("providerID"))
	ticket := strings.TrimSpace(c.Query("ticket"))
	state := strings.TrimSpace(c.Query("state"))
	host := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
	if providerID == "" || ticket == "" || state == "" {
		writeProxyError(c, http.StatusBadRequest, "missing proxy callback parameters")
		return
	}
	isHTTPS := requestIsHTTPS(c)
	stateCookieName := appidentityprovider.ProxyStateCookieName(providerID, isHTTPS)
	cookieState, found, cookieErr := apiMiddleware.SingleCookieValue(c.Request, stateCookieName)
	if cookieErr != nil || !found || len(cookieState) != len(state) || subtle.ConstantTimeCompare([]byte(cookieState), []byte(state)) != 1 {
		writeProxyError(c, http.StatusUnauthorized, "proxy state verification failed")
		return
	}
	exchanged, err := ticketSvc.ExchangeProxyTicket(c.Request.Context(), domainprovider.ProxyTicketExchangeInput{
		ProviderID: providerID,
		Host:       host,
		Ticket:     ticket,
		State:      state,
		SourceIP:   c.ClientIP(),
		IsHTTPS:    isHTTPS,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	clearHostOnlyProxyCookie(c, stateCookieName)
	maxAge := int(time.Until(exchanged.ExpiresAt) / time.Second)
	if maxAge < 1 {
		maxAge = 1
	}
	setHostOnlyProxyCookie(c, exchanged.CookieName, exchanged.CookieValue, maxAge)
	c.Redirect(http.StatusFound, firstNonEmpty(exchanged.ReturnPath, "/"))
}

func (h *proxyHandler) ProxyAppLogout(c *gin.Context) {
	h.handleProxyLogout(c, true)
}

func (h *proxyHandler) handleProxyLogout(c *gin.Context, appOrigin bool) {
	setProxyNoStoreHeaders(c)
	providerID := firstNonEmpty(c.Query("provider_id"), c.Query("providerID"))
	host := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
	returnTo := firstNonEmpty(c.Query("rd"), c.Query("return_to"), c.Query("returnTo"))
	revokeSession := c.Request.Method == http.MethodPost && (c.Query("revoke_session") == "1" || c.Query("revoke_session") == "true")
	if revokeSession && !proxyLogoutCSRFOK(c) {
		writeProxyError(c, http.StatusForbidden, "cross-site logout session revocation rejected")
		return
	}

	isHTTPS := requestIsHTTPS(c)
	cookieDomain := ""
	hostCookieName := ""
	redirectURL := ""
	if providerID != "" {
		hostCookieName = appidentityprovider.ProxyHostCookieName(providerID, isHTTPS)
	}

	if ticketSvc := h.ticketService(); ticketSvc != nil {
		res, err := ticketSvc.RevokeProxySession(c.Request.Context(), domainprovider.ProxyLogoutInput{
			ProviderID:            providerID,
			RequestHost:           host,
			SessionToken:          proxySessionTokenFromRequest(c),
			HostSessionToken:      proxyHostSessionTokenFromRequest(c, providerID),
			ReturnTo:              returnTo,
			RevokePlatformSession: revokeSession,
			IsHTTPS:               isHTTPS,
		})
		if err == nil {
			cookieDomain = res.CookieDomain
			if res.HostCookieName != "" {
				hostCookieName = res.HostCookieName
			}
			redirectURL = res.RedirectURL
		}
	} else if h.service != nil {
		if domain, err := h.service.ProxyCookieDomain(c.Request.Context(), proxyAuthInputForReturnTo(c, firstNonEmpty(returnTo, "/"))); err == nil {
			cookieDomain = domain
		}
	}

	clearProxySessionCookie(c, cookieDomain)
	if cookieDomain != "" {
		clearProxySessionCookie(c, "")
	}
	if hostCookieName != "" {
		clearHostOnlyProxyCookie(c, hostCookieName)
	}
	if appOrigin && providerID != "" {
		clearHostOnlyProxyCookie(c, appidentityprovider.ProxyStateCookieName(providerID, isHTTPS))
	}
	if redirectURL != "" {
		c.Redirect(http.StatusFound, redirectURL)
		return
	}
	c.String(http.StatusOK, "OK")
}

func proxyLogoutCSRFOK(c *gin.Context) bool {
	secFetch := strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")))
	if secFetch != "" && secFetch != "same-origin" && secFetch != "same-site" && secFetch != "none" {
		return false
	}
	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" {
			return false
		}
		expectedHost := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
		if !strings.EqualFold(parsed.Host, expectedHost) {
			return false
		}
	}
	return true
}

func setProxyNoStoreHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
	c.Header("Referrer-Policy", "no-referrer")
}

func schemeFromRequest(c *gin.Context) string {
	if requestIsHTTPS(c) {
		return "https"
	}
	return "http"
}

func buildAppCallbackTarget(targetHost, targetScheme, providerID, ticket, state string) string {
	scheme := targetScheme
	if scheme != "http" && scheme != "https" {
		scheme = "https"
	}
	return scheme + "://" + targetHost + "/_soha/auth/callback?provider_id=" + url.QueryEscape(providerID) +
		"&ticket=" + url.QueryEscape(ticket) +
		"&state=" + url.QueryEscape(state)
}

func extractHostSchemeAndPath(rawTarget, explicitHost string) (string, string, string) {
	scheme := "https"
	host := strings.TrimSpace(explicitHost)
	returnPath := "/"
	if parsed, err := url.Parse(strings.TrimSpace(rawTarget)); err == nil {
		if parsed.IsAbs() {
			if parsed.Scheme == "http" || parsed.Scheme == "https" {
				scheme = parsed.Scheme
			}
			if host == "" {
				host = parsed.Host
			}
			returnPath = firstNonEmpty(parsed.RequestURI(), "/")
		} else if strings.HasPrefix(parsed.Path, "/") {
			returnPath = firstNonEmpty(parsed.RequestURI(), "/")
		}
	}
	return host, scheme, returnPath
}
