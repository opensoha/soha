package sohacli

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

func TestDetectBrowserLoginEnvironment(t *testing.T) {
	baseEnv := func(overrides map[string]string) func(string) string {
		return func(key string) string { return overrides[key] }
	}
	for _, tc := range []struct {
		name      string
		goos      string
		env       map[string]string
		container bool
		wantOK    bool
		wantSub   string
	}{
		{name: "local macOS desktop", goos: "darwin", wantOK: true},
		{name: "local linux with DISPLAY", goos: "linux", env: map[string]string{"DISPLAY": ":0"}, wantOK: true},
		{name: "local linux with WAYLAND_DISPLAY", goos: "linux", env: map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, wantOK: true},
		{name: "local WSL linux", goos: "linux", env: map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, wantOK: true},
		{name: "SSH session", goos: "darwin", env: map[string]string{"SSH_CONNECTION": "1.2.3.4 22 5.6.7.8 22"}, wantSub: "SSH"},
		{name: "CI environment", goos: "darwin", env: map[string]string{"CI": "true"}, wantSub: "CI"},
		{name: "CI=false allowed", goos: "darwin", env: map[string]string{"CI": "false"}, wantOK: true},
		{name: "container environment", goos: "linux", env: map[string]string{"DISPLAY": ":0"}, container: true, wantSub: "container"},
		{name: "headless linux", goos: "linux", wantSub: "headless"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := Runtime{
				goos:        tc.goos,
				lookupEnv:   baseEnv(tc.env),
				isContainer: func() bool { return tc.container },
			}
			ok, reason := detectBrowserLoginEnvironment(rt)
			if ok != tc.wantOK {
				t.Fatalf("detectBrowserLoginEnvironment() = (%v, %q), want ok=%v", ok, reason, tc.wantOK)
			}
			if tc.wantSub != "" && !strings.Contains(reason, tc.wantSub) {
				t.Fatalf("reason = %q, want substring %q", reason, tc.wantSub)
			}
		})
	}
}

func TestAutoLoginUsesBrowserPKCEAndBrandedCallbackPage(t *testing.T) {
	var createdReq sohaapi.DesktopAuthAttemptCreateRequest
	var callbackBody string
	var callbackCSP string
	var callbackStatus int
	callbackDone := make(chan struct{})
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/options":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"enabled":            true,
				"supportsGovernedAI": true,
				"protocolVersion":    2,
				"supportedMethods":   []string{"key", "browser_pkce", "device_code"},
				"verificationOrigin": server.URL,
			}})
		case "/api/v1/auth/desktop/attempts":
			if err := json.NewDecoder(r.Body).Decode(&createdReq); err != nil {
				t.Errorf("decode create attempt: %v", err)
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"attemptId":        "att-cli-1",
				"authorizationUrl": server.URL + "/api/v1/auth/desktop/attempts/att-cli-1/start",
				"expiresAt":        time.Now().Add(5 * time.Minute),
			}})
		case "/api/v1/auth/desktop/attempts/att-cli-1/exchange":
			var req sohaapi.DesktopAuthAttemptExchangeRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode exchange: %v", err)
			}
			sum := sha256.Sum256([]byte(req.CodeVerifier))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != createdReq.CodeChallenge {
				t.Errorf("PKCE verifier mismatch")
			}
			if req.Code != "pkce-code-123" {
				t.Errorf("unexpected exchange code %q", req.Code)
			}
			writeJSON(t, w, authV2Result())
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	path := authV2ConfigPath(t)
	var out, diag bytes.Buffer
	rt := Runtime{
		In:              strings.NewReader(""),
		Out:             &out,
		Err:             &diag,
		ConfigPath:      path,
		isTerminalInput: func() bool { return true },
		goos:            "darwin",
		lookupEnv:       func(string) string { return "" },
		isContainer:     func() bool { return false },
		OpenBrowser: func(authURL string) error {
			if !strings.HasSuffix(authURL, "/api/v1/auth/desktop/attempts/att-cli-1/start") {
				t.Errorf("unexpected authURL %q", authURL)
			}
			go func() {
				defer close(callbackDone)
				callbackURL, _ := url.Parse(createdReq.RedirectURI)
				q := callbackURL.Query()
				q.Set("attempt", "att-cli-1")
				q.Set("code", "pkce-code-123")
				callbackURL.RawQuery = q.Encode()
				resp, err := http.Get(callbackURL.String())
				if err != nil {
					t.Errorf("callback GET failed: %v", err)
					return
				}
				defer func() { _ = resp.Body.Close() }()
				body, _ := io.ReadAll(resp.Body)
				callbackStatus = resp.StatusCode
				callbackCSP = resp.Header.Get("Content-Security-Policy")
				callbackBody = string(body)
			}()
			return nil
		},
	}

	code := Run(t.Context(), []string{
		"login", "--server", server.URL, "--profile", "pkce",
		"--credential-store", "file",
		"--permission-keys", "ai.gateway.invoke,platform.clusters.view",
		"--governed-ai", "--ai-client-id", "codex", "--skill-id", "soha",
	}, rt)
	if code != 0 {
		t.Fatalf("login returned %d, out=%q err=%q", code, out.String(), diag.String())
	}
	if createdReq.ProviderID != "soha" || createdReq.ClientID != sohaapi.SohaCli {
		t.Fatalf("unexpected create attempt request: %#v", createdReq)
	}
	if createdReq.AccessMode != sohaapi.CredentialAccessModeGatewayOnly || createdReq.GovernedAI == nil || createdReq.GovernedAI.AIClientID != "codex" {
		t.Fatalf("expected governed AI binding in PKCE request, got %#v", createdReq)
	}
	if len(createdReq.PermissionKeys) != 2 {
		t.Fatalf("expected 2 permission keys, got %#v", createdReq.PermissionKeys)
	}
	<-callbackDone
	if callbackStatus != http.StatusOK || !strings.Contains(callbackBody, "登录成功") || !strings.Contains(callbackBody, "Soha CLI") {
		t.Fatalf("unexpected callback page status=%d body=%q", callbackStatus, callbackBody)
	}
	if !strings.Contains(callbackBody, `<canvas id="soha-ambient-sky"`) || !strings.Contains(callbackBody, "--soha-bg-wash: #f4f4f4;") || !strings.Contains(callbackBody, "--soha-bg-wash: #000000;") {
		t.Fatal("CLI callback page missing unified ambient sky canvas or exact Soha surface tokens")
	}
	if strings.Contains(callbackBody, "soha-connect://") || strings.Contains(callbackBody, "soha-work://") || strings.Contains(callbackBody, "window.location") {
		t.Fatal("CLI callback page must not auto-open any custom URL scheme")
	}
	if !strings.Contains(callbackCSP, "default-src 'none'") || !strings.Contains(callbackCSP, "'sha256-"+cliCallbackSkyScriptHash+"'") {
		t.Fatalf("unexpected callback CSP %q", callbackCSP)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	profile, err := hydrateProfile(rt, "pkce", cfg.Profiles["pkce"])
	if err != nil || profile.AccessToken != "test-access-new" || profile.AccessMode != string(sohaapi.CredentialAccessModeGatewayOnly) {
		t.Fatalf("unexpected saved PKCE profile: (%#v, %v)", profile, err)
	}
}

func TestCLICallbackPageThemeLocaleAndColorValidation(t *testing.T) {
	t.Run("explicit dark theme and English locale", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:50000/callback/tok?attempt=a1&code=c1&theme=dark&lang=en_US&bg=111111&border=334155&ink=f8fafc&radius=18&sky=1677ff,4096ff,38bdf8", nil)
		rec := httptest.NewRecorder()
		writeCLICallbackPage(rec, req, http.StatusOK, cliCallbackVariantSuccess)
		body := rec.Body.String()
		for _, want := range []string{
			`<html lang="en-US" data-theme="dark">`,
			`<canvas id="soha-ambient-sky"`,
			"--soha-bg-wash:#111111;",
			"--soha-border:#334155;",
			"--soha-ink:#f8fafc;",
			"--soha-card-radius:21px;",
			"Sign-In Complete",
			"Soha CLI · Device Authorization",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("callback HTML missing %q", want)
			}
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "'sha256-"+cliCallbackSkyScriptHash+"'") {
			t.Fatalf("CSP missing sky hash: %q", csp)
		}
	})

	t.Run("ignores out-of-range radius", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:50000/callback/tok?attempt=a1&code=c1&radius=999", nil)
		rec := httptest.NewRecorder()
		writeCLICallbackPage(rec, req, http.StatusOK, cliCallbackVariantSuccess)
		if strings.Contains(rec.Body.String(), "--soha-card-radius:") {
			t.Fatal("out-of-range radius should be ignored")
		}
	})

	t.Run("Accept-Language English fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:50000/callback/tok?attempt=a1&error=access_denied", nil)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		rec := httptest.NewRecorder()
		writeCLICallbackPage(rec, req, http.StatusOK, cliCallbackVariantCancelled)
		body := rec.Body.String()
		if !strings.Contains(body, `<html lang="en-US">`) || !strings.Contains(body, "Sign-In Cancelled") {
			t.Fatalf("expected English fallback, got %q", body[:min(len(body), 300)])
		}
	})

	t.Run("ignores non-hex CSS injection attempts", func(t *testing.T) {
		raw := "http://127.0.0.1:50000/callback/tok?attempt=a1&code=c1&bg=" + url.QueryEscape("red;body{display:none}")
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		rec := httptest.NewRecorder()
		writeCLICallbackPage(rec, req, http.StatusOK, cliCallbackVariantSuccess)
		if strings.Contains(rec.Body.String(), "display:none") {
			t.Fatal("malicious CSS param leaked into callback HTML")
		}
	})

	t.Run("emits :root:root override specificity for dark theme custom colors", func(t *testing.T) {
		raw := "http://127.0.0.1:50000/callback/tok?attempt=a1&code=c1&theme=dark&bg=111111&paper=222222"
		req := httptest.NewRequest(http.MethodGet, raw, nil)
		rec := httptest.NewRecorder()
		writeCLICallbackPage(rec, req, http.StatusOK, cliCallbackVariantSuccess)
		body := rec.Body.String()
		if !strings.Contains(body, ":root:root {") || !strings.Contains(body, "--soha-bg-wash:#111111;") {
			t.Fatalf("expected :root:root dark override block, got:\n%s", body)
		}
	})
}

func TestAutoLoginBrowserDenyDoesNotFallbackToDevice(t *testing.T) {
	var deviceCalls atomic.Int32
	var redirectURI string
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/cli/options":
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"enabled": true, "protocolVersion": 2,
				"supportedMethods":   []string{"key", "browser_pkce", "device_code"},
				"verificationOrigin": server.URL,
			}})
		case "/api/v1/auth/desktop/attempts":
			var req sohaapi.DesktopAuthAttemptCreateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			redirectURI = req.RedirectURI
			writeJSON(t, w, map[string]any{"data": map[string]any{
				"attemptId":        "att-deny",
				"authorizationUrl": server.URL + "/api/v1/auth/desktop/attempts/att-deny/start",
				"expiresAt":        time.Now().Add(time.Minute),
			}})
		case "/api/v1/auth/cli/device-authorizations":
			deviceCalls.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	var out, diag bytes.Buffer
	code := Run(t.Context(), []string{"login", "--server", server.URL, "--credential-store", "file"}, Runtime{
		In: strings.NewReader(""), Out: &out, Err: &diag, ConfigPath: authV2ConfigPath(t),
		isTerminalInput: func() bool { return true },
		goos:            "darwin",
		lookupEnv:       func(string) string { return "" },
		isContainer:     func() bool { return false },
		OpenBrowser: func(string) error {
			go func() {
				u, _ := url.Parse(redirectURI)
				q := u.Query()
				q.Set("attempt", "att-deny")
				q.Set("error", "access_denied")
				u.RawQuery = q.Encode()
				resp, err := http.Get(u.String())
				if err == nil {
					_ = resp.Body.Close()
				}
			}()
			return nil
		},
	})
	if code == 0 || deviceCalls.Load() != 0 || !strings.Contains(diag.String(), "access_denied") {
		t.Fatalf("deny must fail without device fallback: code=%d deviceCalls=%d stderr=%q", code, deviceCalls.Load(), diag.String())
	}
}

func TestAutoLoginFallbacksToDeviceCode(t *testing.T) {
	for _, tc := range []struct {
		name           string
		env            map[string]string
		goos           string
		container      bool
		methods        []string
		openErr        error
		listenErr      error
		wantReasonText string
	}{
		{name: "ssh", goos: "darwin", env: map[string]string{"SSH_TTY": "/dev/pts/1"}, methods: []string{"browser_pkce", "device_code"}, wantReasonText: "SSH session"},
		{name: "ci", goos: "darwin", env: map[string]string{"CI": "true"}, methods: []string{"browser_pkce", "device_code"}, wantReasonText: "CI environment"},
		{name: "container", goos: "linux", env: map[string]string{"DISPLAY": ":0"}, container: true, methods: []string{"browser_pkce", "device_code"}, wantReasonText: "container environment"},
		{name: "headless-linux", goos: "linux", methods: []string{"browser_pkce", "device_code"}, wantReasonText: "headless Linux"},
		{name: "older-server", goos: "darwin", methods: []string{"device_code", "key"}, wantReasonText: "does not advertise browser PKCE"},
		{name: "browser-open-error", goos: "darwin", methods: []string{"browser_pkce", "device_code"}, openErr: errors.New("no browser"), wantReasonText: "Could not open local browser"},
		{name: "loopback-bind-error", goos: "darwin", methods: []string{"browser_pkce", "device_code"}, listenErr: errors.New("port blocked"), wantReasonText: "loopback callback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deviceCreated atomic.Int32
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/auth/cli/options":
					writeJSON(t, w, map[string]any{"data": map[string]any{
						"enabled": true, "protocolVersion": 2,
						"supportedMethods":   tc.methods,
						"verificationOrigin": server.URL,
					}})
				case "/api/v1/auth/desktop/attempts":
					writeJSON(t, w, map[string]any{"data": map[string]any{
						"attemptId":        "att-fallback",
						"authorizationUrl": server.URL + "/api/v1/auth/desktop/attempts/att-fallback/start",
						"expiresAt":        time.Now().Add(time.Minute),
					}})
				case "/api/v1/auth/cli/device-authorizations":
					deviceCreated.Add(1)
					writeJSON(t, w, sohaapi.CLIDeviceAuthorizationEnvelope{Data: sohaapi.CLIDeviceAuthorization{
						GrantID: uuid.New(), DeviceCode: strings.Repeat("d", 43), UserCode: "000042",
						VerificationURI: server.URL + "/auth/device#handle=" + strings.Repeat("h", 43),
						ExpiresAt:       time.Now().Add(time.Minute), ExpiresIn: 60, Interval: 1,
					}})
				case "/api/v1/auth/cli/device-token":
					writeJSON(t, w, authV2Result())
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()

			var diagnostics bytes.Buffer
			rt := Runtime{
				In: strings.NewReader(""), Out: &bytes.Buffer{}, Err: &diagnostics,
				ConfigPath:      authV2ConfigPath(t),
				isTerminalInput: func() bool { return true },
				goos:            tc.goos,
				lookupEnv:       func(k string) string { return tc.env[k] },
				isContainer:     func() bool { return tc.container },
				OpenBrowser:     func(string) error { return tc.openErr },
			}
			if tc.listenErr != nil {
				rt.listenLoopback = func() (net.Listener, error) { return nil, tc.listenErr }
			}
			code := Run(t.Context(), []string{"login", "--server", server.URL, "--credential-store", "file"}, rt)
			diag := diagnostics.String()
			if code != 0 || deviceCreated.Load() != 1 {
				t.Fatalf("expected fallback to device code: code=%d deviceCreated=%d stderr=%q", code, deviceCreated.Load(), diag)
			}
			if !strings.Contains(diag, tc.wantReasonText) {
				t.Fatalf("stderr = %q, want substring %q", diag, tc.wantReasonText)
			}
		})
	}
}
