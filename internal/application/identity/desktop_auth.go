package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	DesktopAuthSohaWebProviderID  = "soha"
	desktopAuthAttemptKind        = "desktop_auth_attempt"
	desktopAuthCallbackKind       = "desktop_auth_callback"
	desktopWebConsentKind         = "desktop_web_consent"
	desktopAuthMaxProviderIDBytes = 128
	desktopAuthMaxAttemptIDBytes  = 128
	desktopAuthMaxCodeBytes       = 512
)

var (
	desktopCallbackPathPattern = regexp.MustCompile(`^/callback/[A-Za-z0-9_-]{16,128}$`)
	desktopVerifierPattern     = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

type desktopAuthCompletion struct {
	ReturnTo      string
	AttemptID     string
	RedirectURI   string
	CodeChallenge string
}

type desktopAuthCallbackPayload struct {
	AttemptID     string                   `json:"attemptId"`
	CodeChallenge string                   `json:"codeChallenge"`
	Principal     domainidentity.Principal `json:"principal"`
	ProviderID    string                   `json:"providerId"`
	ProviderType  string                   `json:"providerType"`
}

func normalizeDesktopClientID(raw string) (string, error) {
	switch strings.TrimSpace(raw) {
	case "", "soha-connect":
		return "soha-connect", nil
	case "soha-work":
		return "soha-work", nil
	default:
		return "", desktopAuthBusinessError(
			apperrors.ErrInvalidArgument,
			"desktop_auth_invalid_client",
			"desktop login client is invalid",
			"桌面登录客户端标识无效",
		)
	}
}

func defaultDesktopDeviceName(clientID string) string {
	if clientID == "soha-work" {
		return "Soha Work"
	}
	return "Soha Connect"
}

func (s *Service) resolveDesktopWebBaseURL(fallback string) (string, error) {
	if base := strings.TrimRight(strings.TrimSpace(s.authConfig().CLI.PublicURL), "/"); base != "" {
		return base, nil
	}
	if base := strings.TrimRight(strings.TrimSpace(fallback), "/"); base != "" {
		return base, nil
	}
	return "", desktopAuthBusinessError(
		apperrors.ErrServiceUnavailable,
		"desktop_auth_public_url_missing",
		"Soha Web public URL is not configured",
		"尚未配置 Soha 网页登录地址",
	)
}

func (s *Service) requireDesktopWebBrowser(
	ctx context.Context,
	principal domainidentity.Principal,
	access domainidentity.AccessContext,
	origin string,
	fallbackOrigin string,
) error {
	base, err := s.resolveDesktopWebBaseURL(fallbackOrigin)
	if err != nil {
		return err
	}
	public, err := url.Parse(base)
	if err != nil || canonicalCLIOrigin(origin) == "" || canonicalCLIOrigin(origin) != canonicalCLIOrigin(public.Scheme+"://"+public.Host) {
		return cliError(apperrors.ErrAccessDenied, "invalid_origin", "Open the sign-in link from the configured Soha site")
	}
	if access.TokenKind != "session_access" || access.SessionID == "" || principal.UserID == "" {
		return cliError(apperrors.ErrAccessDenied, "browser_session_required", "Sign in with a browser account to authorize desktop login")
	}
	session, err := s.sessions.GetAuthSessionByID(ctx, access.SessionID)
	if err != nil || session.Status != "active" || session.ProviderType == "cli_v2" || session.UserID != principal.UserID || !session.ExpiresAt.After(s.cliNow().UTC()) {
		return cliError(apperrors.ErrUnauthorized, "browser_session_required", "A current browser session is required")
	}
	if !isNilDependency(s.cliMFA) {
		return s.requireCLIMFA(ctx, principal.UserID, access.SessionID)
	}
	return nil
}

func (s *Service) CreateDesktopAuthAttempt(ctx context.Context, input domainidentity.DesktopAuthAttemptCreate) (domainidentity.DesktopAuthAttempt, error) {
	providerID := strings.TrimSpace(input.ProviderID)
	if providerID == "" || len(providerID) > desktopAuthMaxProviderIDBytes {
		return domainidentity.DesktopAuthAttempt{}, desktopAuthBusinessError(
			apperrors.ErrInvalidArgument,
			"desktop_auth_invalid_provider",
			"desktop login provider is invalid",
			"桌面登录提供商无效",
		)
	}
	clientID, err := normalizeDesktopClientID(input.ClientID)
	if err != nil {
		return domainidentity.DesktopAuthAttempt{}, err
	}
	deviceName, err := cliDisplay(input.DeviceName, defaultDesktopDeviceName(clientID))
	if err != nil {
		return domainidentity.DesktopAuthAttempt{}, err
	}
	clientVersion, err := cliDisplay(input.ClientVersion, "unknown")
	if err != nil {
		return domainidentity.DesktopAuthAttempt{}, err
	}
	resolvedProviderID := providerID
	if providerID != DesktopAuthSohaWebProviderID {
		provider, resolveErr := s.resolveLoginProvider(ctx, providerID)
		if resolveErr != nil || !provider.Enabled || provider.Type == "password" || provider.Type == "saml" && s.saml == nil {
			return domainidentity.DesktopAuthAttempt{}, desktopAuthBusinessError(
				apperrors.ErrNotFound,
				"desktop_auth_provider_unavailable",
				"desktop login provider is unavailable",
				"桌面登录提供商不可用",
			)
		}
		switch provider.Type {
		case "oidc", "oauth2", "feishu", "dingtalk", "wecom", "saml":
		default:
			return domainidentity.DesktopAuthAttempt{}, desktopAuthBusinessError(
				apperrors.ErrInvalidArgument,
				"desktop_auth_provider_unsupported",
				"desktop login provider is not supported",
				"桌面登录不支持此提供商",
			)
		}
		resolvedProviderID = provider.ID
	}
	redirectURI, err := normalizeDesktopRedirectURI(input.RedirectURI)
	if err != nil {
		return domainidentity.DesktopAuthAttempt{}, err
	}
	if input.CodeChallengeMethod != "S256" || !validDesktopCodeChallenge(input.CodeChallenge) {
		return domainidentity.DesktopAuthAttempt{}, desktopAuthBusinessError(
			apperrors.ErrInvalidArgument,
			"desktop_auth_invalid_challenge",
			"desktop login requires a valid S256 code challenge",
			"桌面登录需要有效的 S256 验证挑战",
		)
	}

	attemptID := uuid.NewString()
	expiresAt := time.Now().UTC().Add(10 * time.Minute)
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: attemptID,
		Kind:  desktopAuthAttemptKind,
		Payload: map[string]any{
			"providerId":    resolvedProviderID,
			"clientId":      clientID,
			"deviceName":    deviceName,
			"clientVersion": clientVersion,
			"redirectUri":   redirectURI,
			"codeChallenge": input.CodeChallenge,
		},
		ExpiresAt: expiresAt,
	}); err != nil {
		return domainidentity.DesktopAuthAttempt{}, fmt.Errorf("store desktop auth attempt: %w", err)
	}
	return domainidentity.DesktopAuthAttempt{AttemptID: attemptID, ExpiresAt: expiresAt}, nil
}

func (s *Service) BeginDesktopAuthAttempt(ctx context.Context, attemptID string) (string, error) {
	return s.BeginDesktopAuthAttemptWithOrigin(ctx, attemptID, "")
}

func (s *Service) BeginDesktopAuthAttemptWithOrigin(ctx context.Context, attemptID, fallbackOrigin string) (string, error) {
	attemptID = strings.TrimSpace(attemptID)
	if attemptID == "" || len(attemptID) > desktopAuthMaxAttemptIDBytes {
		return "", desktopAuthBusinessError(apperrors.ErrInvalidArgument, "desktop_auth_invalid_attempt", "desktop auth attempt is invalid", "桌面登录尝试无效")
	}
	token, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, attemptID, desktopAuthAttemptKind)
	if err != nil {
		return "", desktopAuthBusinessError(apperrors.ErrGone, "desktop_auth_attempt_expired", "desktop auth attempt is unknown or expired", "桌面登录尝试不存在或已过期")
	}
	providerID, _ := token.Payload["providerId"].(string)
	redirectURI, _ := token.Payload["redirectUri"].(string)
	codeChallenge, _ := token.Payload["codeChallenge"].(string)
	redirectURI, err = normalizeDesktopRedirectURI(redirectURI)
	if err != nil || !validDesktopCodeChallenge(codeChallenge) || strings.TrimSpace(providerID) == "" {
		return "", desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_attempt_invalid", "desktop auth attempt is invalid", "桌面登录尝试无效")
	}
	if providerID == DesktopAuthSohaWebProviderID {
		clientIDRaw, _ := token.Payload["clientId"].(string)
		clientID, clientErr := normalizeDesktopClientID(clientIDRaw)
		if clientErr != nil {
			return "", clientErr
		}
		deviceName, _ := token.Payload["deviceName"].(string)
		if strings.TrimSpace(deviceName) == "" {
			deviceName = defaultDesktopDeviceName(clientID)
		}
		clientVersion, _ := token.Payload["clientVersion"].(string)
		if strings.TrimSpace(clientVersion) == "" {
			clientVersion = "unknown"
		}
		base, baseErr := s.resolveDesktopWebBaseURL(fallbackOrigin)
		if baseErr != nil {
			return "", baseErr
		}
		consentToken, secretErr := cliRandomSecret()
		if secretErr != nil {
			return "", fmt.Errorf("generate desktop web consent token: %w", secretErr)
		}
		expiresAt := token.ExpiresAt
		if expiresAt.IsZero() {
			expiresAt = time.Now().UTC().Add(10 * time.Minute)
		}
		if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
			Token: consentToken,
			Kind:  desktopWebConsentKind,
			Payload: map[string]any{
				"attemptId":     attemptID,
				"clientId":      clientID,
				"deviceName":    deviceName,
				"clientVersion": clientVersion,
				"redirectUri":   redirectURI,
				"codeChallenge": codeChallenge,
				"expiresAt":     expiresAt.UTC().Format(time.RFC3339Nano),
			},
			ExpiresAt: expiresAt,
		}); err != nil {
			return "", fmt.Errorf("store desktop web consent: %w", err)
		}
		return base + "/auth/device#consent=" + url.QueryEscape(consentToken) + "&client=" + url.QueryEscape(clientID), nil
	}
	return s.beginProviderAuthorization(ctx, providerID, "", "", &desktopAuthCompletion{
		AttemptID:     attemptID,
		RedirectURI:   redirectURI,
		CodeChallenge: codeChallenge,
	})
}

func (s *Service) InspectDesktopWebConsent(
	ctx context.Context,
	principal domainidentity.Principal,
	access domainidentity.AccessContext,
	origin string,
	fallbackOrigin string,
	input domainidentity.DesktopWebConsentInspect,
) (domainidentity.DesktopWebConsentView, error) {
	consentToken := strings.TrimSpace(input.ConsentToken)
	if !cliSecretPattern.MatchString(consentToken) {
		return domainidentity.DesktopWebConsentView{}, desktopAuthBusinessError(
			apperrors.ErrInvalidArgument,
			"desktop_auth_invalid_consent",
			"desktop web consent token is invalid",
			"桌面登录授权凭证无效",
		)
	}
	if err := s.requireDesktopWebBrowser(ctx, principal, access, origin, fallbackOrigin); err != nil {
		return domainidentity.DesktopWebConsentView{}, err
	}
	token, err := s.ephemeralTokens.GetEphemeralToken(ctx, consentToken, desktopWebConsentKind)
	if err != nil {
		return domainidentity.DesktopWebConsentView{}, desktopAuthBusinessError(
			apperrors.ErrGone,
			"desktop_auth_consent_expired",
			"desktop web sign-in request is unknown or expired",
			"桌面登录请求不存在或已过期",
		)
	}
	attemptID, _ := token.Payload["attemptId"].(string)
	clientIDRaw, _ := token.Payload["clientId"].(string)
	clientID, err := normalizeDesktopClientID(clientIDRaw)
	if err != nil {
		return domainidentity.DesktopWebConsentView{}, err
	}
	deviceName, _ := token.Payload["deviceName"].(string)
	if strings.TrimSpace(deviceName) == "" {
		deviceName = defaultDesktopDeviceName(clientID)
	}
	clientVersion, _ := token.Payload["clientVersion"].(string)
	if strings.TrimSpace(clientVersion) == "" {
		clientVersion = "unknown"
	}
	redirectURI, _ := token.Payload["redirectUri"].(string)
	normalizedRedirect, err := normalizeDesktopRedirectURI(redirectURI)
	if err != nil || strings.TrimSpace(attemptID) == "" {
		return domainidentity.DesktopWebConsentView{}, desktopAuthBusinessError(
			apperrors.ErrUnauthorized,
			"desktop_auth_consent_invalid",
			"desktop web sign-in request is invalid",
			"桌面登录请求无效",
		)
	}
	parsedRedirect, _ := url.Parse(normalizedRedirect)
	current, err := s.CurrentPrincipal(ctx, principal.UserID)
	if err != nil {
		return domainidentity.DesktopWebConsentView{}, err
	}
	expiresAt := token.ExpiresAt
	if rawExp, ok := token.Payload["expiresAt"].(string); ok {
		if parsedExp, parseErr := time.Parse(time.RFC3339Nano, rawExp); parseErr == nil {
			expiresAt = parsedExp
		}
	}
	return domainidentity.DesktopWebConsentView{
		AttemptID:     attemptID,
		ClientID:      clientID,
		DeviceName:    deviceName,
		ClientVersion: clientVersion,
		CallbackHost:  parsedRedirect.Host,
		User:          current,
		ExpiresAt:     expiresAt,
	}, nil
}

func (s *Service) DecideDesktopWebConsent(
	ctx context.Context,
	principal domainidentity.Principal,
	access domainidentity.AccessContext,
	origin string,
	fallbackOrigin string,
	input domainidentity.DesktopWebConsentDecision,
) (domainidentity.DesktopWebConsentDecisionResult, error) {
	consentToken := strings.TrimSpace(input.ConsentToken)
	if !cliSecretPattern.MatchString(consentToken) || (input.Decision != "approve" && input.Decision != "deny") {
		return domainidentity.DesktopWebConsentDecisionResult{}, desktopAuthBusinessError(
			apperrors.ErrInvalidArgument,
			"desktop_auth_invalid_consent",
			"desktop web consent decision is invalid",
			"桌面登录授权决策无效",
		)
	}
	if err := s.requireDesktopWebBrowser(ctx, principal, access, origin, fallbackOrigin); err != nil {
		return domainidentity.DesktopWebConsentDecisionResult{}, err
	}
	token, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, consentToken, desktopWebConsentKind)
	if err != nil {
		return domainidentity.DesktopWebConsentDecisionResult{}, desktopAuthBusinessError(
			apperrors.ErrGone,
			"desktop_auth_consent_expired",
			"desktop web sign-in request is unknown, expired, or already handled",
			"桌面登录请求不存在、已过期或已处理",
		)
	}
	attemptID, _ := token.Payload["attemptId"].(string)
	clientIDRaw, _ := token.Payload["clientId"].(string)
	clientID, _ := normalizeDesktopClientID(clientIDRaw)
	redirectURI, _ := token.Payload["redirectUri"].(string)
	codeChallenge, _ := token.Payload["codeChallenge"].(string)
	redirectURI, err = normalizeDesktopRedirectURI(redirectURI)
	if err != nil || !validDesktopCodeChallenge(codeChallenge) || strings.TrimSpace(attemptID) == "" {
		return domainidentity.DesktopWebConsentDecisionResult{}, desktopAuthBusinessError(
			apperrors.ErrUnauthorized,
			"desktop_auth_consent_invalid",
			"desktop web sign-in request is invalid",
			"桌面登录请求无效",
		)
	}
	if input.Decision == "deny" {
		redirectURL, addErr := addQueryValue(redirectURI, "attempt", attemptID)
		if addErr != nil {
			return domainidentity.DesktopWebConsentDecisionResult{}, addErr
		}
		redirectURL, addErr = addQueryValue(redirectURL, "error", "access_denied")
		if addErr != nil {
			return domainidentity.DesktopWebConsentDecisionResult{}, addErr
		}
		_ = s.recordAudit(ctx, principal, "desktop.web.deny", "success", "desktop web login denied", map[string]any{
			"attemptId": attemptID, "clientId": clientID,
		})
		return domainidentity.DesktopWebConsentDecisionResult{Status: "denied", RedirectURL: redirectURL}, nil
	}
	current, err := s.CurrentPrincipal(ctx, principal.UserID)
	if err != nil {
		return domainidentity.DesktopWebConsentDecisionResult{}, err
	}
	redirectURL, err := s.storeDesktopAuthCallback(
		ctx,
		current,
		domainsettings.LoginProviderSettings{ID: DesktopAuthSohaWebProviderID, Type: "soha_web"},
		desktopAuthCompletion{
			AttemptID:     attemptID,
			RedirectURI:   redirectURI,
			CodeChallenge: codeChallenge,
		},
	)
	if err != nil {
		return domainidentity.DesktopWebConsentDecisionResult{}, err
	}
	_ = s.recordAudit(ctx, current, "desktop.web.approve", "success", "desktop web login approved", map[string]any{
		"attemptId": attemptID, "clientId": clientID,
	})
	return domainidentity.DesktopWebConsentDecisionResult{Status: "approved", RedirectURL: redirectURL}, nil
}

func (s *Service) ConsumeDesktopAuthAttempt(ctx context.Context, attemptID, code, codeVerifier string) (domainidentity.AuthResult, error) {
	attemptID = strings.TrimSpace(attemptID)
	code = strings.TrimSpace(code)
	if attemptID == "" || len(attemptID) > desktopAuthMaxAttemptIDBytes || code == "" || len(code) > desktopAuthMaxCodeBytes || !desktopVerifierPattern.MatchString(codeVerifier) {
		return domainidentity.AuthResult{}, desktopAuthBusinessError(apperrors.ErrInvalidArgument, "desktop_auth_invalid_exchange", "desktop auth exchange payload is invalid", "桌面登录交换参数无效")
	}
	token, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, code, desktopAuthCallbackKind)
	if err != nil {
		return domainidentity.AuthResult{}, desktopAuthBusinessError(apperrors.ErrGone, "desktop_auth_code_expired", "desktop auth code is unknown, expired, or consumed", "桌面登录代码不存在、已过期或已使用")
	}
	var payload desktopAuthCallbackPayload
	rawPayload, err := json.Marshal(token.Payload)
	if err != nil || json.Unmarshal(rawPayload, &payload) != nil {
		return domainidentity.AuthResult{}, desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_code_invalid", "desktop auth code is invalid", "桌面登录代码无效")
	}
	expectedChallenge := desktopCodeChallenge(codeVerifier)
	if subtle.ConstantTimeCompare([]byte(payload.AttemptID), []byte(attemptID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(payload.CodeChallenge), []byte(expectedChallenge)) != 1 {
		return domainidentity.AuthResult{}, desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_verification_failed", "desktop auth verification failed", "桌面登录验证失败")
	}
	result, err := s.issueAuthResult(ctx, payload.Principal, payload.ProviderType)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	_ = s.recordAudit(ctx, payload.Principal, "login", "success", "desktop login succeeded", map[string]any{
		"provider": payload.ProviderID, "providerType": payload.ProviderType,
	})
	return result, nil
}

func (s *Service) completeFederatedLogin(
	ctx context.Context,
	principal domainidentity.Principal,
	provider domainsettings.LoginProviderSettings,
	completion desktopAuthCompletion,
) (string, bool, error) {
	if completion.AttemptID != "" {
		redirectURL, err := s.storeDesktopAuthCallback(ctx, principal, provider, completion)
		return redirectURL, true, err
	}
	result, err := s.issueAuthResult(ctx, principal, provider.Type)
	if err != nil {
		return "", false, err
	}
	exchangeCode, err := s.storeOIDCExchange(ctx, result)
	if err != nil {
		return "", false, err
	}
	redirectURL, err := addQueryValue(validSafeFrontendRedirect(provider.FrontendRedirectURL), "code", exchangeCode)
	if err != nil {
		return "", false, err
	}
	redirectURL, err = addReturnToQuery(redirectURL, completion.ReturnTo)
	return redirectURL, false, err
}

func (s *Service) storeDesktopAuthCallback(
	ctx context.Context,
	principal domainidentity.Principal,
	provider domainsettings.LoginProviderSettings,
	completion desktopAuthCompletion,
) (string, error) {
	redirectURI, err := normalizeDesktopRedirectURI(completion.RedirectURI)
	if err != nil || !validDesktopCodeChallenge(completion.CodeChallenge) || strings.TrimSpace(completion.AttemptID) == "" {
		return "", desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_attempt_invalid", "desktop auth attempt is invalid", "桌面登录尝试无效")
	}
	code := uuid.NewString()
	payload := desktopAuthCallbackPayload{
		AttemptID:     completion.AttemptID,
		CodeChallenge: completion.CodeChallenge,
		Principal:     principal,
		ProviderID:    provider.ID,
		ProviderType:  provider.Type,
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal desktop auth callback: %w", err)
	}
	var payloadMap map[string]any
	if err := json.Unmarshal(rawPayload, &payloadMap); err != nil {
		return "", fmt.Errorf("decode desktop auth callback: %w", err)
	}
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: code, Kind: desktopAuthCallbackKind, Payload: payloadMap,
		ExpiresAt: time.Now().UTC().Add(2 * time.Minute),
	}); err != nil {
		return "", fmt.Errorf("store desktop auth callback: %w", err)
	}
	redirectURL, err := addQueryValue(redirectURI, "attempt", completion.AttemptID)
	if err != nil {
		return "", err
	}
	return addQueryValue(redirectURL, "code", code)
}

func desktopCompletionFromState(payload map[string]any) (desktopAuthCompletion, error) {
	returnTo, err := stateReturnTo(payload)
	if err != nil {
		return desktopAuthCompletion{}, err
	}
	completion := desktopAuthCompletion{ReturnTo: returnTo}
	completion.AttemptID, _ = payload["desktopAttemptId"].(string)
	if completion.AttemptID == "" {
		return completion, nil
	}
	completion.RedirectURI, _ = payload["desktopRedirectUri"].(string)
	completion.CodeChallenge, _ = payload["desktopCodeChallenge"].(string)
	if completion.ReturnTo != "" {
		return desktopAuthCompletion{}, desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_attempt_invalid", "desktop auth attempt is invalid", "桌面登录尝试无效")
	}
	if _, err := normalizeDesktopRedirectURI(completion.RedirectURI); err != nil || !validDesktopCodeChallenge(completion.CodeChallenge) {
		return desktopAuthCompletion{}, desktopAuthBusinessError(apperrors.ErrUnauthorized, "desktop_auth_attempt_invalid", "desktop auth attempt is invalid", "桌面登录尝试无效")
	}
	return completion, nil
}

func addDesktopCompletion(payload map[string]any, completion *desktopAuthCompletion) map[string]any {
	if completion == nil {
		return payload
	}
	payload["desktopAttemptId"] = completion.AttemptID
	payload["desktopRedirectUri"] = completion.RedirectURI
	payload["desktopCodeChallenge"] = completion.CodeChallenge
	return payload
}

func normalizeDesktopRedirectURI(raw string) (string, error) {
	if raw == "" || raw != strings.TrimSpace(raw) {
		return "", desktopAuthBusinessError(apperrors.ErrInvalidArgument, "desktop_auth_invalid_redirect", "desktop redirect URI is invalid", "桌面回调地址无效")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.RawPath != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		!desktopCallbackPathPattern.MatchString(parsed.Path) {
		return "", desktopAuthBusinessError(apperrors.ErrInvalidArgument, "desktop_auth_invalid_redirect", "desktop redirect URI is invalid", "桌面回调地址无效")
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || port < 1024 || port > 65535 || parsed.Host != "127.0.0.1:"+strconv.Itoa(port) {
		return "", desktopAuthBusinessError(apperrors.ErrInvalidArgument, "desktop_auth_invalid_redirect", "desktop redirect URI is invalid", "桌面回调地址无效")
	}
	return parsed.String(), nil
}

func validDesktopCodeChallenge(challenge string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(challenge)
	return err == nil && len(decoded) == sha256.Size && base64.RawURLEncoding.EncodeToString(decoded) == challenge
}

func desktopCodeChallenge(verifier string) string {
	digest := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func desktopAuthBusinessError(kind error, code, english, chinese string) error {
	return apperrors.NewBusiness(kind, code, english, chinese)
}
