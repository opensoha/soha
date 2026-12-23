package sohacli

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const (
	sohaWebProviderID   = "soha"
	pkceCallbackTimeout = 5 * time.Minute

	cliSohaMarkSVGPaths = `<path d="M52.00 114.55 L200.00 29.10 L348.00 114.55 L264.00 163.05 L264.00 200.00 L230.00 180.37 L230.00 143.42 L280.00 114.55 L200.00 68.36 L120.00 114.55 L170.00 143.42 L170.00 256.58 L120.00 285.45 L200.00 331.64 L280.00 285.45 L230.00 256.58 L264.00 236.95 L314.00 265.82 L314.00 171.13 L348.00 151.50 L348.00 285.45 L200.00 370.90 L52.00 285.45 L136.00 236.95 L136.00 163.05 L86.00 134.18 L86.00 228.87 L52.00 248.50 Z"/><path d="M200.00 180.00 L217.32 190.00 L217.32 210.00 L200.00 220.00 L182.68 210.00 L182.68 190.00 Z"/>`

	cliSohaFaviconDataURI = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 400 400'%3E%3Cg fill='%231677ff'%3E%3Cpath d='M52 114.55L200 29.1L348 114.55L264 163.05V200L230 180.37V143.42L280 114.55L200 68.36L120 114.55L170 143.42V256.58L120 285.45L200 331.64L280 285.45L230 256.58L264 236.95L314 265.82V171.13L348 151.5V285.45L200 370.9L52 285.45L136 236.95V163.05L86 134.18V228.87L52 248.5Z'/%3E%3Cpath d='M200 180L217.32 190V210L200 220L182.68 210V190Z'/%3E%3C/g%3E%3C/svg%3E"
)

type pkceFallbackError struct {
	reason string
}

func (e *pkceFallbackError) Error() string { return e.reason }

type cliCallbackPageVariant string

const (
	cliCallbackVariantSuccess   cliCallbackPageVariant = "success"
	cliCallbackVariantCancelled cliCallbackPageVariant = "cancelled"
	cliCallbackVariantAlready   cliCallbackPageVariant = "already"
	cliCallbackVariantInvalid   cliCallbackPageVariant = "invalid"
)

type cliCallbackPageCopy struct {
	title    string
	subtitle string
	enNote   string
	tip      string
	badgeSVG string
	badgeBg  string
}

type pkceCallbackOutcome struct {
	code string
	err  string
}

func rtEnv(rt Runtime, key string) string {
	if rt.lookupEnv != nil {
		return strings.TrimSpace(rt.lookupEnv(key))
	}
	return env(key)
}

func rtGOOS(rt Runtime) string {
	if rt.goos != "" {
		return rt.goos
	}
	return runtime.GOOS
}

func rtInContainer(rt Runtime) bool {
	if rt.isContainer != nil {
		return rt.isContainer()
	}
	if rtEnv(rt, "container") != "" {
		return true
	}
	for _, marker := range []string{"/.dockerenv", "/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

func detectBrowserLoginEnvironment(rt Runtime) (bool, string) {
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if rtEnv(rt, key) != "" {
			return false, "SSH session"
		}
	}
	ci := strings.ToLower(rtEnv(rt, "CI"))
	if ci != "" && ci != "false" && ci != "0" {
		return false, "CI environment"
	}
	for _, key := range []string{"GITHUB_ACTIONS", "GITLAB_CI", "JENKINS_URL", "BUILDKITE"} {
		if rtEnv(rt, key) != "" {
			return false, "CI environment"
		}
	}
	if rtInContainer(rt) {
		return false, "container environment"
	}
	if rtGOOS(rt) == "linux" {
		hasDisplay := rtEnv(rt, "DISPLAY") != "" || rtEnv(rt, "WAYLAND_DISPLAY") != ""
		hasWSL := rtEnv(rt, "WSL_DISTRO_NAME") != "" || rtEnv(rt, "WSL_INTEROP") != ""
		if !hasDisplay && !hasWSL {
			return false, "headless Linux environment"
		}
	}
	return true, ""
}

func cliOptionsSupportsMethod(options sohaapi.CLIAuthOptions, method string) bool {
	for _, supported := range options.SupportedMethods {
		if string(supported) == method {
			return true
		}
	}
	return false
}

func loginAuto(ctx context.Context, rt Runtime, client APIClient, store *credentialStorage, o loginOptions) (loginResponse, func() error, error) {
	if o.deviceCode || o.noBrowser {
		return loginWithDevice(ctx, rt, client, store, o)
	}
	var empty loginResponse
	unlock, err := acquireCredentialLock(ctx, rt.ConfigPath, "pending:"+credentialBinding(o.server, o.profile))
	if err != nil {
		return empty, nil, err
	}
	pending, _, cleanup, err := loadPendingLogin(rt, o)
	if err != nil {
		unlock()
		return empty, nil, err
	}
	if pending != nil {
		if !o.restart {
			unlock()
			return loginWithDevice(ctx, rt, client, store, o)
		}
		if err = cancelDeviceLogin(rt, client, *pending); err != nil {
			if pending.ExpiresAt.After(time.Now()) {
				unlock()
				return empty, nil, fmt.Errorf("pending_cancel_unknown: cancellation could not be confirmed; retry before starting another login")
			}
			_, _ = fmt.Fprintln(rt.Err, "The expired request is being discarded locally. Any previously issued session could not be confirmed revoked; review your CLI sessions in the Web profile.")
		}
		if err = cleanup(); err != nil {
			unlock()
			return empty, nil, err
		}
	}
	unlock()

	fallbackDevice := func(reason string, noBrowser bool) (loginResponse, func() error, error) {
		_, _ = fmt.Fprintf(rt.Err, "%s; using 6-digit device-code login.\n", reason)
		deviceOpts := o
		deviceOpts.method = "device"
		deviceOpts.deviceCode = true
		deviceOpts.noBrowser = noBrowser
		return loginWithDevice(ctx, rt, client, store, deviceOpts)
	}

	canBrowser, reason := detectBrowserLoginEnvironment(rt)
	if !canBrowser {
		return fallbackDevice("Detected "+reason, true)
	}
	if err = store.Probe(o.server, o.profile); err != nil {
		return empty, nil, err
	}
	options, err := client.CLIAuthOptions(ctx)
	if err != nil {
		var status *httpStatusError
		if errors.As(err, &status) && (status.StatusCode == 404 || status.StatusCode == 405) {
			return empty, nil, fmt.Errorf("cli_auth_unsupported: this server does not support CLI authentication protocol v2; upgrade the server or import a Key with --with-token if /auth/context is supported")
		}
		return empty, nil, authRequestFailure(err)
	}
	if int(options.ProtocolVersion) != 2 {
		return empty, nil, fmt.Errorf("unsupported_auth_protocol: this CLI requires authentication protocol v2")
	}
	if !options.Enabled && !cliOptionsSupportsMethod(options, "browser_pkce") && !cliOptionsSupportsMethod(options, "device_code") {
		return empty, nil, fmt.Errorf("cli_auth_disabled: this instance does not allow interactive CLI login; use a Key or contact the administrator")
	}
	if o.governedAI && !options.SupportsGovernedAI {
		return empty, nil, fmt.Errorf("governed_ai_unsupported: this server does not support governed AI sessions")
	}
	if !cliOptionsSupportsMethod(options, "browser_pkce") {
		if !cliOptionsSupportsMethod(options, "device_code") {
			return empty, nil, fmt.Errorf("cli_auth_disabled: this instance does not allow interactive CLI login; use a Key or contact the administrator")
		}
		return fallbackDevice("Server does not advertise browser PKCE login", false)
	}
	result, err := loginWithBrowserPKCE(ctx, rt, client, options, o, true)
	var fallbackErr *pkceFallbackError
	if errors.As(err, &fallbackErr) {
		if !cliOptionsSupportsMethod(options, "device_code") {
			return empty, nil, fmt.Errorf("browser_login_failed: %s; device-code fallback is disabled on this server", fallbackErr.reason)
		}
		return fallbackDevice(fallbackErr.reason, true)
	}
	return result, nil, err
}

func loginWithBrowserPKCE(ctx context.Context, rt Runtime, client APIClient, _ sohaapi.CLIAuthOptions, o loginOptions, allowFallback bool) (loginResponse, error) {
	var empty loginResponse
	listen := rt.listenLoopback
	if listen == nil {
		listen = func() (net.Listener, error) {
			return net.Listen("tcp", "127.0.0.1:0")
		}
	}
	listener, err := listen()
	if err != nil {
		if allowFallback {
			return empty, &pkceFallbackError{reason: "Local loopback callback could not be started"}
		}
		return empty, fmt.Errorf("loopback_unavailable: failed to start local callback listener: %w", err)
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port < 1024 || tcpAddr.Port > 65535 {
		_ = listener.Close()
		if allowFallback {
			return empty, &pkceFallbackError{reason: "Local loopback callback port is outside the valid range"}
		}
		return empty, fmt.Errorf("loopback_unavailable: invalid local callback port")
	}

	callbackTokenBytes := make([]byte, 32)
	if _, err = rand.Read(callbackTokenBytes); err != nil {
		_ = listener.Close()
		return empty, err
	}
	callbackPath := "/callback/" + base64.RawURLEncoding.EncodeToString(callbackTokenBytes)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d%s", tcpAddr.Port, callbackPath)
	verifier, challenge, err := newDeviceVerifier()
	if err != nil {
		_ = listener.Close()
		return empty, err
	}

	createReq := sohaapi.DesktopAuthAttemptCreateRequest{
		ProviderID:          sohaWebProviderID,
		ClientID:            sohaapi.SohaCli,
		DeviceName:          o.deviceName,
		ClientVersion:       version,
		RedirectURI:         redirectURI,
		CodeChallenge:       challenge,
		CodeChallengeMethod: sohaapi.S256,
	}
	if keys := parseCSVFlags(o.permissionKeys); len(keys) > 0 {
		createReq.PermissionKeys = keys
	}
	if o.governedAI {
		createReq.AccessMode = sohaapi.CredentialAccessModeGatewayOnly
		createReq.GovernedAI = &sohaapi.GovernedAITokenBinding{
			Mode:       "gateway_only",
			AIClientID: strings.TrimSpace(o.aiClientID),
			SkillID:    strings.TrimSpace(o.skillID),
		}
	}
	attempt, err := client.CreateDesktopAuthAttempt(ctx, createReq)
	if err != nil {
		_ = listener.Close()
		return empty, err
	}
	authURL, err := validateDesktopAuthorizationURL(attempt.AuthorizationURL, attempt.AttemptID, o.server, o.allowHTTP)
	if err != nil {
		_ = listener.Close()
		return empty, err
	}

	outcomeCh := make(chan pkceCallbackOutcome, 1)
	var mu sync.Mutex
	handled := false
	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeCLICallbackPage(w, http.StatusMethodNotAllowed, cliCallbackVariantInvalid)
			return
		}
		mu.Lock()
		if handled {
			mu.Unlock()
			writeCLICallbackPage(w, http.StatusOK, cliCallbackVariantAlready)
			return
		}
		query := r.URL.Query()
		if query.Get("attempt") != attempt.AttemptID {
			mu.Unlock()
			writeCLICallbackPage(w, http.StatusBadRequest, cliCallbackVariantInvalid)
			return
		}
		callbackErr := strings.TrimSpace(query.Get("error"))
		callbackCode := strings.TrimSpace(query.Get("code"))
		if callbackErr != "" {
			handled = true
			mu.Unlock()
			writeCLICallbackPage(w, http.StatusOK, cliCallbackVariantCancelled)
			outcomeCh <- pkceCallbackOutcome{err: callbackErr}
			return
		}
		if callbackCode == "" {
			mu.Unlock()
			writeCLICallbackPage(w, http.StatusBadRequest, cliCallbackVariantInvalid)
			return
		}
		handled = true
		mu.Unlock()
		writeCLICallbackPage(w, http.StatusOK, cliCallbackVariantSuccess)
		outcomeCh <- pkceCallbackOutcome{code: callbackCode}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeCLICallbackPage(w, http.StatusNotFound, cliCallbackVariantInvalid)
	})

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		_ = server.Serve(listener)
	}()
	shutdownServer := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}
	defer shutdownServer()

	human := rt.Out
	if o.json {
		human = rt.Err
	}
	if _, err = fmt.Fprintf(human, "Instance: %s\nOpening browser for Soha Web sign-in...\nIf the browser does not open automatically, visit:\n%s\n", o.server, authURL); err != nil {
		return empty, err
	}
	if o.governedAI {
		if _, err = fmt.Fprintf(human, "Mode: gateway_only (AI client=%s, skill=%s)\n", terminalLabel(o.aiClientID), terminalLabel(o.skillID)); err != nil {
			return empty, err
		}
	}
	if err = openDeviceBrowser(ctx, rt, authURL); err != nil {
		if allowFallback {
			shutdownServer()
			return empty, &pkceFallbackError{reason: "Could not open local browser"}
		}
		_, _ = fmt.Fprintln(rt.Err, "The browser could not be opened automatically. Open the URL above in a browser on this machine.")
	}
	_, _ = fmt.Fprintln(rt.Err, "Waiting for browser confirmation; Ctrl+C cancels this request.")

	deadline := time.Now().Add(pkceCallbackTimeout)
	if !attempt.ExpiresAt.IsZero() && attempt.ExpiresAt.Before(deadline) {
		deadline = attempt.ExpiresAt
	}
	waitCtx, cancelWait := context.WithDeadline(ctx, deadline)
	defer cancelWait()

	var outcome pkceCallbackOutcome
	select {
	case outcome = <-outcomeCh:
	case <-waitCtx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return empty, context.Canceled
		}
		return empty, &authenticationError{Code: "desktop_auth_attempt_expired", Message: "The browser login attempt expired; start a new login", cause: waitCtx.Err()}
	}
	if outcome.err != "" {
		return empty, &authenticationError{Code: "access_denied", Message: "The browser login request was denied"}
	}
	return client.ExchangeDesktopAuthAttempt(ctx, attempt.AttemptID, sohaapi.DesktopAuthAttemptExchangeRequest{
		Code:         outcome.code,
		CodeVerifier: verifier,
	})
}

func validateDesktopAuthorizationURL(rawURL, attemptID, serverURL string, allowHTTP bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid_authorization_uri: server returned an invalid browser login URL")
	}
	base, err := url.Parse(serverURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid_server_url: invalid configured server URL")
	}
	expectedSuffix := "/api/v1/auth/desktop/attempts/" + url.PathEscape(attemptID) + "/start"
	if !sameServerURL(parsed.Scheme+"://"+parsed.Host, base.Scheme+"://"+base.Host) {
		return "", fmt.Errorf("server_mismatch: browser login link does not match this server origin")
	}
	if !strings.HasSuffix(parsed.Path, expectedSuffix) || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", fmt.Errorf("invalid_authorization_uri: server returned an unexpected browser login path")
	}
	// Preserve any deployment subpath configured on serverURL if the backend omitted it.
	if basePath := strings.TrimRight(base.Path, "/"); basePath != "" && parsed.Path == expectedSuffix {
		parsed.Path = basePath + expectedSuffix
	}
	if _, err = validateLoginServer(parsed.String(), allowHTTP); err != nil {
		return "", err
	}
	return parsed.String(), nil
}

func resolveCLICallbackPageCopy(variant cliCallbackPageVariant) cliCallbackPageCopy {
	const checkSVG = `<svg viewBox="0 0 16 16" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`
	const warnSVG = `<svg viewBox="0 0 16 16" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 4.2v4.3M8 11.4h.01"/></svg>`

	switch variant {
	case cliCallbackVariantSuccess:
		return cliCallbackPageCopy{
			title:    "登录成功",
			subtitle: "已完成 Soha CLI 安全认证，现在可以关闭此标签页并返回终端。",
			enNote:   "Authentication complete. You may close this tab and return to your terminal.",
			tip:      "终端正在完成会话交换并保存凭据。",
			badgeSVG: checkSVG,
			badgeBg:  "#16805a",
		}
	case cliCallbackVariantCancelled:
		return cliCallbackPageCopy{
			title:    "已取消登录",
			subtitle: "你已取消本次 Soha CLI 授权，可关闭此标签页并返回终端。",
			enNote:   "Authentication cancelled. You may close this tab and return to your terminal.",
			tip:      "如需登录，请回到终端重新运行 soha login。",
			badgeSVG: warnSVG,
			badgeBg:  "#ad6400",
		}
	case cliCallbackVariantAlready:
		return cliCallbackPageCopy{
			title:    "授权链接已使用",
			subtitle: "此次登录回调已完成处理，请直接关闭此标签页并返回终端。",
			enNote:   "This callback has already been processed.",
			tip:      "无需重复刷新此页面。",
			badgeSVG: warnSVG,
			badgeBg:  "#ad6400",
		}
	default:
		return cliCallbackPageCopy{
			title:    "无效的登录回调",
			subtitle: "回调参数无效或已过期，请返回终端重新运行 soha login。",
			enNote:   "Invalid CLI login callback.",
			tip:      "请确认打开的是最新一次登录生成的地址。",
			badgeSVG: warnSVG,
			badgeBg:  "#cf304a",
		}
	}
}

func renderCLICallbackPage(variant cliCallbackPageVariant) string {
	copy := resolveCLICallbackPageCopy(variant)
	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s · Soha</title>
<link rel="icon" href="%s">
<style>
:root {
  color-scheme: light dark;
  --bg: #ffffff;
  --tile-bg: #fafafa;
  --tile-border: #eaeaea;
  --text: #0f172a;
  --muted: #52525b;
  --subtle: #71717a;
  --primary: #1677ff;
  --glow-opacity: 0.14;
  --shadow: 0 2px 10px rgba(0, 0, 0, 0.05);
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0a0a0a;
    --tile-bg: #161616;
    --tile-border: #262626;
    --text: #ededed;
    --muted: #a1a1aa;
    --subtle: #71717a;
    --primary: #1668dc;
    --glow-opacity: 0.24;
    --shadow: 0 6px 24px rgba(0, 0, 0, 0.4);
  }
}
* { box-sizing: border-box; }
html, body { height: 100%%; margin: 0; }
body {
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100dvh;
  padding: 24px;
  overflow: hidden;
  background: var(--bg);
  color: var(--text);
  font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", sans-serif;
  -webkit-font-smoothing: antialiased;
}
body::before {
  content: "";
  position: fixed;
  top: -160px;
  left: 50%%;
  transform: translateX(-50%%);
  width: 640px;
  height: 320px;
  border-radius: 999px;
  background: radial-gradient(circle, var(--primary) 0%%, transparent 70%%);
  filter: blur(72px);
  opacity: var(--glow-opacity);
  pointer-events: none;
  z-index: 0;
}
main {
  position: relative;
  z-index: 1;
  width: 100%%;
  max-width: 420px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
}
.brand-tile {
  position: relative;
  width: 68px;
  height: 68px;
  border-radius: 18px;
  background: var(--tile-bg);
  border: 1px solid var(--tile-border);
  box-shadow: var(--shadow);
  display: flex;
  align-items: center;
  justify-content: center;
  margin-bottom: 12px;
}
.brand-mark { width: 40px; height: 40px; display: block; }
.status-badge {
  position: absolute;
  right: -5px;
  bottom: -5px;
  width: 24px;
  height: 24px;
  border-radius: 999px;
  background: %s;
  border: 2px solid var(--bg);
  display: flex;
  align-items: center;
  justify-content: center;
}
.status-badge svg { width: 13px; height: 13px; display: block; }
.brand-name { font-size: 13px; font-weight: 600; color: var(--muted); letter-spacing: -0.01em; margin-bottom: 20px; }
h1 { margin: 0 0 10px; font-size: 24px; font-weight: 600; line-height: 1.25; letter-spacing: -0.025em; }
.subtitle { margin: 0 0 8px; font-size: 14px; line-height: 1.65; color: var(--muted); }
.en-note { margin: 0 0 20px; font-size: 12px; line-height: 1.5; color: var(--subtle); }
.tip { margin: 0; font-size: 12px; line-height: 1.5; color: var(--subtle); }
</style>
</head>
<body>
<main>
  <div class="brand-tile">
    <svg class="brand-mark" viewBox="0 0 400 400" aria-hidden="true"><g fill="#1677ff">%s</g></svg>
    <span class="status-badge" aria-hidden="true">%s</span>
  </div>
  <div class="brand-name">Soha</div>
  <h1>%s</h1>
  <p class="subtitle">%s</p>
  <p class="en-note">%s</p>
  <p class="tip">%s</p>
</main>
</body>
</html>`,
		html.EscapeString(copy.title),
		cliSohaFaviconDataURI,
		copy.badgeBg,
		cliSohaMarkSVGPaths,
		copy.badgeSVG,
		html.EscapeString(copy.title),
		html.EscapeString(copy.subtitle),
		html.EscapeString(copy.enNote),
		html.EscapeString(copy.tip),
	)
}

func writeCLICallbackPage(w http.ResponseWriter, status int, variant cliCallbackPageVariant) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, renderCLICallbackPage(variant))
}
