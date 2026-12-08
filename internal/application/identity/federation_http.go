package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/netguard"
	"golang.org/x/oauth2"
)

const (
	maxFederationHTTPBodyBytes = 1 << 20
	oidcProviderCacheTTL       = 15 * time.Minute
)

type federationTransport struct {
	next          http.RoundTripper
	allowLoopback bool
}

func (t federationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		ip := net.ParseIP(req.URL.Hostname())
		if !t.allowLoopback || req.URL.Scheme != "http" || !ip.IsLoopback() {
			return nil, errors.New("outbound identity endpoints must use HTTPS")
		}
	}
	return t.next.RoundTrip(req)
}

func wrapFederationHTTPClient(client *http.Client, allowLoopback bool) *http.Client {
	copy := *client
	transport := copy.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	copy.Transport = federationTransport{next: transport, allowLoopback: allowLoopback}
	return &copy
}

func newSafeOAuthHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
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
				if !netguard.BlockedOutboundIP(ip) {
					return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				}
			}
			return nil, errors.New("outbound identity endpoint resolves to a blocked or private address")
		},
		TLSHandshakeTimeout: 5 * time.Second,
	}
	return &http.Client{
		Transport: federationTransport{next: transport},
		Timeout:   defaultOAuthHTTPTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func generatePKCEVerifier() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate PKCE verifier: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func readBoundedJSON(body io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(body, maxFederationHTTPBodyBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxFederationHTTPBodyBytes {
		return errors.New("upstream identity response exceeds 1 MiB limit")
	}
	return json.Unmarshal(data, dst)
}

type cachedOIDCProvider struct {
	provider  *oidc.Provider
	expiresAt time.Time
}

type oidcProviderCache struct {
	mu      sync.RWMutex
	entries map[string]cachedOIDCProvider
}

func newOIDCProviderCache() *oidcProviderCache {
	return &oidcProviderCache{entries: make(map[string]cachedOIDCProvider)}
}

func (c *oidcProviderCache) get(key string, now time.Time) (*oidc.Provider, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || !entry.expiresAt.After(now) {
		return nil, false
	}
	return entry.provider, true
}

func (c *oidcProviderCache) set(key string, provider *oidc.Provider, now time.Time) {
	if c == nil || provider == nil {
		return
	}
	c.mu.Lock()
	c.entries[key] = cachedOIDCProvider{provider: provider, expiresAt: now.Add(oidcProviderCacheTTL)}
	c.mu.Unlock()
}

type cachedAppToken struct {
	token     string
	expiresAt time.Time
}

type appTokenCache struct {
	mu      sync.RWMutex
	entries map[string]cachedAppToken
}

func newAppTokenCache() *appTokenCache {
	return &appTokenCache{entries: make(map[string]cachedAppToken)}
}

func (c *appTokenCache) get(key string, now time.Time) (string, bool) {
	if c == nil {
		return "", false
	}
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || entry.token == "" || !entry.expiresAt.After(now) {
		return "", false
	}
	return entry.token, true
}

func (c *appTokenCache) set(key, token string, ttl time.Duration, now time.Time) {
	if c == nil || token == "" || ttl <= 0 {
		return
	}
	if ttl > 2*time.Minute {
		ttl -= time.Minute
	}
	c.mu.Lock()
	c.entries[key] = cachedAppToken{token: token, expiresAt: now.Add(ttl)}
	c.mu.Unlock()
}

func (s *Service) exchangeDingTalkCode(ctx context.Context, provider domainsettings.LoginProviderSettings, code string) (*oauth2.Token, error) {
	payload := map[string]string{
		"clientId":     provider.ClientID,
		"clientSecret": provider.ClientSecret,
		"code":         code,
		"grantType":    "authorization_code",
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.TokenURL, bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := s.oauthHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("dingtalk token returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpireIn     int64  `json:"expireIn"`
		CorpID       string `json:"corpId"`
		Code         string `json:"code"`
		Message      string `json:"message"`
	}
	if err := readBoundedJSON(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode dingtalk token: %w", err)
	}
	if strings.TrimSpace(parsed.AccessToken) == "" {
		return nil, fmt.Errorf("dingtalk token response missing accessToken (code=%s msg=%s)", parsed.Code, parsed.Message)
	}
	ttl := time.Duration(parsed.ExpireIn) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	tok := &oauth2.Token{
		AccessToken:  strings.TrimSpace(parsed.AccessToken),
		RefreshToken: strings.TrimSpace(parsed.RefreshToken),
		TokenType:    "Bearer",
		Expiry:       time.Now().UTC().Add(ttl),
	}
	return tok.WithExtra(map[string]any{"corpId": parsed.CorpID}), nil
}
