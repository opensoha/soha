package pluginrepo

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	domainplugin "github.com/opensoha/soha/internal/domain/plugin"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/netguard"
)

const (
	dialTimeout       = 5 * time.Second
	requestTimeout    = 10 * time.Second
	maxRedirects      = 5
	maxResponseHeader = 64 << 10
	maxManifestBytes  = 2 << 20
	maxMetadataBytes  = 1 << 20
	assetTimeout      = 2 * time.Minute
)

var (
	// ErrEgressBlocked means DNS or dial policy rejected a source destination.
	ErrEgressBlocked = fmt.Errorf("%w: plugin repository destination is not allowed", apperrors.ErrServiceUnavailable)

	globalIPv6 = netip.MustParsePrefix("2000::/3")
	cgnat      = netip.MustParsePrefix("100.64.0.0/10")
	// Supplemental ranges that Go still classifies as global unicast.
	blockedSpecial = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("168.63.129.16/32"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

// LookupFunc resolves a hostname for the SSRF-guarded dialer.
type LookupFunc func(ctx context.Context, network, host string) ([]netip.Addr, error)

// DialFunc dials a resolved address. Tests inject this to avoid binding TCP.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

type hostPolicy struct {
	names     map[string]struct{}
	hostPorts map[string]struct{}
}

func newHostPolicy(hosts []string) (hostPolicy, error) {
	policy := hostPolicy{names: map[string]struct{}{}, hostPorts: map[string]struct{}{}}
	for _, raw := range hosts {
		raw = strings.ToLower(strings.TrimSpace(raw))
		if raw == "" {
			continue
		}
		if strings.ContainsAny(raw, "/?#@") || strings.Contains(raw, "://") {
			return hostPolicy{}, fmt.Errorf("%w: invalid plugin repository allowed host %q", apperrors.ErrInvalidArgument, raw)
		}
		if _, _, err := net.SplitHostPort(raw); err == nil {
			policy.hostPorts[normalizeHost(raw)] = struct{}{}
			continue
		}
		if strings.Contains(raw, ":") {
			// A bare IPv6 literal or an invalid host:port pair.
			if _, parseErr := netip.ParseAddr(raw); parseErr != nil {
				return hostPolicy{}, fmt.Errorf("%w: invalid plugin repository allowed host %q", apperrors.ErrInvalidArgument, raw)
			}
		}
		policy.names[strings.TrimSuffix(raw, ".")] = struct{}{}
	}
	return policy, nil
}

func (policy hostPolicy) allowsPrivate(host, port string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, ok := policy.hostPorts[net.JoinHostPort(host, port)]; ok {
		return true
	}
	_, ok := policy.names[host]
	return ok
}

type httpBuilder struct {
	policy    hostPolicy
	transport http.RoundTripper
	lookup    LookupFunc
	dial      DialFunc
}

func (b *httpBuilder) allowedHost(host string) bool {
	if name, port, err := net.SplitHostPort(host); err == nil {
		return b.policy.allowsPrivate(name, port)
	}
	return b.policy.allowsPrivate(strings.Trim(host, "[]"), "443")
}

func newHTTPBuilder(policy hostPolicy, transport http.RoundTripper, lookup LookupFunc, dial DialFunc) *httpBuilder {
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	return &httpBuilder{policy: policy, transport: transport, lookup: lookup, dial: dial}
}

// client returns a client that sends credentials only to an allowlisted origin.
func (b *httpBuilder) client(originHost, header, token string) *http.Client {
	return &http.Client{
		Timeout:       requestTimeout,
		Transport:     b.roundTripper(originHost, header, token),
		CheckRedirect: stripCrossHostCredentials,
	}
}

// downloadClient streams release assets under the caller's context. Redirects
// and token stripping still use the hardened transport.
func (b *httpBuilder) downloadClient(originHost, header, token string) *http.Client {
	return &http.Client{
		Timeout:       assetTimeout,
		Transport:     b.roundTripper(originHost, header, token),
		CheckRedirect: stripCrossHostCredentials,
	}
}

func (b *httpBuilder) roundTripper(originHost, header, token string) http.RoundTripper {
	base := b.transport
	if base == nil {
		base = b.transportFor()
	}
	if token != "" && header != "" && b.allowedHost(originHost) {
		base = tokenTransport{base: base, origin: normalizeHost(originHost), header: header, token: token}
	}
	return base
}

func (b *httpBuilder) transportFor() http.RoundTripper {
	networkDialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	protocols := &http.Protocols{}
	protocols.SetHTTP1(true)
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return b.dialAddress(ctx, network, address, networkDialer)
		},
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  5 * time.Second,
		IdleConnTimeout:        30 * time.Second,
		MaxResponseHeaderBytes: maxResponseHeader,
		MaxConnsPerHost:        8,
		MaxIdleConnsPerHost:    2,
		DisableCompression:     true,
		Protocols:              protocols,
	}
}

func (b *httpBuilder) dialAddress(ctx context.Context, network, address string, fallback *net.Dialer) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" {
		return nil, ErrEgressBlocked
	}
	allowPrivate := b.policy.allowsPrivate(host, port)
	addresses, err := b.resolve(ctx, host)
	if err != nil || len(addresses) == 0 {
		return nil, requestFailure(ctx, err)
	}
	var chosen netip.Addr
	for _, candidate := range addresses {
		if allowedAddress(candidate, allowPrivate) {
			chosen = candidate.Unmap()
			break
		}
	}
	if !chosen.IsValid() {
		return nil, ErrEgressBlocked
	}
	target := net.JoinHostPort(chosen.String(), port)
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	if b.dial != nil {
		return b.dial(dialCtx, network, target)
	}
	return fallback.DialContext(dialCtx, network, target)
}

func (b *httpBuilder) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address}, nil
	}
	return b.lookup(ctx, "ip", host)
}

type tokenTransport struct {
	base   http.RoundTripper
	origin string
	header string
	token  string
}

func (transport tokenTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Scheme == "https" && normalizeHost(request.URL.Host) == transport.origin {
		request = request.Clone(request.Context())
		request.Header.Set(transport.header, transport.token)
	}
	return transport.base.RoundTrip(request)
}

func stripCrossHostCredentials(request *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects || request.URL.Scheme != "https" {
		return ErrEgressBlocked
	}
	if len(via) != 0 && normalizeHost(via[0].URL.Host) != normalizeHost(request.URL.Host) {
		request.Header.Del("Authorization")
		request.Header.Del("Private-Token")
	}
	return nil
}

func normalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if name, port, err := net.SplitHostPort(host); err == nil {
		return net.JoinHostPort(strings.TrimSuffix(name, "."), port)
	}
	return strings.TrimSuffix(host, ".")
}

func allowedAddress(address netip.Addr, allowPrivate bool) bool {
	address = address.Unmap()
	if !address.IsValid() || address.IsUnspecified() || address.IsMulticast() ||
		address.IsInterfaceLocalMulticast() || address.IsLoopback() ||
		address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() {
		return false
	}
	if address.Is6() && !globalIPv6.Contains(address) {
		if !(allowPrivate && address.IsPrivate()) {
			return false
		}
	}
	if address.IsPrivate() || cgnat.Contains(address) {
		return allowPrivate
	}
	if netguard.BlockedOutboundIP(net.IP(address.AsSlice())) {
		return false
	}
	for _, prefix := range blockedSpecial {
		if prefix.Contains(address) {
			return false
		}
	}
	return true
}

func requestFailure(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, ErrEgressBlocked):
		return ErrEgressBlocked
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", apperrors.ErrServiceUnavailable, context.DeadlineExceeded)
	default:
		return fmt.Errorf("%w: plugin repository request failed", apperrors.ErrServiceUnavailable)
	}
}

func responseStatusError(status int) error {
	switch {
	case status >= 200 && status < 300:
		return nil
	case status >= 300 && status < 400:
		return ErrEgressBlocked
	case status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound:
		// Never confirm that a private repository exists.
		return apperrors.ErrNotFound
	case status == http.StatusTooManyRequests:
		return domainplugin.ErrRepositoryRateLimited
	default:
		return fmt.Errorf("%w: plugin repository returned an unexpected status", apperrors.ErrServiceUnavailable)
	}
}

func getBytes(ctx context.Context, client *http.Client, location string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return nil, apperrors.ErrInvalidArgument
	}
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "Soha-Plugin-Repository")
	response, err := client.Do(request)
	if err != nil {
		return nil, requestFailure(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := responseStatusError(response.StatusCode); err != nil {
		return nil, err
	}
	return readLimited(ctx, response, limit)
}

func getJSON(ctx context.Context, client *http.Client, location string, limit int64, output any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return apperrors.ErrInvalidArgument
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "Soha-Plugin-Repository")
	response, err := client.Do(request)
	if err != nil {
		return requestFailure(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := responseStatusError(response.StatusCode); err != nil {
		return err
	}
	raw, err := readLimited(ctx, response, limit)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, output) != nil {
		return fmt.Errorf("%w: invalid plugin repository response", apperrors.ErrServiceUnavailable)
	}
	return nil
}

func readLimited(ctx context.Context, response *http.Response, limit int64) ([]byte, error) {
	if response.ContentLength > limit {
		return nil, ErrResponseTooLarge
	}
	if len(response.Header.Values("Content-Encoding")) != 0 || response.Uncompressed {
		return nil, fmt.Errorf("%w: unexpected plugin repository response encoding", apperrors.ErrServiceUnavailable)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, requestFailure(ctx, err)
	}
	if int64(len(body)) > limit {
		return nil, ErrResponseTooLarge
	}
	return body, nil
}

func copyResponse(ctx context.Context, response *http.Response, limit, expected int64, destination io.Writer) error {
	if err := responseStatusError(response.StatusCode); err != nil {
		return err
	}
	if response.ContentLength > limit || (expected >= 0 && response.ContentLength > expected) {
		return ErrResponseTooLarge
	}
	if len(response.Header.Values("Content-Encoding")) != 0 || response.Uncompressed {
		return fmt.Errorf("%w: unexpected plugin repository asset encoding", apperrors.ErrServiceUnavailable)
	}
	written, err := io.Copy(destination, io.LimitReader(response.Body, limit+1))
	if err != nil {
		return requestFailure(ctx, err)
	}
	if written > limit || (expected >= 0 && written > expected) {
		return ErrResponseTooLarge
	}
	if expected >= 0 && written != expected {
		return ErrAssetLengthMismatch
	}
	return nil
}

func downloadAsset(ctx context.Context, client *http.Client, location string, limit, expected int64, destination io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return apperrors.ErrInvalidArgument
	}
	request.Header.Set("Accept", "application/octet-stream")
	request.Header.Set("Accept-Encoding", "identity")
	request.Header.Set("User-Agent", "Soha-Plugin-Repository")
	response, err := client.Do(request)
	if err != nil {
		return requestFailure(ctx, err)
	}
	defer func() { _ = response.Body.Close() }()
	return copyResponse(ctx, response, limit, expected, destination)
}

// validateHTTPSURL parses an absolute HTTPS URL without credentials, query or
// fragment. Source URLs are canonical and must not smuggle ambiguous parts.
func validateHTTPSURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 {
		return nil, invalidURL()
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.Opaque != "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, invalidURL()
	}
	if port := parsed.Port(); port != "" && (parsed.Hostname() == "" || !validPort(port)) {
		return nil, invalidURL()
	}
	if strings.Contains(parsed.Hostname(), "_") {
		return nil, invalidURL()
	}
	return parsed, nil
}

func validPort(port string) bool {
	value := 0
	for _, char := range port {
		if char < '0' || char > '9' {
			return false
		}
		value = value*10 + int(char-'0')
		if value > 65535 {
			return false
		}
	}
	return value > 0
}

func hostHeader(parsed *url.URL) string {
	return strings.ToLower(parsed.Host)
}

func invalidURL() error {
	return fmt.Errorf("%w: invalid plugin repository url", apperrors.ErrInvalidArgument)
}
