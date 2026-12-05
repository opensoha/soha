package identityprovider

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	contractauth "github.com/opensoha/soha/contracts/auth"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"golang.org/x/net/publicsuffix"
)

const (
	proxyTicketTTL             = 30 * time.Second
	proxyAEADPrefix            = "v1."
	proxyAEADAADPrefix         = "soha-proxy-session:v1:"
	maxProxyAEADCookieValueLen = 4096
)

type proxyTicketRepository interface {
	CreateProxyTicket(ctx context.Context, ticket domainprovider.ProxyTicket) error
	ConsumeProxyTicket(ctx context.Context, ticketHash string, now time.Time) (domainprovider.ProxyTicket, error)
	RevokeProxySessionJTI(ctx context.Context, jti, providerID string, expiresAt, now time.Time) error
	IsProxySessionJTIRevoked(ctx context.Context, jti string, now time.Time) (bool, error)
}

type proxyMemoryStore struct {
	mu          sync.Mutex
	tickets     map[string]domainprovider.ProxyTicket
	revokedJTIs map[string]time.Time
}

func newProxyMemoryStore() *proxyMemoryStore {
	return &proxyMemoryStore{
		tickets:     make(map[string]domainprovider.ProxyTicket),
		revokedJTIs: make(map[string]time.Time),
	}
}

func (m *proxyMemoryStore) CreateProxyTicket(_ context.Context, ticket domainprovider.ProxyTicket) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tickets[ticket.TicketHash] = ticket
	return nil
}

func (m *proxyMemoryStore) ConsumeProxyTicket(_ context.Context, ticketHash string, now time.Time) (domainprovider.ProxyTicket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ticket, ok := m.tickets[ticketHash]
	if !ok || ticket.ConsumedAt != nil || !ticket.ExpiresAt.After(now) {
		return domainprovider.ProxyTicket{}, apperrors.ErrUnauthorized
	}
	ts := now.UTC()
	ticket.ConsumedAt = &ts
	m.tickets[ticketHash] = ticket
	return ticket, nil
}

func (m *proxyMemoryStore) RevokeProxySessionJTI(_ context.Context, jti, _ string, expiresAt, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.revokedJTIs[jti] = expiresAt.UTC()
	return nil
}

func (m *proxyMemoryStore) IsProxySessionJTIRevoked(_ context.Context, jti string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	exp, ok := m.revokedJTIs[jti]
	return ok && exp.After(now), nil
}

func (s *Service) proxyTickets() proxyTicketRepository {
	if repo, ok := s.repo.(proxyTicketRepository); ok {
		return repo
	}
	if s.proxyMem == nil {
		s.proxyMem = newProxyMemoryStore()
	}
	return s.proxyMem
}

type proxyAEADClaims struct {
	JTI       string    `json:"jti"`
	SessionID string    `json:"sid"`
	UserID    string    `json:"uid"`
	Provider  string    `json:"pid"`
	Host      string    `json:"host"`
	MFA       bool      `json:"mfa,omitempty"`
	ExpiresAt time.Time `json:"exp"`
}

func ProxyHostCookieName(providerID string, isHTTPS bool) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(providerID)))
	suffix := hex.EncodeToString(sum[:4])
	if isHTTPS {
		return "__Host-soha_proxy_" + suffix
	}
	return "soha_proxy_" + suffix
}

func ProxyStateCookieName(providerID string, isHTTPS bool) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(providerID)))
	suffix := hex.EncodeToString(sum[:4])
	if isHTTPS {
		return "__Host-soha_proxy_state_" + suffix
	}
	return "soha_proxy_state_" + suffix
}

func effectiveProxyMode(config map[string]any) string {
	switch strings.ToLower(strings.TrimSpace(configString(config, "mode"))) {
	case domainprovider.ProxyModeForwardAuthDomain:
		return domainprovider.ProxyModeForwardAuthDomain
	case domainprovider.ProxyModeReverseProxy:
		return domainprovider.ProxyModeReverseProxy
	case domainprovider.ProxyModeForwardAuthSingleApp:
		return domainprovider.ProxyModeForwardAuthSingleApp
	case "", domainprovider.ProxyModeForwardAuth:
		if normalizeCookieDomain(configString(config, "cookieDomain", "cookie_domain")) != "" {
			return domainprovider.ProxyModeForwardAuthDomain
		}
		return domainprovider.ProxyModeForwardAuthSingleApp
	default:
		return strings.ToLower(strings.TrimSpace(configString(config, "mode")))
	}
}

func (s *Service) validateProxyProviderConfigForWrite(config map[string]any, isUpdate bool, existingMode string) error {
	rawMode := strings.ToLower(strings.TrimSpace(configString(config, "mode")))
	if rawMode == domainprovider.ProxyModeReverseProxy {
		if !isUpdate || existingMode != domainprovider.ProxyModeReverseProxy {
			return fmt.Errorf("%w: reverse_proxy mode has been removed; use forward_auth_single_app or forward_auth_domain", apperrors.ErrInvalidArgument)
		}
	}
	switch rawMode {
	case "", domainprovider.ProxyModeForwardAuth, domainprovider.ProxyModeForwardAuthSingleApp, domainprovider.ProxyModeForwardAuthDomain, domainprovider.ProxyModeReverseProxy:
	default:
		return fmt.Errorf("%w: unsupported proxy mode", apperrors.ErrInvalidArgument)
	}
	delete(config, "allowPrivateUpstream")
	delete(config, "allow_private_upstream")

	externalHosts, err := validateProxyExternalHosts(config)
	if err != nil {
		return err
	}
	if rawPrefix := strings.TrimSpace(configString(config, "pathPrefix", "path_prefix", "protectedPathPrefix", "protected_path_prefix")); rawPrefix != "" {
		if _, err := contractauth.ValidateProxyPathPrefix(rawPrefix); err != nil {
			return fmt.Errorf("%w: pathPrefix must be a clean path starting with /", apperrors.ErrInvalidArgument)
		}
	}
	for _, skip := range configStringSlice(config, "skipAuthPaths", "skip_auth_paths") {
		if _, err := contractauth.ValidateProxySkipPath(skip); err != nil {
			return fmt.Errorf("%w: skipAuthPaths entries must start with /, cannot be /, and cannot contain traversal segments", apperrors.ErrInvalidArgument)
		}
	}
	for _, header := range configStringMap(config, "headerMappings", "header_mappings") {
		trimmed := strings.TrimSpace(header)
		if trimmed == "" {
			continue
		}
		if !isSafeHeaderName(trimmed) || contractauth.IsDangerousProxyHeader(trimmed) {
			return fmt.Errorf("%w: headerMappings target %q is not allowed", apperrors.ErrInvalidArgument, trimmed)
		}
	}
	cookieDomain := strings.TrimSpace(configString(config, "cookieDomain", "cookie_domain"))
	if rawMode == domainprovider.ProxyModeForwardAuthDomain && cookieDomain == "" {
		return fmt.Errorf("%w: forward_auth_domain requires cookieDomain", apperrors.ErrInvalidArgument)
	}
	if cookieDomain != "" {
		publicURL := ""
		if s.publicAccessURL != nil {
			publicURL = strings.TrimSpace(s.publicAccessURL())
		}
		if err := validatePSLCookieDomain(cookieDomain, publicURL, externalHosts); err != nil {
			return err
		}
	}
	return nil
}

func validateProxyExternalHosts(config map[string]any) ([]string, error) {
	rawHosts := configStringSlice(config, "externalHosts", "external_hosts", "hosts")
	if single := strings.TrimSpace(configString(config, "externalHost", "external_host", "host")); single != "" {
		rawHosts = append(rawHosts, single)
	}
	normalized := make([]string, 0, len(rawHosts))
	for _, raw := range rawHosts {
		host, err := contractauth.NormalizeProxyHost(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid external host %q", apperrors.ErrInvalidArgument, raw)
		}
		normalized = append(normalized, host)
	}
	if len(normalized) > 0 && config != nil {
		if _, hasCamel := config["externalHosts"]; hasCamel {
			config["externalHosts"] = compactStrings(normalized)
		} else if _, hasSnake := config["external_hosts"]; hasSnake {
			config["external_hosts"] = compactStrings(normalized)
		}
	}
	return compactStrings(normalized), nil
}

func validatePSLCookieDomain(rawDomain, publicAccessURL string, externalHosts []string) error {
	domain := normalizeCookieDomain(rawDomain)
	if domain == "" {
		return fmt.Errorf("%w: cookieDomain is invalid", apperrors.ErrInvalidArgument)
	}
	if net.ParseIP(domain) != nil {
		return fmt.Errorf("%w: cookieDomain cannot be an IP address; use forward_auth_single_app", apperrors.ErrInvalidArgument)
	}
	if _, err := publicsuffix.EffectiveTLDPlusOne(domain); err != nil {
		return fmt.Errorf("%w: cookieDomain %q cannot be a public suffix", apperrors.ErrInvalidArgument, domain)
	}
	if publicAccessURL != "" {
		if coreHost, _ := contractauth.SplitProxyHostPort(publicAccessURL); coreHost != "" && !isLoopbackHost(coreHost) {
			if !hostMatchesCookieDomain(coreHost, domain) {
				return fmt.Errorf("%w: cookieDomain %q must cover Soha AccessURL host %q", apperrors.ErrInvalidArgument, domain, coreHost)
			}
		}
	}
	for _, host := range externalHosts {
		hostOnly, _ := contractauth.SplitProxyHostPort(host)
		if hostOnly == "" {
			continue
		}
		if net.ParseIP(hostOnly) != nil || !hostMatchesCookieDomain(hostOnly, domain) {
			return fmt.Errorf("%w: cookieDomain %q does not cover external host %q; use forward_auth_single_app for cross-domain apps", apperrors.ErrInvalidArgument, domain, host)
		}
	}
	return nil
}

func hostMatchesCookieDomain(host, cookieDomain string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	cookieDomain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(cookieDomain), "."))
	return host == cookieDomain || strings.HasSuffix(host, "."+cookieDomain)
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func sealProxyAEADCookie(key []byte, providerID, host string, claims proxyAEADClaims) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("init proxy cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("init proxy gcm: %w", err)
	}
	claims.Provider = strings.TrimSpace(providerID)
	claims.Host = normalizeProxyHost(host)
	claims.ExpiresAt = claims.ExpiresAt.UTC()
	plaintext, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("encode proxy claims: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate proxy nonce: %w", err)
	}
	aad := []byte(proxyAEADAADPrefix + claims.Provider + ":" + claims.Host)
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)
	return proxyAEADPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func openProxyAEADCookie(keys [][]byte, providerID, host, raw string, now time.Time) (proxyAEADClaims, error) {
	if !strings.HasPrefix(raw, proxyAEADPrefix) || len(raw) > maxProxyAEADCookieValueLen {
		return proxyAEADClaims{}, apperrors.ErrUnauthorized
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, proxyAEADPrefix))
	if err != nil {
		return proxyAEADClaims{}, apperrors.ErrUnauthorized
	}
	normHost := normalizeProxyHost(host)
	aad := []byte(proxyAEADAADPrefix + strings.TrimSpace(providerID) + ":" + normHost)
	for _, key := range keys {
		block, err := aes.NewCipher(key)
		if err != nil {
			continue
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			continue
		}
		ns := gcm.NonceSize()
		if len(decoded) <= ns+gcm.Overhead() {
			continue
		}
		plaintext, err := gcm.Open(nil, decoded[:ns], decoded[ns:], aad)
		if err != nil {
			continue
		}
		var claims proxyAEADClaims
		if err := json.Unmarshal(plaintext, &claims); err != nil {
			continue
		}
		if claims.Provider != strings.TrimSpace(providerID) || !proxyHostsEqual(claims.Host, normHost) ||
			strings.TrimSpace(claims.UserID) == "" || strings.TrimSpace(claims.SessionID) == "" || !claims.ExpiresAt.After(now) {
			return proxyAEADClaims{}, apperrors.ErrUnauthorized
		}
		return claims, nil
	}
	return proxyAEADClaims{}, apperrors.ErrUnauthorized
}

func (s *Service) IssueProxyTicket(ctx context.Context, principal domainidentity.Principal, accessCtx domainidentity.AccessContext, input domainprovider.ProxyTicketIssueInput) (domainprovider.ProxyTicketIssueResult, error) {
	if strings.TrimSpace(principal.UserID) == "" || strings.TrimSpace(accessCtx.SessionID) == "" {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("%w: platform session is required", apperrors.ErrUnauthorized)
	}
	state := strings.TrimSpace(input.State)
	if len(state) < 16 {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("%w: proxy auth state is required", apperrors.ErrInvalidArgument)
	}
	normHost, err := contractauth.NormalizeProxyHost(input.Host)
	if err != nil {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("%w: invalid proxy host", apperrors.ErrInvalidArgument)
	}
	returnPath, err := sanitizeProxyReturnPath(input.ReturnPath)
	if err != nil {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("%w: invalid return path", apperrors.ErrInvalidArgument)
	}
	authInput := domainprovider.ProxyAuthInput{
		ProviderID:       strings.TrimSpace(input.ProviderID),
		RequestHost:      normHost,
		RequestPath:      returnPath,
		SourceIP:         input.SourceIP,
		MFAAuthenticated: metadataMFA(accessCtx.Metadata),
	}
	provider, application, err := s.resolveProxyProvider(ctx, authInput)
	if err != nil {
		return domainprovider.ProxyTicketIssueResult{}, err
	}
	session, err := s.validateActiveBrowserSession(ctx, accessCtx.SessionID, principal.UserID)
	if err != nil {
		return domainprovider.ProxyTicketIssueResult{}, err
	}
	authInput.MFAAuthenticated = authInput.MFAAuthenticated || metadataMFA(session.Metadata)
	livePrincipal, err := s.loadPrincipal(ctx, principal.UserID)
	if err != nil {
		return domainprovider.ProxyTicketIssueResult{}, err
	}
	if err := validateProxyProviderAccess(ctx, livePrincipal, provider, application, authInput); err != nil {
		return domainprovider.ProxyTicketIssueResult{}, err
	}
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("generate proxy ticket: %w", err)
	}
	rawTicket := base64.RawURLEncoding.EncodeToString(rawBytes)
	now := time.Now().UTC()
	expiresAt := now.Add(proxyTicketTTL)
	ticketSum := sha256.Sum256([]byte(rawTicket))
	stateSum := sha256.Sum256([]byte(state))
	if err := s.proxyTickets().CreateProxyTicket(ctx, domainprovider.ProxyTicket{
		TicketHash:      hex.EncodeToString(ticketSum[:]),
		ProviderID:      provider.ID,
		ApplicationID:   application.ID,
		Host:            normHost,
		ReturnPath:      returnPath,
		StateHash:       hex.EncodeToString(stateSum[:]),
		UserID:          livePrincipal.UserID,
		SourceSessionID: session.ID,
		ExpiresAt:       expiresAt,
		CreatedAt:       now,
	}); err != nil {
		return domainprovider.ProxyTicketIssueResult{}, fmt.Errorf("store proxy ticket: %w", err)
	}
	return domainprovider.ProxyTicketIssueResult{
		Ticket:     rawTicket,
		Host:       normHost,
		ReturnPath: returnPath,
		ExpiresAt:  expiresAt,
		ProviderID: provider.ID,
	}, nil
}

func (s *Service) ExchangeProxyTicket(ctx context.Context, input domainprovider.ProxyTicketExchangeInput) (domainprovider.ProxyTicketExchangeResult, error) {
	rawTicket := strings.TrimSpace(input.Ticket)
	rawState := strings.TrimSpace(input.State)
	if rawTicket == "" || rawState == "" {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: proxy ticket and state are required", apperrors.ErrUnauthorized)
	}
	normHost, err := contractauth.NormalizeProxyHost(input.Host)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: invalid proxy host", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	ticketSum := sha256.Sum256([]byte(rawTicket))
	ticket, err := s.proxyTickets().ConsumeProxyTicket(ctx, hex.EncodeToString(ticketSum[:]), now)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: proxy ticket is invalid or expired", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(input.ProviderID) != "" && strings.TrimSpace(input.ProviderID) != ticket.ProviderID {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: proxy ticket provider mismatch", apperrors.ErrUnauthorized)
	}
	if !proxyHostsEqual(ticket.Host, normHost) {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: proxy ticket host mismatch", apperrors.ErrUnauthorized)
	}
	stateSum := sha256.Sum256([]byte(rawState))
	expectedStateHash := hex.EncodeToString(stateSum[:])
	if subtle.ConstantTimeCompare([]byte(expectedStateHash), []byte(ticket.StateHash)) != 1 {
		return domainprovider.ProxyTicketExchangeResult{}, fmt.Errorf("%w: proxy state mismatch", apperrors.ErrUnauthorized)
	}
	provider, err := s.repo.GetProvider(ctx, ticket.ProviderID)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	application, err := s.repo.GetProviderApplication(ctx, provider.ID)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	session, err := s.validateActiveBrowserSession(ctx, ticket.SourceSessionID, ticket.UserID)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	principal, err := s.loadPrincipal(ctx, ticket.UserID)
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	if err := validateProxyProviderAccess(ctx, principal, provider, application, domainprovider.ProxyAuthInput{
		ProviderID:       provider.ID,
		RequestHost:      normHost,
		RequestPath:      ticket.ReturnPath,
		SourceIP:         input.SourceIP,
		MFAAuthenticated: metadataMFA(session.Metadata),
	}); err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	expiresAt := now.Add(proxySessionTTL)
	if session.ExpiresAt.Before(expiresAt) {
		expiresAt = session.ExpiresAt.UTC()
	}
	cookieValue, err := sealProxyAEADCookie(s.proxySessionSigningKey(), provider.ID, normHost, proxyAEADClaims{
		JTI:       uuid.NewString(),
		SessionID: session.ID,
		UserID:    principal.UserID,
		Provider:  provider.ID,
		Host:      normHost,
		MFA:       metadataMFA(session.Metadata),
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return domainprovider.ProxyTicketExchangeResult{}, err
	}
	s.recordAudit(ctx, principal, "proxy.session.issued", "success", provider, domainprovider.OIDCClient{}, map[string]any{
		"applicationId": application.ID,
		"host":          normHost,
		"mode":          effectiveProxyMode(provider.Config),
	})
	return domainprovider.ProxyTicketExchangeResult{
		CookieName:  ProxyHostCookieName(provider.ID, input.IsHTTPS),
		CookieValue: cookieValue,
		ExpiresAt:   expiresAt,
		ReturnPath:  firstNonEmpty(ticket.ReturnPath, "/"),
		ProviderID:  provider.ID,
	}, nil
}

func (s *Service) IssueProxySessionForProvider(ctx context.Context, principal domainidentity.Principal, accessCtx domainidentity.AccessContext, providerID string) (domainprovider.ProxySession, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return domainprovider.ProxySession{}, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	sessionID := strings.TrimSpace(accessCtx.SessionID)
	if sessionID == "" {
		return domainprovider.ProxySession{}, fmt.Errorf("%w: platform session is required", apperrors.ErrUnauthorized)
	}
	session, err := s.validateActiveBrowserSession(ctx, sessionID, principal.UserID)
	if err != nil {
		return domainprovider.ProxySession{}, err
	}
	now := time.Now().UTC()
	expiresAt := now.Add(proxySessionTTL)
	if session.ExpiresAt.Before(expiresAt) {
		expiresAt = session.ExpiresAt.UTC()
	}
	aud := jwt.ClaimStrings{proxySessionAudience}
	if pid := strings.TrimSpace(providerID); pid != "" {
		aud = append(aud, "provider:"+pid)
	}
	claims := proxySessionClaims{
		TokenType: proxySessionTokenType,
		SessionID: sessionID,
		MFA:       metadataMFA(session.Metadata),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    proxySessionIssuer,
			Subject:   principal.UserID,
			Audience:  aud,
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	value, err := token.SignedString(s.proxySessionSigningKey())
	if err != nil {
		return domainprovider.ProxySession{}, fmt.Errorf("sign proxy session: %w", err)
	}
	return domainprovider.ProxySession{Token: value, ExpiresAt: expiresAt}, nil
}

func (s *Service) RevokeProxySession(ctx context.Context, input domainprovider.ProxyLogoutInput) (domainprovider.ProxyLogoutResult, error) {
	now := time.Now().UTC()
	result := domainprovider.ProxyLogoutResult{}
	var provider domainprovider.Provider
	var application domainportal.Application
	if resolved, app, err := s.resolveProxyProvider(ctx, domainprovider.ProxyAuthInput{
		ProviderID:  input.ProviderID,
		RequestHost: input.RequestHost,
		RequestPath: "/",
	}); err == nil {
		provider, application = resolved, app
		result.CookieDomain = proxyCookieDomain(provider, input.RequestHost)
		result.HostCookieName = ProxyHostCookieName(provider.ID, input.IsHTTPS)
		result.RedirectURL = s.validateProxyLogoutRedirect(input.ReturnTo, provider, application)
	} else {
		result.RedirectURL = s.validateProxyLogoutRedirect(input.ReturnTo, domainprovider.Provider{}, domainportal.Application{})
	}

	keys := s.proxySessionVerificationKeys(now)
	var sourceSessionID, userID string
	if raw := strings.TrimSpace(input.HostSessionToken); raw != "" && provider.ID != "" {
		if claims, err := openProxyAEADCookie(keys, provider.ID, input.RequestHost, raw, now); err == nil {
			_ = s.proxyTickets().RevokeProxySessionJTI(ctx, claims.JTI, provider.ID, claims.ExpiresAt, now)
			sourceSessionID, userID, result.Revoked = claims.SessionID, claims.UserID, true
		}
	}
	if raw := strings.TrimSpace(input.SessionToken); raw != "" {
		if claims, err := s.parseRawProxyJWTClaims(raw, now); err == nil {
			exp := now.Add(proxySessionTTL)
			if claims.ExpiresAt != nil {
				exp = claims.ExpiresAt.Time.UTC()
			}
			_ = s.proxyTickets().RevokeProxySessionJTI(ctx, claims.ID, provider.ID, exp, now)
			if sourceSessionID == "" {
				sourceSessionID, userID = claims.SessionID, claims.Subject
			}
			result.Revoked = true
		}
	}
	if input.RevokePlatformSession && sourceSessionID != "" && s.users != nil {
		_ = s.users.RevokeSessionByID(ctx, sourceSessionID)
	}
	if result.Revoked {
		s.recordAudit(ctx, domainidentity.Principal{UserID: userID}, "proxy.logout", "success", provider, domainprovider.OIDCClient{}, map[string]any{
			"host":                  input.RequestHost,
			"revokePlatformSession": input.RevokePlatformSession,
		})
	}
	return result, nil
}

func (s *Service) validateProxyLogoutRedirect(raw string, provider domainprovider.Provider, application domainportal.Application) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "\\\r\n\x00") || strings.HasPrefix(raw, "//") {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || parsed.Fragment != "" {
		return ""
	}
	if !parsed.IsAbs() {
		if strings.HasPrefix(parsed.Path, "/") {
			return raw
		}
		return ""
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.Host == "" {
		return ""
	}
	if provider.ID != "" && proxyHostMatches(provider, application, parsed.Host) {
		return raw
	}
	if s.publicAccessURL != nil {
		if base, err := url.Parse(strings.TrimSpace(s.publicAccessURL())); err == nil && base.Host != "" &&
			strings.EqualFold(base.Scheme, parsed.Scheme) && strings.EqualFold(base.Host, parsed.Host) {
			return raw
		}
	}
	return ""
}

func (s *Service) parseRawProxyJWTClaims(tokenString string, now time.Time) (*proxySessionClaims, error) {
	for _, signingKey := range s.proxySessionVerificationKeys(now) {
		candidate := &proxySessionClaims{}
		token, err := jwt.ParseWithClaims(tokenString, candidate, func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
			}
			return signingKey, nil
		}, jwt.WithIssuer(proxySessionIssuer), jwt.WithAudience(proxySessionAudience))
		if err == nil && token.Valid {
			return candidate, nil
		}
	}
	return nil, apperrors.ErrUnauthorized
}

func (s *Service) validateProxyAEADToken(ctx context.Context, keys [][]byte, providerID, requestHost, raw string, now time.Time) (domainidentity.Principal, bool, error) {
	claims, err := openProxyAEADCookie(keys, providerID, requestHost, raw, now)
	if err != nil {
		return domainidentity.Principal{}, false, err
	}
	if revoked, revErr := s.proxyTickets().IsProxySessionJTIRevoked(ctx, claims.JTI, now); revErr != nil || revoked {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: proxy session revoked", apperrors.ErrUnauthorized)
	}
	session, err := s.validateActiveBrowserSession(ctx, claims.SessionID, claims.UserID)
	if err != nil {
		return domainidentity.Principal{}, false, err
	}
	principal, err := s.loadPrincipal(ctx, claims.UserID)
	return principal, metadataMFA(session.Metadata), err
}

func (s *Service) parseProxyTokenForProvider(ctx context.Context, input domainprovider.ProxyAuthInput, provider domainprovider.Provider, requestHost string) (domainidentity.Principal, bool, error) {
	now := time.Now().UTC()
	keys := s.proxySessionVerificationKeys(now)
	if raw := strings.TrimSpace(input.HostSessionToken); raw != "" {
		if principal, mfa, err := s.validateProxyAEADToken(ctx, keys, provider.ID, requestHost, raw, now); err == nil {
			return principal, mfa, nil
		}
	}
	raw := strings.TrimSpace(input.SessionToken)
	if raw == "" {
		return domainidentity.Principal{}, false, apperrors.ErrUnauthorized
	}
	if strings.HasPrefix(raw, proxyAEADPrefix) {
		return s.validateProxyAEADToken(ctx, keys, provider.ID, requestHost, raw, now)
	}
	return s.validateProxyJWTToken(ctx, provider.ID, raw, now)
}

func (s *Service) validateProxyJWTToken(ctx context.Context, providerID, raw string, now time.Time) (domainidentity.Principal, bool, error) {
	claims, err := s.parseRawProxyJWTClaims(raw, now)
	if err != nil || claims.TokenType != proxySessionTokenType || strings.TrimSpace(claims.Subject) == "" || strings.TrimSpace(claims.SessionID) == "" {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: invalid proxy session", apperrors.ErrUnauthorized)
	}
	if hasScopedProviderAudience(claims.Audience) && !containsString(claims.Audience, "provider:"+providerID) {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: proxy session provider mismatch", apperrors.ErrUnauthorized)
	}
	if claims.ID != "" {
		if revoked, revErr := s.proxyTickets().IsProxySessionJTIRevoked(ctx, claims.ID, now); revErr != nil || revoked {
			return domainidentity.Principal{}, false, fmt.Errorf("%w: proxy session revoked", apperrors.ErrUnauthorized)
		}
	}
	session, err := s.validateActiveBrowserSession(ctx, claims.SessionID, claims.Subject)
	if err != nil {
		return domainidentity.Principal{}, false, err
	}
	principal, err := s.loadPrincipal(ctx, claims.Subject)
	return principal, metadataMFA(session.Metadata), err
}

func hasScopedProviderAudience(aud jwt.ClaimStrings) bool {
	for _, a := range aud {
		if strings.HasPrefix(a, "provider:") {
			return true
		}
	}
	return false
}

func sanitizeProxyReturnPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "/", nil
	}
	if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\\\r\n\x00") {
		return "", apperrors.ErrInvalidArgument
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.User != nil {
		return "", apperrors.ErrInvalidArgument
	}
	canonPath, err := contractauth.CanonicalizeProxyPath(parsed.Path)
	if err != nil {
		return "", apperrors.ErrInvalidArgument
	}
	if parsed.RawQuery != "" {
		return canonPath + "?" + parsed.RawQuery, nil
	}
	return canonPath, nil
}

func (s *Service) resolveProxyIdentityHeaders(ctx context.Context, principal domainidentity.Principal, provider domainprovider.Provider) map[string]string {
	immutableUser := ""
	displayName := strings.TrimSpace(principal.UserName)
	if s.users != nil && strings.TrimSpace(principal.UserID) != "" {
		if user, err := s.users.GetByID(ctx, principal.UserID); err == nil {
			immutableUser = strings.TrimSpace(user.Username)
			if strings.TrimSpace(user.DisplayName) != "" {
				displayName = strings.TrimSpace(user.DisplayName)
			}
		}
	}
	if immutableUser == "" {
		immutableUser = strings.TrimSpace(principal.UserID)
	}
	return buildProxyIdentityHeaders(principal, immutableUser, displayName, provider)
}

func buildProxyIdentityHeaders(principal domainidentity.Principal, immutableUsername, displayName string, provider domainprovider.Provider) map[string]string {
	defaults := map[string]string{
		"user":     "X-Soha-User",
		"name":     "X-Soha-Name",
		"userId":   "X-Soha-User-ID",
		"email":    "X-Soha-Email",
		"roles":    "X-Soha-Roles",
		"teams":    "X-Soha-Teams",
		"groups":   "X-Soha-Groups",
		"projects": "X-Soha-Projects",
		"tags":     "X-Soha-Tags",
	}
	claims := map[string]string{
		"user":     firstNonEmpty(immutableUsername, principal.UserID),
		"name":     encodeHeaderSafeDisplayName(displayName),
		"userId":   principal.UserID,
		"email":    principal.Email,
		"roles":    strings.Join(principal.Roles, ","),
		"teams":    strings.Join(principal.Teams, ","),
		"groups":   strings.Join(compactStrings(append(append([]string{}, principal.Roles...), principal.Teams...)), ","),
		"projects": strings.Join(principal.Projects, ","),
		"tags":     strings.Join(principal.Tags, ","),
	}
	mapping := configStringMap(provider.Config, "headerMappings", "header_mappings")
	headers := make(map[string]string, len(defaults))
	for claim, defaultHeader := range defaults {
		headerName := firstNonEmpty(mapping[claim], defaultHeader)
		if !isSafeHeaderName(headerName) || contractauth.IsDangerousProxyHeader(headerName) {
			continue
		}
		if value := strings.TrimSpace(claims[claim]); value != "" {
			headers[textproto.CanonicalMIMEHeaderKey(headerName)] = value
		}
	}
	return headers
}

func encodeHeaderSafeDisplayName(raw string) string {
	var b strings.Builder
	isASCII := true
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if r > 0x7e {
			isASCII = false
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" {
		return ""
	}
	if isASCII {
		return cleaned
	}
	return mime.BEncoding.Encode("utf-8", cleaned)
}

func isBrowserNavigationRequest(input domainprovider.ProxyAuthInput) bool {
	method := strings.ToUpper(strings.TrimSpace(firstNonEmpty(input.OriginalMethod, input.Method)))
	if method != "" && method != "GET" && method != "HEAD" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(input.RequestedWith), "XMLHttpRequest") {
		return false
	}
	secFetch := strings.ToLower(strings.TrimSpace(input.SecFetchMode))
	if secFetch != "" && secFetch != "navigate" {
		return false
	}
	accept := strings.ToLower(strings.TrimSpace(input.Accept))
	if accept != "" && strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html") && !strings.Contains(accept, "*/*") {
		return false
	}
	return true
}

func isCORSPreflightRequest(input domainprovider.ProxyAuthInput) bool {
	method := strings.ToUpper(strings.TrimSpace(firstNonEmpty(input.OriginalMethod, input.Method)))
	if method != "OPTIONS" {
		return false
	}
	return strings.TrimSpace(input.Origin) != "" || strings.TrimSpace(input.AccessControlRequestMethod) != ""
}
