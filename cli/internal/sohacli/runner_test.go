package sohacli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type mcpTestIO struct {
	input    *bytes.Reader
	expected int
	done     chan struct{}
	once     sync.Once
	mu       sync.Mutex
	output   bytes.Buffer
}

func newMCPTestIO(input string, expectedResponses int) *mcpTestIO {
	return &mcpTestIO{
		input:    bytes.NewReader([]byte(input)),
		expected: expectedResponses,
		done:     make(chan struct{}),
	}
}

func (stdio *mcpTestIO) Read(p []byte) (int, error) {
	n, err := stdio.input.Read(p)
	if err != io.EOF {
		return n, err
	}
	select {
	case <-stdio.done:
	case <-time.After(3 * time.Second):
	}
	return 0, io.EOF
}

func (stdio *mcpTestIO) Write(p []byte) (int, error) {
	stdio.mu.Lock()
	defer stdio.mu.Unlock()
	n, err := stdio.output.Write(p)
	if bytes.Count(stdio.output.Bytes(), []byte{'\n'}) >= stdio.expected {
		stdio.once.Do(func() { close(stdio.done) })
	}
	return n, err
}

func (stdio *mcpTestIO) String() string {
	stdio.mu.Lock()
	defer stdio.mu.Unlock()
	return stdio.output.String()
}

func TestRunLoginStoresProfileAndRedactsShow(t *testing.T) {
	ctx := context.Background()
	configPath := filepath.Join(t.TempDir(), "private", "config.json")
	accessToken := "access-token-value-12345"
	refreshToken := "refresh-token-value-9999"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/options":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"protocolVersion":  2,
				"supportedMethods": []string{"password", "device_code"},
			}})
		case "/api/v1/auth/cli/password":
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected method %s", r.Method)
			}
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode login request: %v", err)
			}
			if req["login"] != "ada" || req["password"] != "secret" {
				t.Fatalf("unexpected login payload %#v", req)
			}
			now := time.Now().UTC()
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"user": map[string]any{
						"userId":   "u-1",
						"userName": "Ada",
						"roles":    []string{"developer"},
					},
					"tokens": map[string]any{
						"accessToken":              accessToken,
						"refreshToken":             refreshToken,
						"tokenType":                "Bearer",
						"protocolVersion":          2,
						"credentialKind":           "session",
						"sessionId":                testV2SessionID,
						"expiresAt":                now.Add(time.Hour),
						"refreshExpiresAt":         now.Add(24 * time.Hour),
						"sessionAbsoluteExpiresAt": now.Add(7 * 24 * time.Hour),
					},
				},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	var out bytes.Buffer
	var errOut bytes.Buffer
	code := Run(ctx, []string{
		"login",
		"--method", "password", "--credential-store", "file",
		"--server", server.URL + "/",
		"--login", "ada",
		"--password", "secret",
		"--profile", "dev",
		"--ai-client-id", "codex-local",
		"--ai-client", "Codex",
	}, Runtime{Out: &out, Err: &errOut, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("login returned %d, output %q, stderr %q", code, out.String(), errOut.String())
	}
	if strings.Contains(out.String(), accessToken) || strings.Contains(out.String(), refreshToken) || strings.Contains(out.String(), "secret") {
		t.Fatalf("login output leaked sensitive material: %q", out.String())
	}

	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile, err := hydrateProfile(Runtime{ConfigPath: configPath}, "dev", cfg.Profiles["dev"])
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CurrentProfile != "dev" || profile.ServerURL != server.URL {
		t.Fatalf("unexpected saved profile: %#v", cfg)
	}
	if profile.AccessToken != accessToken || profile.RefreshToken != refreshToken {
		t.Fatalf("token was not stored in local profile")
	}
	if profile.AIClientID != "codex-local" || profile.AIClientName != "Codex" {
		t.Fatalf("AI client context was not stored: %#v", profile)
	}
	assertPrivateTestConfig(t, configPath)

	var showOut bytes.Buffer
	code = Run(ctx, []string{"profile", "show", "dev"}, Runtime{Out: &showOut, Err: &bytes.Buffer{}, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("profile show returned %d", code)
	}
	if strings.Contains(showOut.String(), accessToken) || strings.Contains(showOut.String(), refreshToken) {
		t.Fatalf("profile show leaked full token: %q", showOut.String())
	}
	if !strings.Contains(showOut.String(), "credentialRef") || strings.Contains(showOut.String(), "accessToken") || strings.Contains(showOut.String(), "refreshToken") {
		t.Fatal("profile show must expose credential metadata without loading secret values")
	}
}

func TestRunLoginReadsPasswordFromStdin(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "private", "config.json")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/options":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"protocolVersion":  2,
				"supportedMethods": []string{"password", "device_code"},
			}})
		case "/api/v1/auth/cli/password":
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode login request: %v", err)
			}
			if req["password"] != "secret-from-stdin" {
				t.Fatalf("unexpected password payload %#v", req)
			}
			now := time.Now().UTC()
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"user": map[string]any{
						"userId":   "u-1",
						"userName": "Ada",
					},
					"tokens": map[string]any{
						"accessToken":              "access-token-value-12345",
						"refreshToken":             "refresh-token-value-12345",
						"tokenType":                "Bearer",
						"protocolVersion":          2,
						"credentialKind":           "session",
						"sessionId":                testV2SessionID,
						"expiresAt":                now.Add(time.Hour),
						"refreshExpiresAt":         now.Add(24 * time.Hour),
						"sessionAbsoluteExpiresAt": now.Add(7 * 24 * time.Hour),
					},
				},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	var out bytes.Buffer
	var errOut bytes.Buffer
	code := Run(context.Background(), []string{
		"login",
		"--method", "password", "--credential-store", "file",
		"--server", server.URL,
		"--login", "ada", "--password-stdin",
	}, Runtime{
		In:         strings.NewReader("secret-from-stdin\n"),
		Out:        &out,
		Err:        &errOut,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("login returned %d, stderr %q", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "Password: ") {
		t.Fatal("explicit password-stdin must not emit an interactive prompt")
	}
	if strings.Contains(out.String()+errOut.String(), "secret-from-stdin") {
		t.Fatalf("login output leaked password: stdout=%q stderr=%q", out.String(), errOut.String())
	}
}

func TestHTTPTimeoutDefaultsAndOverrides(t *testing.T) {
	if got := (APIClient{}).httpClient().Timeout; got != defaultHTTPTimeout {
		t.Fatalf("default timeout = %s, want %s", got, defaultHTTPTimeout)
	}
	custom := &http.Client{Timeout: 2 * time.Second}
	if got := (APIClient{Client: custom}).httpClient(); got == custom || got.Timeout != custom.Timeout || got.Transport != custom.Transport {
		t.Fatal("API client must preserve injected transport/timeout without mutating the caller's client")
	}
	overridden := (APIClient{Client: &http.Client{}, Timeout: 5 * time.Second}).httpClient()
	if got := overridden.Timeout; got != 5*time.Second {
		t.Fatalf("override timeout = %s, want 5s", got)
	}
}

func TestResolveRuntimeTimeoutFromFlagAndEnv(t *testing.T) {
	t.Setenv("SOHA_HTTP_TIMEOUT", "250ms")
	args, timeout, err := resolveRuntimeTimeout([]string{"capabilities"}, 0)
	if err != nil {
		t.Fatalf("resolve env timeout: %v", err)
	}
	if timeout != 250*time.Millisecond || strings.Join(args, " ") != "capabilities" {
		t.Fatalf("unexpected env timeout result: args=%#v timeout=%s", args, timeout)
	}

	args, timeout, err = resolveRuntimeTimeout([]string{"capabilities", "--timeout", "1"}, 0)
	if err != nil {
		t.Fatalf("resolve trailing timeout flag: %v", err)
	}
	if timeout != time.Second || strings.Join(args, " ") != "capabilities" {
		t.Fatalf("unexpected trailing timeout result: args=%#v timeout=%s", args, timeout)
	}

	args, timeout, err = resolveRuntimeTimeout([]string{"--timeout=2s", "capabilities"}, 0)
	if err != nil {
		t.Fatalf("resolve leading timeout flag: %v", err)
	}
	if timeout != 2*time.Second || strings.Join(args, " ") != "capabilities" {
		t.Fatalf("unexpected leading timeout result: args=%#v timeout=%s", args, timeout)
	}

	if _, _, err := resolveRuntimeTimeout([]string{"capabilities", "--timeout", "0"}, 0); err == nil {
		t.Fatalf("expected zero timeout to fail")
	}
}

func TestExpiredProfileRefreshesAndPersists(t *testing.T) {
	var refreshCalls int
	var capabilitiesCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/refresh":
			refreshCalls++
			if r.Header.Get("Authorization") != "" {
				t.Fatalf("refresh should not send an Authorization header, got %q", r.Header.Get("Authorization"))
			}
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode refresh request: %v", err)
			}
			if req["refreshToken"] != "refresh-old" || req["refreshRequestId"] == "" {
				t.Fatalf("unexpected refresh token payload %#v", req)
			}
			now := time.Now().UTC()
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"user": map[string]any{
					"userId":   "u-2",
					"userName": "Grace",
				},
				"tokens": map[string]any{
					"accessToken":              "access-new",
					"refreshToken":             "refresh-new",
					"expiresIn":                3600,
					"expiresAt":                now.Add(time.Hour),
					"refreshExpiresAt":         now.Add(24 * time.Hour),
					"sessionAbsoluteExpiresAt": now.Add(7 * 24 * time.Hour),
					"protocolVersion":          2,
					"credentialKind":           "session",
					"sessionId":                testV2SessionID,
					"tokenType":                "Bearer",
				},
			}})
		case "/api/v1/ai-gateway/capabilities":
			capabilitiesCalls++
			if r.Header.Get("Authorization") != "Bearer access-new" {
				t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name":           "soha AI Gateway",
				"permissionKeys": []string{},
				"tools":          []map[string]any{},
				"resources":      []map[string]any{},
				"prompts":        []map[string]any{},
				"skills":         []map[string]any{},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:    server.URL,
		AccessToken:  "access-old",
		RefreshToken: "refresh-old",
		ExpiresAt:    time.Now().Add(-time.Hour),
		UserID:       "u-1",
		UserName:     "Ada",
		AIClientID:   "profile-client",
		AIClientName: "Codex",
		SkillID:      "profile-skill",
		Source:       "profile-source",
	})

	var out bytes.Buffer
	var errOut bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev"}, Runtime{
		Out:        &out,
		Err:        &errOut,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("capabilities returned %d, stderr %q", code, errOut.String())
	}
	if refreshCalls != 1 || capabilitiesCalls != 1 {
		t.Fatalf("unexpected calls: refresh=%d capabilities=%d", refreshCalls, capabilitiesCalls)
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Profiles["dev"].AccessToken != "" || cfg.Profiles["dev"].RefreshToken != "" || cfg.Profiles["dev"].CredentialRef == "" {
		t.Fatal("refreshed credentials must migrate out of plaintext config")
	}
	profile, err := hydrateProfile(Runtime{ConfigPath: configPath}, "dev", cfg.Profiles["dev"])
	if err != nil {
		t.Fatal(err)
	}
	if profile.AccessToken != "access-new" || profile.RefreshToken != "refresh-new" {
		t.Fatalf("profile tokens were not refreshed: %#v", profile)
	}
	if !profile.ExpiresAt.After(time.Now().Add(30 * time.Minute)) {
		t.Fatalf("profile expiry was not updated from expiresIn: %s", profile.ExpiresAt)
	}
	if profile.UserID != "u-2" || profile.UserName != "Grace" {
		t.Fatalf("profile user was not updated: %#v", profile)
	}
	if profile.AIClientID != "profile-client" || profile.Source != "profile-source" {
		t.Fatalf("profile context was not preserved: %#v", profile)
	}
}

func TestUnauthorizedProfileRefreshesRetriesAndPersists(t *testing.T) {
	var refreshCalls int
	var capabilitiesCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/refresh":
			refreshCalls++
			if r.Header.Get("Authorization") != "" {
				t.Fatalf("refresh should not send an Authorization header, got %q", r.Header.Get("Authorization"))
			}
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode refresh request: %v", err)
			}
			if req["refreshToken"] != "refresh-old" || req["refreshRequestId"] == "" {
				t.Fatalf("unexpected refresh token payload %#v", req)
			}
			now := time.Now().UTC()
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"user": map[string]any{
					"userId":   "u-2",
					"userName": "Grace",
				},
				"tokens": map[string]any{
					"accessToken":              "access-new",
					"refreshToken":             "refresh-new",
					"expiresIn":                3600,
					"expiresAt":                now.Add(time.Hour),
					"refreshExpiresAt":         now.Add(24 * time.Hour),
					"sessionAbsoluteExpiresAt": now.Add(7 * 24 * time.Hour),
					"protocolVersion":          2,
					"credentialKind":           "session",
					"sessionId":                testV2SessionID,
					"tokenType":                "Bearer",
				},
			}})
		case "/api/v1/ai-gateway/capabilities":
			capabilitiesCalls++
			switch capabilitiesCalls {
			case 1:
				if r.Header.Get("Authorization") != "Bearer access-old" {
					t.Fatalf("unexpected first Authorization header %q", r.Header.Get("Authorization"))
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"code":"unauthorized","message":"authorization changed, refresh required"}}`))
			case 2:
				if r.Header.Get("Authorization") != "Bearer access-new" {
					t.Fatalf("unexpected retry Authorization header %q", r.Header.Get("Authorization"))
				}
				writeJSON(t, w, map[string]any{"data": map[string]any{
					"name":           "soha AI Gateway",
					"permissionKeys": []string{},
					"tools":          []map[string]any{},
					"resources":      []map[string]any{},
					"prompts":        []map[string]any{},
					"skills":         []map[string]any{},
				}})
			default:
				t.Fatalf("unexpected capabilities call %d", capabilitiesCalls)
			}
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:    server.URL,
		AccessToken:  "access-old",
		RefreshToken: "refresh-old",
		ExpiresAt:    time.Now().Add(time.Hour),
		UserID:       "u-1",
		UserName:     "Ada",
		AIClientID:   "profile-client",
		AIClientName: "Codex",
		SkillID:      "profile-skill",
		Source:       "profile-source",
	})

	var out bytes.Buffer
	var errOut bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev"}, Runtime{
		Out:        &out,
		Err:        &errOut,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("capabilities returned %d, stderr %q", code, errOut.String())
	}
	if refreshCalls != 1 || capabilitiesCalls != 2 {
		t.Fatalf("unexpected calls: refresh=%d capabilities=%d", refreshCalls, capabilitiesCalls)
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Profiles["dev"].AccessToken != "" || cfg.Profiles["dev"].RefreshToken != "" || cfg.Profiles["dev"].CredentialRef == "" {
		t.Fatal("refreshed credentials must migrate out of plaintext config")
	}
	profile, err := hydrateProfile(Runtime{ConfigPath: configPath}, "dev", cfg.Profiles["dev"])
	if err != nil {
		t.Fatal(err)
	}
	if profile.AccessToken != "access-new" || profile.RefreshToken != "refresh-new" {
		t.Fatalf("profile tokens were not refreshed: %#v", profile)
	}
	if !profile.ExpiresAt.After(time.Now().Add(30 * time.Minute)) {
		t.Fatalf("profile expiry was not updated from expiresIn: %s", profile.ExpiresAt)
	}
	if profile.UserID != "u-2" || profile.UserName != "Grace" {
		t.Fatalf("profile user was not updated: %#v", profile)
	}
	if profile.AIClientID != "profile-client" || profile.Source != "profile-source" {
		t.Fatalf("profile context was not preserved: %#v", profile)
	}
}

func TestExpiredProfileWithoutRefreshTokenFailsBeforeRequest(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		t.Fatalf("server should not be called for an expired profile without refresh token")
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:   server.URL,
		AccessToken: "access-old",
		ExpiresAt:   time.Now().Add(-time.Minute),
		UserID:      "u-1",
		UserName:    "Ada",
	})

	var errOut bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev"}, Runtime{
		Out:        &bytes.Buffer{},
		Err:        &errOut,
		ConfigPath: configPath,
	})
	if code == 0 {
		t.Fatalf("expected capabilities to fail")
	}
	if calls != 0 {
		t.Fatalf("server was called %d times", calls)
	}
	for _, want := range []string{"access token expired", "run soha login again"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("stderr missing %q: %q", want, errOut.String())
		}
	}
}

func TestRunContextCommandsDoNotRefreshExpiredProfile(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		t.Fatalf("context commands should not call the server, got %s %s", r.Method, r.URL.Path)
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:    server.URL,
		AccessToken:  "access-old",
		RefreshToken: "refresh-old",
		ExpiresAt:    time.Now().Add(-time.Minute),
		UserID:       "u-1",
		UserName:     "Ada",
	})

	var showOut bytes.Buffer
	var showErr bytes.Buffer
	code := Run(context.Background(), []string{"context", "show", "--profile", "dev"}, Runtime{
		Out:        &showOut,
		Err:        &showErr,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("context show returned %d, stderr %q", code, showErr.String())
	}
	for _, want := range []string{`"profile": "dev"`, `"source": "soha"`, server.URL} {
		if !strings.Contains(showOut.String(), want) {
			t.Fatalf("context show output missing %q: %q", want, showOut.String())
		}
	}

	var setOut bytes.Buffer
	var setErr bytes.Buffer
	code = Run(context.Background(), []string{
		"context", "set",
		"--profile", "dev",
		"--ai-client-id", "local-client",
		"--marketplace", "marketplace.opensoha.com",
		"--marketplace-source-id", "opensoha-official",
	}, Runtime{
		Out:        &setOut,
		Err:        &setErr,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("context set returned %d, stderr %q", code, setErr.String())
	}
	if calls != 0 {
		t.Fatalf("server was called %d times", calls)
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile, err := hydrateProfile(Runtime{ConfigPath: configPath}, "dev", cfg.Profiles["dev"])
	if err != nil {
		t.Fatalf("hydrate profile: %v", err)
	}
	if profile.AccessToken != "access-old" || profile.RefreshToken != "refresh-old" {
		t.Fatalf("context set should not refresh tokens: %#v", profile)
	}
	if profile.AIClientID != "local-client" || profile.Source != "soha" {
		t.Fatalf("context set did not persist local context defaults: %#v", profile)
	}
	if profile.MarketplaceURL != "https://marketplace.opensoha.com" || profile.MarketplaceSourceID != "opensoha-official" {
		t.Fatalf("context set did not persist marketplace defaults: %#v", profile)
	}
}

func TestSOHATokenOverrideIgnoresStoredExpiry(t *testing.T) {
	t.Setenv("SOHA_TOKEN", "override-token")

	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/ai-gateway/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer override-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		writeJSON(t, w, map[string]any{"data": map[string]any{
			"name":           "soha AI Gateway",
			"permissionKeys": []string{},
			"tools":          []map[string]any{},
			"resources":      []map[string]any{},
			"prompts":        []map[string]any{},
			"skills":         []map[string]any{},
		}})
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:   server.URL,
		AccessToken: "access-old",
		ExpiresAt:   time.Now().Add(-time.Minute),
		UserID:      "u-1",
		UserName:    "Ada",
	})

	var errOut bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev"}, Runtime{
		Out:        &bytes.Buffer{},
		Err:        &errOut,
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("capabilities returned %d, stderr %q", code, errOut.String())
	}
	if calls != 1 {
		t.Fatalf("server calls = %d, want 1", calls)
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile, err := hydrateProfile(Runtime{ConfigPath: configPath}, "dev", cfg.Profiles["dev"])
	if err != nil {
		t.Fatalf("hydrate profile: %v", err)
	}
	if profile.AccessToken != "access-old" {
		t.Fatalf("SOHA_TOKEN override should not be persisted: %#v", profile)
	}
}

func TestRunPlatformCapabilitiesUsesClusterCapabilityMatrix(t *testing.T) {
	var platformCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/clusters/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		platformCalls++
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		for header, want := range map[string]string{
			"X-Soha-AI-Client-ID": "client-1",
			"X-Soha-AI-Client":    "Codex",
			"X-Soha-Skill-ID":     "k8s-sre",
			"X-Soha-Source":       "cli-test",
		} {
			if got := r.Header.Get(header); got != want {
				t.Fatalf("%s header = %q, want %q", header, got, want)
			}
		}
		writeJSON(t, w, map[string]any{"items": []map[string]any{
			{
				"key":              "resource.yaml.apply",
				"label":            "YAML apply and delete",
				"category":         "configuration",
				"requiredScopes":   []string{"cluster", "namespace"},
				"riskLevel":        "mutate",
				"requiresApproval": true,
				"docsUrl":          "/operations/agent-runtime",
				"direct":           map[string]any{"status": "available"},
				"agent":            map[string]any{"status": "unsupported", "reason": "YAML apply and delete are not supported for agent-connected clusters yet"},
			},
		}})
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:   server.URL,
		AccessToken: "access-token",
		UserID:      "u-1",
		UserName:    "Ada",
	})

	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"capabilities",
		"--profile", "dev",
		"--domain", "platform",
		"--output", "names",
		"--ai-client-id", "client-1",
		"--ai-client", "Codex",
		"--skill-id", "k8s-sre",
		"--source", "cli-test",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("platform capabilities returned %d", code)
	}
	if platformCalls != 1 {
		t.Fatalf("platform capabilities calls = %d, want 1", platformCalls)
	}
	text := out.String()
	for _, want := range []string{"profile: dev", "capability\tresource.yaml.apply", "mutate", "approval", "scopes=cluster,namespace", "agent=unsupported:YAML apply"} {
		if !strings.Contains(text, want) {
			t.Fatalf("platform capabilities output missing %q in %q", want, text)
		}
	}
}

func TestRunDiagnoseIncludesClusterCapabilityMatrix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/capabilities":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name":           "soha AI Gateway",
				"permissionKeys": []string{"ai.gateway.invoke"},
				"tools":          []map[string]any{},
				"resources":      []map[string]any{},
				"prompts":        []map[string]any{},
				"skills":         []map[string]any{},
			}})
		case "/api/v1/clusters/capabilities":
			writeJSON(t, w, map[string]any{"items": []map[string]any{
				{
					"key":              "pod.exec",
					"label":            "Pod exec and terminal",
					"category":         "workloads",
					"requiredScopes":   []string{"cluster", "namespace", "pod"},
					"riskLevel":        "execute",
					"requiresApproval": true,
					"docsUrl":          "/operations/agent-runtime",
					"direct":           map[string]any{"status": "available"},
					"agent":            map[string]any{"status": "partial", "reason": "non-interactive exec is available through the agent; interactive terminal sessions remain direct-only"},
				},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:   server.URL,
		AccessToken: "access-token",
		UserID:      "u-1",
		UserName:    "Ada",
	})

	var out bytes.Buffer
	code := Run(context.Background(), []string{"diagnose", "--profile", "dev", "--cluster-capability", "pod.exec"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("diagnose returned %d", code)
	}
	text := out.String()
	for _, want := range []string{"clusterCapability: pod.exec", "riskLevel: execute", "requiresApproval: true", "requiredScopes: cluster,namespace,pod", "agentStatus: partial", "interactive terminal sessions remain direct-only"} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnose output missing %q in %q", want, text)
		}
	}
}

func TestRunCloudFleetDiagnosticsConsumesCapabilityMatrix(t *testing.T) {
	var diagnosticsCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cloud/tenants/tenant-1/agent-fleets/fleet-1/diagnostics" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		diagnosticsCalls++
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected method %s", r.Method)
		}
		if r.Header.Get("Authorization") != "Bearer access-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		writeJSON(t, w, map[string]any{"diagnostics": cloudFleetDiagnosticsFixture()})
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:   server.URL,
		AccessToken: "access-token",
		UserID:      "u-1",
		UserName:    "Ada",
	})

	var out bytes.Buffer
	code := Run(context.Background(), []string{"cloud", "fleet", "diagnostics", "--profile", "dev", "--tenant-id", "tenant-1", "--fleet-id", "fleet-1"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("cloud fleet diagnostics returned %d", code)
	}
	for _, want := range []string{
		"profile: dev",
		"tenant: tenant-1",
		"fleet: fleet-1",
		"status: degraded",
		"clusters: total=2 available=1 degraded=1 unknown=0",
		"capabilities: available=11 partial=1 unsupported=1",
		"gap\thelm.releases\tmissing=cluster-2",
		"cluster\tcluster-2\tdegraded",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("cloud diagnostics output missing %q in %q", want, out.String())
		}
	}

	var jsonOut bytes.Buffer
	code = Run(context.Background(), []string{"cloud", "fleet", "diagnostics", "--profile", "dev", "--tenant-id", "tenant-1", "--fleet-id", "fleet-1", "--output", "json"}, Runtime{
		Out:        &jsonOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("cloud fleet diagnostics json returned %d", code)
	}
	var decoded CloudFleetCapabilityDiagnostics
	if err := json.Unmarshal(jsonOut.Bytes(), &decoded); err != nil {
		t.Fatalf("decode cloud diagnostics JSON: %v\n%s", err, jsonOut.String())
	}
	if decoded.FleetID != "fleet-1" || decoded.Status != "degraded" || len(decoded.CapabilityGaps) != 3 {
		t.Fatalf("unexpected cloud diagnostics JSON: %#v", decoded)
	}
	if diagnosticsCalls != 2 {
		t.Fatalf("diagnostics calls = %d, want 2", diagnosticsCalls)
	}
}

func TestRunVersionOutputsBuildInfo(t *testing.T) {
	oldVersion, oldCommit, oldDate := version, commit, date
	version, commit, date = "1.2.3", "abc1234", "2026-06-09T00:00:00Z"
	defer func() {
		version, commit, date = oldVersion, oldCommit, oldDate
	}()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"version", "--json"}, Runtime{Out: &out, Err: &bytes.Buffer{}})
	if code != 0 {
		t.Fatalf("version returned %d", code)
	}
	var got VersionInfo
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode version JSON: %v\n%s", err, out.String())
	}
	if got.Version != "1.2.3" || got.Commit != "abc1234" || got.Date != "2026-06-09T00:00:00Z" || got.GoOS == "" || got.GoArch == "" {
		t.Fatalf("unexpected version info: %#v", got)
	}
}

func TestRunHelpUsesStdoutAndExitZero(t *testing.T) {
	tests := [][]string{
		{"--help"},
		{"capabilities", "--help"},
		{"plugin", "--help"},
		{"plugin", "search", "--help"},
		{"version", "--help"},
	}
	for _, args := range tests {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var out bytes.Buffer
			var errOut bytes.Buffer
			code := Run(context.Background(), args, Runtime{Out: &out, Err: &errOut})
			if code != 0 {
				t.Fatalf("%v returned %d", args, code)
			}
			if out.Len() == 0 {
				t.Fatalf("%v wrote no help output", args)
			}
			if errOut.Len() != 0 {
				t.Fatalf("%v wrote help to stderr: %q", args, errOut.String())
			}
		})
	}
}

func TestAPIClientHTTPErrorPaths(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name:   "401 wrapped error",
			status: http.StatusUnauthorized,
			body:   `{"error":{"code":"unauthorized","message":"login required"}}`,
			want:   "unauthorized: login required",
		},
		{
			name:   "403 top-level message",
			status: http.StatusForbidden,
			body:   `{"code":"forbidden","message":"permission denied"}`,
			want:   "forbidden: permission denied",
		},
		{
			name:   "429 plain text",
			status: http.StatusTooManyRequests,
			body:   "slow down",
			want:   "slow down",
		},
		{
			name:   "5xx empty body",
			status: http.StatusInternalServerError,
			body:   "",
			want:   "500 Internal Server Error",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			_, err := (APIClient{ServerURL: server.URL, Token: "token"}).Capabilities(context.Background(), nil)
			if err == nil {
				t.Fatalf("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestRunRedactsBackendErrorOnStderr(t *testing.T) {
	const secret = "backend-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"message":"Authorization=Bearer ` + secret + `"}}`))
	}))
	defer server.Close()

	var stderr bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev"}, Runtime{
		Out:        &bytes.Buffer{},
		Err:        &stderr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 1 {
		t.Fatalf("Run() code = %d, stderr = %q", code, stderr.String())
	}
	if strings.Contains(stderr.String(), secret) || !strings.Contains(stderr.String(), "[REDACTED]") {
		t.Fatalf("stderr did not redact backend error: %q", stderr.String())
	}
}

func TestAPIClientDecodeTimeoutAndEmptyResponseErrors(t *testing.T) {
	for _, test := range []struct {
		name      string
		size      int
		decode    bool
		wantError bool
	}{
		{name: "response at limit", size: 10 << 20, decode: true},
		{name: "oversized decoded response", size: (10 << 20) + 1, decode: true, wantError: true},
		{name: "oversized ignored response", size: (10 << 20) + 1, wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{}` + strings.Repeat(" ", test.size-2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			var out any
			var destination any
			if test.decode {
				destination = &out
			}
			err := (APIClient{ServerURL: server.URL}).doJSON(t.Context(), http.MethodGet, "/test", "", nil, nil, destination)
			if test.wantError {
				if err == nil || !strings.Contains(err.Error(), "response exceeds size limit") {
					t.Fatalf("expected response size error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("response at limit failed: %v", err)
			}
		})
	}

	for _, test := range []struct {
		name   string
		status int
	}{
		{name: "oversized unauthorized response", status: http.StatusUnauthorized},
		{name: "oversized rate limited response", status: http.StatusTooManyRequests},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "7")
				if test.status == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, `{"error":{"code":"upstream_error","message":"large upstream failure"}}`+strings.Repeat(" ", 10<<20))
			}))
			defer server.Close()
			err := (APIClient{ServerURL: server.URL}).doJSON(t.Context(), http.MethodGet, "/test", "", nil, nil, nil)
			status, ok := err.(*httpStatusError)
			if !ok || status.StatusCode != test.status || status.RetryAfter != 7 || status.AuthRejected != (test.status == http.StatusUnauthorized) {
				t.Fatalf("expected preserved HTTP status and headers, got %#v", err)
			}
			if status.Code != "" || strings.Contains(status.Message, "large upstream failure") {
				t.Fatalf("oversized error body was decoded: %#v", status)
			}
		})
	}

	t.Run("bad JSON", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":`))
		}))
		defer server.Close()

		_, err := (APIClient{ServerURL: server.URL}).Capabilities(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "decode response") {
			t.Fatalf("expected decode response error, got %v", err)
		}
	})

	t.Run("empty response", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		_, err := (APIClient{ServerURL: server.URL}).Capabilities(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "returned empty response") {
			t.Fatalf("expected empty response error, got %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"name":"late"}}`))
		}))
		defer server.Close()

		_, err := (APIClient{ServerURL: server.URL, Timeout: 20 * time.Millisecond}).Capabilities(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "request failed") {
			t.Fatalf("expected timeout request failure, got %v", err)
		}
	})
}

func TestRunCapabilitiesNamesSendsGatewayHeaders(t *testing.T) {
	ctx := context.Background()
	var sawCapabilities bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ai-gateway/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		sawCapabilities = true
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Soha-AI-Client-ID") != "override-client" {
			t.Fatalf("unexpected AI client id header %q", r.Header.Get("X-Soha-AI-Client-ID"))
		}
		if r.Header.Get("X-Soha-AI-Client") != "Codex" {
			t.Fatalf("unexpected AI client header %q", r.Header.Get("X-Soha-AI-Client"))
		}
		if r.Header.Get("X-Soha-Skill-ID") != "skill-override" {
			t.Fatalf("unexpected skill header %q", r.Header.Get("X-Soha-Skill-ID"))
		}
		if r.Header.Get("X-Soha-Source") != "profile-source" {
			t.Fatalf("unexpected source header %q", r.Header.Get("X-Soha-Source"))
		}
		writeJSON(t, w, map[string]any{
			"data": map[string]any{
				"name":           "soha AI Gateway",
				"version":        "v1alpha1",
				"permissionKeys": []string{"ai.gateway.view"},
				"tools": []map[string]any{{
					"name":             "delivery.applications.list",
					"description":      "List delivery applications",
					"riskLevel":        "read",
					"requiresApproval": false,
				}},
				"resources": []map[string]any{{"name": "delivery.applications"}},
				"prompts":   []map[string]any{{"name": "delivery.release.diagnose"}},
				"skills":    []map[string]any{{"id": "delivery-developer", "name": "Developer Delivery", "category": "delivery"}},
			},
		})
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	var out bytes.Buffer
	code := Run(ctx, []string{
		"capabilities",
		"--profile", "dev",
		"--output", "names",
		"--ai-client-id", "override-client",
		"--skill-id", "skill-override",
	}, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("capabilities returned %d", code)
	}
	if !sawCapabilities {
		t.Fatalf("capabilities endpoint was not called")
	}
	text := out.String()
	for _, want := range []string{
		"profile: dev",
		"tool\tdelivery.applications.list\tread\tdirect",
		"resource\tdelivery.applications",
		"prompt\tdelivery.release.diagnose",
		"skill\tdelivery-developer\tDeveloper Delivery",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("capabilities output missing %q in %q", want, text)
		}
	}
}

func TestRunCapabilitiesJSONFlag(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ai-gateway/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		writeJSON(t, w, map[string]any{
			"data": map[string]any{
				"name":           "soha AI Gateway",
				"version":        "v1alpha1",
				"permissionKeys": []string{"ai.gateway.view"},
				"tools":          []map[string]any{{"name": "k8s.pods.list", "riskLevel": "read"}},
			},
		})
	}))
	defer server.Close()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev", "--json"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("capabilities --json returned %d", code)
	}
	var manifest Manifest
	if err := json.Unmarshal(out.Bytes(), &manifest); err != nil {
		t.Fatalf("expected JSON manifest: %v\n%s", err, out.String())
	}
	if len(manifest.Tools) != 1 || manifest.Tools[0].Name != "k8s.pods.list" {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}

	var yamlOut bytes.Buffer
	code = Run(context.Background(), []string{"capabilities", "--profile", "dev", "--output", "yaml"}, Runtime{
		Out:        &yamlOut,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("capabilities --output yaml returned %d", code)
	}
	for _, want := range []string{"name:", "tools:", "name: k8s.pods.list", "permissionKeys:"} {
		if !strings.Contains(yamlOut.String(), want) {
			t.Fatalf("capabilities YAML output missing %q in %s", want, yamlOut.String())
		}
	}
}

func TestRunCapabilitiesInputsOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ai-gateway/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		writeJSON(t, w, map[string]any{
			"data": map[string]any{
				"name":           "soha AI Gateway",
				"version":        "v1alpha1",
				"permissionKeys": []string{"ai.gateway.view"},
				"tools": []map[string]any{
					{
						"name": "k8s.pods.logs",
						"inputSchema": map[string]any{
							"type":     "object",
							"required": []any{"podName", "clusterId", "namespace"},
							"properties": map[string]any{
								"tailLines": map[string]any{"type": "integer"},
								"clusterId": map[string]any{"type": "string"},
								"namespace": map[string]any{"type": "string"},
								"podName":   map[string]any{"type": "string"},
								"previous":  map[string]any{"type": "boolean"},
							},
						},
						"outputSchema": map[string]any{
							"type":     "object",
							"required": []any{"lines"},
							"properties": map[string]any{
								"lines":   map[string]any{"type": "array"},
								"podName": map[string]any{"type": "string"},
							},
						},
					},
					{
						"name": "delivery.applications.list",
					},
				},
			},
		})
	}))
	defer server.Close()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"capabilities", "--profile", "dev", "--output", "inputs"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("capabilities --output inputs returned %d", code)
	}
	text := out.String()
	for _, want := range []string{
		"profile: dev",
		"tool\tk8s.pods.logs\trequired=clusterId,namespace,podName\tfields=clusterId,namespace,podName,previous,tailLines\toutputRequired=lines\toutputFields=lines,podName",
		"tool\tdelivery.applications.list\trequired=\tfields=\toutputRequired=\toutputFields=",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("capabilities inputs output missing %q in %q", want, text)
		}
	}
}

func TestRunToolCallReadsInputFileAndRedactsOutput(t *testing.T) {
	inputFile := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(inputFile, []byte(`{"clusterId":"cluster-a","password":"secret"}`), 0o600); err != nil {
		t.Fatalf("write input: %v", err)
	}
	var invoked bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/capabilities":
			writeJSON(t, w, map[string]any{"data": map[string]any{"tools": []map[string]any{{"name": "k8s.pods.list", "riskLevel": "read"}}}})
			return
		case "/api/v1/ai-gateway/tools/k8s.pods.list/invoke":
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		invoked = true
		var req map[string]map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req["input"]["clusterId"] != "cluster-a" {
			t.Fatalf("unexpected tool input %#v", req)
		}
		writeJSON(t, w, map[string]any{"data": map[string]any{
			"toolName": "k8s.pods.list",
			"result":   "success",
			"output":   map[string]any{"message": "password=supersecret"},
		}})
	}))
	defer server.Close()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"tool", "call", "k8s.pods.list", "--profile", "dev", "--input", inputFile}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("tool call returned %d", code)
	}
	if !invoked {
		t.Fatalf("tool invoke endpoint was not called")
	}
	if strings.Contains(out.String(), "supersecret") {
		t.Fatalf("tool output leaked sensitive value: %s", out.String())
	}
}

func TestRunToolCallSupportsOperationalPlanAndTrigger(t *testing.T) {
	var invoked int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/capabilities":
			writeJSON(t, w, map[string]any{"data": map[string]any{"tools": []map[string]any{
				{"name": "virtualization.vms.create.plan", "riskLevel": "analyze"},
				{"name": "docker.projects.deploy.trigger", "riskLevel": "execute", "requiresApproval": true},
			}}})
		case "/api/v1/ai-gateway/tools/docker.projects.deploy.trigger/invoke":
			invoked++
			var req map[string]map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode request: %v", err)
			}
			if req["input"]["idempotencyKey"] != "demo-deploy-1" || req["input"]["projectId"] != "project-1" {
				t.Fatalf("unexpected trigger input %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"toolName": "docker.projects.deploy.trigger",
				"result":   "pending_approval",
				"output":   map[string]any{"operationId": "op-1"},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	var preview bytes.Buffer
	code := Run(context.Background(), []string{
		"tool", "call", "virtualization.vms.create.plan", "--profile", "dev", "--preview",
		"--input-json", `{"connectionId":"conn-1","cloudInit":"password=supersecret"}`,
	}, Runtime{Out: &preview, Err: &bytes.Buffer{}, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("operational plan preview returned %d", code)
	}
	if invoked != 0 || strings.Contains(preview.String(), "supersecret") || !strings.Contains(preview.String(), "[REDACTED]") {
		t.Fatalf("preview invoked or leaked sensitive input: %s", preview.String())
	}

	var out bytes.Buffer
	code = Run(context.Background(), []string{
		"tool", "call", "docker.projects.deploy.trigger", "--profile", "dev", "--yes",
		"--input-json", `{"projectId":"project-1","idempotencyKey":"demo-deploy-1"}`,
	}, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("operational trigger returned %d", code)
	}
	if invoked != 1 || !strings.Contains(out.String(), "pending_approval") || !strings.Contains(out.String(), "op-1") {
		t.Fatalf("unexpected operational trigger result: %s", out.String())
	}
}

func TestRunResourceReadAndPromptGetProxyGatewayAPI(t *testing.T) {
	var resourceCalled bool
	var promptCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Soha-Source") != "profile-source" {
			t.Fatalf("unexpected source header %q", r.Header.Get("X-Soha-Source"))
		}
		switch r.URL.Path {
		case "/api/v1/ai-gateway/resources/read":
			resourceCalled = true
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode resource request: %v", err)
			}
			if req["uri"] != "soha://delivery/applications" {
				t.Fatalf("unexpected resource uri %#v", req)
			}
			contextValues, _ := req["context"].(map[string]any)
			if contextValues["applicationId"] != "app-1" {
				t.Fatalf("unexpected resource context %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name":     "soha://delivery/applications",
				"uri":      "soha://delivery/applications",
				"mimeType": "application/json",
				"text":     `{"summary":"token=secret"}`,
			}})
		case "/api/v1/ai-gateway/prompts/get":
			promptCalled = true
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode prompt request: %v", err)
			}
			if req["name"] != "soha.delivery.plan_release" {
				t.Fatalf("unexpected prompt name %#v", req)
			}
			arguments, _ := req["arguments"].(map[string]any)
			contextValues, _ := req["context"].(map[string]any)
			if arguments["applicationId"] != "app-1" || contextValues["environmentId"] != "dev" {
				t.Fatalf("unexpected prompt payload %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name":        "soha.delivery.plan_release",
				"description": "Plan release",
				"messages": []map[string]any{{
					"role":    "user",
					"content": "plan release token=secret",
				}},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	var resourceOut bytes.Buffer
	code := Run(context.Background(), []string{"resource", "read", "soha://delivery/applications", "--profile", "dev", "--context-json", `{"applicationId":"app-1"}`}, Runtime{
		Out:        &resourceOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("resource read returned %d", code)
	}
	if !resourceCalled {
		t.Fatalf("resource read endpoint was not called")
	}
	if strings.Contains(resourceOut.String(), "secret") {
		t.Fatalf("resource output leaked sensitive value: %s", resourceOut.String())
	}

	var promptOut bytes.Buffer
	code = Run(context.Background(), []string{"prompt", "get", "soha.delivery.plan_release", "--profile", "dev", "--arguments-json", `{"applicationId":"app-1"}`, "--context-json", `{"environmentId":"dev"}`}, Runtime{
		Out:        &promptOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("prompt get returned %d", code)
	}
	if !promptCalled {
		t.Fatalf("prompt get endpoint was not called")
	}
	if strings.Contains(promptOut.String(), "secret") {
		t.Fatalf("prompt output leaked sensitive value: %s", promptOut.String())
	}
	if !strings.Contains(promptOut.String(), "soha.delivery.plan_release") {
		t.Fatalf("prompt output missing prompt name: %s", promptOut.String())
	}
}

func TestRunTokenAndServiceAccountCommands(t *testing.T) {
	paths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths[r.Method+" "+r.URL.Path]++
		switch r.URL.Path {
		case "/api/v1/ai-gateway/personal-access-tokens":
			switch r.Method {
			case http.MethodGet:
				writeJSON(t, w, map[string]any{"items": []map[string]any{{"id": "pat-1", "name": "local", "tokenPrefix": "soha_pat_abc"}}})
			case http.MethodPost:
				var req map[string]any
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatalf("decode token create: %v", err)
				}
				if req["name"] != "local" {
					t.Fatalf("unexpected token create payload %#v", req)
				}
				writeJSON(t, w, map[string]any{"data": map[string]any{
					"token": map[string]any{"id": "pat-2", "name": "local", "tokenPrefix": "soha_pat_def"},
					"value": "soha_pat_plain_once",
				}})
			default:
				t.Fatalf("unexpected token method %s", r.Method)
			}
		case "/api/v1/ai-gateway/personal-access-tokens/pat-1/revoke":
			writeJSON(t, w, map[string]any{"status": "ok"})
		case "/api/v1/ai-gateway/service-accounts":
			switch r.Method {
			case http.MethodGet:
				writeJSON(t, w, map[string]any{"items": []map[string]any{{"id": "sa-1", "name": "ci", "status": "active"}}})
			case http.MethodPost:
				writeJSON(t, w, map[string]any{"data": map[string]any{"id": "sa-2", "name": "ci", "status": "active"}})
			default:
				t.Fatalf("unexpected service account method %s", r.Method)
			}
		case "/api/v1/ai-gateway/service-account-tokens":
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":               "sat-1",
				"serviceAccountId": "sa-2",
				"name":             "runner",
				"tokenPrefix":      "soha_sat_abc",
				"permissionKeys":   []string{"ai.gateway.invoke"},
			}}})
		case "/api/v1/ai-gateway/service-accounts/sa-2/tokens":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"token": map[string]any{"id": "sat-1", "serviceAccountId": "sa-2", "name": "runner", "tokenPrefix": "soha_sat_abc"},
				"value": "soha_sat_plain_once",
			}})
		case "/api/v1/ai-gateway/service-account-tokens/sat-1/revoke":
			writeJSON(t, w, map[string]any{"status": "ok"})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	commands := [][]string{
		{"token", "list", "--profile", "dev"},
		{"token", "create", "--profile", "dev", "--name", "local", "--permission-keys", "ai.gateway.view"},
		{"token", "revoke", "--profile", "dev", "pat-1"},
		{"service-account", "list", "--profile", "dev"},
		{"service-account", "create", "--profile", "dev", "--name", "ci", "--role-ids", "operator"},
		{"service-account", "token-list", "--profile", "dev"},
		{"service-account", "token-create", "--profile", "dev", "--service-account-id", "sa-2", "--name", "runner"},
		{"service-account", "token-revoke", "--profile", "dev", "sat-1"},
	}
	for _, args := range commands {
		var out bytes.Buffer
		code := Run(context.Background(), args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
		if code != 0 {
			t.Fatalf("%v returned %d", args, code)
		}
	}

	yamlCommands := []struct {
		args []string
		want string
	}{
		{[]string{"token", "list", "--profile", "dev", "--output", "yaml"}, "id: pat-1"},
		{[]string{"service-account", "list", "--profile", "dev", "--output", "yaml"}, "id: sa-1"},
		{[]string{"service-account", "token-list", "--profile", "dev", "--output", "yaml"}, "serviceAccountId: sa-2"},
	}
	for _, tc := range yamlCommands {
		var out bytes.Buffer
		code := Run(context.Background(), tc.args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
		if code != 0 {
			t.Fatalf("%v returned %d", tc.args, code)
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v YAML output missing %q in %s", tc.args, tc.want, out.String())
		}
		if strings.Contains(out.String(), "plain_once") || strings.Contains(out.String(), "secret") {
			t.Fatalf("%v YAML output leaked sensitive value: %s", tc.args, out.String())
		}
	}

	if paths["GET /api/v1/ai-gateway/personal-access-tokens"] != 2 ||
		paths["POST /api/v1/ai-gateway/personal-access-tokens"] != 1 ||
		paths["POST /api/v1/ai-gateway/personal-access-tokens/pat-1/revoke"] != 1 ||
		paths["GET /api/v1/ai-gateway/service-accounts"] != 2 ||
		paths["POST /api/v1/ai-gateway/service-accounts"] != 1 ||
		paths["GET /api/v1/ai-gateway/service-account-tokens"] != 2 ||
		paths["POST /api/v1/ai-gateway/service-accounts/sa-2/tokens"] != 1 ||
		paths["POST /api/v1/ai-gateway/service-account-tokens/sat-1/revoke"] != 1 {
		t.Fatalf("unexpected calls: %#v", paths)
	}
}

func TestRunPluginCommands(t *testing.T) {
	paths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		paths[r.Method+" "+r.URL.Path]++
		switch r.URL.Path {
		case "/api/v1/plugins/marketplace":
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":        "opensoha.k8s-sre-pack",
				"name":      "K8s SRE Pack",
				"version":   "0.1.0",
				"publisher": "opensoha",
				"type":      "skill-pack",
				"source":    "marketplace:opensoha/k8s-sre-pack",
				"manifest":  pluginManifestFixture(),
			}}})
		case "/api/v1/plugins/install":
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode install: %v", err)
			}
			if req["pluginId"] != "opensoha.k8s-sre-pack" {
				t.Fatalf("unexpected install payload %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
		case "/api/v1/plugins/installed":
			writeJSON(t, w, map[string]any{"items": []map[string]any{installedPluginFixture("enabled")}})
		case "/api/v1/plugins/opensoha.k8s-sre-pack/enable":
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
		case "/api/v1/plugins/opensoha.k8s-sre-pack/disable":
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("disabled")})
		case "/api/v1/plugins/opensoha.k8s-sre-pack/config":
			if r.Method != http.MethodPut {
				t.Fatalf("unexpected method for plugin config: %s", r.Method)
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode plugin config: %v", err)
			}
			if _, ok := req["enabled"]; ok {
				t.Fatalf("plugin config should omit enabled unless --enable is provided: %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
		case "/api/v1/plugins/opensoha.k8s-sre-pack":
			if r.Method != http.MethodDelete {
				writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
				return
			}
			writeJSON(t, w, map[string]any{"status": "ok"})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	commands := [][]string{
		{"plugin", "search", "--profile", "dev", "--query", "k8s"},
		{"plugin", "install", "--profile", "dev", "opensoha.k8s-sre-pack", "--enable"},
		{"plugin", "list", "--profile", "dev"},
		{"plugin", "enable", "--profile", "dev", "opensoha.k8s-sre-pack"},
		{"plugin", "disable", "--profile", "dev", "opensoha.k8s-sre-pack"},
		{"plugin", "config", "--profile", "dev", "opensoha.k8s-sre-pack", "--metadata-json", `{"mode":"dry-run"}`},
		{"plugin", "remove", "--profile", "dev", "opensoha.k8s-sre-pack"},
	}
	for _, args := range commands {
		var out bytes.Buffer
		code := Run(context.Background(), args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
		if code != 0 {
			t.Fatalf("%v returned %d with output %q", args, code, out.String())
		}
	}
	if paths["GET /api/v1/plugins/marketplace"] != 1 ||
		paths["POST /api/v1/plugins/install"] != 1 ||
		paths["GET /api/v1/plugins/installed"] != 1 ||
		paths["POST /api/v1/plugins/opensoha.k8s-sre-pack/enable"] != 1 ||
		paths["POST /api/v1/plugins/opensoha.k8s-sre-pack/disable"] != 1 ||
		paths["PUT /api/v1/plugins/opensoha.k8s-sre-pack/config"] != 1 ||
		paths["DELETE /api/v1/plugins/opensoha.k8s-sre-pack"] != 1 {
		t.Fatalf("unexpected plugin calls: %#v", paths)
	}
}

func TestRunPluginRepositoryInstallPreviewConfirm(t *testing.T) {
	const token = "preview-token-secret"
	var previewBodies []map[string]any
	var installBodies []map[string]any
	counts := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		counts[r.Method+" "+r.URL.Path]++
		switch r.URL.Path {
		case "/api/v1/plugins/repository/preview":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode preview: %v", err)
			}
			previewBodies = append(previewBodies, body)
			writeJSON(t, w, map[string]any{"data": pluginRepositoryPreviewFixture(token)})
		case "/api/v1/plugins/repository/install":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode install: %v", err)
			}
			installBodies = append(installBodies, body)
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("installed")})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{
		"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin",
		"--ref", "v1.2.0", "--yes", "--json",
	}, Runtime{Out: &out, Err: &errOut, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("repository install returned %d: stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	jsonText := out.String() + errOut.String()
	if strings.Contains(jsonText, token) || strings.Contains(jsonText, `"previewToken"`) {
		t.Fatalf("repository preview leaked its token: %s", jsonText)
	}
	if strings.ContainsAny(jsonText, "\x1b\u202e") {
		t.Fatalf("repository preview emitted terminal controls: %q", jsonText)
	}
	if len(installBodies) != 1 || len(installBodies[0]) != 1 || installBodies[0]["previewToken"] != token {
		t.Fatalf("install must send only the preview token by default: %#v", installBodies)
	}
	if len(previewBodies) != 1 || previewBodies[0]["repositoryUrl"] != "https://github.com/example/plugin" || previewBodies[0]["ref"] != "v1.2.0" {
		t.Fatalf("unexpected preview request: %#v", previewBodies)
	}

	out.Reset()
	errOut.Reset()
	code = Run(context.Background(), []string{
		"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin",
		"--enable", "--yes",
	}, Runtime{Out: &out, Err: &errOut, ConfigPath: configPath})
	if code != 0 {
		t.Fatalf("enabled repository install returned %d: stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if _, ok := previewBodies[1]["ref"]; ok {
		t.Fatalf("empty ref should be omitted: %#v", previewBodies[1])
	}
	if len(installBodies[1]) != 2 || installBodies[1]["enable"] != true || installBodies[1]["previewToken"] != token {
		t.Fatalf("explicit --enable must be the only extra install field: %#v", installBodies[1])
	}
	if strings.Contains(out.String()+errOut.String(), token) {
		t.Fatalf("human repository output leaked its token")
	}
	if strings.ContainsAny(out.String()+errOut.String(), "\x1b\u202e") {
		t.Fatalf("human repository preview emitted terminal controls")
	}
}

func TestRunPluginRepositoryNoLegacyFallback(t *testing.T) {
	t.Run("missing-resource-is-not-an-unsupported-endpoint", func(t *testing.T) {
		missing := &httpStatusError{StatusCode: http.StatusNotFound, Code: "not_found"}
		if got := repositoryPluginEndpointError(missing); got != missing {
			t.Fatalf("missing repository resource was treated as an unsupported endpoint: %v", got)
		}
	})

	t.Run("preview-unavailable", func(t *testing.T) {
		counts := map[string]int{}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			counts[r.Method+" "+r.URL.Path]++
			http.Error(w, "not found", http.StatusNotFound)
		}))
		defer server.Close()
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{
			"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "--yes", "--json",
		}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
		if code == 0 || !strings.Contains(errOut.String(), "no legacy fallback") {
			t.Fatalf("unavailable preview should fail without fallback: code=%d stderr=%s", code, errOut.String())
		}
		if counts["POST /api/v1/plugins/repository/preview"] != 1 || counts["POST /api/v1/plugins/install"] != 0 || counts["POST /api/v1/plugins/repository/install"] != 0 {
			t.Fatalf("unexpected calls after preview failure: %#v", counts)
		}
	})

	t.Run("install-unavailable", func(t *testing.T) {
		counts := map[string]int{}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			counts[r.Method+" "+r.URL.Path]++
			switch r.URL.Path {
			case "/api/v1/plugins/repository/preview":
				writeJSON(t, w, map[string]any{"data": pluginRepositoryPreviewFixture("preview-token")})
			default:
				http.Error(w, "not found", http.StatusNotFound)
			}
		}))
		defer server.Close()
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{
			"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "--yes", "--json",
		}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
		if code == 0 || !strings.Contains(errOut.String(), "no legacy fallback") {
			t.Fatalf("unavailable confirm should fail without fallback: code=%d stderr=%s", code, errOut.String())
		}
		if counts["POST /api/v1/plugins/repository/preview"] != 1 || counts["POST /api/v1/plugins/repository/install"] != 1 || counts["POST /api/v1/plugins/install"] != 0 {
			t.Fatalf("unexpected calls after confirm failure: %#v", counts)
		}
	})

	t.Run("server-error-does-not-echo-token", func(t *testing.T) {
		const token = "preview-token-secret"
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/plugins/repository/preview":
				writeJSON(t, w, map[string]any{"data": pluginRepositoryPreviewFixture(token)})
			case "/api/v1/plugins/repository/install":
				http.Error(w, `{"error":"rejected preview-token-secret"}`, http.StatusConflict)
			default:
				t.Fatalf("unexpected path %s", r.URL.Path)
			}
		}))
		defer server.Close()
		var out, errOut bytes.Buffer
		code := Run(context.Background(), []string{
			"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "--yes", "--json",
		}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
		if code == 0 || strings.Contains(out.String()+errOut.String(), token) {
			t.Fatalf("server token echo was not redacted: code=%d stdout=%s stderr=%s", code, out.String(), errOut.String())
		}
	})
}

func TestRunPluginRepositoryConfirmationRequiredBeforeWrite(t *testing.T) {
	installs := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/plugins/repository/preview":
			writeJSON(t, w, map[string]any{"data": pluginRepositoryPreviewFixture("preview-token")})
		case "/api/v1/plugins/repository/install":
			installs++
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("installed")})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{
		"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin",
	}, Runtime{In: bytes.NewReader(nil), Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
	if code == 0 || !strings.Contains(errOut.String(), "--yes") {
		t.Fatalf("non-interactive preview should stop before write: code=%d stderr=%s", code, errOut.String())
	}
	if installs != 0 {
		t.Fatalf("unconfirmed repository install wrote %d times", installs)
	}
}

func TestRunPluginRepositoryFlagsRejectAmbiguousSource(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Error(w, "unexpected", http.StatusInternalServerError)
	}))
	defer server.Close()
	configPath := writeTestConfig(t, server.URL)
	for _, args := range [][]string{
		{"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "--source", "other", "--yes"},
		{"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "--manifest", "plugin.json", "--yes"},
		{"plugin", "install", "--profile", "dev", "--repository", "https://github.com/example/plugin", "plugin-id", "--yes"},
		{"plugin", "upgrade", "--profile", "dev", "--repository", "--version", "1.0.0", "plugin-id", "--yes"},
		{"plugin", "install", "--profile", "dev", "--yes", "plugin-id"},
	} {
		var out bytes.Buffer
		if code := Run(context.Background(), args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath}); code == 0 {
			t.Fatalf("%v accepted ambiguous repository source flags", args)
		}
	}
	if requests != 0 {
		t.Fatalf("ambiguous repository flags made %d HTTP requests", requests)
	}
}

func TestRunPluginRepositoryUpgradeUsesStoredSourceAndPermissions(t *testing.T) {
	const token = "upgrade-preview-token"
	upgrades := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/plugins/example.plugin":
			installed := installedPluginFixture("installed")
			installed["requestedPermissions"] = map[string]any{
				"required": []string{"ai.gateway.view"},
				"domain":   []string{"workspace.resource.view"},
			}
			installed["sourceInfo"] = map[string]any{
				"kind":            "github-repo",
				"canonicalSource": "https://github.com/example/plugin",
				"commitSha":       strings.Repeat("a", 40),
				"official":        false,
				"pinnedRef":       "v1.0.0",
			}
			writeJSON(t, w, map[string]any{"data": installed})
		case "/api/v1/plugins/repository/preview":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode preview: %v", err)
			}
			if body["repositoryUrl"] != "https://github.com/example/plugin" || body["ref"] != nil {
				t.Fatalf("upgrade must preview the stored source: %#v", body)
			}
			preview := pluginRepositoryPreviewFixture(token)
			manifest, ok := preview["manifest"].(map[string]any)
			if !ok {
				t.Error("preview fixture is missing a manifest")
				return
			}
			manifest["id"] = "example.plugin"
			manifest["permissions"] = map[string]any{
				"required": []string{"ai.gateway.view", "ai.gateway.invoke"},
				"domain":   []string{"workspace.resource.view", "workspace.resource.write"},
			}
			writeJSON(t, w, map[string]any{"data": preview})
		case "/api/v1/plugins/example.plugin/repository/upgrade":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode upgrade: %v", err)
			}
			if body["previewToken"] != token || body["confirmPermissionIncrease"] != true {
				t.Fatalf("unexpected repository upgrade body: %#v", body)
			}
			upgrades++
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
		case "/api/v1/plugins/example.plugin/upgrade":
			t.Fatalf("repository upgrade fell back to the legacy route")
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{
		"plugin", "upgrade", "--profile", "dev", "--repository", "--yes", "--confirm-permission-increase", "--json", "example.plugin",
	}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
	if code != 0 {
		t.Fatalf("repository upgrade returned %d: stdout=%s stderr=%s", code, out.String(), errOut.String())
	}
	if upgrades != 1 || strings.Contains(out.String()+errOut.String(), token) {
		t.Fatalf("unexpected upgrade result: calls=%d stdout=%s stderr=%s", upgrades, out.String(), errOut.String())
	}
	for _, want := range []string{"ai.gateway.invoke", "workspace.resource.write"} {
		if !strings.Contains(errOut.String(), want) {
			t.Fatalf("upgrade review did not show added permission %q: %s", want, errOut.String())
		}
	}

	upgrades = 0
	out.Reset()
	errOut.Reset()
	code = Run(context.Background(), []string{
		"plugin", "upgrade", "--profile", "dev", "--repository", "--yes", "example.plugin",
	}, Runtime{Out: &out, Err: &errOut, ConfigPath: writeTestConfig(t, server.URL)})
	if code == 0 || !strings.Contains(errOut.String(), "--confirm-permission-increase") {
		t.Fatalf("unacknowledged permissions should stop before write: code=%d stderr=%s", code, errOut.String())
	}
	if upgrades != 0 {
		t.Fatalf("unacknowledged repository upgrade wrote %d times", upgrades)
	}
}

func pluginRepositoryPreviewFixture(token string) map[string]any {
	manifest := pluginManifestFixture()
	manifest["description"] = "safe\x1b[2Jdescription\u202e"
	return map[string]any{
		"manifest": manifest,
		"sourceInfo": map[string]any{
			"kind":                "github-repo",
			"canonicalSource":     "https://github.com/example/plugin",
			"commitSha":           strings.Repeat("a", 40),
			"rawManifestChecksum": "sha256:" + strings.Repeat("b", 64),
			"official":            false,
			"pinnedRef":           "v1.2.0",
		},
		"checksumStatus":  "computed",
		"signatureStatus": "unverified",
		"previewToken":    token,
		"expiresAt":       "2026-11-21T12:00:00Z",
	}
}

func TestRunPluginMarketplaceSourceFlags(t *testing.T) {
	var searchQuery url.Values
	var showQuery url.Values
	var installPayload map[string]any
	var upgradePayload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v1/plugins/marketplace":
			searchQuery = r.URL.Query()
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":        "opensoha.k8s-sre-pack",
				"name":      "K8s SRE Pack",
				"version":   "0.1.0",
				"publisher": "opensoha",
				"type":      "skill-pack",
				"source":    "marketplace:opensoha/k8s-sre-pack",
				"manifest":  pluginManifestFixture(),
			}}})
		case "/api/v1/plugins/marketplace/opensoha.k8s-sre-pack":
			showQuery = r.URL.Query()
			writeJSON(t, w, map[string]any{"data": sensitiveMarketplacePluginFixture()})
		case "/api/v1/plugins/install":
			if err := json.NewDecoder(r.Body).Decode(&installPayload); err != nil {
				t.Fatalf("decode install: %v", err)
			}
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("installed")})
		case "/api/v1/plugins/opensoha.k8s-sre-pack/upgrade":
			if err := json.NewDecoder(r.Body).Decode(&upgradePayload); err != nil {
				t.Fatalf("decode upgrade: %v", err)
			}
			writeJSON(t, w, map[string]any{"data": installedPluginFixture("enabled")})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:           server.URL,
		AccessToken:         "profile-token",
		UserID:              "u-1",
		UserName:            "Ada",
		AIClientID:          "profile-client",
		AIClientName:        "Codex",
		SkillID:             "profile-skill",
		Source:              "profile-source",
		MarketplaceURL:      "https://profile.market.example/catalog",
		MarketplaceSourceID: "profile-source-id",
	})
	commands := [][]string{
		{"plugin", "search", "--profile", "dev", "--query", "k8s"},
		{"plugin", "show", "--profile", "dev", "--marketplace", "https://flag.market.example/catalog", "--source-id", "flag-source", "--version", "0.2.0", "opensoha.k8s-sre-pack"},
		{"plugin", "install", "--profile", "dev", "--version", "0.1.0", "opensoha.k8s-sre-pack"},
		{"plugin", "upgrade", "--profile", "dev", "--marketplace", "https://flag.market.example/catalog", "--source-id", "flag-source", "--version", "0.2.0", "opensoha.k8s-sre-pack"},
	}
	for _, args := range commands {
		var out bytes.Buffer
		code := Run(context.Background(), args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
		if code != 0 {
			t.Fatalf("%v returned %d with output %q", args, code, out.String())
		}
	}

	if searchQuery.Get("marketplaceUrl") != "https://profile.market.example/catalog" ||
		searchQuery.Get("sourceId") != "profile-source-id" ||
		searchQuery.Get("q") != "k8s" {
		t.Fatalf("unexpected marketplace search query: %s", searchQuery.Encode())
	}
	if showQuery.Get("marketplaceUrl") != "https://flag.market.example/catalog" ||
		showQuery.Get("sourceId") != "flag-source" ||
		showQuery.Get("version") != "0.2.0" {
		t.Fatalf("unexpected marketplace show query: %s", showQuery.Encode())
	}
	if installPayload["marketplaceUrl"] != "https://profile.market.example/catalog" ||
		installPayload["sourceId"] != "profile-source-id" ||
		installPayload["version"] != "0.1.0" {
		t.Fatalf("unexpected install payload: %#v", installPayload)
	}
	if upgradePayload["marketplaceUrl"] != "https://flag.market.example/catalog" ||
		upgradePayload["sourceId"] != "flag-source" ||
		upgradePayload["version"] != "0.2.0" {
		t.Fatalf("unexpected upgrade payload: %#v", upgradePayload)
	}
}

func TestRunPluginQueryOutputFormats(t *testing.T) {
	paths := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		paths[r.Method+" "+r.URL.Path]++
		switch r.URL.Path {
		case "/api/v1/plugins/marketplace":
			writeJSON(t, w, map[string]any{"items": []map[string]any{sensitiveMarketplacePluginFixture()}})
		case "/api/v1/plugins/marketplace/opensoha.k8s-sre-pack":
			writeJSON(t, w, map[string]any{"data": sensitiveMarketplacePluginFixture()})
		case "/api/v1/plugins/installed":
			writeJSON(t, w, map[string]any{"items": []map[string]any{sensitiveInstalledPluginFixture("enabled")}})
		case "/api/v1/plugins/opensoha.k8s-sre-pack":
			if r.Method != http.MethodGet {
				t.Fatalf("unexpected method for plugin show installed: %s", r.Method)
			}
			writeJSON(t, w, map[string]any{"data": sensitiveInstalledPluginFixture("enabled")})
		case "/api/v1/plugins/opensoha.k8s-sre-pack/manifest":
			writeJSON(t, w, map[string]any{"data": sensitivePluginManifestFixture()})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	configPath := writeTestConfig(t, server.URL)
	cases := []struct {
		name     string
		args     []string
		want     []string
		wantJSON bool
	}{
		{
			name: "search table",
			args: []string{"plugin", "search", "--profile", "dev", "--query", "k8s", "--output", "table"},
			want: []string{"opensoha.k8s-sre-pack\tskill-pack\topensoha\t0.1.0\tinstalled=true\tK8s SRE Pack"},
		},
		{
			name:     "search json",
			args:     []string{"plugin", "search", "--profile", "dev", "--query", "k8s", "--output", "json"},
			want:     []string{`"id": "opensoha.k8s-sre-pack"`, `"metadata":`},
			wantJSON: true,
		},
		{
			name: "search yaml",
			args: []string{"plugin", "search", "--profile", "dev", "--query", "k8s", "--output", "yaml"},
			want: []string{"id: opensoha.k8s-sre-pack", `secrets: "[REDACTED]"`},
		},
		{
			name:     "search legacy json flag",
			args:     []string{"plugin", "search", "--profile", "dev", "--query", "k8s", "--json"},
			want:     []string{`"id": "opensoha.k8s-sre-pack"`},
			wantJSON: true,
		},
		{
			name: "list table",
			args: []string{"plugin", "list", "--profile", "dev", "--output", "table"},
			want: []string{"opensoha.k8s-sre-pack\tenabled\tskill-pack\t0.1.0\tK8s SRE Pack"},
		},
		{
			name:     "list json",
			args:     []string{"plugin", "list", "--profile", "dev", "--output", "json"},
			want:     []string{`"configuredSecretRefs": "[REDACTED]"`, `"status": "enabled"`},
			wantJSON: true,
		},
		{
			name: "list yaml",
			args: []string{"plugin", "list", "--profile", "dev", "--output", "yaml"},
			want: []string{`configuredSecretRefs: "[REDACTED]"`, "status: enabled"},
		},
		{
			name: "show table",
			args: []string{"plugin", "show", "--profile", "dev", "--output", "table", "opensoha.k8s-sre-pack"},
			want: []string{"source: marketplace:opensoha/k8s-sre-pack token=[REDACTED]", "summary: summary password=[REDACTED]"},
		},
		{
			name:     "show json",
			args:     []string{"plugin", "show", "--profile", "dev", "--output", "json", "opensoha.k8s-sre-pack"},
			want:     []string{`"summary": "summary password=[REDACTED]"`, `"source": "marketplace:opensoha/k8s-sre-pack token=[REDACTED]"`},
			wantJSON: true,
		},
		{
			name: "show yaml",
			args: []string{"plugin", "show", "--profile", "dev", "--output", "yaml", "opensoha.k8s-sre-pack"},
			want: []string{`summary: "summary password=[REDACTED]"`, `source: "marketplace:opensoha/k8s-sre-pack token=[REDACTED]"`},
		},
		{
			name: "show installed yaml",
			args: []string{"plugin", "show", "--profile", "dev", "--installed", "--output", "yaml", "opensoha.k8s-sre-pack"},
			want: []string{`configuredSecretRefs: "[REDACTED]"`, "status: enabled"},
		},
		{
			name:     "show manifest default json",
			args:     []string{"plugin", "show", "--profile", "dev", "--manifest", "opensoha.k8s-sre-pack"},
			want:     []string{`"id": "opensoha.k8s-sre-pack"`, `"secrets": "[REDACTED]"`},
			wantJSON: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			code := Run(context.Background(), tc.args, Runtime{Out: &out, Err: &bytes.Buffer{}, ConfigPath: configPath})
			if code != 0 {
				t.Fatalf("%v returned %d with output %q", tc.args, code, out.String())
			}
			text := out.String()
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Fatalf("%v output missing %q in %s", tc.args, want, text)
				}
			}
			if tc.wantJSON && !json.Valid([]byte(text)) {
				t.Fatalf("%v output is not valid JSON: %s", tc.args, text)
			}
			assertNoPluginSensitiveValues(t, text)
		})
	}

	var invalidErr bytes.Buffer
	code := Run(context.Background(), []string{"plugin", "list", "--output", "xml"}, Runtime{
		Out:        &bytes.Buffer{},
		Err:        &invalidErr,
		ConfigPath: configPath,
	})
	if code == 0 {
		t.Fatalf("plugin list accepted invalid output format")
	}
	if !strings.Contains(invalidErr.String(), `unsupported output format "xml"`) {
		t.Fatalf("plugin list invalid output error mismatch: %q", invalidErr.String())
	}
	if paths["GET /api/v1/plugins/marketplace"] != 4 ||
		paths["GET /api/v1/plugins/installed"] != 3 ||
		paths["GET /api/v1/plugins/marketplace/opensoha.k8s-sre-pack"] != 3 ||
		paths["GET /api/v1/plugins/opensoha.k8s-sre-pack"] != 1 ||
		paths["GET /api/v1/plugins/opensoha.k8s-sre-pack/manifest"] != 1 {
		t.Fatalf("unexpected plugin query calls: %#v", paths)
	}
}

func pluginManifestFixture() map[string]any {
	return map[string]any{
		"id":        "opensoha.k8s-sre-pack",
		"name":      "K8s SRE Pack",
		"version":   "0.1.0",
		"publisher": "opensoha",
		"type":      "skill-pack",
		"permissions": map[string]any{
			"required": []string{"ai.gateway.view", "ai.gateway.invoke"},
			"domain":   []string{"workspace.resource.view"},
		},
	}
}

func installedPluginFixture(status string) map[string]any {
	return map[string]any{
		"id":                   "opensoha.k8s-sre-pack",
		"name":                 "K8s SRE Pack",
		"version":              "0.1.0",
		"publisher":            "opensoha",
		"type":                 "skill-pack",
		"status":               status,
		"source":               "marketplace:opensoha/k8s-sre-pack",
		"manifest":             pluginManifestFixture(),
		"checksumStatus":       "not_provided",
		"signatureStatus":      "catalog",
		"requestedPermissions": pluginManifestFixture()["permissions"],
		"configuredSecretRefs": map[string]string{},
		"installedBy":          "admin",
		"installedAt":          "2026-06-08T00:00:00Z",
		"updatedAt":            "2026-06-08T00:00:00Z",
		"metadata":             map[string]any{"permissionModel": "requested-only"},
	}
}

func sensitiveMarketplacePluginFixture() map[string]any {
	return map[string]any{
		"id":        "opensoha.k8s-sre-pack",
		"name":      "K8s SRE Pack",
		"version":   "0.1.0",
		"publisher": "opensoha",
		"type":      "skill-pack",
		"summary":   "summary password=plain-password-value",
		"source":    "marketplace:opensoha/k8s-sre-pack token=plain-token-value",
		"riskLevel": "read",
		"installed": true,
		"manifest":  sensitivePluginManifestFixture(),
	}
}

func sensitiveInstalledPluginFixture(status string) map[string]any {
	item := installedPluginFixture(status)
	item["source"] = "marketplace:opensoha/k8s-sre-pack token=plain-token-value"
	item["manifest"] = sensitivePluginManifestFixture()
	item["configuredSecretRefs"] = map[string]string{"apiToken": "secret://prod/plugin-token"}
	item["metadata"] = map[string]any{
		"permissionModel": "requested-only",
		"password":        "plain-password-value",
		"note":            "secret=plain-secret-value",
	}
	return item
}

func sensitivePluginManifestFixture() map[string]any {
	item := pluginManifestFixture()
	item["description"] = "manifest password=plain-password-value"
	item["homepage"] = "https://plugins.example/opensoha.k8s-sre-pack?token=plain-token-value"
	item["secrets"] = map[string]any{
		"required": []map[string]any{{
			"name":        "api-token",
			"description": "service password=plain-password-value",
			"required":    true,
			"secretRef":   "secret://prod/plugin-token",
		}},
	}
	item["metadata"] = map[string]any{
		"password": "plain-password-value",
		"note":     "authorization=plain-token-value",
	}
	return item
}

func assertNoPluginSensitiveValues(t *testing.T, text string) {
	t.Helper()
	for _, raw := range []string{
		"plain-token-value",
		"plain-password-value",
		"plain-secret-value",
		"secret://prod/plugin-token",
	} {
		if strings.Contains(text, raw) {
			t.Fatalf("plugin output leaked sensitive value %q in %s", raw, text)
		}
	}
}

func TestRunAuditListAndDiagnoseHints(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/audit-logs":
			if r.URL.Query().Get("toolName") != "k8s.pods.logs" || r.URL.Query().Get("limit") != "10" {
				t.Fatalf("unexpected audit query %s", r.URL.RawQuery)
			}
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":       "audit-1",
				"toolName": "k8s.pods.logs",
				"result":   "success",
				"summary":  "ok token=secret",
			}}})
		case "/api/v1/ai-gateway/capabilities":
			if r.Header.Get("X-Soha-AI-Client-ID") != "diag-client" {
				t.Fatalf("unexpected AI client id header %q", r.Header.Get("X-Soha-AI-Client-ID"))
			}
			if r.Header.Get("X-Soha-AI-Client") != "Diagnose Client" {
				t.Fatalf("unexpected AI client header %q", r.Header.Get("X-Soha-AI-Client"))
			}
			if r.Header.Get("X-Soha-Skill-ID") != "k8s-sre" {
				t.Fatalf("unexpected skill id header %q", r.Header.Get("X-Soha-Skill-ID"))
			}
			if r.Header.Get("X-Soha-Source") != "codex-mcp" {
				t.Fatalf("unexpected source header %q", r.Header.Get("X-Soha-Source"))
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name":           "soha AI Gateway",
				"permissionKeys": []string{"ai.gateway.invoke"},
				"tools": []map[string]any{{
					"name":             "k8s.pods.logs",
					"domain":           "k8s",
					"action":           "logs",
					"riskLevel":        "read",
					"mcpAdapterId":     "k8s.v1",
					"mcpToolName":      "k8s.pods.logs",
					"requiresApproval": false,
					"permissionKeys":   []string{"ai.gateway.invoke", "platform.workloads.view"},
					"requiredScopes":   []string{"cluster", "namespace", "pod"},
					"inputSchema": map[string]any{
						"type":     "object",
						"required": []string{"clusterId", "namespace", "podName"},
						"properties": map[string]any{
							"clusterId":    map[string]any{"type": "string"},
							"namespace":    map[string]any{"type": "string"},
							"podName":      map[string]any{"type": "string"},
							"container":    map[string]any{"type": "string"},
							"tailLines":    map[string]any{"type": "integer"},
							"sinceSeconds": map[string]any{"type": "integer"},
							"previous":     map[string]any{"type": "boolean"},
						},
					},
					"outputSchema": map[string]any{
						"type":     "object",
						"required": []string{"lines"},
						"properties": map[string]any{
							"lines":   map[string]any{"type": "array"},
							"podName": map[string]any{"type": "string"},
						},
					},
				}},
				"resources": []map[string]any{{
					"name":           "soha://k8s/runtime",
					"description":    "Kubernetes runtime manifest",
					"permissionKeys": []string{"ai.gateway.invoke", "workspace.resource.view"},
					"requiredScopes": []string{"cluster", "namespace"},
					"contextSchema": map[string]any{
						"type":     "object",
						"required": []string{"clusterId"},
						"properties": map[string]any{
							"clusterId": map[string]any{"type": "string"},
							"namespace": map[string]any{"type": "string"},
							"podName":   map[string]any{"type": "string"},
						},
					},
				}},
				"prompts": []map[string]any{{
					"name":           "soha.k8s.diagnose_workload",
					"description":    "Diagnose workload",
					"permissionKeys": []string{"ai.gateway.invoke", "workspace.resource.view"},
					"requiredScopes": []string{"cluster", "namespace", "workload"},
					"argumentSchema": map[string]any{
						"type":     "object",
						"required": []string{"clusterId"},
						"properties": map[string]any{
							"clusterId": map[string]any{"type": "string"},
							"namespace": map[string]any{"type": "string"},
							"symptom":   map[string]any{"type": "string"},
						},
					},
					"contextSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"clusterId": map[string]any{"type": "string"},
							"namespace": map[string]any{"type": "string"},
						},
					},
				}},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	configPath := writeTestConfig(t, server.URL)

	var auditOut bytes.Buffer
	code := Run(context.Background(), []string{"audit", "list", "--profile", "dev", "--tool-name", "k8s.pods.logs", "--limit", "10"}, Runtime{
		Out:        &auditOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("audit list returned %d", code)
	}
	if strings.Contains(auditOut.String(), "secret") {
		t.Fatalf("audit output leaked sensitive text: %s", auditOut.String())
	}

	var auditYAMLOut bytes.Buffer
	code = Run(context.Background(), []string{"audit", "list", "--profile", "dev", "--tool-name", "k8s.pods.logs", "--limit", "10", "--output", "yaml"}, Runtime{
		Out:        &auditYAMLOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("audit list --output yaml returned %d", code)
	}
	if !strings.Contains(auditYAMLOut.String(), "id: audit-1") || !strings.Contains(auditYAMLOut.String(), "toolName: k8s.pods.logs") || strings.Contains(auditYAMLOut.String(), "secret") {
		t.Fatalf("unexpected audit YAML output: %s", auditYAMLOut.String())
	}

	var invalidAuditErr bytes.Buffer
	code = Run(context.Background(), []string{"audit", "list", "--output", "xml"}, Runtime{
		Out:        &bytes.Buffer{},
		Err:        &invalidAuditErr,
		ConfigPath: configPath,
	})
	if code == 0 {
		t.Fatalf("audit list accepted invalid output format")
	}
	if !strings.Contains(invalidAuditErr.String(), `unsupported output format "xml"`) {
		t.Fatalf("audit list invalid output error mismatch: %q", invalidAuditErr.String())
	}

	var diagOut bytes.Buffer
	code = Run(context.Background(), []string{"diagnose", "--profile", "dev", "--tool", "k8s.pods.logs", "--ai-client-id", "diag-client", "--ai-client", "Diagnose Client", "--skill-id", "k8s-sre", "--source", "codex-mcp"}, Runtime{
		Out:        &diagOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("diagnose returned %d", code)
	}
	for _, want := range []string{"permissionKeys: 1", "aiClientId: diag-client", "aiClient: Diagnose Client", "skillId: k8s-sre", "source: codex-mcp", "domain: k8s", "action: logs", "mcpAdapterId: k8s.v1", "mcpToolName: k8s.pods.logs", "requiredPermissionKeys:", "inputRequired: clusterId,namespace,podName", "inputFields: clusterId,container,namespace,podName,previous,sinceSeconds,tailLines", "outputRequired: lines", "outputFields: lines,podName", "MCP tool grants", "skill bindings"} {
		if !strings.Contains(diagOut.String(), want) {
			t.Fatalf("diagnose output missing %q in %s", want, diagOut.String())
		}
	}

	var resourceDiagOut bytes.Buffer
	code = Run(context.Background(), []string{"diagnose", "--profile", "dev", "--resource", "soha://k8s/runtime", "--ai-client-id", "diag-client", "--ai-client", "Diagnose Client", "--skill-id", "k8s-sre", "--source", "codex-mcp"}, Runtime{
		Out:        &resourceDiagOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("diagnose resource returned %d", code)
	}
	for _, want := range []string{"resource: soha://k8s/runtime", "requiredPermissionKeys:", "requiredScopes: cluster,namespace", "contextRequired: clusterId", "contextFields: clusterId,namespace,podName", "resources/read", "context scope fields"} {
		if !strings.Contains(resourceDiagOut.String(), want) {
			t.Fatalf("resource diagnose output missing %q in %s", want, resourceDiagOut.String())
		}
	}

	var promptDiagOut bytes.Buffer
	code = Run(context.Background(), []string{"diagnose", "--profile", "dev", "--prompt", "soha.k8s.diagnose_workload", "--ai-client-id", "diag-client", "--ai-client", "Diagnose Client", "--skill-id", "k8s-sre", "--source", "codex-mcp"}, Runtime{
		Out:        &promptDiagOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("diagnose prompt returned %d", code)
	}
	for _, want := range []string{"prompt: soha.k8s.diagnose_workload", "requiredPermissionKeys:", "requiredScopes: cluster,namespace,workload", "argumentRequired: clusterId", "argumentFields: clusterId,namespace,symptom", "contextFields: clusterId,namespace", "prompts/get", "arguments/context"} {
		if !strings.Contains(promptDiagOut.String(), want) {
			t.Fatalf("prompt diagnose output missing %q in %s", want, promptDiagOut.String())
		}
	}
}

func TestRunDiagnoseReportsApprovalRequiredToolState(t *testing.T) {
	var capabilitiesCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ai-gateway/capabilities" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected method %s", r.Method)
		}
		capabilitiesCalls++
		writeJSON(t, w, map[string]any{"data": map[string]any{
			"name":           "soha AI Gateway",
			"permissionKeys": []string{"ai.gateway.invoke", "delivery.releases.execute"},
			"tools": []map[string]any{{
				"name":             "delivery.actions.trigger",
				"domain":           "delivery",
				"action":           "trigger",
				"riskLevel":        "mutate",
				"mcpAdapterId":     "delivery.v1",
				"mcpToolName":      "delivery.actions.trigger",
				"requiresApproval": true,
				"permissionKeys":   []string{"ai.gateway.invoke", "delivery.releases.execute"},
				"requiredScopes":   []string{"application", "environment"},
				"inputSchema": map[string]any{
					"type":     "object",
					"required": []string{"applicationId", "environmentId"},
					"properties": map[string]any{
						"applicationId": map[string]any{"type": "string"},
						"environmentId": map[string]any{"type": "string"},
						"releaseId":     map[string]any{"type": "string"},
					},
				},
			}},
			"resources": []map[string]any{},
			"prompts":   []map[string]any{},
			"skills":    []map[string]any{},
		}})
	}))
	defer server.Close()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"diagnose", "--profile", "dev", "--tool", "delivery.actions.trigger"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("diagnose returned %d", code)
	}
	if capabilitiesCalls != 1 {
		t.Fatalf("capabilities endpoint calls = %d, want 1", capabilitiesCalls)
	}
	text := out.String()
	for _, want := range []string{
		"tool: delivery.actions.trigger",
		"riskLevel: mutate",
		"requiresApproval: true",
		"requiredPermissionKeys: ai.gateway.invoke,delivery.releases.execute",
		"requiredScopes: application,environment",
		"inputRequired: applicationId,environmentId",
		"inputFields: applicationId,environmentId,releaseId",
		"AI access policies",
		"resource scopes",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnose output missing %q in %s", want, text)
		}
	}
}

func TestRunGovernanceStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ai-gateway/governance/status" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("windowHours") != "48" {
			t.Fatalf("unexpected governance query %s", r.URL.RawQuery)
		}
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		writeJSON(t, w, map[string]any{"data": map[string]any{
			"generatedAt": "2026-05-29T00:00:00Z",
			"windowHours": 48,
			"health": map[string]any{
				"status":  "degraded",
				"message": "review token=secret",
				"checks": []map[string]any{{
					"name":    "high_risk_guardrails",
					"status":  "degraded",
					"message": "high risk token=secret",
					"count":   1,
				}},
			},
			"metrics": map[string]any{"totalCalls": 3, "successCount": 1, "denyCount": 1, "failureCount": 1, "pendingApprovalCount": 0, "dryRunCount": 0, "riskCounts": map[string]any{"mutate": 1}},
			"tokens": map[string]any{
				"personalAccessTokens":  map[string]any{"active": 1},
				"serviceAccountTokens":  map[string]any{"active": 2},
				"expiringSoon":          []map[string]any{{"id": "pat-1", "tokenPrefix": "soha_pat_abc", "daysUntilDue": 3}},
				"lastUsedTrackingState": "enabled",
			},
			"clients":         map[string]any{"total": 1, "active": 1, "pendingApproval": 1, "pendingApprovalClientIds": []string{"codex-local"}, "registrationApproval": "configured"},
			"approvals":       map[string]any{"pending": 2, "dueSoon": 1, "stalePending": 1, "overdue": 0, "oldestPendingHours": 25, "oldestPendingRequestId": "approval-stale", "nextDueAt": "2026-05-29T00:30:00Z", "nextDueRequestId": "approval-due", "dueSoonRequestIds": []string{"approval-due"}, "stalePendingRequestIds": []string{"approval-stale"}},
			"policyCoverage":  map[string]any{"accessPolicies": 2, "activeAccessPolicies": 1, "toolGrants": 2, "activeToolGrants": 1, "skillBindings": 2, "activeSkillBindings": 1, "budgetState": "configured", "rateLimitState": "configured", "redactionPolicyState": "configured", "resourceScopeState": "configured", "resourceScopedAccessPolicies": 1, "resourceScopedToolGrants": 1},
			"redaction":       map[string]any{"totalMatches": 5, "auditsWithRedaction": 2, "inputAudits": 1, "outputAudits": 1, "fieldMatches": 1, "sensitiveKeyMatches": 1, "sensitiveTextMatches": 0, "valuePatternMatches": 1, "secretClassifierMatches": 1, "structuredSecretMatches": 1, "topTargets": []map[string]any{{"key": "input", "count": 1}, {"key": "output", "count": 1}}, "topMatchTypes": []map[string]any{{"key": "secret_classifier", "count": 1}}, "topClassifiers": []map[string]any{{"key": "openai", "count": 1}}, "topFieldPaths": []map[string]any{{"key": "metadata.apiToken", "count": 1}}, "topPolicies": []map[string]any{{"key": "policy-redaction", "count": 2}}, "topTools": []map[string]any{{"key": "k8s.pods.logs", "count": 1}}},
			"anomalies":       []map[string]any{{"type": "high_risk_allow_without_approval", "severity": "warning", "summary": "failed token=secret", "count": 1, "subjectType": "role", "subjectId": "developer", "aiClientId": "codex-local", "policyId": "policy-risk-open", "riskLevel": "mutate"}, {"type": "approval_sla_due_soon", "severity": "warning", "summary": "approval waits", "count": 1, "approvalRequestId": "approval-due"}},
			"recommendations": []string{"rotate token=secret"},
			"recommendationActions": []map[string]any{{
				"type":       "high_risk_guardrails",
				"severity":   "warning",
				"summary":    "fix token=secret",
				"action":     "create_high_risk_approval_guardrail",
				"targetKind": "access_policies",
				"refs":       []string{"policy-risk-open"},
				"count":      1,
				"metadata":   map[string]any{"policyTemplate": "approval_guardrail"},
			}},
		}})
	}))
	defer server.Close()

	var out bytes.Buffer
	code := Run(context.Background(), []string{"governance", "status", "--profile", "dev", "--window-hours", "48"}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("governance status returned %d", code)
	}
	text := out.String()
	for _, want := range []string{"health: degraded", "healthCheck: degraded\thigh_risk_guardrails\tcount=1\thigh risk token=[REDACTED]", "calls: total=3", "approvals: pending=2 dueSoon=1 stale=1 overdue=0 oldestPendingHours=25 nextDue=2026-05-29T00:30:00Z", "policyCoverage:", "access=2 activeAccess=1", "grants=2 activeGrants=1", "skills=2 activeSkills=1", "resourceScopes=configured", "scopedAccess=1", "scopedGrants=1", "redaction: matches=5 audits=2 inputAudits=1 outputAudits=1", "redactionClassifiers: openai=1", "redactionPolicies: policy-redaction=2", "redactionTools: k8s.pods.logs=1", "finding: warning", "policy=policy-risk-open", "approval=approval-due", "subject=role:developer", "client=codex-local", "risk=mutate", "recommendationAction: warning", "action=create_high_risk_approval_guardrail", "target=access_policies", "refs=policy-risk-open"} {
		if !strings.Contains(text, want) {
			t.Fatalf("governance output missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "token=secret") {
		t.Fatalf("governance output leaked sensitive value: %s", text)
	}

	var jsonOut bytes.Buffer
	code = Run(context.Background(), []string{"governance", "status", "--profile", "dev", "--window-hours", "48", "--json"}, Runtime{
		Out:        &jsonOut,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("governance status --json returned %d", code)
	}
	jsonText := jsonOut.String()
	for _, want := range []string{"\"riskCounts\"", "\"pendingApprovalClientIds\"", "\"daysUntilDue\"", "\"policyId\"", "\"riskLevel\"", "\"approvalRequestId\"", "\"approvals\"", "\"dueSoonRequestIds\"", "\"activeAccessPolicies\"", "\"activeToolGrants\"", "\"resourceScopeState\"", "\"resourceScopedAccessPolicies\"", "\"redaction\"", "\"auditsWithRedaction\"", "\"topClassifiers\"", "\"recommendationActions\"", "\"create_high_risk_approval_guardrail\"", "\"policyTemplate\""} {
		if !strings.Contains(jsonText, want) {
			t.Fatalf("governance JSON output missing %q in %s", want, jsonText)
		}
	}
	if strings.Contains(jsonText, "token=secret") {
		t.Fatalf("governance JSON output leaked sensitive value: %s", jsonText)
	}

	var yamlOut bytes.Buffer
	code = Run(context.Background(), []string{"governance", "status", "--profile", "dev", "--window-hours", "48", "--output", "yaml"}, Runtime{
		Out:        &yamlOut,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("governance status --output yaml returned %d", code)
	}
	yamlText := yamlOut.String()
	for _, want := range []string{"health:", "status: degraded", "riskCounts:", "mutate: 1", "pendingApprovalClientIds:", "- codex-local", "recommendationActions:", "policyTemplate: approval_guardrail"} {
		if !strings.Contains(yamlText, want) {
			t.Fatalf("governance YAML output missing %q in %s", want, yamlText)
		}
	}
	if strings.Contains(yamlText, "token=secret") {
		t.Fatalf("governance YAML output leaked sensitive value: %s", yamlText)
	}

	var invalidFormatOut bytes.Buffer
	var invalidFormatErr bytes.Buffer
	code = Run(context.Background(), []string{"governance", "status", "--profile", "dev", "--window-hours", "48", "--output", "xml"}, Runtime{
		Out:        &invalidFormatOut,
		Err:        &invalidFormatErr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code == 0 {
		t.Fatalf("governance status accepted invalid output format")
	}
	if !strings.Contains(invalidFormatErr.String(), `unsupported output format "xml"`) {
		t.Fatalf("governance status invalid output error mismatch: %q", invalidFormatErr.String())
	}

	var invalidOut bytes.Buffer
	var invalidErr bytes.Buffer
	code = Run(context.Background(), []string{"governance", "status", "--profile", "dev", "--window-hours", "169"}, Runtime{
		Out:        &invalidOut,
		Err:        &invalidErr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code == 0 {
		t.Fatalf("governance status accepted invalid window")
	}
	if !strings.Contains(invalidErr.String(), "window-hours must be between 1 and 168") {
		t.Fatalf("governance status invalid window error mismatch: %q", invalidErr.String())
	}
}

func TestRunApprovalListAndApprove(t *testing.T) {
	var approved bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v1/ai-gateway/approval-requests":
			if r.Method != http.MethodGet {
				t.Fatalf("unexpected approval list method %s", r.Method)
			}
			if r.URL.Query().Get("status") != "pending" || r.URL.Query().Get("toolName") != "delivery.actions.trigger" || r.URL.Query().Get("limit") != "5" {
				t.Fatalf("unexpected approval query %s", r.URL.RawQuery)
			}
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":        "approval-1",
				"status":    "pending",
				"strategy":  "require_approval",
				"toolName":  "delivery.actions.trigger",
				"riskLevel": "execute",
				"summary":   "waiting token=secret",
				"toolInput": map[string]any{"token": "secret", "applicationId": "app-1"},
				"output":    map[string]any{"password": "secret"},
				"createdAt": "2026-05-29T00:00:00Z",
				"updatedAt": "2026-05-29T00:00:00Z",
			}}})
		case "/api/v1/ai-gateway/approval-requests/approval-1/approve":
			approved = true
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected approval decision method %s", r.Method)
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode approval decision request: %v", err)
			}
			if req["comment"] != "ship it" {
				t.Fatalf("unexpected approval decision payload %#v", req)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"request": map[string]any{
					"id":              "approval-1",
					"status":          "executed",
					"strategy":        "require_approval",
					"toolName":        "delivery.actions.trigger",
					"riskLevel":       "execute",
					"summary":         "executed token=secret",
					"decisionComment": "ship token=secret",
					"output":          map[string]any{"authorization": "Bearer secret"},
					"createdAt":       "2026-05-29T00:00:00Z",
					"updatedAt":       "2026-05-29T00:01:00Z",
				},
				"invocation": map[string]any{
					"toolName":  "delivery.actions.trigger",
					"riskLevel": "execute",
					"result":    "success",
					"output":    map[string]any{"token": "secret", "releaseBundleId": "bundle-1"},
				},
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	configPath := writeTestConfig(t, server.URL)

	var listOut bytes.Buffer
	code := Run(context.Background(), []string{"approval", "list", "--profile", "dev", "--status", "pending", "--tool-name", "delivery.actions.trigger", "--limit", "5"}, Runtime{
		Out:        &listOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("approval list returned %d", code)
	}
	if !strings.Contains(listOut.String(), "approval-1") || strings.Contains(listOut.String(), "secret") {
		t.Fatalf("unexpected approval list output: %s", listOut.String())
	}

	var listYAMLOut bytes.Buffer
	code = Run(context.Background(), []string{"approval", "list", "--profile", "dev", "--status", "pending", "--tool-name", "delivery.actions.trigger", "--limit", "5", "--output", "yaml"}, Runtime{
		Out:        &listYAMLOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("approval list --output yaml returned %d", code)
	}
	if !strings.Contains(listYAMLOut.String(), "id: approval-1") || !strings.Contains(listYAMLOut.String(), "toolName: delivery.actions.trigger") || strings.Contains(listYAMLOut.String(), "secret") {
		t.Fatalf("unexpected approval list YAML output: %s", listYAMLOut.String())
	}

	var approveOut bytes.Buffer
	code = Run(context.Background(), []string{"approval", "approve", "approval-1", "--profile", "dev", "--comment", "ship it"}, Runtime{
		Out:        &approveOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("approval approve returned %d", code)
	}
	if !approved {
		t.Fatalf("approval decision endpoint was not called")
	}
	if !strings.Contains(approveOut.String(), "\"status\": \"executed\"") || !strings.Contains(approveOut.String(), "bundle-1") || strings.Contains(approveOut.String(), "secret") {
		t.Fatalf("unexpected approval approve output: %s", approveOut.String())
	}
}

func TestRunApprovalTimelineAndAuditFilter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer profile-token" {
			t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/api/v1/ai-gateway/approval-requests/approval-1/timeline":
			if r.Method != http.MethodGet {
				t.Fatalf("unexpected approval timeline method %s", r.Method)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"request": map[string]any{
					"id":        "approval-1",
					"status":    "pending",
					"strategy":  "require_approval",
					"toolName":  "delivery.actions.trigger",
					"riskLevel": "execute",
					"summary":   "waiting",
					"createdAt": "2026-05-29T00:00:00Z",
					"updatedAt": "2026-05-29T00:01:00Z",
				},
				"trace": map[string]any{
					"approvalMode":        "all",
					"currentStageIndex":   1,
					"currentStageName":    "security",
					"workflowRunId":       "workflow-1",
					"pendingRequirements": []any{"stage:1:approvals:0/1"},
					"decisions": []any{map[string]any{
						"userId":  "release-1",
						"comment": "ship token=secret",
					}},
				},
				"events": []map[string]any{
					{
						"id":        "event-1",
						"kind":      "audit",
						"action":    "ai_gateway.approval.vote",
						"result":    "pending",
						"summary":   "vote token=secret",
						"metadata":  map[string]any{"token": "secret"},
						"createdAt": "2026-05-29T00:01:00Z",
					},
				},
			}})
		case "/api/v1/ai-gateway/audit-logs":
			if r.Method != http.MethodGet {
				t.Fatalf("unexpected audit list method %s", r.Method)
			}
			if r.URL.Query().Get("approvalRequestId") != "approval-1" {
				t.Fatalf("expected approvalRequestId query, got %s", r.URL.RawQuery)
			}
			writeJSON(t, w, map[string]any{"items": []map[string]any{{
				"id":        "audit-1",
				"action":    "ai_gateway.approval.vote",
				"result":    "pending",
				"summary":   "vote",
				"createdAt": "2026-05-29T00:01:00Z",
			}}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	configPath := writeTestConfig(t, server.URL)

	var timelineOut bytes.Buffer
	code := Run(context.Background(), []string{"approval", "timeline", "approval-1", "--profile", "dev"}, Runtime{
		Out:        &timelineOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("approval timeline returned %d", code)
	}
	if !strings.Contains(timelineOut.String(), "workflow-1") || strings.Contains(timelineOut.String(), "secret") {
		t.Fatalf("unexpected approval timeline output: %s", timelineOut.String())
	}

	var timelineYAMLOut bytes.Buffer
	code = Run(context.Background(), []string{"approval", "timeline", "approval-1", "--profile", "dev", "--output", "yaml"}, Runtime{
		Out:        &timelineYAMLOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("approval timeline --output yaml returned %d", code)
	}
	if !strings.Contains(timelineYAMLOut.String(), "workflowRunId: workflow-1") || strings.Contains(timelineYAMLOut.String(), "secret") {
		t.Fatalf("unexpected approval timeline YAML output: %s", timelineYAMLOut.String())
	}

	var auditOut bytes.Buffer
	code = Run(context.Background(), []string{"audit", "list", "--profile", "dev", "--approval-request-id", "approval-1"}, Runtime{
		Out:        &auditOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("audit list returned %d", code)
	}
	if !strings.Contains(auditOut.String(), "audit-1") {
		t.Fatalf("unexpected audit list output: %s", auditOut.String())
	}

	var auditYAMLOut bytes.Buffer
	code = Run(context.Background(), []string{"audit", "list", "--profile", "dev", "--approval-request-id", "approval-1", "--output", "yaml"}, Runtime{
		Out:        &auditYAMLOut,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("audit list --output yaml returned %d", code)
	}
	if !strings.Contains(auditYAMLOut.String(), "id: audit-1") {
		t.Fatalf("unexpected audit YAML output: %s", auditYAMLOut.String())
	}
}

func TestRunCompletionPrintsScript(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{"completion", "bash"}, Runtime{Out: &out, Err: &bytes.Buffer{}})
	if code != 0 {
		t.Fatalf("completion returned %d", code)
	}
	if !strings.Contains(out.String(), "complete -F _soha_completion soha") {
		t.Fatalf("unexpected completion output: %s", out.String())
	}
	for _, want := range []string{
		"version",
		"delivery",
		"batches workflows plans",
		"approval",
		"add",
		`add)`,
		"plugin",
		`plugin)`,
		"search show install list enable disable upgrade rollback config remove rm",
		"auth)",
		"revoke-session",
		"token-rotate",
		"rotation-status",
		"docs",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("completion output missing %q: %s", want, out.String())
		}
	}
}

func TestRunDocsGeneratesMarkdown(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{"docs"}, Runtime{Out: &out, Err: &bytes.Buffer{}})
	if code != 0 {
		t.Fatalf("docs returned %d", code)
	}
	for _, want := range []string{
		"# Soha CLI Command Reference",
		"| `delivery batches` | `soha delivery batches <list\\|get\\|create\\|cancel> [id] [options]` |",
		"Generated with `soha docs --format markdown`.",
		"| `tool call` | `soha tool call <name> [--preview] [--yes] [options]` |",
		"| `docs` | `soha docs [--format markdown]` |",
		"| `auth sessions` |",
		"| `auth mfa verify` |",
		"| `network-access sessions` |",
		"| `directory sync` |",
		"| `observe healing-runs` |",
		"| `auth revoke-session` |",
		"| `token rotate` |",
		"| `token rotation-status` |",
		"| `service-account token-rotate` |",
		"| `service-account rotation-status` |",
	} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("docs output missing %q: %s", want, out.String())
		}
	}
}

func TestCommandDocsFileIsFresh(t *testing.T) {
	var generated bytes.Buffer
	if err := writeCommandDocsMarkdown(&generated); err != nil {
		t.Fatalf("generate command docs: %v", err)
	}

	path := filepath.Join("..", "..", "docs", "commands.md")
	committed, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(committed) != generated.String() {
		t.Fatalf("%s is stale; regenerate it with `go run ./cmd/soha docs --format markdown > docs/commands.md`", path)
	}
}

func TestLoadMCPRuntimeProfileDefaultsToOfficialSaaS(t *testing.T) {
	t.Setenv("SOHA_TOKEN", "ephemeral-token")
	t.Setenv("SOHA_SERVER", "")
	profile, err := loadMCPRuntimeProfile(context.Background(), Runtime{
		ConfigPath: filepath.Join(t.TempDir(), "private", "missing.json"),
	}, "", "", "")
	if err != nil {
		t.Fatalf("load MCP runtime profile: %v", err)
	}
	if profile.ServerURL != defaultServerURL {
		t.Fatalf("MCP server URL = %q, want official SaaS %q", profile.ServerURL, defaultServerURL)
	}
	if profile.AccessToken != "ephemeral-token" {
		t.Fatalf("MCP token was not loaded from SOHA_TOKEN")
	}
}

func TestLoadMCPRuntimeProfileRequiresExplicitSelfHostedURL(t *testing.T) {
	t.Setenv("SOHA_TOKEN", "")
	t.Setenv("SOHA_SERVER", "")
	configPath := writeTestConfig(t, "https://soha.internal.example")
	_, err := loadMCPRuntimeProfile(context.Background(), Runtime{ConfigPath: configPath}, "dev", "", "")
	if err == nil || !strings.Contains(err.Error(), "pass --base-url https://soha.internal.example") {
		t.Fatalf("expected explicit self-hosted URL guidance, got %v", err)
	}
	profile, err := loadMCPRuntimeProfile(context.Background(), Runtime{ConfigPath: configPath}, "dev", "https://soha.internal.example", "")
	if err != nil {
		t.Fatalf("load explicit self-hosted MCP profile: %v", err)
	}
	if profile.ServerURL != "https://soha.internal.example" {
		t.Fatalf("self-hosted MCP server URL = %q", profile.ServerURL)
	}
}

func TestRunMCPStartProxiesToolsToGateway(t *testing.T) {
	ctx := context.Background()
	var invoked bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/capabilities":
			if r.Header.Get("X-Soha-Source") != "soha-mcp" {
				t.Fatalf("unexpected MCP source header %q", r.Header.Get("X-Soha-Source"))
			}
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"name":    "soha AI Gateway",
					"version": "v1alpha1",
					"tools": []map[string]any{{
						"title":            "List Applications",
						"version":          "1",
						"execution":        map[string]any{"mode": "sync", "idempotent": true},
						"name":             "delivery.applications.list",
						"description":      "List delivery applications",
						"domain":           "delivery",
						"action":           "list",
						"riskLevel":        "read",
						"mcpAdapterId":     "delivery.v1",
						"mcpToolName":      "delivery.applications.list",
						"requiresApproval": false,
						"permissionKeys":   []string{"ai.gateway.invoke", "delivery.applications.view"},
						"requiredScopes":   []string{"toolBusinessLine", "toolApplication"},
						"inputSchema": map[string]any{
							"type":       "object",
							"required":   []string{"applicationId"},
							"properties": map[string]any{"applicationId": map[string]any{"type": "string"}},
						},
						"outputSchema": map[string]any{
							"type":       "object",
							"properties": map[string]any{"items": map[string]any{"type": "array"}},
						},
					}},
					"resources": []map[string]any{{
						"name":           "soha://delivery/applications",
						"description":    "Delivery application manifest",
						"permissionKeys": []string{"ai.gateway.invoke", "delivery.applications.view"},
						"requiredScopes": []string{"businessLine", "application"},
						"contextSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"applicationId": map[string]any{"type": "string"},
								"environmentId": map[string]any{"type": "string"},
							},
						},
					}},
					"prompts": []map[string]any{{
						"name":           "soha.delivery.plan_release",
						"description":    "Plan release",
						"permissionKeys": []string{"ai.gateway.invoke", "delivery.applications.view"},
						"requiredScopes": []string{"application", "environment"},
						"argumentSchema": map[string]any{
							"type":     "object",
							"required": []string{"applicationId"},
							"properties": map[string]any{
								"applicationId": map[string]any{"type": "string", "description": "Delivery application id."},
								"environmentId": map[string]any{"type": "string", "description": "Target environment id."},
							},
						},
						"contextSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"applicationId": map[string]any{"type": "string"},
								"environmentId": map[string]any{"type": "string"},
							},
						},
					}},
				},
			})
		case "/api/v1/ai-gateway/tools/delivery.applications.list/invoke":
			invoked = true
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected invoke method %s", r.Method)
			}
			if r.Header.Get("Authorization") != "Bearer profile-token" {
				t.Fatalf("unexpected Authorization header %q", r.Header.Get("Authorization"))
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode invoke request: %v", err)
			}
			input, _ := req["input"].(map[string]any)
			refs, _ := req["secretRefs"].(map[string]any)
			if input["search"] != "api" || input["_sohaSecretRefs"] != nil || refs["APP_TOKEN"] != "soha://secrets/app-token" || req["capabilityVersion"] != "1" {
				t.Fatalf("unexpected invoke payload %#v", req)
			}
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"toolName":  "delivery.applications.list",
					"riskLevel": "read",
					"result":    "success",
					"output":    []map[string]any{{"id": "app-1", "name": "api"}},
				},
			})
		case "/api/v1/ai-gateway/resources/read":
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected resource read method %s", r.Method)
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode resource read request: %v", err)
			}
			if req["uri"] != "soha://delivery/applications" {
				t.Fatalf("unexpected resource read payload %#v", req)
			}
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"name":     "soha://delivery/applications",
					"uri":      "soha://delivery/applications",
					"mimeType": "application/json",
					"text":     `{"uri":"soha://delivery/applications","relatedTools":["delivery.applications.list"]}`,
				},
			})
		case "/api/v1/ai-gateway/prompts/get":
			if r.Method != http.MethodPost {
				t.Fatalf("unexpected prompt get method %s", r.Method)
			}
			var req map[string]any
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode prompt get request: %v", err)
			}
			if req["name"] != "soha.delivery.plan_release" {
				t.Fatalf("unexpected prompt get payload %#v", req)
			}
			arguments, _ := req["arguments"].(map[string]any)
			contextValues, _ := req["context"].(map[string]any)
			if arguments["applicationId"] != "app-1" || contextValues["environmentId"] != "prod" {
				t.Fatalf("unexpected prompt get payload %#v", req)
			}
			writeJSON(t, w, map[string]any{
				"data": map[string]any{
					"name":        "soha.delivery.plan_release",
					"description": "Plan release",
					"messages": []map[string]any{{
						"role":    "user",
						"content": "plan release with application app-1",
					}},
				},
			})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"soha-cli-test","version":"1.0.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delivery.applications.list","arguments":{"search":"api","_sohaSecretRefs":{"APP_TOKEN":"soha://secrets/app-token"}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"soha://delivery/applications"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"prompts/list"}`,
		`{"jsonrpc":"2.0","id":6,"method":"prompts/get","params":{"name":"soha.delivery.plan_release","arguments":{"applicationId":"app-1"},"_meta":{"soha":{"context":{"environmentId":"prod"}}}}}`,
		"",
	}, "\n")
	stdio := newMCPTestIO(input, 7)
	var stderr bytes.Buffer
	code := Run(ctx, []string{"mcp", "--profile", "dev", "--base-url", server.URL}, Runtime{
		In:         stdio,
		Out:        stdio,
		Err:        &stderr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("mcp returned %d: %s", code, stderr.String())
	}
	if !invoked {
		t.Fatalf("tool invocation endpoint was not called")
	}
	text := stdio.String()
	if !strings.Contains(text, `"serverInfo":{"name":"soha","version":"0.1.0"}`) || !strings.Contains(text, `"instructions":"soha MCP is a Gateway proxy.`) || !strings.Contains(text, `permission checks`) || !strings.Contains(text, `audit`) {
		t.Fatalf("MCP initialize response missing server info or instructions: %q", text)
	}
	if !strings.Contains(text, `"tools"`) || !strings.Contains(text, "delivery.applications.list") {
		t.Fatalf("MCP tools/list response missing tool: %q", text)
	}
	if !strings.Contains(text, `"applicationId":{"type":"string"}`) || !strings.Contains(text, `"_sohaSecretRefs"`) || !strings.Contains(text, `soha://secrets/`) {
		t.Fatalf("MCP tools/list response missing structured input schema: %q", text)
	}
	if !strings.Contains(text, `"outputSchema"`) || !strings.Contains(text, `"items":{"type":"array"}`) {
		t.Fatalf("MCP tools/list response missing structured output schema: %q", text)
	}
	if !strings.Contains(text, `"annotations":{"destructiveHint":false,"idempotentHint":true,"openWorldHint":true,"readOnlyHint":true,"title":"List Applications"}`) {
		t.Fatalf("MCP tools/list response missing tool annotations: %q", text)
	}
	for _, want := range []string{
		`"capabilityVersion":"1"`,
		`"execution":{"idempotent":true,"mode":"sync"}`,
		`"requiredScopes":["toolBusinessLine","toolApplication"]`,
		`"requiresApproval":false`,
		`"riskLevel":"read"`,
		`"domain":"delivery"`,
		`"action":"list"`,
		`"mcpAdapterId":"delivery.v1"`,
		`"mcpToolName":"delivery.applications.list"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("MCP tools/list response missing soha metadata %q: %q", want, text)
		}
	}
	if !strings.Contains(text, "app-1") {
		t.Fatalf("MCP tools/call response missing successful result: %q", text)
	}
	if !strings.Contains(text, `"structuredContent"`) || !strings.Contains(text, `"required":["toolName","riskLevel","requiresApproval","result"]`) {
		t.Fatalf("MCP response must advertise and return the Gateway envelope: %q", text)
	}
	if !strings.Contains(text, `"uri":"soha://delivery/applications"`) || !strings.Contains(text, `"contents"`) {
		t.Fatalf("MCP resources/read response missing resource content: %q", text)
	}
	if !strings.Contains(text, `"contextSchema"`) || !strings.Contains(text, `"environmentId":{"type":"string"}`) {
		t.Fatalf("MCP list response missing resource/prompt context schema: %q", text)
	}
	if !strings.Contains(text, `"permissionKeys":["ai.gateway.invoke","delivery.applications.view"]`) || !strings.Contains(text, `"requiredScopes":["businessLine","application"]`) {
		t.Fatalf("MCP resources/list response missing soha metadata: %q", text)
	}
	if !strings.Contains(text, `"requiredScopes":["application","environment"]`) || !strings.Contains(text, `"soha.delivery.plan_release"`) {
		t.Fatalf("MCP prompts/list response missing soha metadata: %q", text)
	}
	if !strings.Contains(text, `"arguments":[{"name":"applicationId","description":"Delivery application id.","required":true}`) || !strings.Contains(text, `"argumentSchema"`) {
		t.Fatalf("MCP prompts/list response missing prompt argument schema: %q", text)
	}
	if !strings.Contains(text, `"messages"`) || !strings.Contains(text, "plan release with application app-1") {
		t.Fatalf("MCP prompts/get response missing prompt message: %q", text)
	}
}

func TestRunMCPStartRedactsBackendErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/ai-gateway/capabilities":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name": "soha AI Gateway", "version": "v1alpha1",
				"tools": []map[string]any{{
					"name": "test.failure", "inputSchema": map[string]any{"type": "object"},
				}},
				"resources": []map[string]any{{"name": "soha://test/failure"}},
			}})
		case "/api/v1/ai-gateway/tools/test.failure/invoke":
			w.WriteHeader(http.StatusBadGateway)
			writeJSON(t, w, map[string]any{"error": map[string]any{
				"code": "tool_failed", "message": "token=tool-token-12345 password=tool-password-12345",
			}})
		case "/api/v1/ai-gateway/resources/read":
			w.WriteHeader(http.StatusBadGateway)
			writeJSON(t, w, map[string]any{"error": map[string]any{
				"code": "resource_failed", "message": "secret=resource-secret-12345 authorization=Bearer-value",
			}})
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"soha-cli-test","version":"1.0.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"test.failure","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"soha://test/failure"}}`,
		"",
	}, "\n")
	stdio := newMCPTestIO(input, 3)
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{"mcp", "--profile", "dev", "--base-url", server.URL}, Runtime{
		In:         stdio,
		Out:        stdio,
		Err:        &stderr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("mcp returned %d: %s", code, stderr.String())
	}
	output := stdio.String() + stderr.String()
	for _, secret := range []string{"tool-token-12345", "tool-password-12345", "resource-secret-12345", "Bearer-value"} {
		if strings.Contains(output, secret) {
			t.Fatalf("MCP output leaked %q: %q", secret, output)
		}
	}
	if strings.Count(output, "[REDACTED]") < 4 {
		t.Fatalf("MCP output did not redact every sensitive value: %q", output)
	}
}

func TestRedactSensitiveTextCoversAssignmentsJSONAndBearerCredentials(t *testing.T) {
	input := `token=first password=second {"api_key":"third"} Authorization=Bearer fourth bare Bearer fifth`
	output := redactSensitiveText(input)
	for _, secret := range []string{"first", "second", "third", "fourth", "fifth"} {
		if strings.Contains(output, secret) {
			t.Fatalf("redacted text leaked %q: %q", secret, output)
		}
	}
	if strings.Count(output, "[REDACTED]") != 5 {
		t.Fatalf("unexpected redacted text %q", output)
	}
}

func TestRunMCPStartRejectsEmptyCapabilityNames(t *testing.T) {
	var operationCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/ai-gateway/capabilities" {
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"name": "soha AI Gateway", "version": "v1alpha1",
				"tools": []map[string]any{{
					"name": "test.tool", "inputSchema": map[string]any{"type": "object"},
				}},
				"resources": []map[string]any{{"name": "soha://test/resource"}},
				"prompts":   []map[string]any{{"name": "test.prompt"}},
			}})
			return
		}
		operationCalls++
		t.Fatalf("empty MCP params should not call backend path %s", r.URL.Path)
	}))
	defer server.Close()

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"soha-cli-test","version":"1.0.0"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized","params":{}}`,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"arguments":{"search":"api"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{}}`,
		`{"jsonrpc":"2.0","id":3,"method":"prompts/get","params":{"arguments":{"applicationId":"app-1"}}}`,
		"",
	}, "\n")
	stdio := newMCPTestIO(input, 4)
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{"mcp", "start", "--profile", "dev", "--base-url", server.URL}, Runtime{
		In:         stdio,
		Out:        stdio,
		Err:        &stderr,
		ConfigPath: writeTestConfig(t, server.URL),
	})
	if code != 0 {
		t.Fatalf("mcp start returned %d: %s", code, stderr.String())
	}
	if operationCalls != 0 {
		t.Fatalf("backend operation endpoints were called %d times", operationCalls)
	}
	text := stdio.String()
	for _, want := range []string{`"code":-32602`} {
		if !strings.Contains(text, want) {
			t.Fatalf("MCP validation output missing %q in %q", want, text)
		}
	}
}

func TestMCPToolAnnotationsMapRiskHints(t *testing.T) {
	for _, tc := range []struct {
		name            string
		riskLevel       string
		wantReadOnly    bool
		wantDestructive bool
		wantIdempotent  bool
	}{
		{name: "read", riskLevel: "read", wantReadOnly: true},
		{name: "analyze", riskLevel: "analyze"},
		{name: "mutate", riskLevel: "mutate", wantDestructive: true},
		{name: "execute", riskLevel: "execute", wantDestructive: true},
		{name: "high", riskLevel: "high", wantDestructive: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			annotations := mcpToolAnnotations(ToolCapability{
				Name:      "tool." + tc.name,
				Title:     "Tool " + tc.name,
				RiskLevel: tc.riskLevel,
			})

			if annotations["title"] != "Tool "+tc.name {
				t.Fatalf("title = %#v", annotations["title"])
			}
			if annotations["readOnlyHint"] != tc.wantReadOnly {
				t.Fatalf("readOnlyHint = %#v, want %v", annotations["readOnlyHint"], tc.wantReadOnly)
			}
			if annotations["destructiveHint"] != tc.wantDestructive {
				t.Fatalf("destructiveHint = %#v, want %v", annotations["destructiveHint"], tc.wantDestructive)
			}
			if annotations["idempotentHint"] != tc.wantIdempotent {
				t.Fatalf("idempotentHint = %#v, want %v", annotations["idempotentHint"], tc.wantIdempotent)
			}
			if annotations["openWorldHint"] != true {
				t.Fatalf("openWorldHint = %#v, want true", annotations["openWorldHint"])
			}
		})
	}
}

func TestRunKnowledgeSearch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/ai/knowledge/search" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer profile-token" {
			t.Fatalf("authorization = %q", got)
		}
		if got := r.Header.Get("X-Soha-Skill-ID"); got != "knowledge-researcher" {
			t.Fatalf("skill header = %q", got)
		}
		var input KnowledgeSearchRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if strings.Join(input.KnowledgeBaseIDs, ",") != "runbooks,handbook" || input.Query != "rollback" || input.TopK != 3 {
			t.Fatalf("unexpected search input %#v", input)
		}
		if input.Filters == nil || strings.Join(input.Filters.SourceIDs, ",") != "git-main" {
			t.Fatalf("unexpected filters %#v", input.Filters)
		}
		writeJSON(t, w, map[string]any{"data": map[string]any{
			"query": "rollback", "candidateCount": 7, "timingMs": 12, "noAnswer": false, "traceId": "trace-1",
			"hits": []map[string]any{{
				"chunkId": "chunk-1", "documentId": "doc-1", "knowledgeBaseId": "runbooks", "title": "Rollback guide",
				"content": "Use the verified rollback procedure.", "score": 0.92, "lexicalScore": 0.8, "vectorScore": 0.95,
				"citation": map[string]any{"id": "citation:chunk-1", "knowledgeBaseId": "runbooks", "documentId": "doc-1", "documentTitle": "Rollback guide", "chunkId": "chunk-1", "location": map[string]any{"uri": "https://docs/runbook"}, "uri": "https://docs/runbook", "score": 0.92, "contentHash": "sha256:abc"},
			}},
			"citations": []map[string]any{{"id": "citation:chunk-1", "knowledgeBaseId": "runbooks", "documentId": "doc-1", "documentTitle": "Rollback guide", "chunkId": "chunk-1", "location": map[string]any{"uri": "https://docs/runbook"}, "uri": "https://docs/runbook", "score": 0.92, "contentHash": "sha256:abc"}},
		}})
	}))
	defer server.Close()

	var out, stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"knowledge", "search", "--base-ids", "runbooks, handbook,runbooks", "--query", " rollback ",
		"--top-k", "3", "--source-ids", "git-main", "--profile", "dev",
	}, Runtime{Out: &out, Err: &stderr, ConfigPath: writeTestConfig(t, server.URL)})
	if code != 0 {
		t.Fatalf("knowledge search returned %d: %s", code, stderr.String())
	}
	for _, want := range []string{"trace: trace-1", "hits=1 candidates=7", "Rollback guide", "document=doc-1", "https://docs/runbook"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("summary missing %q: %s", want, out.String())
		}
	}
}

func TestRunKnowledgeSearchValidatesRequiredFlags(t *testing.T) {
	for _, args := range [][]string{
		{"knowledge", "search", "--query", "rollback"},
		{"knowledge", "search", "--base-ids", "runbooks"},
		{"knowledge", "search", "--base-ids", "runbooks", "--query", "rollback", "--top-k", "51"},
	} {
		var stderr bytes.Buffer
		if code := Run(context.Background(), args, Runtime{Out: &bytes.Buffer{}, Err: &stderr, ConfigPath: filepath.Join(t.TempDir(), "private", "missing.json")}); code == 0 {
			t.Fatalf("expected validation failure for %v", args)
		}
	}
}

func TestRunMCPInstallUsesCurrentProfile(t *testing.T) {
	var out bytes.Buffer
	code := Run(context.Background(), []string{
		"mcp", "install",
		"--command", "/usr/local/bin/soha",
		"--ai-client-id", "codex-local",
		"--ai-client", "Codex",
		"--skill-id", "k8s-sre",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, "https://soha.example"),
	})
	if code != 0 {
		t.Fatalf("mcp install returned %d", code)
	}
	text := out.String()
	for _, want := range []string{`"/usr/local/bin/soha"`, `"mcp"`, `"--profile"`, `"dev"`, `"--base-url"`, `"https://soha.example"`, `"--ai-client-id"`, `"codex-local"`, `"--ai-client"`, `"Codex"`, `"--skill-id"`, `"k8s-sre"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("mcp install output missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, `"start"`) {
		t.Fatalf("mcp install should use the direct MCP entry point: %q", text)
	}
}

func TestRunSkillListAndInstall(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	dest := t.TempDir()
	writeSkill(t, source, "delivery-developer", "# Delivery Developer\n")
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")

	var listOut bytes.Buffer
	code := Run(ctx, []string{"skill", "list", "--source", source}, Runtime{Out: &listOut, Err: &bytes.Buffer{}})
	if code != 0 {
		t.Fatalf("skill list returned %d", code)
	}
	if listOut.String() != "delivery-developer\nk8s-sre\n" {
		t.Fatalf("unexpected skill list output %q", listOut.String())
	}

	var installOut bytes.Buffer
	code = Run(ctx, []string{"skill", "install", "--source", source, "--dest", dest, "delivery-developer"}, Runtime{
		Out: &installOut,
		Err: &bytes.Buffer{},
	})
	if code != 0 {
		t.Fatalf("skill install returned %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(dest, "delivery-developer", "SKILL.md"))
	if err != nil {
		t.Fatalf("read installed skill: %v", err)
	}
	if string(raw) != "# Delivery Developer\n" {
		t.Fatalf("unexpected installed skill content %q", string(raw))
	}

	var errOut bytes.Buffer
	code = Run(ctx, []string{"skill", "install", "--source", source, "--dest", dest, "delivery-developer"}, Runtime{
		Out: &bytes.Buffer{},
		Err: &errOut,
	})
	if code == 0 {
		t.Fatalf("expected duplicate skill install to fail")
	}
	if !strings.Contains(errOut.String(), "--overwrite") {
		t.Fatalf("expected overwrite guidance, got %q", errOut.String())
	}
}

func TestRunSkillLifecycle(t *testing.T) {
	ctx := context.Background()
	dest := filepath.Join(t.TempDir(), "skills")
	sourceV1 := t.TempDir()
	writeSkill(t, sourceV1, "delivery-developer", "# Delivery Developer v1\n")
	writeSkill(t, sourceV1, "k8s-sre", "# K8s SRE v1\n")

	var stderr bytes.Buffer
	if code := Run(ctx, []string{"skill", "install", "--source", sourceV1, "--dest", dest, "--all"}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code != 0 {
		t.Fatalf("skill install returned %d: %s", code, stderr.String())
	}

	sourceV2 := t.TempDir()
	writeSkill(t, sourceV2, "delivery-developer", "# Delivery Developer v2\n")
	writeSkill(t, sourceV2, "k8s-sre", "# K8s SRE v1\n")
	stderr.Reset()
	if code := Run(ctx, []string{"skill", "update", "--source", sourceV2, "--dest", dest}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code != 0 {
		t.Fatalf("skill update returned %d: %s", code, stderr.String())
	}
	assertFileContent(t, filepath.Join(dest, "delivery-developer", "SKILL.md"), "# Delivery Developer v2\n")

	var statusOut bytes.Buffer
	if code := Run(ctx, []string{"skill", "status", "--dest", dest, "--json"}, Runtime{Out: &statusOut, Err: &stderr}); code != 0 {
		t.Fatalf("skill status returned %d: %s", code, stderr.String())
	}
	for _, want := range []string{`"managed": true`, `"drifted": false`, `"previous"`} {
		if !strings.Contains(statusOut.String(), want) {
			t.Fatalf("skill status missing %q: %s", want, statusOut.String())
		}
	}

	stderr.Reset()
	if code := Run(ctx, []string{"skill", "rollback", "--dest", dest}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code != 0 {
		t.Fatalf("skill rollback returned %d: %s", code, stderr.String())
	}
	assertFileContent(t, filepath.Join(dest, "delivery-developer", "SKILL.md"), "# Delivery Developer v1\n")

	stderr.Reset()
	if code := Run(ctx, []string{"skill", "remove", "--dest", dest, "delivery-developer"}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code != 0 {
		t.Fatalf("skill remove returned %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dest, "delivery-developer")); !os.IsNotExist(err) {
		t.Fatalf("removed skill still exists: %v", err)
	}
	assertFileContent(t, filepath.Join(dest, "k8s-sre", "SKILL.md"), "# K8s SRE v1\n")

	stderr.Reset()
	if code := Run(ctx, []string{"skill", "rollback", "--dest", dest}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code != 0 {
		t.Fatalf("skill rollback after remove returned %d: %s", code, stderr.String())
	}
	assertFileContent(t, filepath.Join(dest, "delivery-developer", "SKILL.md"), "# Delivery Developer v1\n")

	auditRaw, err := os.ReadFile(filepath.Join(skillStateRoot(dest), "audit.jsonl"))
	if err != nil {
		t.Fatalf("read skill audit: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(auditRaw)), "\n")
	if len(lines) != 7 {
		t.Fatalf("got %d audit events, want 7: %s", len(lines), auditRaw)
	}
	for _, line := range lines {
		var event skillAuditEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("decode audit event: %v", err)
		}
		if event.SchemaVersion != skillAuditEventSchema || !strings.HasPrefix(event.Checksum, "sha256:") {
			t.Fatalf("invalid audit event: %#v", event)
		}
	}
}

func TestRunSkillRollbackRejectsTamperedPreviousGeneration(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "skills")
	sourceV1 := t.TempDir()
	writeSkill(t, sourceV1, "k8s-sre", "# K8s SRE v1\n")
	if code := Run(context.Background(), []string{"skill", "install", "--source", sourceV1, "--dest", dest, "--all"}, Runtime{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}); code != 0 {
		t.Fatalf("initial skill install returned %d", code)
	}
	sourceV2 := t.TempDir()
	writeSkill(t, sourceV2, "k8s-sre", "# K8s SRE v2\n")
	if code := Run(context.Background(), []string{"skill", "update", "--source", sourceV2, "--dest", dest}, Runtime{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}}); code != 0 {
		t.Fatalf("skill update returned %d", code)
	}
	state, err := readSkillInstallState(dest)
	if err != nil || state.Previous == nil {
		t.Fatalf("read previous generation: %#v, %v", state, err)
	}
	previousSkill := filepath.Join(skillStateRoot(dest), "versions", state.Previous.ID, "k8s-sre", "SKILL.md")
	if err := os.WriteFile(previousSkill, []byte("tampered\n"), 0o644); err != nil {
		t.Fatalf("tamper previous generation: %v", err)
	}
	var stderr bytes.Buffer
	if code := Run(context.Background(), []string{"skill", "rollback", "--dest", dest}, Runtime{Out: &bytes.Buffer{}, Err: &stderr}); code == 0 {
		t.Fatalf("tampered rollback unexpectedly succeeded")
	}
	if !strings.Contains(stderr.String(), "integrity verification") {
		t.Fatalf("unexpected rollback error: %s", stderr.String())
	}
	assertFileContent(t, filepath.Join(dest, "k8s-sre", "SKILL.md"), "# K8s SRE v2\n")
}

func TestRunSetupProjectScope(t *testing.T) {
	project := t.TempDir()
	t.Chdir(project)
	source := t.TempDir()
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "delivery-developer", "# Delivery Developer\n")

	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"setup", "--client", "codex", "--scope", "project", "--mode", "both",
		"--source", source, "--skills", "delivery-developer", "--command", "/opt/bin/soha",
	}, Runtime{Out: &bytes.Buffer{}, Err: &stderr, ConfigPath: filepath.Join(t.TempDir(), "private", "soha.json")})
	if code != 0 {
		t.Fatalf("project setup returned %d: %s", code, stderr.String())
	}
	for _, path := range []string{
		filepath.Join(project, ".codex", "config.toml"),
		filepath.Join(project, ".agents", "skills", "soha", "SKILL.md"),
		filepath.Join(project, ".soha", "skills", "delivery-developer", "SKILL.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("project setup did not write %s: %v", path, err)
		}
	}
}

func assertFileContent(t *testing.T, path, expected string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(raw) != expected {
		t.Fatalf("unexpected content in %s: %q", path, string(raw))
	}
}

func TestRunSetupMCPModeAndCheck(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	configPath := filepath.Join(t.TempDir(), "private", "soha.json")
	codexConfig := filepath.Join(t.TempDir(), "config.toml")
	args := []string{
		"setup", "--client", "codex", "--mode", "mcp",
		"--base-url", "soha.internal.example",
		"--codex-config", codexConfig,
		"--command", "/opt/bin/soha",
		"--skills-source", filepath.Join(t.TempDir(), "must-not-be-read"),
	}
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), args, Runtime{Out: &out, Err: &stderr, ConfigPath: configPath}); code != 0 {
		t.Fatalf("setup mcp returned %d: %s", code, stderr.String())
	}
	raw, err := os.ReadFile(codexConfig)
	if err != nil {
		t.Fatalf("read Codex config: %v", err)
	}
	for _, want := range []string{
		`[mcp_servers.soha]`,
		`command = "/opt/bin/soha"`,
		`args = ["mcp", "--profile", "default", "--base-url", "https://soha.internal.example"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("Codex MCP config missing %q:\n%s", want, string(raw))
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "soha", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("mcp-only setup wrote a skill package: %v", err)
	}

	out.Reset()
	stderr.Reset()
	checkArgs := append(append([]string(nil), args...), "--check")
	if code := Run(context.Background(), checkArgs, Runtime{Out: &out, Err: &stderr, ConfigPath: configPath}); code != 0 {
		t.Fatalf("setup check returned %d: %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Checked Codex MCP server soha") {
		t.Fatalf("setup check output missing MCP result: %q", out.String())
	}
}

func TestRunSetupSkillModeDoesNotWriteMCPConfig(t *testing.T) {
	source := t.TempDir()
	dest := t.TempDir()
	configPath := filepath.Join(t.TempDir(), "private", "soha.json")
	codexConfig := filepath.Join(t.TempDir(), "config.toml")
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "delivery-developer", "# Delivery Developer\n")
	args := []string{
		"setup", "--client=codex", "--mode", "skill",
		"--source", source,
		"--skills", "delivery-developer",
		"--dest", dest,
		"--no-runtime-skills",
		"--codex-config", codexConfig,
		"--command", "/opt/bin/soha",
	}
	var out, stderr bytes.Buffer
	if code := Run(context.Background(), args, Runtime{Out: &out, Err: &stderr, ConfigPath: configPath}); code != 0 {
		t.Fatalf("setup skill returned %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(codexConfig); !os.IsNotExist(err) {
		t.Fatalf("skill-only setup wrote MCP config: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "soha", "SKILL.md")); err != nil {
		t.Fatalf("skill-only setup did not install meta skill: %v", err)
	}

	out.Reset()
	stderr.Reset()
	checkArgs := append(append([]string(nil), args...), "--check")
	if code := Run(context.Background(), checkArgs, Runtime{Out: &out, Err: &stderr, ConfigPath: configPath}); code != 0 {
		t.Fatalf("skill setup check returned %d: %s", code, stderr.String())
	}
	if !strings.Contains(out.String(), "Checked Codex Soha skill package") {
		t.Fatalf("skill setup check output missing skill result: %q", out.String())
	}
}

func TestRunSetupDoesNotPersistProfileWhenTargetConfigFails(t *testing.T) {
	configPath := writeTestConfig(t, "https://before.example")
	blockedParent := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blockedParent, []byte("blocked\n"), 0o600); err != nil {
		t.Fatalf("write blocking file: %v", err)
	}
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{
		"setup", "--client", "codex", "--mode", "mcp",
		"--profile", "dev",
		"--base-url", "https://after.example",
		"--codex-config", filepath.Join(blockedParent, "config.toml"),
	}, Runtime{Out: &bytes.Buffer{}, Err: &stderr, ConfigPath: configPath})
	if code == 0 {
		t.Fatalf("setup unexpectedly succeeded with an invalid target config path")
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("reload Soha config: %v", err)
	}
	if got := cfg.Profiles["dev"].ServerURL; got != "https://before.example" {
		t.Fatalf("failed setup persisted profile URL %q", got)
	}
}

func TestRunAddCodexInstallsMCPAndSkills(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	dest := t.TempDir()
	runtimeDest := t.TempDir()
	codexConfig := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(codexConfig, []byte("[mcp_servers]\n\n[mcp_servers.antd]\ncommand = \"antd\"\nargs = [\"mcp\"]\n"), 0o600); err != nil {
		t.Fatalf("write codex config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(source), "index.json"), []byte(`{"skills":[]}`+"\n"), 0o644); err != nil {
		t.Fatalf("write skills index: %v", err)
	}
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "delivery-developer", "# Delivery Developer\n")
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")

	var out bytes.Buffer
	code := Run(ctx, []string{
		"add", "codex",
		"--source", source,
		"--dest", dest,
		"--runtime-skill-dest", runtimeDest,
		"--codex-config", codexConfig,
		"--command", "/tmp/soha",
		"--skills", "k8s-sre,delivery-developer",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, "https://soha.example"),
	})
	if code != 0 {
		t.Fatalf("add codex returned %d, output %q", code, out.String())
	}
	raw, err := os.ReadFile(codexConfig)
	if err != nil {
		t.Fatalf("read codex config: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		`[mcp_servers.antd]`,
		`[mcp_servers.soha]`,
		`type = "stdio"`,
		`command = "/tmp/soha"`,
		`args = ["mcp", "--profile", "dev", "--base-url", "https://soha.example", "--ai-client-id", "profile-client", "--ai-client", "Codex", "--skill-id", "profile-skill"]`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("codex config missing %q in:\n%s", want, text)
		}
	}
	if strings.Count(text, "[mcp_servers.soha]") != 1 {
		t.Fatalf("expected one soha MCP section, got config:\n%s", text)
	}
	wrapper, err := os.ReadFile(filepath.Join(dest, "soha", "SKILL.md"))
	if err != nil {
		t.Fatalf("read codex skill wrapper: %v", err)
	}
	for _, want := range []string{"name: soha", "# Soha", "## Create An Application Service", "delivery-developer.md"} {
		if !strings.Contains(string(wrapper), want) {
			t.Fatalf("wrapper missing %q in:\n%s", want, string(wrapper))
		}
	}
	reference, err := os.ReadFile(filepath.Join(dest, "soha", "references", "skills", "k8s-sre.md"))
	if err != nil {
		t.Fatalf("read copied reference skill: %v", err)
	}
	if string(reference) != "# K8s SRE\n" {
		t.Fatalf("unexpected reference content %q", string(reference))
	}
	runtimeSkill, err := os.ReadFile(filepath.Join(runtimeDest, "k8s-sre", "SKILL.md"))
	if err != nil {
		t.Fatalf("read runtime skill: %v", err)
	}
	if string(runtimeSkill) != "# K8s SRE\n" {
		t.Fatalf("unexpected runtime skill content %q", string(runtimeSkill))
	}
}

func TestRunAddCodexUpsertsExistingMCPSection(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	dest := t.TempDir()
	codexConfig := filepath.Join(t.TempDir(), "config.toml")
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")
	initial := "[mcp_servers]\n\n[mcp_servers.soha]\ncommand = \"old\"\nargs = [\"old\"]\n\n[mcp_servers.node_repl]\ncommand = \"node\"\n"
	if err := os.WriteFile(codexConfig, []byte(initial), 0o600); err != nil {
		t.Fatalf("write codex config: %v", err)
	}

	var out bytes.Buffer
	code := Run(ctx, []string{
		"add", "codex",
		"--profile", "local",
		"--source", source,
		"--dest", dest,
		"--runtime-skill-dest", t.TempDir(),
		"--codex-config", codexConfig,
		"--command", "/opt/bin/soha",
		"--skill-id", "k8s-sre",
		"--skills", "k8s-sre",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: writeTestConfig(t, "https://soha.example"),
	})
	if code != 0 {
		t.Fatalf("add codex returned %d, output %q", code, out.String())
	}
	raw, err := os.ReadFile(codexConfig)
	if err != nil {
		t.Fatalf("read codex config: %v", err)
	}
	text := string(raw)
	if strings.Count(text, "[mcp_servers.soha]") != 1 {
		t.Fatalf("expected one soha MCP section, got config:\n%s", text)
	}
	if strings.Contains(text, `command = "old"`) || strings.Contains(text, `args = ["old"]`) {
		t.Fatalf("old MCP section was not replaced:\n%s", text)
	}
	for _, want := range []string{
		`[mcp_servers.node_repl]`,
		`command = "/opt/bin/soha"`,
		`args = ["mcp", "--profile", "local", "--ai-client-id", "codex-local", "--ai-client", "Codex", "--skill-id", "k8s-sre"]`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("config missing %q in:\n%s", want, text)
		}
	}
}

func TestRunAddCodexConfiguresProfileServer(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")
	configPath := filepath.Join(t.TempDir(), "private", "config.json")
	codexConfig := filepath.Join(t.TempDir(), "config.toml")

	var out bytes.Buffer
	code := Run(ctx, []string{
		"add", "codex",
		"--source", source,
		"--dest", t.TempDir(),
		"--no-runtime-skills",
		"--codex-config", codexConfig,
		"--command", "/tmp/soha",
		"--skills", "k8s-sre",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("add codex returned %d, output %q", code, out.String())
	}
	cfg, err := loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	profile := cfg.Profiles["default"]
	if profile.ServerURL != defaultServerURL {
		t.Fatalf("default server URL = %q, want %q", profile.ServerURL, defaultServerURL)
	}
	if profile.AIClientID != "codex-local" || profile.AIClientName != "Codex" || profile.Source != "codex" {
		t.Fatalf("unexpected generated profile context: %#v", profile)
	}

	out.Reset()
	code = Run(ctx, []string{
		"add", "codex",
		"--profile", "cloud",
		"--server", "api.example.com",
		"--source", source,
		"--dest", t.TempDir(),
		"--no-runtime-skills",
		"--codex-config", codexConfig,
		"--command", "/tmp/soha",
		"--skills", "k8s-sre",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("add codex with server override returned %d, output %q", code, out.String())
	}
	cfg, err = loadConfig(configPath)
	if err != nil {
		t.Fatalf("load config after override: %v", err)
	}
	if got := cfg.Profiles["cloud"].ServerURL; got != "https://api.example.com" {
		t.Fatalf("server override = %q, want https://api.example.com", got)
	}
}

func TestRunAddInteractiveSelectsTargets(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	source := t.TempDir()
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")
	configPath := filepath.Join(t.TempDir(), "private", "config.json")

	var out bytes.Buffer
	code := Run(ctx, []string{
		"add",
		"--source", source,
		"--command", "/tmp/soha",
		"--skills", "k8s-sre",
		"--no-runtime-skills",
	}, Runtime{
		In:         strings.NewReader("1,3\n"),
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: configPath,
	})
	if code != 0 {
		t.Fatalf("interactive add returned %d, output %q", code, out.String())
	}
	if !strings.Contains(out.String(), "Select AI agents or IDEs") {
		t.Fatalf("interactive prompt missing from output: %q", out.String())
	}
	codexConfig, err := os.ReadFile(filepath.Join(home, ".codex", "config.toml"))
	if err != nil {
		t.Fatalf("read codex config: %v", err)
	}
	if !strings.Contains(string(codexConfig), `[mcp_servers.soha]`) {
		t.Fatalf("codex config missing soha MCP section:\n%s", string(codexConfig))
	}
	cursorConfig, err := os.ReadFile(filepath.Join(home, ".cursor", "mcp.json"))
	if err != nil {
		t.Fatalf("read cursor config: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(cursorConfig, &decoded); err != nil {
		t.Fatalf("decode cursor config: %v\n%s", err, string(cursorConfig))
	}
	servers, ok := decoded["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("cursor config has invalid mcpServers: %#v", decoded)
	}
	if _, ok := servers["soha"]; !ok {
		t.Fatalf("cursor config missing soha MCP entry: %#v", decoded)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "soha", "SKILL.md")); err != nil {
		t.Fatalf("codex skill package missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor", "skills-cursor", "soha", "SKILL.md")); err != nil {
		t.Fatalf("cursor skill package missing: %v", err)
	}
}

func TestRunAddKiroUpdatesJSONCConfig(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	writeSohaAgentSkill(t, source)
	writeSkill(t, source, "k8s-sre", "# K8s SRE\n")
	configPath := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(configPath, []byte("{\n  \"mcpServers\": {\n    // existing comment\n    \"old\": {\"command\": \"old\", \"args\": []}\n  }\n}\n"), 0o600); err != nil {
		t.Fatalf("write JSONC config: %v", err)
	}

	var out bytes.Buffer
	code := Run(ctx, []string{
		"add", "kiro",
		"--config", configPath,
		"--source", source,
		"--dest", t.TempDir(),
		"--command", "/tmp/soha",
		"--skills", "k8s-sre",
		"--no-runtime-skills",
	}, Runtime{
		Out:        &out,
		Err:        &bytes.Buffer{},
		ConfigPath: filepath.Join(t.TempDir(), "private", "config.json"),
	})
	if code != 0 {
		t.Fatalf("add kiro returned %d, output %q", code, out.String())
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read Kiro config: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode rewritten Kiro config: %v\n%s", err, string(raw))
	}
	servers, ok := decoded["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("Kiro config has invalid mcpServers: %#v", decoded)
	}
	if _, ok := servers["old"]; !ok {
		t.Fatalf("existing MCP entry was not preserved: %#v", decoded)
	}
	soha, ok := servers["soha"].(map[string]any)
	if !ok {
		t.Fatalf("Kiro config has invalid soha entry: %#v", servers)
	}
	if soha["command"] != "/tmp/soha" || soha["disabled"] != false {
		t.Fatalf("unexpected soha Kiro entry: %#v", soha)
	}
}

func writeTestConfig(t *testing.T, serverURL string) string {
	t.Helper()
	return writeTestConfigWithProfile(t, ProfileConfig{
		ServerURL:    serverURL,
		AccessToken:  "profile-token",
		UserID:       "u-1",
		UserName:     "Ada",
		AIClientID:   "profile-client",
		AIClientName: "Codex",
		SkillID:      "profile-skill",
		Source:       "profile-source",
	})
}

const testV2SessionID = "11111111-1111-4111-8111-111111111111"

func writeTestConfigWithProfile(t *testing.T, profile ProfileConfig) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private", "config.json")
	writeTestProfileAtPath(t, path, "dev", profile, true)
	return path
}

func writeTestProfileAtPath(t *testing.T, path, name string, profile ProfileConfig, makeCurrent bool) {
	t.Helper()
	if profile.AccessToken == "" && profile.RefreshToken == "" {
		cfg, err := loadConfig(path)
		if err != nil {
			t.Fatalf("load config: %v", err)
		}
		if makeCurrent {
			cfg.CurrentProfile = name
		}
		cfg.SchemaVersion = 2
		cfg.Profiles[name] = profile
		if err := saveConfig(path, cfg); err != nil {
			t.Fatalf("save config: %v", err)
		}
		return
	}
	kind := profile.CredentialKind
	protocolVersion := profile.ProtocolVersion
	sessionID := ""
	var refreshExpiresAt, absoluteExpiresAt *time.Time
	if profile.RefreshToken != "" {
		if kind == "" {
			kind = "session"
		}
		if protocolVersion == 0 {
			protocolVersion = 2
		}
		if profile.credential != nil && profile.credential.SessionID != "" {
			sessionID = profile.credential.SessionID
		} else {
			sessionID = testV2SessionID
		}
		idle := time.Now().Add(7 * 24 * time.Hour)
		abs := time.Now().Add(30 * 24 * time.Hour)
		refreshExpiresAt = &idle
		absoluteExpiresAt = &abs
	} else if kind == "" {
		kind = "personal_access_token"
	}
	envelope := credentialEnvelope{
		Version:           2,
		Server:            canonicalServerURL(profile.ServerURL),
		Profile:           name,
		Kind:              kind,
		ProtocolVersion:   protocolVersion,
		AccessToken:       profile.AccessToken,
		RefreshToken:      profile.RefreshToken,
		ExpiresAt:         profile.ExpiresAt,
		RefreshExpiresAt:  refreshExpiresAt,
		AbsoluteExpiresAt: absoluteExpiresAt,
		SessionID:         sessionID,
		Generation:        1,
	}
	rt := Runtime{ConfigPath: path, Err: &bytes.Buffer{}}
	if err := saveAuthenticatedProfile(context.Background(), rt, name, profile, envelope, "file", makeCurrent); err != nil {
		t.Fatalf("save authenticated test profile %q: %v", name, err)
	}
}

func writeSkill(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create skill dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write skill: %v", err)
	}
}

func writeSohaAgentSkill(t *testing.T, source string) {
	t.Helper()
	root := filepath.Join(source, "agent-skills", "soha")
	if err := os.MkdirAll(filepath.Join(root, "agents"), 0o755); err != nil {
		t.Fatalf("create Soha agent skill fixture: %v", err)
	}
	markdown := "---\nname: soha\ndescription: Use Soha MCP and delivery workflows.\n---\n\n# Soha\n\n## Create An Application Service\n\nRead delivery-developer.md.\n"
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(markdown), 0o644); err != nil {
		t.Fatalf("write Soha agent skill fixture: %v", err)
	}
	openai := "interface:\n  display_name: \"Soha\"\n  short_description: \"Soha workflows\"\n  default_prompt: \"Use $soha for delivery work.\"\n"
	if err := os.WriteFile(filepath.Join(root, "agents", "openai.yaml"), []byte(openai), 0o644); err != nil {
		t.Fatalf("write Soha agent metadata fixture: %v", err)
	}
}

func cloudFleetDiagnosticsFixture() map[string]any {
	return map[string]any{
		"tenantId": "tenant-1",
		"fleetId":  "fleet-1",
		"mode":     "agent",
		"status":   "degraded",
		"clusterStatusCounts": map[string]any{
			"total":     2,
			"available": 1,
			"degraded":  1,
			"unknown":   0,
		},
		"capabilityStatusCounts": map[string]any{
			"available":   11,
			"partial":     1,
			"unsupported": 1,
		},
		"capabilityGaps": []map[string]any{
			{
				"key":                   "helm.releases",
				"missingClusterIds":     []string{"cluster-2"},
				"partialClusterIds":     []string{},
				"unsupportedClusterIds": []string{},
				"reasons":               []map[string]any{},
			},
			{
				"key":                   "pod.exec",
				"missingClusterIds":     []string{},
				"partialClusterIds":     []string{"cluster-2"},
				"unsupportedClusterIds": []string{},
				"reasons": []map[string]any{
					{
						"clusterId": "cluster-2",
						"status":    "partial",
						"reason":    "interactive terminal requires agent 0.2.0",
					},
				},
			},
			{
				"key":                   "port.forward",
				"missingClusterIds":     []string{},
				"partialClusterIds":     []string{},
				"unsupportedClusterIds": []string{"cluster-2"},
				"reasons":               []map[string]any{},
			},
		},
		"clusters": []map[string]any{
			{
				"clusterId":   "cluster-1",
				"clusterName": "acme-primary",
				"displayName": "Acme Primary",
				"status":      "available",
				"counts": map[string]any{
					"available":   7,
					"partial":     0,
					"unsupported": 0,
				},
				"degradedCapabilities": []map[string]any{},
				"missingCapabilities":  []string{},
			},
			{
				"clusterId":   "cluster-2",
				"clusterName": "acme-edge",
				"displayName": "Acme Edge",
				"status":      "degraded",
				"counts": map[string]any{
					"available":   4,
					"partial":     1,
					"unsupported": 1,
				},
				"degradedCapabilities": []map[string]any{
					{
						"key":    "pod.exec",
						"status": "partial",
						"reason": "interactive terminal requires agent 0.2.0",
					},
					{
						"key":    "port.forward",
						"status": "unsupported",
					},
				},
				"missingCapabilities": []string{"helm.releases"},
			},
		},
		"message": "One or more assigned clusters have partial, unsupported, missing, or unknown managed-agent capabilities.",
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("write JSON: %v", err)
	}
}
