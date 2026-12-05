package runner

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cfgpkg "github.com/opensoha/soha/agent/internal/agent/config"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"go.uber.org/zap"
)

func TestW5OutpostDecisionCacheSingleflightIPv6AndPathTraversal(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var coreChecks atomic.Int32
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		coreChecks.Add(1)
		select {
		case <-gate:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"decision":   "allow",
				"statusCode": 200,
				"headers": map[string]string{
					"X-Soha-User":   "immutable_ada",
					"X-Soha-Name":   "Ada",
					"Remote-User":   "immutable_ada",
					"Set-Cookie":    "evil=1",
					"Authorization": "Bearer leaked",
				},
			},
		})
	}))
	defer srv.Close()

	r := New(cfgpkg.ControlPlaneConfig{
		BaseURL:     srv.URL,
		BearerToken: "test-token",
		Outpost: cfgpkg.OutpostConfig{
			Enabled:          true,
			DecisionCacheTTL: 5 * time.Second,
		},
	}, zap.NewNop())
	// Verify CheckRedirect refuses redirects on agent httpClient.
	if err := r.httpClient.CheckRedirect(&http.Request{}, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("runner httpClient CheckRedirect = %v, want ErrUseLastResponse", err)
	}

	rt, err := newOutpostRuntime(base64.StdEncoding.EncodeToString(pub))
	if err != nil {
		t.Fatal(err)
	}
	rt.decisions = newOutpostDecisionCache(5 * time.Second)
	r.outpost = rt

	now := time.Now().UTC()
	cfg := sohaapi.IdentityOutpostRuntimeConfig{
		OutpostID:            "outpost-1",
		ProtocolVersion:      "v1",
		ConfigurationVersion: 1,
		IssuedAt:             now,
		ExpiresAt:            now.Add(10 * time.Minute),
		KeyID:                "test-key",
		CheckURL:             "/identity/outposts/outpost-1/check",
		Routes: []sohaapi.IdentityOutpostRoute{
			{ApplicationID: "app-1", Host: "[2001:db8::1]", PathPrefix: "/", ProviderID: "provider-1", SkipPaths: []string{"/public"}},
		},
	}
	cfg.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, outpostConfigPayload(cfg)))
	if err := rt.apply(cfg, "test-key", now); err != nil {
		t.Fatalf("apply() error = %v", err)
	}

	// Path traversal rejected fail-closed with 400 Bad Request before skip-path check.
	badRes, badErr := r.CheckOutpostAccess(context.Background(), ForwardAuthRequest{
		Method: "GET", RequestHost: "[2001:db8::1]:8443", RequestPath: "/public/../admin", SessionToken: "tok-1",
	})
	if !errors.Is(badErr, ErrInvalidProxyRequest) || badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal check = %#v, %v; want 400 ErrInvalidProxyRequest", badRes, badErr)
	}

	// 8 concurrent identical requests coalesce via singleflight into 1 Core check, then cached on next call!
	hostCookie, _ := outpostHostCookieNames("provider-1")
	req := ForwardAuthRequest{
		Method:      "GET",
		OriginalURL: "https://[2001:db8::1]:8443/private",
		RequestHost: "[2001:db8::1]:8443",
		RequestPath: "/private",
		Cookies:     map[string]string{hostCookie: "v1.aead-token"},
		SourceIP:    "203.0.113.10",
	}
	var wg sync.WaitGroup
	results := make([]ForwardAuthResult, 8)
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = r.CheckOutpostAccess(context.Background(), req)
		}(i)
	}
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	for i := 0; i < 8; i++ {
		if errs[i] != nil || results[i].Decision != "allow" {
			t.Fatalf("concurrent check #%d = %#v, %v", i, results[i], errs[i])
		}
		if results[i].Headers["X-Soha-Name"] != "Ada" || results[i].Headers["Remote-User"] != "immutable_ada" {
			t.Fatalf("expanded outpost identity headers missing: %#v", results[i].Headers)
		}
		if results[i].Headers["Set-Cookie"] != "" || results[i].Headers["Authorization"] != "" {
			t.Fatalf("dangerous headers leaked: %#v", results[i].Headers)
		}
	}
	if coreChecks.Load() != 1 {
		t.Fatalf("singleflight coreChecks = %d, want 1", coreChecks.Load())
	}

	// Subsequent call hits decision cache (still 1 Core check total).
	if _, err := r.CheckOutpostAccess(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if coreChecks.Load() != 1 {
		t.Fatalf("cached coreChecks = %d, want 1", coreChecks.Load())
	}

	// Applying a new configuration version invalidates decision cache immediately.
	cfg2 := cfg
	cfg2.ConfigurationVersion = 2
	cfg2.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, outpostConfigPayload(cfg2)))
	if err := rt.apply(cfg2, "test-key", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.CheckOutpostAccess(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if coreChecks.Load() != 2 {
		t.Fatalf("post-invalidation coreChecks = %d, want 2", coreChecks.Load())
	}
}
