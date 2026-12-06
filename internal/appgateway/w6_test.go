package appgateway

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/stretchr/testify/require"
)

type revokableFakeCoreClient struct {
	*fakeCoreClient
	revokedMu sync.Mutex
	revoked   []string
}

func (c *revokableFakeCoreClient) RevokeHostedAppGatewaySession(_ context.Context, sessionID, userID, gatewayToken string) error {
	c.revokedMu.Lock()
	defer c.revokedMu.Unlock()
	c.revoked = append(c.revoked, sessionID+":"+userID+":"+gatewayToken)
	return nil
}

func TestW6ConfigRejectsSameSiteInsecureHTTPExcessiveCacheTTLAndWorldReadableSecret(t *testing.T) {
	t.Parallel()

	sameSite := baseTestEnv()
	sameSite[EnvAppsDomain] = "apps.example.com"
	sameSite[EnvPublicCoreURL] = "https://soha.example.com"
	_, err := LoadConfigFromLookup(mapLookup(sameSite))
	require.Error(t, err)

	insecureProd := baseTestEnv()
	insecureProd[EnvAppsDomain] = "apps.example.com"
	insecureProd[EnvPublicScheme] = "http"
	_, err = LoadConfigFromLookup(mapLookup(insecureProd))
	require.Error(t, err)

	insecureLocal := baseTestEnv()
	insecureLocal[EnvAppsDomain] = "apps.local"
	insecureLocal[EnvPublicScheme] = "http"
	_, err = LoadConfigFromLookup(mapLookup(insecureLocal))
	require.Error(t, err)

	excessiveTTL := baseTestEnv()
	excessiveTTL[EnvDecisionCacheTTL] = "16s"
	_, err = LoadConfigFromLookup(mapLookup(excessiveTTL))
	require.Error(t, err)

	validMaxTTL := baseTestEnv()
	validMaxTTL[EnvDecisionCacheTTL] = "15s"
	cfg, err := LoadConfigFromLookup(mapLookup(validMaxTTL))
	require.NoError(t, err)
	require.Equal(t, 15*time.Second, cfg.DecisionCacheTTL)

	// World-readable secret file must be rejected (private=true enforced).
	dir := t.TempDir()
	insecureFile := filepath.Join(dir, "cookie-secret")
	// #nosec G306 -- Test intentionally creates a world-readable file to verify rejection.
	require.NoError(t, os.WriteFile(insecureFile, []byte("0123456789abcdef0123456789abcdef\n"), 0o644))
	envFile := baseTestEnv()
	delete(envFile, EnvCookieSecret)
	envFile[EnvCookieSecretFile] = insecureFile
	_, err = LoadConfigFromLookup(mapLookup(envFile))
	require.Error(t, err)
}

func TestW6DualCookieSecretRotationAndLogoutCoreRevocation(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	prevSecret := "previous-cookie-secret-0123456789ab"
	activeSecret := "active-cookie-secret-fedcba98765432"
	decision := sampleAllowDecision(true)
	core := &revokableFakeCoreClient{
		fakeCoreClient: &fakeCoreClient{
			accessFn: func(_ context.Context, _ sohaapi.HostedAppGatewayAccessCheckRequest, _ string) (sohaapi.HostedAppGatewayAccessDecision, error) {
				return decision, nil
			},
		},
	}
	srv := newTestServer(t, core, newMemoryObjectReader(map[string]string{
		"hosted-apps/app_sales/rev_01/index.html": "<html>dual-key</html>",
	}), func(cfg *Config) {
		cfg.CookieSecret = activeSecret
		cfg.PreviousCookieSecret = prevSecret
	})

	// Cookie minted with previous secret must still authenticate seamlessly.
	prevCookie := mustTestSessionCookie(t, prevSecret, testAppHost, true, now)
	req := newTLSRequest(http.MethodGet, "https://"+testAppHost+"/", nil)
	req.AddCookie(prevCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
	require.Equal(t, "frame-ancestors 'self'", rec.Header().Get("Content-Security-Policy"))
	require.Equal(t, "same-origin", rec.Header().Get("Cross-Origin-Resource-Policy"))
	require.Equal(t, "max-age=31536000; includeSubDomains", rec.Header().Get("Strict-Transport-Security"))

	// Logout with previous-secret cookie must still call Core session revocation!
	logoutReq := newTLSRequest(http.MethodPost, "https://"+testAppHost+"/_soha/logout", nil)
	logoutReq.Header.Set("Origin", "https://"+testAppHost)
	logoutReq.AddCookie(prevCookie)
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	require.Equal(t, http.StatusNoContent, logoutRec.Code)
	core.revokedMu.Lock()
	require.Equal(t, []string{"sess_carol_01:usr_carol:" + testGatewayToken}, core.revoked)
	core.revokedMu.Unlock()
}

func TestW6EdgeRateLimiterAndNegativeHostCache(t *testing.T) {
	t.Parallel()

	var coreCalls atomic.Int64
	core := &fakeCoreClient{
		accessFn: func(_ context.Context, req sohaapi.HostedAppGatewayAccessCheckRequest, _ string) (sohaapi.HostedAppGatewayAccessDecision, error) {
			coreCalls.Add(1)
			return sohaapi.HostedAppGatewayAccessDecision{
				Decision: sohaapi.HostedAppAccessDecisionKindNotFound,
				Host:     req.Host,
			}, nil
		},
	}
	now := time.Date(2026, 12, 6, 4, 0, 0, 0, time.UTC)
	srv := newTestServer(t, core, newMemoryObjectReader(nil), nil,
		WithClock(func() time.Time { return now }),
		WithEdgeRateLimit(3),
	)

	// 3 requests for unknown host: only 1 hits Core due to 3s negative host cache.
	for i := 0; i < 3; i++ {
		req := newTLSRequest(http.MethodGet, "https://ghost-app.apps.example.com/", nil)
		req.RemoteAddr = "198.51.100.7:44321"
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		require.Equal(t, http.StatusNotFound, rec.Code)
	}
	require.Equal(t, int64(1), coreCalls.Load(), "3s negative host cache should shield Core from repeated unknown host probes")

	// 4th request from same IP+host hits edge rate limit -> 429 before Core.
	req4 := newTLSRequest(http.MethodGet, "https://ghost-app.apps.example.com/", nil)
	req4.RemoteAddr = "198.51.100.7:44321"
	rec4 := httptest.NewRecorder()
	srv.ServeHTTP(rec4, req4)
	require.Equal(t, http.StatusTooManyRequests, rec4.Code)
	require.NotEmpty(t, rec4.Header().Get("Retry-After"))
	require.Equal(t, int64(1), coreCalls.Load())

	// After 4s, negative host cache expires and another client IP reaches Core again.
	now = now.Add(4 * time.Second)
	reqOtherIP := newTLSRequest(http.MethodGet, "https://ghost-app.apps.example.com/", nil)
	reqOtherIP.RemoteAddr = "198.51.100.8:44321"
	recOther := httptest.NewRecorder()
	srv.ServeHTTP(recOther, reqOtherIP)
	require.Equal(t, http.StatusNotFound, recOther.Code)
	require.Equal(t, int64(2), coreCalls.Load())
}

func TestW6DynamicSecurityHeadersCORSStripLocationSanitizationFetchSiteAndDisplayNameEncoding(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	decision := runtimeDecision()
	decision.User.DisplayName = "李博"
	core := &fakeCoreClient{
		accessFn: func(_ context.Context, _ sohaapi.HostedAppGatewayAccessCheckRequest, _ string) (sohaapi.HostedAppGatewayAccessDecision, error) {
			return decision, nil
		},
	}

	var captured *http.Request
	var nextLocation string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		captured = r.Clone(r.Context())
		h := make(http.Header)
		h.Set("Content-Type", "text/html")
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Expose-Headers", "X-Secret")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors https://evil.example")
		if nextLocation != "" {
			h.Set("Location", nextLocation)
		}
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        h,
			Body:          io.NopCloser(strings.NewReader("ok")),
			ContentLength: -1,
			Request:       r,
		}, nil
	})
	srv := newDynamicTestServer(t, core, transport, nil)
	cookie := mustTestSessionCookie(t, testCookieSecret, testAppHost, true, now)

	// Cross-site non-navigation fetch rejected with 403.
	csReq := newTLSRequest(http.MethodGet, "https://"+testAppHost+"/api/data", nil)
	csReq.Header.Set("Sec-Fetch-Site", "cross-site")
	csReq.Header.Set("Sec-Fetch-Mode", "cors")
	csReq.AddCookie(cookie)
	csRec := httptest.NewRecorder()
	srv.ServeHTTP(csRec, csReq)
	require.Equal(t, http.StatusForbidden, csRec.Code)

	// Cross-site top-level navigation allowed; headers & CORS stripping & Location sanitization applied.
	nextLocation = "javascript:alert(1)"
	navReq := newTLSRequest(http.MethodGet, "https://"+testAppHost+"/", nil)
	navReq.Header.Set("Sec-Fetch-Site", "cross-site")
	navReq.Header.Set("Sec-Fetch-Mode", "navigate")
	navReq.AddCookie(cookie)
	navRec := httptest.NewRecorder()
	srv.ServeHTTP(navRec, navReq)
	require.Equal(t, http.StatusOK, navRec.Code)
	require.Empty(t, navRec.Header().Get("Access-Control-Allow-Origin"))
	require.Empty(t, navRec.Header().Get("Access-Control-Allow-Credentials"))
	require.Empty(t, navRec.Header().Get("Access-Control-Expose-Headers"))
	require.Empty(t, navRec.Header().Get("Location"))
	require.Equal(t, "nosniff", navRec.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "same-origin", navRec.Header().Get("Referrer-Policy"))
	require.Equal(t, "SAMEORIGIN", navRec.Header().Get("X-Frame-Options"))
	require.Equal(t, "same-origin", navRec.Header().Get("Cross-Origin-Resource-Policy"))
	require.Equal(t, "default-src 'self'; frame-ancestors 'self'", navRec.Header().Get("Content-Security-Policy"))
	require.Equal(t, "max-age=31536000; includeSubDomains", navRec.Header().Get("Strict-Transport-Security"))

	// X-Soha-User is immutable pairwise ID; X-Soha-User-Display-Name is RFC 2047 B-encoded for non-ASCII.
	require.NotNil(t, captured)
	require.Equal(t, decision.User.ID, captured.Header.Get("X-Soha-User"))
	require.Equal(t, mime.BEncoding.Encode("utf-8", "李博"), captured.Header.Get("X-Soha-User-Display-Name"))

	// Internal cluster .svc.cluster.local Location must be stripped.
	nextLocation = "http://other-internal.app-runtime.svc.cluster.local/admin"
	svcReq := newTLSRequest(http.MethodGet, "https://"+testAppHost+"/", nil)
	svcReq.AddCookie(cookie)
	svcRec := httptest.NewRecorder()
	srv.ServeHTTP(svcRec, svcReq)
	require.Equal(t, http.StatusOK, svcRec.Code)
	require.Empty(t, svcRec.Header().Get("Location"))
}

func TestW6DynamicWatcherHubCoalescesConcurrentStreams(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	initial := runtimeDecision()
	var revoke atomic.Bool
	var pollCalls atomic.Int64

	core := &fakeCoreClient{
		accessFn: func(_ context.Context, _ sohaapi.HostedAppGatewayAccessCheckRequest, _ string) (sohaapi.HostedAppGatewayAccessDecision, error) {
			pollCalls.Add(1)
			if revoke.Load() {
				changed := cloneDecision(initial)
				changed.User.DisplayName = "Renamed User"
				return changed, nil
			}
			return initial, nil
		},
	}

	const streamCount = 8
	var activeStreams atomic.Int32
	allConnected := make(chan struct{})
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if activeStreams.Add(1) == streamCount {
			close(allConnected)
		}
		h := make(http.Header)
		h.Set("Content-Type", "text/event-stream")
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        h,
			Body:          &cancelAwareBody{ctx: r.Context()},
			ContentLength: -1,
			Request:       r,
		}, nil
	})
	srv := newTestServer(t, core, newMemoryObjectReader(nil), func(cfg *Config) {
		cfg.RuntimeNamespace = "app-runtime"
		cfg.RuntimeClusterDomain = "cluster.local"
	}, WithDynamicRecheckInterval(60*time.Millisecond))
	srv.runtimeTransport = transport

	cookie := mustTestSessionCookie(t, testCookieSecret, testAppHost, true, now)
	var wg sync.WaitGroup
	for i := 0; i < streamCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := newTLSRequest(http.MethodGet, "https://"+testAppHost+"/events", nil)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
		}()
	}

	select {
	case <-allConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for concurrent streams to connect")
	}

	// Wait for ~3 shared poll ticks while all 8 streams are connected.
	// Without coalescing, 8 streams * 3 ticks would add ~24 polls; with coalescing, only ~3!
	beforePolls := pollCalls.Load()
	time.Sleep(200 * time.Millisecond)
	duringPolls := pollCalls.Load() - beforePolls
	require.LessOrEqual(t, duringPolls, int64(6), "watcher hub must coalesce concurrent streams into a single poll loop (got %d polls)", duringPolls)

	// Trigger DisplayName change -> ALL 8 streams must cancel cleanly!
	revoke.Store(true)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for coalesced streams to cancel on displayName change")
	}
}
