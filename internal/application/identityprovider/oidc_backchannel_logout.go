package identityprovider

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
)

const (
	oidcBackchannelLogoutEventURI = "http://schemas.openid.net/event/backchannel-logout"
	oidcBackchannelLogoutTimeout  = 5 * time.Second
	oidcBackchannelLogoutTTL      = 2 * time.Minute
	maxBackchannelConcurrency     = 16
	maxBackchannelResponseBytes   = 4 << 10
)

// oidcLogoutTokenClaims implements OpenID Connect Back-Channel Logout 1.0 §2.4.
// Per spec, a logout token MUST NOT contain a nonce claim.
type oidcLogoutTokenClaims struct {
	SessionID string                    `json:"sid,omitempty"`
	Events    map[string]map[string]any `json:"events"`
	jwt.RegisteredClaims
}

func (s *Service) SetBackchannelHTTPClient(client *http.Client) {
	s.backchannelClient = client
}

func (s *Service) SetBackchannelLogoutSyncForTest(sync bool) {
	s.backchannelSync = sync
}

func (s *Service) SetBackchannelFallbackIssuer(issuer string) {
	s.backchannelFallbackIssuer = strings.TrimSpace(issuer)
}

func (s *Service) NotifyPlatformSessionRevoked(ctx context.Context, issuer, userID, platformSessionID string) {
	platformSessionID = strings.TrimSpace(platformSessionID)
	if platformSessionID == "" {
		return
	}
	sessions, err := s.repo.RevokeOIDCSessionsByPlatformSession(ctx, platformSessionID, time.Now().UTC())
	if err != nil || len(sessions) == 0 {
		return
	}
	if strings.TrimSpace(userID) != "" {
		filtered := make([]domainprovider.OIDCSession, 0, len(sessions))
		for _, session := range sessions {
			if session.UserID == userID {
				filtered = append(filtered, session)
			}
		}
		sessions = filtered
	}
	s.dispatchBackchannelLogouts(ctx, issuer, sessions)
}

func (s *Service) NotifyUserSessionsRevoked(ctx context.Context, issuer, userID string) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}
	sessions, err := s.repo.RevokeOIDCSessionsByUser(ctx, userID, time.Now().UTC())
	if err != nil || len(sessions) == 0 {
		return
	}
	s.dispatchBackchannelLogouts(ctx, issuer, sessions)
}

// PrepareUserSessionsRevocation snapshots a user's active OIDC sessions before
// the user row is deleted (ON DELETE CASCADE removes identity_oidc_sessions),
// returning a callback to dispatch back-channel logouts only after commit.
func (s *Service) PrepareUserSessionsRevocation(ctx context.Context, issuer, userID string) func(context.Context) {
	userID = strings.TrimSpace(userID)
	if userID == "" || s.repo == nil {
		return nil
	}
	lister, ok := s.repo.(interface {
		ListActiveOIDCSessionsByUser(context.Context, string, time.Time) ([]domainprovider.OIDCSession, error)
	})
	if !ok {
		return nil
	}
	sessions, err := lister.ListActiveOIDCSessionsByUser(ctx, userID, time.Now().UTC())
	if err != nil || len(sessions) == 0 {
		return nil
	}
	resolvedIssuer := s.resolveBackchannelIssuer(issuer)
	targets := s.resolveBackchannelTargets(ctx, sessions)
	if len(targets) == 0 {
		return nil
	}
	return func(dispatchCtx context.Context) {
		if resolvedIssuer == "" {
			return
		}
		s.dispatchBackchannelTargets(dispatchCtx, resolvedIssuer, targets)
	}
}

func (s *Service) resolveBackchannelIssuer(issuer string) string {
	if normalized := normalizeIssuer(issuer); normalized != "" {
		return normalized
	}
	if s.publicAccessURL != nil {
		if normalized := normalizeIssuer(s.publicAccessURL()); normalized != "" {
			return normalized
		}
	}
	return normalizeIssuer(s.backchannelFallbackIssuer)
}

func newDefaultBackchannelHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: oidcBackchannelLogoutTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if isBlockedBackchannelIP(ip) {
					continue
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			return nil, errors.New("backchannel logout target resolves to a blocked address")
		},
		TLSHandshakeTimeout: oidcBackchannelLogoutTimeout,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 8,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   oidcBackchannelLogoutTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (s *Service) ensureBackchannelRuntime() {
	if s.backchannelInitOnce == nil {
		// Defensive fallback for zero-value &Service{} literals in unit tests.
		s.backchannelInitOnce = &sync.Once{}
	}
	s.backchannelInitOnce.Do(func() {
		if s.backchannelSem == nil {
			s.backchannelSem = make(chan struct{}, maxBackchannelConcurrency)
		}
		if s.defaultBackchannelClient == nil {
			s.defaultBackchannelClient = newDefaultBackchannelHTTPClient()
		}
	})
}

func (s *Service) backchannelHTTPClient() *http.Client {
	if s.backchannelClient != nil {
		return s.backchannelClient
	}
	s.ensureBackchannelRuntime()
	return s.defaultBackchannelClient
}

// isBlockedBackchannelIP blocks link-local (including cloud metadata 169.254.169.254),
// multicast, and unspecified addresses while allowing admin-configured internal RFC1918 and loopback apps.
func isBlockedBackchannelIP(ip net.IP) bool {
	return ip == nil ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

type backchannelTarget struct {
	session domainprovider.OIDCSession
	client  domainprovider.OIDCClient
}

func (s *Service) dispatchBackchannelLogouts(ctx context.Context, issuer string, sessions []domainprovider.OIDCSession) {
	if len(sessions) == 0 {
		return
	}
	resolvedIssuer := s.resolveBackchannelIssuer(issuer)
	if resolvedIssuer == "" {
		return
	}
	targets := s.resolveBackchannelTargets(ctx, sessions)
	if len(targets) == 0 {
		return
	}
	s.dispatchBackchannelTargets(ctx, resolvedIssuer, targets)
}

func (s *Service) dispatchBackchannelTargets(ctx context.Context, resolvedIssuer string, targets []backchannelTarget) {
	if len(targets) == 0 {
		return
	}
	if s.backchannelSync {
		for _, target := range targets {
			s.sendBackchannelLogout(ctx, resolvedIssuer, target.client, target.session)
		}
		return
	}
	s.ensureBackchannelRuntime()
	detached := context.WithoutCancel(ctx)
	for _, target := range targets {
		select {
		case s.backchannelSem <- struct{}{}:
			go func(t backchannelTarget) {
				defer func() { <-s.backchannelSem }()
				reqCtx, cancel := context.WithTimeout(detached, oidcBackchannelLogoutTimeout)
				defer cancel()
				s.sendBackchannelLogout(reqCtx, resolvedIssuer, t.client, t.session)
			}(target)
		default:
			s.recordAudit(ctx, domainidentity.Principal{UserID: target.session.UserID}, "oidc.backchannel_logout", "failure",
				domainprovider.Provider{ID: target.client.ProviderID, Type: domainprovider.ProviderTypeOIDC}, target.client,
				map[string]any{"sessionId": target.session.ID, "reason": "concurrency_limit"})
		}
	}
}

func (s *Service) resolveBackchannelTargets(ctx context.Context, sessions []domainprovider.OIDCSession) []backchannelTarget {
	type dedupKey struct {
		clientID  string
		userID    string
		sessionID string
	}
	seen := make(map[dedupKey]struct{}, len(sessions))
	clientCache := make(map[string]domainprovider.OIDCClient)
	targets := make([]backchannelTarget, 0, len(sessions))
	for _, session := range sessions {
		key := dedupKey{clientID: session.ClientID, userID: session.UserID, sessionID: session.ID}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		client, ok := clientCache[session.ClientID]
		if !ok {
			loaded, err := s.repo.GetOIDCClientByClientID(ctx, session.ClientID)
			if err != nil {
				continue
			}
			client = loaded
			clientCache[session.ClientID] = client
		}
		if !clientEnabled(client) || strings.TrimSpace(client.BackchannelLogoutURI) == "" {
			continue
		}
		if client.BackchannelLogoutSessionRequired && strings.TrimSpace(session.ID) == "" {
			continue
		}
		targets = append(targets, backchannelTarget{session: session, client: client})
	}
	return targets
}

func (s *Service) sendBackchannelLogout(ctx context.Context, issuer string, client domainprovider.OIDCClient, session domainprovider.OIDCSession) {
	principal := domainidentity.Principal{UserID: session.UserID}
	provider, err := s.repo.GetProvider(ctx, client.ProviderID)
	if err != nil {
		s.recordAudit(ctx, principal, "oidc.backchannel_logout", "failure", domainprovider.Provider{ID: client.ProviderID, Type: domainprovider.ProviderTypeOIDC}, client, map[string]any{"sessionId": session.ID, "reason": "provider_not_found"})
		return
	}
	key, privateKey, err := s.ensureSigningKey(ctx, provider)
	if err != nil {
		s.recordAudit(ctx, principal, "oidc.backchannel_logout", "failure", provider, client, map[string]any{"sessionId": session.ID, "reason": "signing_key_unavailable"})
		return
	}
	now := time.Now().UTC()
	claims := oidcLogoutTokenClaims{
		SessionID: strings.TrimSpace(session.ID),
		Events: map[string]map[string]any{
			oidcBackchannelLogoutEventURI: {},
		},
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   session.UserID,
			Audience:  jwt.ClaimStrings{client.ClientID},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(oidcBackchannelLogoutTTL)),
			ID:        uuid.NewString(),
		},
	}
	logoutToken, err := signOIDCLogoutToken(key.Algorithm, privateKey, key.KeyID, claims)
	if err != nil {
		s.recordAudit(ctx, principal, "oidc.backchannel_logout", "failure", provider, client, map[string]any{"sessionId": session.ID, "reason": "sign_failed"})
		return
	}
	body := url.Values{"logout_token": {logoutToken}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(client.BackchannelLogoutURI), strings.NewReader(body))
	if err != nil {
		s.recordAudit(ctx, principal, "oidc.backchannel_logout", "failure", provider, client, map[string]any{"sessionId": session.ID, "reason": "invalid_request"})
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.backchannelHTTPClient().Do(req)
	if err != nil {
		s.recordAudit(ctx, principal, "oidc.backchannel_logout", "failure", provider, client, map[string]any{"sessionId": session.ID, "reason": err.Error()})
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBackchannelResponseBytes))
	result := "success"
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		result = "failure"
	}
	s.recordAudit(ctx, principal, "oidc.backchannel_logout", result, provider, client, map[string]any{
		"sessionId":  session.ID,
		"statusCode": resp.StatusCode,
	})
}
