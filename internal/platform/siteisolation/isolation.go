package siteisolation

import (
	"fmt"
	"net"
	"strings"

	domainapphosting "github.com/opensoha/soha/internal/domain/apphosting"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"golang.org/x/net/publicsuffix"
)

// ValidateAppsDomainIsolatedFromCore ensures hosted applications are served from
// an independent eTLD+1 isolated from Soha Core (preventing same-site cookie
// tossing, SameSite=Lax CSRF, and site-wide storage sharing), except on local
// loopback development domains.
func ValidateAppsDomainIsolatedFromCore(appsDomain, coreURL string) error {
	domain := domainapphosting.NormalizeAppsDomain(appsDomain)
	coreTrimmed := strings.TrimSpace(coreURL)
	if domain == "" || coreTrimmed == "" || domainapphosting.IsLoopbackTestDomain(domain) {
		return nil
	}
	coreHost := extractHostnameFromURLOrHost(coreTrimmed)
	if coreHost == "" || isLoopbackHostname(coreHost) {
		return nil
	}
	if strings.EqualFold(domain, coreHost) || strings.HasSuffix(domain, "."+coreHost) || strings.HasSuffix(coreHost, "."+domain) {
		return apperrors.NewBusiness(
			apperrors.ErrInvalidArgument,
			"apps_domain_same_site_as_core",
			fmt.Sprintf("appsDomain %q must use an independent domain isolated from Soha Core host %q", domain, coreHost),
			fmt.Sprintf("托管应用泛域名 %q 必须使用与 Soha 主站（%q）完全独立的根域（不同 eTLD+1），禁止共享父域", domain, coreHost),
		)
	}
	appETLD1, appErr := publicsuffix.EffectiveTLDPlusOne(domain)
	coreETLD1, coreErr := publicsuffix.EffectiveTLDPlusOne(coreHost)
	if appErr == nil && coreErr == nil && strings.EqualFold(appETLD1, coreETLD1) {
		return apperrors.NewBusiness(
			apperrors.ErrInvalidArgument,
			"apps_domain_same_site_as_core",
			fmt.Sprintf("appsDomain %q must not share eTLD+1 %q with Soha Core host %q", domain, coreETLD1, coreHost),
			fmt.Sprintf("托管应用泛域名 %q 不能与 Soha 主站（%q）共享主域 %q，请配置完全独立的托管域名", domain, coreHost, coreETLD1),
		)
	}
	return nil
}

func extractHostnameFromURLOrHost(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if idx := strings.Index(trimmed, "://"); idx >= 0 {
		trimmed = trimmed[idx+3:]
	}
	if idx := strings.IndexAny(trimmed, "/?#"); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		trimmed = host
	}
	return strings.ToLower(strings.Trim(strings.TrimSuffix(trimmed, "."), "[]"))
}

func isLoopbackHostname(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".test") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
