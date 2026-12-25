package identityprovider

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	contractauth "github.com/opensoha/soha/contracts/auth"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainprovider "github.com/opensoha/soha/internal/domain/identityprovider"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"golang.org/x/crypto/bcrypt"
)

const (
	defaultOIDCAccessTokenTTLSeconds  = 3600
	defaultOIDCIDTokenTTLSeconds      = 300
	defaultOIDCRefreshTokenTTLSeconds = 30 * 24 * 60 * 60
	authorizationCodeTTL              = 5 * time.Minute
	oidcLogoutConfirmationTTL         = 5 * time.Minute
	oidcLogoutConfirmationFlow        = "oidc-logout-confirmation"
	proxySessionTTL                   = 12 * time.Hour
	proxySessionIssuer                = "soha-proxy-provider"
	proxySessionAudience              = "soha-proxy"
	proxySessionTokenType             = "proxy_session"
	maxOIDCRedirectURIRegexes         = 100
	maxOIDCRedirectURIRegexLength     = 2048
)

var providerSecretRefPattern = regexp.MustCompile(`^soha://secrets/[A-Za-z0-9._-]+(?:/versions/[1-9][0-9]*)?$`)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type UserRepository interface {
	GetByID(context.Context, string) (domainidentity.User, error)
	GetAuthzState(context.Context, string) (domainidentity.AuthzState, error)
	ListRoles(context.Context, string) ([]string, error)
	ListTeams(context.Context, string) ([]string, error)
	ListProjects(context.Context, string) ([]string, error)
	GetAuthSessionByID(context.Context, string) (domainidentity.Session, error)
	RevokeSessionByID(context.Context, string) error
}

type oidcValidatedRefreshRepository interface {
	RotateOIDCRefreshTokenValidated(context.Context, string, domainprovider.OIDCRefreshToken, time.Time, func(domainprovider.OIDCSession) error) (domainprovider.OIDCSession, error)
}

type Service struct {
	repo                      domainprovider.Repository
	users                     UserRepository
	permissions               *appaccess.PermissionResolver
	audit                     AuditRecorder
	encryptionKey             string
	encryptionKeys            keyring.Ring
	saml                      SAMLIdentityProviderRuntime
	outpostSigningKeyID       string
	outpostSigningKey         ed25519.PrivateKey
	publicAccessURL           func() string
	outpostRuntimeControl     OutpostRuntimeControl
	jwksCache                 *jwksCacheState
	proxyMem                  func() *proxyMemoryStore
	backchannelClient         *http.Client
	defaultBackchannelClient  *http.Client
	backchannelSync           bool
	backchannelFallbackIssuer string
	backchannelSem            chan struct{}
	backchannelInitOnce       *sync.Once
}

func (s *Service) SetPublicAccessURL(accessURL func() string) { s.publicAccessURL = accessURL }

// ForTransaction reuses protocol validation and secret handling with transaction-scoped
// persistence and an audit recorder that is flushed only after commit.
func (s *Service) ForTransaction(repo domainprovider.Repository, audit AuditRecorder) *Service {
	copy := *s
	copy.repo, copy.audit = repo, audit
	return &copy
}

func (s *Service) SetOutpostSigningKey(keyID string, key ed25519.PrivateKey) {
	s.outpostSigningKeyID = strings.TrimSpace(keyID)
	s.outpostSigningKey = append(ed25519.PrivateKey(nil), key...)
}

func New(repo domainprovider.Repository, users UserRepository, permissions *appaccess.PermissionResolver, audit AuditRecorder, encryptionKey string) *Service {
	var once sync.Once
	return &Service{
		repo:                     repo,
		users:                    users,
		permissions:              permissions,
		audit:                    audit,
		encryptionKey:            strings.TrimSpace(encryptionKey),
		jwksCache:                &jwksCacheState{},
		proxyMem:                 sync.OnceValue(newProxyMemoryStore),
		backchannelSem:           make(chan struct{}, maxBackchannelConcurrency),
		defaultBackchannelClient: newDefaultBackchannelHTTPClient(),
		backchannelInitOnce:      &once,
	}
}

func NewWithEncryptionKeys(repo domainprovider.Repository, users UserRepository, permissions *appaccess.PermissionResolver, audit AuditRecorder, encryptionKeys keyring.Ring) *Service {
	var once sync.Once
	return &Service{
		repo:                     repo,
		users:                    users,
		permissions:              permissions,
		audit:                    audit,
		encryptionKeys:           encryptionKeys,
		jwksCache:                &jwksCacheState{},
		proxyMem:                 sync.OnceValue(newProxyMemoryStore),
		backchannelSem:           make(chan struct{}, maxBackchannelConcurrency),
		defaultBackchannelClient: newDefaultBackchannelHTTPClient(),
		backchannelInitOnce:      &once,
	}
}

func (s *Service) Discovery(issuer string) domainprovider.DiscoveryDocument {
	issuer = normalizeIssuer(issuer)
	return domainprovider.DiscoveryDocument{
		Issuer:                issuer,
		AuthorizationEndpoint: issuer + "/oauth2/authorize",
		TokenEndpoint:         issuer + "/oauth2/token",
		UserInfoEndpoint:      issuer + "/oauth2/userinfo",
		JWKSURI:               issuer + "/oauth2/jwks",
		RevocationEndpoint:    issuer + "/oauth2/revoke",
		IntrospectionEndpoint: issuer + "/oauth2/introspect",
		EndSessionEndpoint:    issuer + "/oauth2/logout",
		ResponseTypesSupported: []string{
			"code",
		},
		ResponseModesSupported: []string{
			"query",
			"form_post",
		},
		SubjectTypesSupported: []string{
			"public",
		},
		IDTokenSigningAlgValuesSupported: []string{
			domainprovider.OIDCSigningAlgRS256,
			domainprovider.OIDCSigningAlgES256,
		},
		ScopesSupported: []string{
			"openid",
			"offline_access",
			"profile",
			"email",
			"groups",
			"roles",
			"teams",
			"projects",
			"tags",
		},
		TokenEndpointAuthMethodsSupported: []string{
			"client_secret_basic",
			"client_secret_post",
			"none",
		},
		RevocationEndpointAuthMethodsSupported: []string{
			"client_secret_basic",
			"client_secret_post",
			"none",
		},
		IntrospectionEndpointAuthMethodsSupported: []string{
			"client_secret_basic",
			"client_secret_post",
		},
		ClaimsSupported: []string{
			"sub",
			"name",
			"preferred_username",
			"email",
			"email_verified",
			"groups",
			"roles",
			"teams",
			"projects",
			"tags",
			"auth_time",
			"azp",
			"amr",
			"acr",
		},
		CodeChallengeMethodsSupported: []string{
			"S256",
		},
		GrantTypesSupported: []string{
			"authorization_code",
			"refresh_token",
		},
		BackchannelLogoutSupported:        true,
		BackchannelLogoutSessionSupported: true,
	}
}

func (s *Service) JWKS(ctx context.Context) (domainprovider.JWKS, error) {
	keys, err := s.cachedPublicKeys(ctx)
	if err != nil {
		return domainprovider.JWKS{}, err
	}
	out := make([]map[string]any, 0, len(keys))
	for _, key := range keys {
		if key.jwk != nil {
			out = append(out, cloneMap(key.jwk))
		}
	}
	return domainprovider.JWKS{Keys: out}, nil
}

func (s *Service) Authorize(ctx context.Context, issuer string, principal domainidentity.Principal, input domainprovider.AuthorizeInput) (domainprovider.AuthorizeResult, error) {
	client, provider, application, err := s.resolveAuthorizeClient(ctx, input.ClientID)
	if err != nil {
		return domainprovider.AuthorizeResult{}, err
	}
	redirectURI, responseMode, prompts, err := validateAuthorizeRequest(client, input)
	if err != nil {
		return domainprovider.AuthorizeResult{}, err
	}
	authTime, amr, err := s.authorizePrincipalSession(ctx, principal, input, prompts, redirectURI, input.State, responseMode)
	if err != nil {
		return domainprovider.AuthorizeResult{}, err
	}
	if strings.TrimSpace(input.ResponseType) != "code" {
		err := fmt.Errorf("%w: response_type must be code", apperrors.ErrInvalidArgument)
		return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "unsupported_response_type", err)
	}
	if err := s.validateProviderAccess(ctx, principal, provider, application, input.PlatformSessionID); err != nil {
		s.recordAudit(ctx, principal, "oidc.authorize", "deny", provider, client, map[string]any{"reason": err.Error()})
		if errors.Is(err, apperrors.ErrMFARequired) {
			if prompts["none"] {
				return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "interaction_required", err)
			}
			return domainprovider.AuthorizeResult{}, err
		}
		return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, authorizeRedirectErrorCode(err), err)
	}
	scopes, err := normalizeRequestedScopes(input.Scope, client.AllowedScopes)
	if err != nil {
		return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "invalid_scope", err)
	}
	codeChallengeMethod, err := validateAuthorizePKCE(client, input.CodeChallenge, input.CodeChallengeMethod)
	if err != nil {
		return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "invalid_request", err)
	}
	now := time.Now().UTC()
	authorizationSourceIP := canonicalAuthorizationSource(requestctx.FromContext(ctx).SourceIP)
	if _, err := s.currentOIDCAccess(ctx, client.ClientID, provider.ID, principal.UserID, input.PlatformSessionID, authorizationSourceIP); err != nil {
		if errors.Is(err, apperrors.ErrMFARequired) {
			if prompts["none"] {
				return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "interaction_required", err)
			}
			return domainprovider.AuthorizeResult{}, err
		}
		return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, authorizeRedirectErrorCode(err), err)
	}
	needConsent, err := s.shouldRequireConsent(ctx, client, principal.UserID, scopes, prompts)
	if err != nil {
		return domainprovider.AuthorizeResult{}, err
	}
	if needConsent {
		if prompts["none"] {
			consentErr := fmt.Errorf("%w: user consent required", apperrors.ErrAccessDenied)
			return domainprovider.AuthorizeResult{}, authorizeRedirectError(redirectURI, input.State, responseMode, "consent_required", consentErr)
		}
		consentToken, err := s.createConsentChallenge(ctx, issuer, provider, client, principal, redirectURI, responseMode, scopes, input, codeChallengeMethod, authTime, amr, authorizationSourceIP, now)
		if err != nil {
			return domainprovider.AuthorizeResult{}, err
		}
		return domainprovider.AuthorizeResult{}, &domainprovider.AuthorizeConsentError{ConsentToken: consentToken}
	}
	rawCode, err := randomToken(32)
	if err != nil {
		return domainprovider.AuthorizeResult{}, err
	}
	if err := s.repo.CreateAuthorizationCode(ctx, domainprovider.AuthorizationCode{
		ID:                  uuid.NewString(),
		ProviderID:          provider.ID,
		ClientID:            client.ClientID,
		UserID:              principal.UserID,
		CodeHash:            hashToken(rawCode),
		RedirectURI:         redirectURI,
		Scopes:              scopes,
		Nonce:               input.Nonce,
		CodeChallenge:       strings.TrimSpace(input.CodeChallenge),
		CodeChallengeMethod: codeChallengeMethod,
		ExpiresAt:           now.Add(authorizationCodeTTL),
		CreatedAt:           now,
		Metadata: map[string]any{
			"issuer":                   normalizeIssuer(issuer),
			"state":                    input.State,
			"platformSessionId":        strings.TrimSpace(input.PlatformSessionID),
			"authTime":                 authTime.UTC().Unix(),
			"amr":                      amr,
			oidcAuthorizationSourceKey: authorizationSourceIP,
		},
	}); err != nil {
		return domainprovider.AuthorizeResult{}, fmt.Errorf("create authorization code: %w", err)
	}
	state := input.State
	s.recordAudit(ctx, principal, "oidc.authorize", "success", provider, client, map[string]any{
		"redirectUri":       redirectURI,
		"scopes":            scopes,
		"platformSessionId": strings.TrimSpace(input.PlatformSessionID),
	})
	return domainprovider.AuthorizeResult{
		RedirectURI:  redirectURI,
		Code:         rawCode,
		State:        state,
		ResponseMode: responseMode,
	}, nil
}

func validateAuthorizeRequest(client domainprovider.OIDCClient, input domainprovider.AuthorizeInput) (string, string, map[string]bool, error) {
	redirectURI := strings.TrimSpace(input.RedirectURI)
	if !redirectURIAllowed(client, redirectURI) {
		return "", "", nil, fmt.Errorf("%w: redirect_uri is not registered", apperrors.ErrInvalidArgument)
	}
	if hasControlChars(input.State) || hasControlChars(input.Nonce) {
		return "", "", nil, fmt.Errorf("%w: state and nonce must not contain control characters", apperrors.ErrInvalidArgument)
	}
	responseMode := strings.TrimSpace(input.ResponseMode)
	if responseMode == "" {
		responseMode = "query"
	}
	if responseMode != "query" && responseMode != "form_post" {
		err := fmt.Errorf("%w: unsupported response_mode", apperrors.ErrInvalidArgument)
		return "", "", nil, authorizeRedirectError(redirectURI, input.State, "query", "invalid_request", err)
	}
	prompts, err := parseOIDCPrompt(input.Prompt)
	if err != nil {
		return "", "", nil, authorizeRedirectError(redirectURI, input.State, responseMode, "invalid_request", err)
	}
	return redirectURI, responseMode, prompts, nil
}

func (s *Service) authorizePrincipalSession(ctx context.Context, principal domainidentity.Principal, input domainprovider.AuthorizeInput, prompts map[string]bool, redirectURI, state, responseMode string) (time.Time, []string, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		if prompts["none"] {
			err := fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
			return time.Time{}, nil, authorizeRedirectError(redirectURI, state, responseMode, "login_required", err)
		}
		return time.Time{}, nil, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	if prompts["login"] && !input.ReauthSatisfied {
		return time.Time{}, nil, &domainprovider.AuthorizeReauthError{
			Reason: "prompt=login requires fresh authentication",
			Err:    fmt.Errorf("%w: reauthentication required", apperrors.ErrUnauthorized),
		}
	}
	return s.resolveAuthorizeSessionAuth(ctx, principal, input, prompts["none"], redirectURI, state, responseMode)
}

func (s *Service) resolveAuthorizeSessionAuth(ctx context.Context, principal domainidentity.Principal, input domainprovider.AuthorizeInput, promptNone bool, redirectURI, state, responseMode string) (time.Time, []string, error) {
	now := time.Now().UTC()
	rawMaxAge := strings.TrimSpace(input.MaxAge)
	var maxAge int64
	hasMaxAge := false
	if rawMaxAge != "" {
		parsed, err := strconv.ParseInt(rawMaxAge, 10, 64)
		if err != nil || parsed < 0 {
			err := fmt.Errorf("%w: max_age must be a non-negative integer", apperrors.ErrInvalidArgument)
			return time.Time{}, nil, authorizeRedirectError(redirectURI, state, responseMode, "invalid_request", err)
		}
		maxAge = parsed
		hasMaxAge = true
	}
	sessionID := strings.TrimSpace(input.PlatformSessionID)
	if s.users == nil || sessionID == "" {
		if hasMaxAge {
			return time.Time{}, nil, maxAgeAuthError(promptNone, redirectURI, state, responseMode)
		}
		return now, []string{"pwd"}, nil
	}
	session, err := s.users.GetAuthSessionByID(ctx, sessionID)
	if err != nil || session.UserID != principal.UserID || session.Status != "active" || !session.ExpiresAt.After(now) {
		if hasMaxAge {
			return time.Time{}, nil, maxAgeAuthError(promptNone, redirectURI, state, responseMode)
		}
		return now, []string{"pwd"}, nil
	}
	authTime := session.AuthenticatedAt.UTC()
	if authTime.IsZero() {
		authTime = session.LastSeenAt.UTC()
	}
	if authTime.IsZero() {
		authTime = now
	}
	if hasMaxAge && now.Unix()-authTime.Unix() > maxAge {
		return time.Time{}, nil, maxAgeAuthError(promptNone, redirectURI, state, responseMode)
	}
	return authTime, sessionAMR(session), nil
}

func maxAgeAuthError(promptNone bool, redirectURI, state, responseMode string) error {
	base := fmt.Errorf("%w: reauthentication required", apperrors.ErrUnauthorized)
	if promptNone {
		return authorizeRedirectError(redirectURI, state, responseMode, "login_required", base)
	}
	return &domainprovider.AuthorizeReauthError{Reason: "max_age exceeded", Err: base}
}

func sessionAMR(session domainidentity.Session) []string {
	amr := []string{"pwd"}
	if strings.TrimSpace(session.ProviderType) != "" && session.ProviderType != "password" {
		amr = []string{"ext"}
	}
	if metadataMFA(session.Metadata) {
		amr = append(amr, "mfa")
	}
	return amr
}

func (s *Service) Token(ctx context.Context, issuer string, input domainprovider.TokenInput) (domainprovider.TokenResponse, error) {
	if input.BasicAuthMalformed {
		return domainprovider.TokenResponse{}, oauthInvalidRequestError("malformed Basic Authorization header")
	}
	if input.HasBasicAuth && input.HasPostSecret {
		return domainprovider.TokenResponse{}, oauthInvalidRequestError("multiple client authentication methods are not allowed")
	}
	switch strings.TrimSpace(input.GrantType) {
	case "authorization_code":
		return s.tokenAuthorizationCode(ctx, issuer, input)
	case "refresh_token":
		return s.tokenRefresh(ctx, issuer, input)
	default:
		return domainprovider.TokenResponse{}, oauthUnsupportedGrantTypeError("unsupported grant_type")
	}
}

func (s *Service) tokenAuthorizationCode(ctx context.Context, issuer string, input domainprovider.TokenInput) (domainprovider.TokenResponse, error) {
	client, provider, err := s.authenticateTokenClient(ctx, input, "authorization_code")
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	rawCode := strings.TrimSpace(input.Code)
	if rawCode == "" {
		return domainprovider.TokenResponse{}, oauthInvalidRequestError("code is required")
	}
	now := time.Now().UTC()
	code, err := s.repo.GetAuthorizationCode(ctx, hashToken(rawCode), now)
	if err != nil {
		return domainprovider.TokenResponse{}, oauthInvalidGrantError("authorization code is invalid or expired", apperrors.ErrUnauthorized)
	}
	if err := validateAuthorizationCodeBinding(code, client, provider, input); err != nil {
		return domainprovider.TokenResponse{}, err
	}
	if code.ConsumedAt != nil {
		if err := s.repo.RevokeOIDCSessionsByAuthorizationCode(ctx, code.ID, now); err != nil {
			return domainprovider.TokenResponse{}, fmt.Errorf("revoke oidc sessions after authorization code replay: %w", err)
		}
		return domainprovider.TokenResponse{}, s.authorizationCodeReplay(ctx, code, provider, client)
	}
	return s.exchangeValidatedAuthorizationCode(ctx, normalizeIssuer(issuer), client, provider, code, now)
}

func (s *Service) exchangeValidatedAuthorizationCode(ctx context.Context, issuer string, client domainprovider.OIDCClient, provider domainprovider.Provider, code domainprovider.AuthorizationCode, now time.Time) (domainprovider.TokenResponse, error) {
	platformSessionID := metadataStringFromMap(code.Metadata, "platformSessionId")
	authorizationSourceIP := canonicalAuthorizationSource(metadataStringFromMap(code.Metadata, oidcAuthorizationSourceKey))
	principal, err := s.currentOIDCAccess(ctx, client.ClientID, provider.ID, code.UserID, platformSessionID, authorizationSourceIP)
	if err != nil {
		return domainprovider.TokenResponse{}, oauthInvalidGrantError(err.Error(), nonInteractiveAuthorizationError(err))
	}
	accessTTL := ttlSeconds(client.AccessTokenTTLSeconds, defaultOIDCAccessTokenTTLSeconds)
	sessionID := uuid.NewString()
	sessionExpiry := now.Add(time.Duration(accessTTL) * time.Second)
	offlineAccess := containsString(code.Scopes, "offline_access")
	var refreshToken *domainprovider.OIDCRefreshToken
	refreshTokenValue := ""
	if containsString(normalizeGrantTypes(client.AllowedGrantTypes), "refresh_token") && offlineAccess {
		refreshTokenValue, err = randomToken(48)
		if err != nil {
			return domainprovider.TokenResponse{}, err
		}
		refreshTTL := ttlSeconds(client.RefreshTokenTTLSeconds, defaultOIDCRefreshTokenTTLSeconds)
		sessionExpiry = now.Add(time.Duration(refreshTTL) * time.Second)
		refreshToken = &domainprovider.OIDCRefreshToken{
			ID: uuid.NewString(), SessionID: sessionID, FamilyID: uuid.NewString(), TokenHash: hashToken(refreshTokenValue),
			ExpiresAt: sessionExpiry, CreatedAt: now,
		}
	}
	authTime := authorizationCodeAuthTime(code.Metadata, now)
	amr := authorizationCodeAMR(code.Metadata)
	if err := s.createOIDCSession(ctx, domainprovider.OIDCSession{
		ID:                    sessionID,
		ProviderID:            provider.ID,
		ClientID:              client.ClientID,
		UserID:                principal.UserID,
		PlatformSessionID:     platformSessionID,
		AuthorizationCodeID:   code.ID,
		PlatformSessionBound:  platformSessionID != "" && !offlineAccess,
		OfflineAccess:         offlineAccess,
		AuthorizationSourceIP: authorizationSourceIP,
		Scopes:                code.Scopes,
		AuthTime:              authTime,
		ExpiresAt:             sessionExpiry,
		LastSeenAt:            now,
		CreatedAt:             now,
	}, refreshToken, amr); err != nil {
		if errors.Is(err, apperrors.ErrConflict) {
			return domainprovider.TokenResponse{}, s.authorizationCodeReplay(ctx, code, provider, client)
		}
		if errors.Is(err, apperrors.ErrUnauthorized) {
			return domainprovider.TokenResponse{}, oauthInvalidGrantError("authorization code is invalid or expired", err)
		}
		return domainprovider.TokenResponse{}, err
	}
	response, err := s.issueOIDCTokenResponse(ctx, issuer, provider, client, principal, sessionID, code.Scopes, code.Nonce, authTime, amr, now)
	if err != nil {
		_ = s.repo.RevokeOIDCSession(ctx, sessionID, client.ClientID, now)
		return domainprovider.TokenResponse{}, err
	}
	if platformSessionID != "" && offlineAccess {
		if _, err := s.currentOIDCAccess(ctx, client.ClientID, provider.ID, code.UserID, platformSessionID, authorizationSourceIP); err != nil {
			_ = s.repo.RevokeOIDCSession(ctx, sessionID, client.ClientID, now)
			return domainprovider.TokenResponse{}, oauthInvalidGrantError(err.Error(), nonInteractiveAuthorizationError(err))
		}
	}
	response.RefreshToken = refreshTokenValue
	s.recordAudit(ctx, principal, "oidc.token", "success", provider, client, map[string]any{
		"scopes":            code.Scopes,
		"sessionId":         sessionID,
		"platformSessionId": platformSessionID,
	})
	return response, nil
}

func (s *Service) authorizationCodeReplay(ctx context.Context, code domainprovider.AuthorizationCode, provider domainprovider.Provider, client domainprovider.OIDCClient) error {
	s.recordAudit(ctx, domainidentity.Principal{UserID: code.UserID}, "oidc.code.replay", "deny", provider, client, map[string]any{
		"authorizationCodeId": code.ID,
	})
	return oauthInvalidGrantError("authorization code replay detected", apperrors.ErrUnauthorized)
}

func (s *Service) authenticateTokenClient(ctx context.Context, input domainprovider.TokenInput, requiredGrant string) (domainprovider.OIDCClient, domainprovider.Provider, error) {
	clientID := strings.TrimSpace(input.ClientID)
	if clientID == "" {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, oauthInvalidClientError("client_id is required", input.HasBasicAuth)
	}
	client, err := s.repo.GetOIDCClientByClientID(ctx, clientID)
	if err != nil || !clientEnabled(client) {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, oauthInvalidClientError("invalid client credentials", input.HasBasicAuth)
	}
	if err := s.verifyClientSecret(client, input); err != nil {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, oauthInvalidClientError("invalid client credentials", input.HasBasicAuth)
	}
	provider, err := s.repo.GetProvider(ctx, client.ProviderID)
	if err != nil || !providerEnabled(provider) {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, oauthInvalidClientError("oidc provider is disabled", input.HasBasicAuth)
	}
	if !containsString(normalizeGrantTypes(client.AllowedGrantTypes), requiredGrant) {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, oauthUnauthorizedClientError(requiredGrant + " grant is not allowed")
	}
	return client, provider, nil
}

func validateAuthorizationCodeBinding(code domainprovider.AuthorizationCode, client domainprovider.OIDCClient, provider domainprovider.Provider, input domainprovider.TokenInput) error {
	if code.ProviderID != provider.ID || code.ClientID != client.ClientID {
		return oauthInvalidGrantError("authorization code does not belong to this client", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(input.RedirectURI) != code.RedirectURI {
		return oauthInvalidGrantError("redirect_uri does not match authorization request", apperrors.ErrUnauthorized)
	}
	if !redirectURIAllowed(client, input.RedirectURI) {
		return oauthInvalidGrantError("redirect_uri is no longer registered", apperrors.ErrUnauthorized)
	}
	return verifyPKCE(code, input.CodeVerifier)
}

func (s *Service) tokenRefresh(ctx context.Context, issuer string, input domainprovider.TokenInput) (domainprovider.TokenResponse, error) {
	client, provider, err := s.authenticateTokenClient(ctx, input, "refresh_token")
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	rawToken := strings.TrimSpace(input.RefreshToken)
	if rawToken == "" {
		return domainprovider.TokenResponse{}, oauthInvalidRequestError("refresh_token is required")
	}
	repository, ok := s.repo.(oidcValidatedRefreshRepository)
	if !ok {
		return domainprovider.TokenResponse{}, fmt.Errorf("%w: validated OIDC refresh rotation is not configured", apperrors.ErrUnsupportedOperation)
	}
	nextValue, err := randomToken(48)
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	now := time.Now().UTC()
	var scopes []string
	session, err := repository.RotateOIDCRefreshTokenValidated(ctx, hashToken(rawToken), domainprovider.OIDCRefreshToken{
		ID: uuid.NewString(), TokenHash: hashToken(nextValue), CreatedAt: now,
	}, now, func(session domainprovider.OIDCSession) error {
		if session.ClientID != client.ClientID || session.ProviderID != provider.ID {
			return oauthInvalidGrantError("refresh token client mismatch", apperrors.ErrUnauthorized)
		}
		narrowed, err := narrowRefreshScopes(input.Scope, session.Scopes)
		if err != nil {
			return oauthInvalidScopeError(err.Error())
		}
		scopes = narrowed
		return nil
	})
	if err != nil {
		var oauthErr *domainprovider.OAuthError
		if errors.As(err, &oauthErr) {
			return domainprovider.TokenResponse{}, err
		}
		return domainprovider.TokenResponse{}, oauthInvalidGrantError(err.Error(), err)
	}
	principal, amr, err := s.currentOIDCSessionAccess(ctx, session)
	if err != nil {
		_ = s.repo.RevokeOIDCSession(ctx, session.ID, session.ClientID, now)
		return domainprovider.TokenResponse{}, oauthInvalidGrantError(err.Error(), nonInteractiveAuthorizationError(err))
	}
	response, err := s.issueOIDCTokenResponse(ctx, normalizeIssuer(issuer), provider, client, principal, session.ID, scopes, "", session.AuthTime, amr, now)
	if err != nil {
		_ = s.repo.RevokeOIDCSession(ctx, session.ID, session.ClientID, now)
		return domainprovider.TokenResponse{}, err
	}
	response.RefreshToken = nextValue
	s.recordAudit(ctx, principal, "oidc.token.refresh", "success", provider, client, map[string]any{"sessionId": session.ID, "platformSessionId": session.PlatformSessionID})
	return response, nil
}

func narrowRefreshScopes(requestedRaw string, granted []string) ([]string, error) {
	if strings.TrimSpace(requestedRaw) == "" {
		return granted, nil
	}
	requested := compactStrings(strings.Fields(requestedRaw))
	for _, scope := range requested {
		if !containsString(granted, scope) {
			return nil, fmt.Errorf("%w: requested scope exceeds originally granted scopes", apperrors.ErrInvalidArgument)
		}
	}
	sort.Strings(requested)
	return requested, nil
}

func (s *Service) issueOIDCTokenResponse(ctx context.Context, issuer string, provider domainprovider.Provider, client domainprovider.OIDCClient, principal domainidentity.Principal, sessionID string, scopes []string, nonce string, authTime time.Time, amr []string, now time.Time) (domainprovider.TokenResponse, error) {
	signingKey, privateKey, err := s.ensureSigningKey(ctx, provider)
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	user, _ := s.users.GetByID(ctx, principal.UserID)
	accessTTL := ttlSeconds(client.AccessTokenTTLSeconds, defaultOIDCAccessTokenTTLSeconds)
	accessClaims := newOIDCTokenClaims(domainprovider.TokenTypeAccess, issuer, client.ClientID, principal, sessionID, authTime, now, accessTTL, true)
	applyOIDCScopedClaims(&accessClaims, principal, user, scopes)
	accessClaims.Scope = strings.Join(scopes, " ")
	accessToken, err := signOIDCToken(signingKey.Algorithm, privateKey, signingKey.KeyID, oidcAccessTokenHeaderTyp, accessClaims)
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	idClaims := newOIDCTokenClaims(domainprovider.TokenTypeID, issuer, client.ClientID, principal, sessionID, authTime, now, ttlSeconds(client.IDTokenTTLSeconds, defaultOIDCIDTokenTTLSeconds), false)
	applyOIDCScopedClaims(&idClaims, principal, user, scopes)
	idClaims.AuthorizedParty = client.ClientID
	idClaims.Nonce = nonce
	idClaims.AccessTokenHash = computeOIDCATHash(accessToken)
	if len(amr) > 0 {
		idClaims.AMR = append([]string(nil), amr...)
		if containsString(amr, "mfa") {
			idClaims.ACR = "urn:soha:acr:mfa"
		} else {
			idClaims.ACR = "urn:soha:acr:pwd"
		}
	}
	idToken, err := signOIDCToken(signingKey.Algorithm, privateKey, signingKey.KeyID, oidcIDTokenHeaderTyp, idClaims)
	if err != nil {
		return domainprovider.TokenResponse{}, err
	}
	// Recheck after signing: revocation observed at this delivery boundary
	// withholds the response. Already-in-flight reads are not an atomic snapshot.
	if err := s.validateCurrentOIDCSession(ctx, sessionID, client.ClientID, principal.UserID); err != nil {
		return domainprovider.TokenResponse{}, oauthInvalidGrantError(err.Error(), nonInteractiveAuthorizationError(err))
	}
	return domainprovider.TokenResponse{AccessToken: accessToken, IDToken: idToken, TokenType: "Bearer", ExpiresIn: int64(accessTTL), Scope: strings.Join(scopes, " ")}, nil
}

func newOIDCTokenClaims(tokenType, issuer, clientID string, principal domainidentity.Principal, sessionID string, authTime, now time.Time, ttl int, includeNotBefore bool) oidcTokenClaims {
	reg := jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   principal.UserID,
		Audience:  jwt.ClaimStrings{clientID},
		ID:        uuid.NewString(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(ttl) * time.Second)),
	}
	if includeNotBefore {
		reg.NotBefore = jwt.NewNumericDate(now)
	}
	return oidcTokenClaims{
		TokenType:        tokenType,
		ClientID:         clientID,
		SessionID:        sessionID,
		AuthTime:         authTime.Unix(),
		RegisteredClaims: reg,
	}
}

func applyOIDCScopedClaims(claims *oidcTokenClaims, principal domainidentity.Principal, user domainidentity.User, scopes []string) {
	if claims == nil {
		return
	}
	if containsString(scopes, "profile") {
		claims.UserName = principal.UserName
		claims.PreferredUsername = firstNonEmpty(user.Username, principal.UserName)
	}
	if containsString(scopes, "email") {
		claims.Email = principal.Email
		verified := userEmailVerified(user)
		claims.EmailVerified = &verified
	}
	if containsString(scopes, "groups") {
		claims.Groups = oidcGroups(principal)
	}
	if containsString(scopes, "roles") {
		claims.Roles = append([]string(nil), principal.Roles...)
	}
	if containsString(scopes, "teams") {
		claims.Teams = append([]string(nil), principal.Teams...)
	}
	if containsString(scopes, "projects") {
		claims.Projects = append([]string(nil), principal.Projects...)
	}
	if containsString(scopes, "tags") {
		claims.Tags = append([]string(nil), principal.Tags...)
	}
}

func oidcGroups(principal domainidentity.Principal) []string {
	merged := make([]string, 0, len(principal.Roles)+len(principal.Teams))
	merged = append(merged, principal.Roles...)
	merged = append(merged, principal.Teams...)
	out := compactStrings(merged)
	sort.Strings(out)
	return out
}

func userEmailVerified(user domainidentity.User) bool {
	if strings.TrimSpace(user.Email) == "" {
		return false
	}
	if user.Preferences != nil {
		if unverified, ok := user.Preferences["emailUnverified"].(bool); ok && unverified {
			return false
		}
		if verified, ok := user.Preferences["emailVerified"].(bool); ok {
			return verified
		}
	}
	return !strings.HasSuffix(strings.ToLower(strings.TrimSpace(user.Email)), ".login.local")
}

func authorizationCodeAuthTime(metadata map[string]any, fallback time.Time) time.Time {
	if metadata == nil {
		return fallback
	}
	switch raw := metadata["authTime"].(type) {
	case int64:
		if raw > 0 {
			return time.Unix(raw, 0).UTC()
		}
	case float64:
		if raw > 0 {
			return time.Unix(int64(raw), 0).UTC()
		}
	}
	return fallback
}

func authorizationCodeAMR(metadata map[string]any) []string {
	if metadata == nil {
		return []string{"pwd"}
	}
	switch raw := metadata["amr"].(type) {
	case []string:
		if len(raw) > 0 {
			return append([]string(nil), raw...)
		}
	case []any:
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return []string{"pwd"}
}

func (s *Service) Introspect(ctx context.Context, issuer, token string, auth domainprovider.ClientAuthInput) (domainprovider.IntrospectionResponse, error) {
	if auth.BasicAuthMalformed {
		return domainprovider.IntrospectionResponse{}, oauthInvalidRequestError("malformed Basic Authorization header")
	}
	if auth.HasBasicAuth && auth.HasPostSecret {
		return domainprovider.IntrospectionResponse{}, oauthInvalidRequestError("multiple client authentication methods are not allowed")
	}
	client, err := s.authenticateConfidentialClient(ctx, auth)
	if err != nil {
		return domainprovider.IntrospectionResponse{}, oauthInvalidClientError("invalid client credentials", auth.HasBasicAuth)
	}
	token = normalizeOIDCTokenValue(token)
	if token == "" {
		return domainprovider.IntrospectionResponse{Active: false}, nil
	}
	if claims, parseErr := s.parseOIDCAccessToken(ctx, issuer, token); parseErr == nil && claims.ClientID == client.ClientID {
		out := domainprovider.IntrospectionResponse{
			Active:    true,
			Subject:   claims.Subject,
			ClientID:  claims.ClientID,
			Scope:     claims.Scope,
			TokenType: "Bearer",
			Issuer:    claims.Issuer,
			Audience:  append([]string(nil), claims.Audience...),
			JWTID:     claims.ID,
			Username:  firstNonEmpty(claims.PreferredUsername, claims.UserName),
		}
		if claims.ExpiresAt != nil {
			out.ExpiresAt = claims.ExpiresAt.Unix()
		}
		if claims.IssuedAt != nil {
			out.IssuedAt = claims.IssuedAt.Unix()
		}
		if claims.NotBefore != nil {
			out.NotBefore = claims.NotBefore.Unix()
		}
		return out, nil
	}
	refreshTok, session, err := s.repo.GetOIDCRefreshTokenByHash(ctx, hashToken(token), time.Now().UTC())
	if err != nil || session.ClientID != client.ClientID {
		return domainprovider.IntrospectionResponse{Active: false}, nil
	}
	if err := s.validateCurrentOIDCSession(ctx, session.ID, client.ClientID, session.UserID); err != nil {
		return domainprovider.IntrospectionResponse{Active: false}, nil
	}
	return domainprovider.IntrospectionResponse{
		Active:    true,
		Subject:   session.UserID,
		ClientID:  session.ClientID,
		Scope:     strings.Join(session.Scopes, " "),
		TokenType: "refresh_token",
		Issuer:    normalizeIssuer(issuer),
		Audience:  []string{session.ClientID},
		JWTID:     refreshTok.ID,
		ExpiresAt: refreshTok.ExpiresAt.Unix(),
		IssuedAt:  refreshTok.CreatedAt.Unix(),
	}, nil
}

func (s *Service) Revoke(ctx context.Context, issuer, token string, auth domainprovider.ClientAuthInput) error {
	if auth.BasicAuthMalformed {
		return oauthInvalidRequestError("malformed Basic Authorization header")
	}
	if auth.HasBasicAuth && auth.HasPostSecret {
		return oauthInvalidRequestError("multiple client authentication methods are not allowed")
	}
	client, err := s.authenticateRevocationClient(ctx, auth)
	if err != nil {
		return oauthInvalidClientError("invalid client credentials", auth.HasBasicAuth)
	}
	token = normalizeOIDCTokenValue(token)
	if token == "" {
		return nil
	}
	claims, err := s.parseOIDCToken(ctx, issuer, token, domainprovider.TokenTypeAccess, false, true)
	if err == nil && claims.ClientID == client.ClientID {
		return s.repo.RevokeOIDCSession(ctx, claims.SessionID, client.ClientID, time.Now().UTC())
	}
	return s.repo.RevokeOIDCSessionByRefreshToken(ctx, hashToken(token), client.ClientID, time.Now().UTC())
}

func (s *Service) authenticateRevocationClient(ctx context.Context, auth domainprovider.ClientAuthInput) (domainprovider.OIDCClient, error) {
	clientID := strings.TrimSpace(auth.ClientID)
	if clientID == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: client authentication is required", apperrors.ErrUnauthorized)
	}
	client, err := s.repo.GetOIDCClientByClientID(ctx, clientID)
	if err != nil || !clientEnabled(client) {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: invalid client credentials", apperrors.ErrUnauthorized)
	}
	if client.ClientType == domainprovider.OIDCClientTypePublic {
		return client, nil
	}
	return s.authenticateConfidentialClient(ctx, auth)
}

func (s *Service) EndSession(ctx context.Context, issuer string, input domainprovider.EndSessionInput) (domainprovider.EndSessionResult, error) {
	hint := strings.TrimSpace(input.IDTokenHint)
	redirectURI := strings.TrimSpace(input.PostLogoutRedirectURI)
	if hint == "" {
		return s.endSessionWithoutHint(ctx, issuer, redirectURI, input.CurrentSessionID)
	}
	claims, err := s.parseOIDCToken(ctx, issuer, hint, domainprovider.TokenTypeID, false, true)
	if err != nil {
		return domainprovider.EndSessionResult{}, err
	}
	client, err := s.repo.GetOIDCClientByClientID(ctx, claims.ClientID)
	if err != nil {
		return domainprovider.EndSessionResult{}, err
	}
	if redirectURI != "" && !containsString(client.PostLogoutRedirectURIs, redirectURI) {
		return domainprovider.EndSessionResult{}, fmt.Errorf("%w: post_logout_redirect_uri is not registered", apperrors.ErrInvalidArgument)
	}
	callerUser := strings.TrimSpace(input.CurrentUserID)
	if callerUser != "" && callerUser != claims.Subject {
		return domainprovider.EndSessionResult{}, fmt.Errorf("%w: logout subject does not match authenticated user", apperrors.ErrAccessDenied)
	}
	ownsSession, err := s.revokeOwnedEndSession(ctx, issuer, client.ClientID, claims, callerUser, strings.TrimSpace(input.CurrentSessionID))
	if err != nil {
		return domainprovider.EndSessionResult{}, err
	}
	return domainprovider.EndSessionResult{
		RedirectURI:  redirectURI,
		State:        input.State,
		ClearCookies: ownsSession || callerUser == "",
	}, nil
}

func (s *Service) endSessionWithoutHint(ctx context.Context, issuer, redirectURI, currentSessionID string) (domainprovider.EndSessionResult, error) {
	if redirectURI != "" {
		return domainprovider.EndSessionResult{}, oauthInvalidRequestError("id_token_hint is required with post_logout_redirect_uri")
	}
	var revoked []domainprovider.OIDCSession
	if s.repo != nil {
		revoked, _ = s.repo.RevokeOIDCSessionsByPlatformSession(ctx, strings.TrimSpace(currentSessionID), time.Now().UTC())
	}
	if err := s.revokePlatformSessionIfPresent(ctx, currentSessionID); err != nil {
		return domainprovider.EndSessionResult{}, err
	}
	s.dispatchBackchannelLogouts(ctx, issuer, revoked)
	return domainprovider.EndSessionResult{ClearCookies: true}, nil
}

func (s *Service) IssueOIDCLogoutConfirmation(sessionID string) string {
	if sessionID == "" {
		return ""
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := s.SignReauthCookie(oidcLogoutConfirmationFlow, timestamp+"|"+sessionID)
	if len(signature) == 0 {
		return ""
	}
	return timestamp + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (s *Service) VerifyOIDCLogoutConfirmation(sessionID, token string) bool {
	if sessionID == "" || (s.encryptionKeys.Active().ID() == "" && s.encryptionKey == "") {
		return false
	}
	timestamp, encodedSignature, ok := strings.Cut(token, ".")
	if !ok {
		return false
	}
	issuedUnix, err := strconv.ParseInt(timestamp, 10, 64)
	now := time.Now()
	if err != nil || issuedUnix > now.Unix() || issuedUnix <= now.Add(-oidcLogoutConfirmationTTL).Unix() {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(encodedSignature)
	if err != nil {
		return false
	}
	for _, key := range s.proxySessionVerificationKeys(now) {
		if hmac.Equal(signature, reauthCookieMAC(key, oidcLogoutConfirmationFlow, timestamp+"|"+sessionID)) {
			return true
		}
	}
	return false
}

func (s *Service) revokeOwnedEndSession(ctx context.Context, issuer, clientID string, claims *oidcTokenClaims, callerUser, callerSession string) (bool, error) {
	now := time.Now().UTC()
	session, sessErr := s.repo.GetOIDCSession(ctx, claims.SessionID, now)
	ownsSession := (callerUser != "" && callerUser == claims.Subject) ||
		(sessErr == nil && callerSession != "" && session.PlatformSessionID != "" && callerSession == session.PlatformSessionID)
	if !ownsSession {
		return false, nil
	}
	logoutSessions := make([]domainprovider.OIDCSession, 0, 2)
	if sessErr == nil {
		if err := s.repo.RevokeOIDCSession(ctx, session.ID, clientID, now); err != nil {
			return false, err
		}
		logoutSessions = append(logoutSessions, session)
		if siblings, sibErr := s.repo.RevokeOIDCSessionsByPlatformSession(ctx, session.PlatformSessionID, now); sibErr == nil {
			logoutSessions = append(logoutSessions, siblings...)
		}
		if err := s.revokePlatformSessionIfPresent(ctx, session.PlatformSessionID); err != nil {
			return false, err
		}
	}
	if callerSession != "" && (sessErr != nil || callerSession != session.PlatformSessionID) {
		if siblings, sibErr := s.repo.RevokeOIDCSessionsByPlatformSession(ctx, callerSession, now); sibErr == nil {
			logoutSessions = append(logoutSessions, siblings...)
		}
		if err := s.revokePlatformSessionIfPresent(ctx, callerSession); err != nil {
			return false, err
		}
	}
	s.dispatchBackchannelLogouts(ctx, issuer, logoutSessions)
	return true, nil
}

func (s *Service) revokePlatformSessionIfPresent(ctx context.Context, sessionID string) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" || s.users == nil {
		return nil
	}
	err := s.users.RevokeSessionByID(ctx, sessionID)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return err
	}
	return nil
}

func (s *Service) UserInfo(ctx context.Context, issuer, bearerToken string) (domainprovider.UserInfoResponse, error) {
	claims, err := s.parseOIDCAccessToken(ctx, issuer, bearerToken)
	if err != nil {
		return domainprovider.UserInfoResponse{}, oauthInvalidTokenError("invalid access token")
	}
	principal, err := s.loadPrincipal(ctx, claims.Subject)
	if err != nil {
		return domainprovider.UserInfoResponse{}, oauthInvalidTokenError("invalid access token")
	}
	user, _ := s.users.GetByID(ctx, claims.Subject)
	out := domainprovider.UserInfoResponse{Subject: principal.UserID}
	scopes := strings.Fields(claims.Scope)
	if containsString(scopes, "profile") {
		out.Name = principal.UserName
		out.PreferredUsername = firstNonEmpty(user.Username, principal.UserName)
	}
	if containsString(scopes, "email") {
		out.Email = principal.Email
		verified := userEmailVerified(user)
		out.EmailVerified = &verified
	}
	if containsString(scopes, "groups") {
		out.Groups = oidcGroups(principal)
	}
	if containsString(scopes, "roles") {
		out.Roles = append([]string(nil), principal.Roles...)
	}
	if containsString(scopes, "teams") {
		out.Teams = append([]string(nil), principal.Teams...)
	}
	if containsString(scopes, "projects") {
		out.Projects = append([]string(nil), principal.Projects...)
	}
	if containsString(scopes, "tags") {
		out.Tags = append([]string(nil), principal.Tags...)
	}
	return out, nil
}

func (s *Service) IssueProxySession(ctx context.Context, principal domainidentity.Principal, accessCtx domainidentity.AccessContext) (domainprovider.ProxySession, error) {
	return s.IssueProxySessionForProvider(ctx, principal, accessCtx, "")
}

func (s *Service) ProxyAuth(ctx context.Context, principal domainidentity.Principal, input domainprovider.ProxyAuthInput) (domainprovider.ProxyAuthResult, error) {
	canonicalPath, err := canonicalProxyPathFromInput(input)
	if err != nil {
		return domainprovider.ProxyAuthResult{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	provider, application, err := s.resolveProxyProvider(ctx, input)
	if err != nil {
		return domainprovider.ProxyAuthResult{}, err
	}
	originalURL := proxyOriginalURL(input)
	requestHost := proxyRequestHost(input)
	mode := effectiveProxyMode(provider.Config)
	result := domainprovider.ProxyAuthResult{
		OriginalURL:       originalURL,
		CookieDomain:      proxyCookieDomain(provider, requestHost),
		ProxyMode:         mode,
		HostCookieName:    ProxyHostCookieName(provider.ID, true),
		BrowserNavigation: isBrowserNavigationRequest(input),
		Provider:          redactProviderSecrets(provider),
		Application:       application,
	}
	if err := validateProxyProviderRuntime(provider, application); err != nil {
		return domainprovider.ProxyAuthResult{}, err
	}
	if isCORSPreflightRequest(input) {
		if configBoolean(provider.Config, "allowCorsPreflight", "allow_cors_preflight") {
			result.Decision = domainprovider.ProxyDecisionAllow
			result.Reason = "cors_preflight"
			result.Skipped = true
			result.CORSPreflightAllowed = true
			return result, nil
		}
		result.Decision = domainprovider.ProxyDecisionLogin
		result.Reason = "cors_preflight_authentication_required"
		result.BrowserNavigation = false
		return result, nil
	}
	if proxyPathSkipped(provider, canonicalPath) {
		result.Decision = domainprovider.ProxyDecisionAllow
		result.Reason = "skip_auth_path"
		result.Skipped = true
		return result, nil
	}
	if strings.TrimSpace(principal.UserID) == "" {
		if parsedPrincipal, mfa, parseErr := s.parseProxyTokenForProvider(ctx, input, provider, requestHost); parseErr == nil {
			principal = parsedPrincipal
			input.MFAAuthenticated = mfa
		}
	}
	if strings.TrimSpace(principal.UserID) == "" {
		result.Decision = domainprovider.ProxyDecisionLogin
		result.Reason = "authentication required"
		result.LoginURL = s.proxyLoginURL(provider.ID, originalURL)
		s.recordAudit(ctx, principal, "proxy.login", "denied", provider, domainprovider.OIDCClient{}, map[string]any{
			"applicationId": application.ID,
			"originalUrl":   originalURL,
			"reason":        result.Reason,
		})
		return result, nil
	}
	if err := validateProxyProviderAccess(ctx, principal, provider, application, input); err != nil {
		result.Decision = domainprovider.ProxyDecisionDeny
		if errors.Is(err, apperrors.ErrMFARequired) {
			result.Reason = "mfa_required"
		} else {
			result.Reason = err.Error()
		}
		s.recordAudit(ctx, principal, "proxy.deny", "denied", provider, domainprovider.OIDCClient{}, map[string]any{
			"applicationId": application.ID,
			"originalUrl":   originalURL,
			"reason":        result.Reason,
		})
		return result, nil
	}
	result.Decision = domainprovider.ProxyDecisionAllow
	result.Reason = "proxy access allowed"
	result.Headers = s.resolveProxyIdentityHeaders(ctx, principal, provider)
	return result, nil
}

func (s *Service) ProxyCookieDomain(ctx context.Context, input domainprovider.ProxyAuthInput) (string, error) {
	provider, _, err := s.resolveProxyProvider(ctx, input)
	if err != nil {
		return "", err
	}
	return proxyCookieDomain(provider, proxyRequestHost(input)), nil
}

func (s *Service) ListProviders(ctx context.Context, principal domainidentity.Principal, filter domainprovider.ProviderFilter) ([]domainprovider.Provider, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityProvidersView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListProviders(ctx, filter)
	if err != nil {
		return nil, err
	}
	for index := range items {
		items[index] = redactProviderSecrets(items[index])
	}
	return items, nil
}

func (s *Service) GetProvider(ctx context.Context, principal domainidentity.Principal, providerID string) (domainprovider.Provider, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityProvidersView); err != nil {
		return domainprovider.Provider{}, err
	}
	item, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	return redactProviderSecrets(item), nil
}

func (s *Service) CreateProvider(ctx context.Context, principal domainidentity.Principal, input domainprovider.ProviderInput) (domainprovider.Provider, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "create")); err != nil {
		return domainprovider.Provider{}, err
	}
	now := time.Now().UTC()
	item, err := providerFromInput("", input, principal, now)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	if item.Type == domainprovider.ProviderTypeProxy {
		if err := s.validateProxyProviderConfigForWrite(item.Config, false, ""); err != nil {
			return domainprovider.Provider{}, err
		}
	}
	if err := s.ensureProviderApplicationAvailable(ctx, item.ApplicationID, item.ID); err != nil {
		return domainprovider.Provider{}, err
	}
	var created domainprovider.Provider
	if item.Type == domainprovider.ProviderTypeSAML {
		created, err = s.createSAMLProvider(ctx, item, now)
	} else {
		created, err = s.repo.CreateProvider(ctx, item)
	}
	if err != nil {
		return domainprovider.Provider{}, err
	}
	if created.Type == domainprovider.ProviderTypeOIDC {
		if _, _, keyErr := s.ensureSigningKey(ctx, created); keyErr != nil {
			return domainprovider.Provider{}, keyErr
		}
	}
	s.recordAudit(ctx, principal, "identity.provider.create", "success", created, domainprovider.OIDCClient{}, nil)
	return redactProviderSecrets(created), nil
}

func (s *Service) UpdateProvider(ctx context.Context, principal domainidentity.Principal, providerID string, input domainprovider.ProviderInput) (domainprovider.Provider, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "update")); err != nil {
		return domainprovider.Provider{}, err
	}
	current, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	now := time.Now().UTC()
	if input.SecretRefs == nil {
		input.SecretRefs = current.SecretRefs
	}
	item, err := providerFromInput(current.ID, input, principal, now)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	if item.Type == domainprovider.ProviderTypeProxy {
		existingMode := strings.ToLower(strings.TrimSpace(configString(current.Config, "mode")))
		if err := s.validateProxyProviderConfigForWrite(item.Config, true, existingMode); err != nil {
			return domainprovider.Provider{}, err
		}
	}
	item.CreatedBy = current.CreatedBy
	item.CreatedAt = current.CreatedAt
	if item.Type != current.Type {
		return domainprovider.Provider{}, fmt.Errorf("%w: provider type cannot be changed", apperrors.ErrInvalidArgument)
	}
	if err := s.ensureProviderApplicationAvailable(ctx, item.ApplicationID, item.ID); err != nil {
		return domainprovider.Provider{}, err
	}
	var updated domainprovider.Provider
	if item.Type == domainprovider.ProviderTypeSAML {
		updated, err = s.updateSAMLProvider(ctx, item, now)
	} else {
		updated, err = s.repo.UpdateProvider(ctx, item)
	}
	if err != nil {
		return domainprovider.Provider{}, err
	}
	s.recordAudit(ctx, principal, "identity.provider.update", "success", updated, domainprovider.OIDCClient{}, nil)
	return redactProviderSecrets(updated), nil
}

func (s *Service) DeleteProvider(ctx context.Context, principal domainidentity.Principal, providerID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "delete")); err != nil {
		return err
	}
	item, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteProvider(ctx, item.ID); err != nil {
		return err
	}
	s.recordAudit(ctx, principal, "identity.provider.delete", "success", item, domainprovider.OIDCClient{}, nil)
	return nil
}

func (s *Service) ensureProviderApplicationAvailable(ctx context.Context, applicationID, currentProviderID string) error {
	applicationID = strings.TrimSpace(applicationID)
	if applicationID == "" {
		return fmt.Errorf("%w: application_id is required", apperrors.ErrInvalidArgument)
	}
	providers, err := s.repo.ListProviders(ctx, domainprovider.ProviderFilter{ApplicationID: applicationID})
	if err != nil {
		return err
	}
	for _, provider := range providers {
		if provider.ID != strings.TrimSpace(currentProviderID) {
			return fmt.Errorf("%w: application already has an identity provider", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func (s *Service) ListOutposts(ctx context.Context, principal domainidentity.Principal, filter domainprovider.OutpostFilter) ([]domainprovider.Outpost, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityOutpostsView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListOutposts(ctx, filter)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	for i := range items {
		items[i] = s.outpostManagementView(items[i], now)
	}
	return items, nil
}

func (s *Service) GetOutpost(ctx context.Context, principal domainidentity.Principal, outpostID string) (domainprovider.Outpost, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityOutpostsView); err != nil {
		return domainprovider.Outpost{}, err
	}
	item, err := s.repo.GetOutpost(ctx, outpostID)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	return s.outpostManagementView(item, time.Now().UTC()), nil
}

func (s *Service) CreateOutpost(ctx context.Context, principal domainidentity.Principal, input domainprovider.OutpostInput) (domainprovider.Outpost, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityOutpostsManage, "create")); err != nil {
		return domainprovider.Outpost{}, err
	}
	now := time.Now().UTC()
	item, err := outpostFromInput("", input, principal, now)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	token, err := randomToken(32)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	item.TokenHash = hashToken(token)
	created, err := s.repo.CreateOutpost(ctx, item)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	created.Token = token
	s.recordAudit(ctx, principal, "identity.outpost.create", "success", domainprovider.Provider{ID: created.ID, Type: "outpost"}, domainprovider.OIDCClient{}, map[string]any{
		"mode":          created.Mode,
		"runtimeStatus": created.RuntimeStatus,
	})
	return s.outpostManagementView(created, now), nil
}

func (s *Service) UpdateOutpost(ctx context.Context, principal domainidentity.Principal, outpostID string, input domainprovider.OutpostInput) (domainprovider.Outpost, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityOutpostsManage, "update")); err != nil {
		return domainprovider.Outpost{}, err
	}
	current, err := s.repo.GetOutpost(ctx, outpostID)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	now := time.Now().UTC()
	item, err := outpostFromInput(current.ID, input, principal, now)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	item.TokenHash = current.TokenHash
	item.CreatedBy = current.CreatedBy
	item.CreatedAt = current.CreatedAt
	updated, err := s.repo.UpdateOutpost(ctx, item)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	s.recordAudit(ctx, principal, "identity.outpost.update", "success", domainprovider.Provider{ID: updated.ID, Type: "outpost"}, domainprovider.OIDCClient{}, map[string]any{
		"mode":          updated.Mode,
		"runtimeStatus": updated.RuntimeStatus,
	})
	return s.outpostManagementView(updated, now), nil
}

func (s *Service) DeleteOutpost(ctx context.Context, principal domainidentity.Principal, outpostID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityOutpostsManage, "delete")); err != nil {
		return err
	}
	item, err := s.repo.GetOutpost(ctx, outpostID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteOutpost(ctx, item.ID); err != nil {
		return err
	}
	s.recordAudit(ctx, principal, "identity.outpost.delete", "success", domainprovider.Provider{ID: item.ID, Type: "outpost"}, domainprovider.OIDCClient{}, map[string]any{
		"mode": item.Mode,
	})
	return nil
}

func (s *Service) RotateOutpostToken(ctx context.Context, principal domainidentity.Principal, outpostID string) (domainprovider.Outpost, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityOutpostsManage, "rotate")); err != nil {
		return domainprovider.Outpost{}, err
	}
	outpost, err := s.repo.GetOutpost(ctx, outpostID)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	token, err := randomToken(32)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	outpost.TokenHash = hashToken(token)
	outpost.UpdatedBy = principal.UserID
	outpost.UpdatedAt = time.Now().UTC()
	updated, err := s.repo.RotateOutpostToken(ctx, outpost)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	updated.Token = token
	s.recordAudit(ctx, principal, "identity.outpost.token.rotate", "success", domainprovider.Provider{ID: updated.ID, Type: "outpost"}, domainprovider.OIDCClient{}, nil)
	return s.outpostManagementView(updated, outpost.UpdatedAt), nil
}

func (s *Service) checkOutpost(ctx context.Context, outpostID string, input domainprovider.OutpostCheckInput) (domainprovider.ProxyAuthResult, error) {
	if err := s.authorizeOutpostRuntimeAccess(ctx, outpostID); err != nil {
		return domainprovider.ProxyAuthResult{}, err
	}
	proxyInput := proxyAuthInputFromOutpostCheck(input)
	provider, _, err := s.resolveProxyProvider(ctx, proxyInput)
	if err != nil {
		return domainprovider.ProxyAuthResult{}, err
	}
	if !providerAssignedToOutpost(provider, outpostID) {
		return domainprovider.ProxyAuthResult{}, fmt.Errorf("%w: proxy provider is not assigned to outpost", apperrors.ErrAccessDenied)
	}
	proxyInput.ProviderID = provider.ID
	return s.ProxyAuth(ctx, domainidentity.Principal{}, proxyInput)
}

func (s *Service) recordOutpostEvents(ctx context.Context, outpostID string, input domainprovider.OutpostEventsInput) (domainprovider.OutpostEventsResult, error) {
	outpost, err := s.authenticateOutpost(ctx, outpostID, input.Token)
	if err != nil {
		return domainprovider.OutpostEventsResult{}, err
	}
	assigned, err := s.outpostAssignedProviderIDs(ctx, outpost.ID)
	if err != nil {
		return domainprovider.OutpostEventsResult{}, err
	}
	accepted := 0
	for _, event := range input.Events {
		providerID := strings.TrimSpace(event.ProviderID)
		if providerID != "" {
			if _, ok := assigned[providerID]; !ok {
				return domainprovider.OutpostEventsResult{}, fmt.Errorf("%w: proxy provider is not assigned to outpost", apperrors.ErrAccessDenied)
			}
		}
		s.recordOutpostEvent(ctx, outpost, event)
		accepted++
	}
	return domainprovider.OutpostEventsResult{Accepted: accepted}, nil
}

func (s *Service) ListOIDCClients(ctx context.Context, principal domainidentity.Principal, providerID string) ([]domainprovider.OIDCClient, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityProvidersView); err != nil {
		return nil, err
	}
	providerID = strings.TrimSpace(providerID)
	if providerID != "" {
		if _, err := s.requireOIDCProvider(ctx, providerID); err != nil {
			return nil, err
		}
	}
	items, err := s.repo.ListOIDCClients(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return oidcClientsForResponse(items), nil
}

func (s *Service) GetOIDCClient(ctx context.Context, principal domainidentity.Principal, clientID string) (domainprovider.OIDCClient, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermIdentityProvidersView); err != nil {
		return domainprovider.OIDCClient{}, err
	}
	item, err := s.repo.GetOIDCClient(ctx, clientID)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	return oidcClientForResponse(item), nil
}

func (s *Service) CreateOIDCClient(ctx context.Context, principal domainidentity.Principal, providerID string, input domainprovider.OIDCClientInput) (domainprovider.OIDCClientCreated, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "create")); err != nil {
		return domainprovider.OIDCClientCreated{}, err
	}
	if providerID = strings.TrimSpace(providerID); providerID != "" {
		input.ProviderID = providerID
	}
	if strings.TrimSpace(input.ClientID) == "" {
		input.ClientID = uuid.NewString()
	}
	provider, err := s.requireOIDCProvider(ctx, input.ProviderID)
	if err != nil {
		return domainprovider.OIDCClientCreated{}, err
	}
	secret := strings.TrimSpace(input.ClientSecret)
	if secret == "" && strings.ToLower(strings.TrimSpace(input.ClientType)) != domainprovider.OIDCClientTypePublic {
		secret, err = randomToken(32)
		if err != nil {
			return domainprovider.OIDCClientCreated{}, err
		}
	}
	item, err := oidcClientFromInput("", input, secret)
	if err != nil {
		return domainprovider.OIDCClientCreated{}, err
	}
	if err := s.protectOIDCClientSecret(&item, secret); err != nil {
		return domainprovider.OIDCClientCreated{}, err
	}
	created, err := s.repo.CreateOIDCClient(ctx, item)
	if err != nil {
		return domainprovider.OIDCClientCreated{}, err
	}
	s.recordAudit(ctx, principal, "identity.oidc_client.create", "success", provider, created, nil)
	return domainprovider.OIDCClientCreated{Client: oidcClientForResponse(created), ClientSecret: secret}, nil
}

func (s *Service) UpdateOIDCClient(ctx context.Context, principal domainidentity.Principal, clientID string, input domainprovider.OIDCClientInput) (domainprovider.OIDCClient, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "update")); err != nil {
		return domainprovider.OIDCClient{}, err
	}
	current, err := s.repo.GetOIDCClient(ctx, clientID)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	if strings.TrimSpace(input.ProviderID) == "" {
		input.ProviderID = current.ProviderID
	}
	if strings.TrimSpace(input.ClientID) == "" {
		input.ClientID = current.ClientID
	}
	if strings.EqualFold(strings.TrimSpace(input.ClientType), domainprovider.OIDCClientTypeConfidential) &&
		current.ClientType == domainprovider.OIDCClientTypePublic && strings.TrimSpace(input.ClientSecret) == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: switching to a confidential client requires a client secret", apperrors.ErrInvalidArgument)
	}
	provider, err := s.requireOIDCProvider(ctx, input.ProviderID)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	item, err := oidcClientFromInput(current.ID, input, strings.TrimSpace(input.ClientSecret))
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	item.CreatedAt = current.CreatedAt
	secret := strings.TrimSpace(input.ClientSecret)
	if secret == "" && item.ClientType != domainprovider.OIDCClientTypePublic {
		item.ClientSecretHash = current.ClientSecretHash
		item.ClientSecretCiphertext = current.ClientSecretCiphertext
		item.ClientSecretHashAtEncryption = current.ClientSecretHashAtEncryption
	} else if secret != "" {
		if err := s.protectOIDCClientSecret(&item, secret); err != nil {
			return domainprovider.OIDCClient{}, err
		}
	}
	updated, err := s.repo.UpdateOIDCClient(ctx, item)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	s.recordAudit(ctx, principal, "identity.oidc_client.update", "success", provider, updated, nil)
	return oidcClientForResponse(updated), nil
}

func (s *Service) DeleteOIDCClient(ctx context.Context, principal domainidentity.Principal, clientID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "delete")); err != nil {
		return err
	}
	item, err := s.repo.GetOIDCClient(ctx, clientID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteOIDCClient(ctx, item.ID); err != nil {
		return err
	}
	s.recordAudit(ctx, principal, "identity.oidc_client.delete", "success", domainprovider.Provider{ID: item.ProviderID, Type: domainprovider.ProviderTypeOIDC}, item, nil)
	return nil
}

type oidcTokenClaims struct {
	TokenType         string   `json:"token_type"`
	ClientID          string   `json:"client_id"`
	AuthorizedParty   string   `json:"azp,omitempty"`
	SessionID         string   `json:"sid"`
	AuthTime          int64    `json:"auth_time"`
	Scope             string   `json:"scope,omitempty"`
	Nonce             string   `json:"nonce,omitempty"`
	AccessTokenHash   string   `json:"at_hash,omitempty"`
	AMR               []string `json:"amr,omitempty"`
	ACR               string   `json:"acr,omitempty"`
	UserName          string   `json:"name,omitempty"`
	PreferredUsername string   `json:"preferred_username,omitempty"`
	Email             string   `json:"email,omitempty"`
	EmailVerified     *bool    `json:"email_verified,omitempty"`
	Groups            []string `json:"groups,omitempty"`
	Roles             []string `json:"roles,omitempty"`
	Teams             []string `json:"teams,omitempty"`
	Projects          []string `json:"projects,omitempty"`
	Tags              []string `json:"tags,omitempty"`
	jwt.RegisteredClaims
}

type proxySessionClaims struct {
	TokenType string `json:"token_type"`
	SessionID string `json:"sid,omitempty"`
	MFA       bool   `json:"mfa,omitempty"`
	jwt.RegisteredClaims
}

func (s *Service) resolveAuthorizeClient(ctx context.Context, clientID string) (domainprovider.OIDCClient, domainprovider.Provider, domainportal.Application, error) {
	client, err := s.repo.GetOIDCClientByClientID(ctx, clientID)
	if err != nil {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, domainportal.Application{}, err
	}
	if !clientEnabled(client) {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: oidc client is disabled", apperrors.ErrUnauthorized)
	}
	if !containsString(normalizeGrantTypes(client.AllowedGrantTypes), "authorization_code") {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: authorization_code grant is not allowed", apperrors.ErrInvalidArgument)
	}
	provider, err := s.repo.GetProvider(ctx, client.ProviderID)
	if err != nil {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, domainportal.Application{}, err
	}
	application, err := s.repo.GetProviderApplication(ctx, provider.ID)
	if err != nil {
		return domainprovider.OIDCClient{}, domainprovider.Provider{}, domainportal.Application{}, err
	}
	return client, provider, application, nil
}

func (s *Service) resolveProxyProvider(ctx context.Context, input domainprovider.ProxyAuthInput) (domainprovider.Provider, domainportal.Application, error) {
	providerID := strings.TrimSpace(input.ProviderID)
	if providerID != "" {
		provider, err := s.repo.GetProvider(ctx, providerID)
		if err != nil {
			return domainprovider.Provider{}, domainportal.Application{}, err
		}
		application, err := s.repo.GetProviderApplication(ctx, provider.ID)
		if err != nil {
			return domainprovider.Provider{}, domainportal.Application{}, err
		}
		if provider.Type != domainprovider.ProviderTypeProxy {
			return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: provider is not a proxy provider", apperrors.ErrInvalidArgument)
		}
		host := proxyRequestHost(input)
		if host == "" {
			return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: proxy host is required", apperrors.ErrInvalidArgument)
		}
		if !proxyHostMatches(provider, application, host) {
			return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: proxy host does not match provider", apperrors.ErrAccessDenied)
		}
		pathPrefix := proxyPathPrefix(provider)
		if !pathHasPrefix(proxyPath(input), pathPrefix) {
			return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: proxy path does not match provider", apperrors.ErrAccessDenied)
		}
		return provider, application, nil
	}
	host := proxyRequestHost(input)
	path := proxyPath(input)
	if host == "" {
		return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: proxy host is required", apperrors.ErrInvalidArgument)
	}
	providers, err := s.repo.ListProviders(ctx, domainprovider.ProviderFilter{
		Type:   domainprovider.ProviderTypeProxy,
		Status: domainprovider.ProviderStatusEnabled,
	})
	if err != nil {
		return domainprovider.Provider{}, domainportal.Application{}, err
	}
	var bestProvider domainprovider.Provider
	var bestApplication domainportal.Application
	bestScore := -1
	for _, provider := range providers {
		if !providerEnabled(provider) || provider.Type != domainprovider.ProviderTypeProxy {
			continue
		}
		if len(configStringSlice(provider.Config, "externalHosts", "external_hosts")) > 0 && !proxyHostMatches(provider, domainportal.Application{}, host) {
			continue
		}
		application, err := s.repo.GetProviderApplication(ctx, provider.ID)
		if err != nil {
			continue
		}
		if !proxyHostMatches(provider, application, host) {
			continue
		}
		pathPrefix := proxyPathPrefix(provider)
		if !pathHasPrefix(path, pathPrefix) {
			continue
		}
		score := len(pathPrefix)
		if score > bestScore {
			bestProvider = provider
			bestApplication = application
			bestScore = score
		}
	}
	if bestScore < 0 {
		return domainprovider.Provider{}, domainportal.Application{}, fmt.Errorf("%w: proxy provider not found", apperrors.ErrNotFound)
	}
	return bestProvider, bestApplication, nil
}

func (s *Service) validateProviderAccess(ctx context.Context, principal domainidentity.Principal, provider domainprovider.Provider, application domainportal.Application, sessionID string) error {
	if !providerEnabled(provider) || provider.Type != domainprovider.ProviderTypeOIDC {
		return fmt.Errorf("%w: oidc provider is disabled", apperrors.ErrUnauthorized)
	}
	_, err := s.currentApplicationAccess(ctx, principal.UserID, application, sessionID)
	return err
}

func authorizeRedirectError(redirectURI, state, responseMode, code string, err error) error {
	if strings.TrimSpace(code) == "" {
		code = authorizeRedirectErrorCode(err)
	}
	return &domainprovider.AuthorizeRedirectError{
		RedirectURI:  strings.TrimSpace(redirectURI),
		State:        state,
		ResponseMode: responseMode,
		Code:         strings.TrimSpace(code),
		Err:          err,
	}
}

func authorizeRedirectErrorCode(err error) string {
	switch {
	case errors.Is(err, apperrors.ErrMFARequired):
		return "mfa_required"
	case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrUnauthorized):
		return "access_denied"
	case errors.Is(err, apperrors.ErrInvalidArgument):
		return "invalid_request"
	default:
		return "server_error"
	}
}

func validateProxyProviderAccess(ctx context.Context, principal domainidentity.Principal, provider domainprovider.Provider, application domainportal.Application, input domainprovider.ProxyAuthInput) error {
	if err := validateProxyProviderRuntime(provider, application); err != nil {
		return err
	}
	sourceIP := strings.TrimSpace(input.SourceIP)
	if sourceIP == "" {
		sourceIP = requestctx.FromContext(ctx).SourceIP
	}
	return applicationPolicyAccessError(principal, application, domainportal.AccessPolicyContext{
		SourceIP: sourceIP, MFAAuthenticated: input.MFAAuthenticated, Now: time.Now().UTC(),
	})
}

func applicationPolicyAccessError(principal domainidentity.Principal, application domainportal.Application, access domainportal.AccessPolicyContext) error {
	if domainportal.CanAccessApplicationWithContext(principal, application, access) {
		return nil
	}
	conditions := domainportal.ApplicationPolicyConditionsFromMetadata(application.Metadata)
	if conditions.RequireMFA && !access.MFAAuthenticated {
		withMFA := access
		withMFA.MFAAuthenticated = true
		if domainportal.CanAccessApplicationWithContext(principal, application, withMFA) {
			return fmt.Errorf("%w: application policy requires step-up", apperrors.ErrMFARequired)
		}
	}
	return fmt.Errorf("%w: application access denied", apperrors.ErrAccessDenied)
}

func validateProxyProviderRuntime(provider domainprovider.Provider, application domainportal.Application) error {
	if !providerEnabled(provider) || provider.Type != domainprovider.ProviderTypeProxy {
		return fmt.Errorf("%w: proxy provider is disabled", apperrors.ErrUnauthorized)
	}
	if application.Status != domainportal.ApplicationStatusEnabled {
		return fmt.Errorf("%w: application is disabled", apperrors.ErrAccessDenied)
	}
	return nil
}

func (s *Service) verifyClientSecret(client domainprovider.OIDCClient, input domainprovider.TokenInput) error {
	if client.ClientType == domainprovider.OIDCClientTypePublic {
		if !client.RequirePKCE {
			return fmt.Errorf("%w: public clients must require PKCE", apperrors.ErrUnauthorized)
		}
		return nil
	}
	if strings.TrimSpace(client.ClientSecretHash) == "" {
		return fmt.Errorf("%w: confidential client authentication is required", apperrors.ErrUnauthorized)
	}
	secret := strings.TrimSpace(input.ClientSecret)
	if secret == "" {
		return fmt.Errorf("%w: client authentication is required", apperrors.ErrUnauthorized)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecretHash), []byte(secret)); err != nil {
		return fmt.Errorf("%w: invalid client credentials", apperrors.ErrUnauthorized)
	}
	return nil
}

func (s *Service) authenticateConfidentialClient(ctx context.Context, input domainprovider.ClientAuthInput) (domainprovider.OIDCClient, error) {
	clientID := strings.TrimSpace(input.ClientID)
	if clientID == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: client authentication is required", apperrors.ErrUnauthorized)
	}
	client, err := s.repo.GetOIDCClientByClientID(ctx, clientID)
	if err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: invalid client credentials", apperrors.ErrUnauthorized)
	}
	if !clientEnabled(client) {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: oidc client is disabled", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(client.ClientSecretHash) == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: confidential client authentication is required", apperrors.ErrUnauthorized)
	}
	secret := strings.TrimSpace(input.ClientSecret)
	if secret == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: client authentication is required", apperrors.ErrUnauthorized)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecretHash), []byte(secret)); err != nil {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: invalid client credentials", apperrors.ErrUnauthorized)
	}
	return client, nil
}

func (s *Service) requireOIDCProvider(ctx context.Context, providerID string) (domainprovider.Provider, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return domainprovider.Provider{}, fmt.Errorf("%w: provider_id is required", apperrors.ErrInvalidArgument)
	}
	provider, err := s.repo.GetProvider(ctx, providerID)
	if err != nil {
		return domainprovider.Provider{}, err
	}
	if provider.Type != domainprovider.ProviderTypeOIDC {
		return domainprovider.Provider{}, fmt.Errorf("%w: oidc clients require an oidc provider", apperrors.ErrInvalidArgument)
	}
	return provider, nil
}

func (s *Service) loadPrincipal(ctx context.Context, userID string) (domainidentity.Principal, error) {
	if s.users == nil {
		return domainidentity.Principal{}, fmt.Errorf("%w: user repository unavailable", apperrors.ErrUnauthorized)
	}
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	state, err := s.users.GetAuthzState(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(state.Status) != "active" || strings.TrimSpace(user.Status) != "active" {
		return domainidentity.Principal{}, fmt.Errorf("%w: account is not active", apperrors.ErrUnauthorized)
	}
	roles, err := s.users.ListRoles(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user roles: %w", err)
	}
	teams, err := s.users.ListTeams(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user teams: %w", err)
	}
	projects, err := s.users.ListProjects(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user projects: %w", err)
	}
	userName := strings.TrimSpace(user.DisplayName)
	if userName == "" {
		userName = user.Username
	}
	return domainidentity.Principal{
		UserID:   user.ID,
		UserName: userName,
		Email:    user.Email,
		Roles:    roles,
		Teams:    teams,
		Projects: projects,
		Tags:     append([]string(nil), user.Tags...),
	}, nil
}

func (s *Service) authenticateOutpost(ctx context.Context, outpostID, token string) (domainprovider.Outpost, error) {
	outpostID = strings.TrimSpace(outpostID)
	if outpostID == "" {
		return domainprovider.Outpost{}, fmt.Errorf("%w: outpost_id is required", apperrors.ErrInvalidArgument)
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return domainprovider.Outpost{}, fmt.Errorf("%w: outpost token is required", apperrors.ErrUnauthorized)
	}
	outpost, err := s.repo.GetOutpost(ctx, outpostID)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	if strings.TrimSpace(outpost.TokenHash) == "" {
		return domainprovider.Outpost{}, fmt.Errorf("%w: outpost token is not configured", apperrors.ErrUnauthorized)
	}
	if subtle.ConstantTimeCompare([]byte(outpost.TokenHash), []byte(hashToken(token))) != 1 {
		return domainprovider.Outpost{}, fmt.Errorf("%w: invalid outpost token", apperrors.ErrUnauthorized)
	}
	return outpost, nil
}

func (s *Service) outpostProxyProviders(ctx context.Context, outpostID string) ([]domainprovider.Provider, error) {
	providers, err := s.repo.ListProviders(ctx, domainprovider.ProviderFilter{
		Type:   domainprovider.ProviderTypeProxy,
		Status: domainprovider.ProviderStatusEnabled,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domainprovider.Provider, 0)
	for _, provider := range providers {
		if !providerEnabled(provider) || provider.Type != domainprovider.ProviderTypeProxy {
			continue
		}
		if configString(provider.Config, "outpostId", "outpost_id") != outpostID {
			continue
		}
		out = append(out, provider)
	}
	return out, nil
}

func (s *Service) outpostAssignedProviderIDs(ctx context.Context, outpostID string) (map[string]struct{}, error) {
	providers, err := s.outpostProxyProviders(ctx, outpostID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]struct{}, len(providers))
	for _, provider := range providers {
		out[provider.ID] = struct{}{}
	}
	return out, nil
}

func providerAssignedToOutpost(provider domainprovider.Provider, outpostID string) bool {
	return configString(provider.Config, "outpostId", "outpost_id") == strings.TrimSpace(outpostID)
}

func proxyAuthInputFromOutpostCheck(input domainprovider.OutpostCheckInput) domainprovider.ProxyAuthInput {
	return domainprovider.ProxyAuthInput{
		ProviderID:     strings.TrimSpace(input.ProviderID),
		OriginalURL:    strings.TrimSpace(input.OriginalURL),
		ForwardedHost:  strings.TrimSpace(input.ForwardedHost),
		ForwardedProto: strings.TrimSpace(input.ForwardedProto),
		ForwardedURI:   strings.TrimSpace(input.ForwardedURI),
		RequestHost:    strings.TrimSpace(input.RequestHost),
		RequestPath:    strings.TrimSpace(input.RequestPath),
		Method:         strings.TrimSpace(input.Method),
		OriginalMethod: strings.TrimSpace(input.Method),
		SessionToken:   strings.TrimSpace(input.SessionToken),
		SourceIP:       strings.TrimSpace(input.SourceIP),
	}
}

func (s *Service) RotateSigningKey(ctx context.Context, principal domainidentity.Principal, providerID string) (domainprovider.SigningKey, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermIdentityProvidersManage, "rotate")); err != nil {
		return domainprovider.SigningKey{}, err
	}
	provider, err := s.requireOIDCProvider(ctx, providerID)
	if err != nil {
		return domainprovider.SigningKey{}, err
	}
	now := time.Now().UTC()
	item, _, err := s.generateSigningKeyForAlg(provider.ID, oidcSigningAlgorithm(provider), now)
	if err != nil {
		return domainprovider.SigningKey{}, err
	}
	rotated, err := s.repo.RotateSigningKey(ctx, provider.ID, item, now)
	if err != nil {
		return domainprovider.SigningKey{}, err
	}
	s.invalidateJWKSCache()
	s.recordAudit(ctx, principal, "identity.signing_key.rotate", "success", provider, domainprovider.OIDCClient{}, map[string]any{"kid": rotated.KeyID, "alg": rotated.Algorithm})
	return rotated, nil
}

func (s *Service) parseOIDCAccessToken(ctx context.Context, issuer, tokenString string) (*oidcTokenClaims, error) {
	return s.parseOIDCToken(ctx, issuer, tokenString, domainprovider.TokenTypeAccess, true, false)
}

func (s *Service) parseOIDCToken(ctx context.Context, issuer, tokenString, tokenType string, requireActiveSession, allowExpired bool) (*oidcTokenClaims, error) {
	tokenString = normalizeOIDCTokenValue(tokenString)
	if tokenString == "" {
		return nil, fmt.Errorf("%w: bearer token is required", apperrors.ErrUnauthorized)
	}
	publicKeys, err := s.oidcPublicKeyMap(ctx)
	if err != nil {
		return nil, err
	}
	expectedIssuer := normalizeIssuer(issuer)
	parseOpts := oidcJWTParserOptions(expectedIssuer, allowExpired)
	claims := &oidcTokenClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, oidcKeyFunc(publicKeys), parseOpts...)
	if err != nil && errors.Is(err, errOIDCUnknownSigningKey) {
		if refreshed, reloadErr := s.forceReloadOIDCPublicKeyMap(ctx); reloadErr == nil && refreshed != nil {
			claims = &oidcTokenClaims{}
			token, err = jwt.ParseWithClaims(tokenString, claims, oidcKeyFunc(refreshed), parseOpts...)
		}
	}
	if err != nil || !token.Valid {
		return nil, fmt.Errorf("%w: invalid token", apperrors.ErrUnauthorized)
	}
	if err := validateParsedOIDCClaims(token, claims, expectedIssuer, tokenType); err != nil {
		return nil, err
	}
	if err := s.verifyParsedOIDCSession(ctx, claims, tokenType, requireActiveSession); err != nil {
		return nil, err
	}
	return claims, nil
}

func (s *Service) oidcPublicKeyMap(ctx context.Context) (map[string]cachedPublicKey, error) {
	keys, err := s.cachedPublicKeys(ctx)
	if err != nil {
		return nil, err
	}
	publicKeys := make(map[string]cachedPublicKey, len(keys))
	for _, key := range keys {
		publicKeys[key.kid] = key
	}
	return publicKeys, nil
}

func oidcJWTParserOptions(expectedIssuer string, allowExpired bool) []jwt.ParserOption {
	opts := []jwt.ParserOption{jwt.WithValidMethods([]string{domainprovider.OIDCSigningAlgRS256, domainprovider.OIDCSigningAlgES256})}
	if allowExpired {
		return append(opts, jwt.WithoutClaimsValidation())
	}
	return append(opts, jwt.WithIssuer(expectedIssuer))
}

var errOIDCUnknownSigningKey = errors.New("unknown signing key")

func oidcKeyFunc(publicKeys map[string]cachedPublicKey) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		entry, ok := publicKeys[kid]
		if !ok {
			return nil, errOIDCUnknownSigningKey
		}
		if !strings.EqualFold(token.Method.Alg(), entry.alg) {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return entry.publicKey, nil
	}
}

func validateParsedOIDCClaims(token *jwt.Token, claims *oidcTokenClaims, expectedIssuer, tokenType string) error {
	if claims.Issuer != expectedIssuer {
		return fmt.Errorf("%w: issuer mismatch", apperrors.ErrUnauthorized)
	}
	typ, _ := token.Header["typ"].(string)
	if tokenType == domainprovider.TokenTypeAccess && !strings.EqualFold(typ, oidcAccessTokenHeaderTyp) {
		return fmt.Errorf("%w: unexpected access token header type", apperrors.ErrUnauthorized)
	}
	if tokenType == domainprovider.TokenTypeID && strings.EqualFold(typ, oidcAccessTokenHeaderTyp) {
		return fmt.Errorf("%w: access token cannot be used as id token", apperrors.ErrUnauthorized)
	}
	if claims.TokenType != tokenType || strings.TrimSpace(claims.SessionID) == "" {
		return fmt.Errorf("%w: unexpected token type", apperrors.ErrUnauthorized)
	}
	return nil
}

func (s *Service) verifyParsedOIDCSession(ctx context.Context, claims *oidcTokenClaims, tokenType string, requireActiveSession bool) error {
	if !requireActiveSession {
		return nil
	}
	session, err := s.repo.GetOIDCSession(ctx, claims.SessionID, time.Now().UTC())
	if err != nil || session.ClientID != claims.ClientID || session.UserID != claims.Subject {
		return fmt.Errorf("%w: oidc session is invalid", apperrors.ErrUnauthorized)
	}
	if tokenType == domainprovider.TokenTypeAccess {
		return s.validateCurrentOIDCSession(ctx, claims.SessionID, claims.ClientID, claims.Subject)
	}
	return nil
}

func (s *Service) parseProxySession(ctx context.Context, tokenString string) (domainidentity.Principal, error) {
	principal, _, err := s.parseProxySessionAccess(ctx, tokenString)
	return principal, err
}

func (s *Service) parseProxySessionAccess(ctx context.Context, tokenString string) (domainidentity.Principal, bool, error) {
	tokenString = strings.TrimSpace(tokenString)
	if tokenString == "" {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: proxy session is required", apperrors.ErrUnauthorized)
	}
	var claims *proxySessionClaims
	for _, signingKey := range s.proxySessionVerificationKeys(time.Now().UTC()) {
		candidate := &proxySessionClaims{}
		token, err := jwt.ParseWithClaims(tokenString, candidate, func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
			}
			return signingKey, nil
		}, jwt.WithIssuer(proxySessionIssuer), jwt.WithAudience(proxySessionAudience))
		if err == nil && token.Valid {
			claims = candidate
			break
		}
	}
	if claims == nil {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: invalid proxy session", apperrors.ErrUnauthorized)
	}
	if claims.TokenType != proxySessionTokenType || strings.TrimSpace(claims.Subject) == "" || strings.TrimSpace(claims.SessionID) == "" {
		return domainidentity.Principal{}, false, fmt.Errorf("%w: invalid proxy session", apperrors.ErrUnauthorized)
	}
	session, err := s.validateActiveBrowserSession(ctx, claims.SessionID, claims.Subject)
	if err != nil {
		return domainidentity.Principal{}, false, err
	}
	principal, err := s.loadPrincipal(ctx, claims.Subject)
	return principal, metadataMFA(session.Metadata), err
}

func (s *Service) validateActiveBrowserSession(ctx context.Context, sessionID, userID string) (domainidentity.Session, error) {
	session, err := s.users.GetAuthSessionByID(ctx, sessionID)
	if err != nil ||
		session.Status != "active" ||
		session.UserID != userID ||
		session.ProviderType == "cli_v2" ||
		session.GovernedAI != nil ||
		session.AccessMode == domainidentity.CredentialAccessModeGatewayOnly ||
		!session.ExpiresAt.After(time.Now().UTC()) {
		return domainidentity.Session{}, fmt.Errorf("%w: platform session is invalid", apperrors.ErrUnauthorized)
	}
	authzState, err := s.users.GetAuthzState(ctx, userID)
	if err != nil || authzState.Status != "active" || session.AuthzVersion < authzState.AuthzVersion {
		return domainidentity.Session{}, fmt.Errorf("%w: platform session is invalid", apperrors.ErrUnauthorized)
	}
	return session, nil
}

func metadataMFA(metadata map[string]any) bool {
	if value, ok := metadata["mfa"].(bool); ok && value {
		return true
	}
	if value, ok := metadata["mfaAuthenticated"].(bool); ok && value {
		return true
	}
	switch values := metadata["amr"].(type) {
	case []string:
		for _, value := range values {
			if strings.EqualFold(value, "mfa") {
				return true
			}
		}
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok && strings.EqualFold(text, "mfa") {
				return true
			}
		}
	}
	return false
}

func (s *Service) proxySessionSigningKey() []byte {
	secret := strings.TrimSpace(s.encryptionKeys.Active().Secret())
	if secret == "" {
		secret = strings.TrimSpace(s.encryptionKey)
	}
	return proxySessionKey(secret)
}

func (s *Service) proxySessionVerificationKeys(now time.Time) [][]byte {
	if s.encryptionKeys.Active().ID() == "" {
		return [][]byte{proxySessionKey(s.encryptionKey)}
	}
	keys := s.encryptionKeys.ValidKeys(now)
	out := make([][]byte, 0, len(keys))
	for _, key := range keys {
		out = append(out, proxySessionKey(key.Secret()))
	}
	return out
}

func proxySessionKey(secret string) []byte {
	sum := sha256.Sum256([]byte("soha-proxy-session:" + strings.TrimSpace(secret)))
	return sum[:]
}

func (s *Service) SignReauthCookie(flow, payload string) []byte {
	if s.encryptionKeys.Active().ID() == "" && s.encryptionKey == "" {
		return nil
	}
	return reauthCookieMAC(s.proxySessionSigningKey(), flow, payload)
}

func (s *Service) VerifyReauthCookie(ctx context.Context, flow, payload string, signature []byte, userID, sessionID string, issuedAt time.Time) bool {
	if s.users == nil || userID == "" || (s.encryptionKeys.Active().ID() == "" && s.encryptionKey == "") {
		return false
	}
	for _, key := range s.proxySessionVerificationKeys(time.Now().UTC()) {
		if hmac.Equal(signature, reauthCookieMAC(key, flow, payload)) {
			session, err := s.validateActiveBrowserSession(ctx, sessionID, userID)
			return err == nil && session.AuthenticatedAt.After(issuedAt)
		}
	}
	return false
}

func reauthCookieMAC(key []byte, flow, payload string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte("soha-reauth:" + flow + "|" + payload))
	return mac.Sum(nil)
}

func normalizeOIDCTokenValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 7 && strings.EqualFold(value[:7], "Bearer ") {
		return strings.TrimSpace(value[7:])
	}
	return value
}

func providerFromInput(providerID string, input domainprovider.ProviderInput, principal domainidentity.Principal, now time.Time) (domainprovider.Provider, error) {
	applicationID := strings.TrimSpace(input.ApplicationID)
	if applicationID == "" {
		return domainprovider.Provider{}, fmt.Errorf("%w: application_id is required", apperrors.ErrInvalidArgument)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return domainprovider.Provider{}, fmt.Errorf("%w: provider name is required", apperrors.ErrInvalidArgument)
	}
	providerType := strings.ToLower(strings.TrimSpace(input.Type))
	if providerType == "" {
		providerType = domainprovider.ProviderTypeOIDC
	}
	if providerType != domainprovider.ProviderTypeOIDC && providerType != domainprovider.ProviderTypeProxy && providerType != domainprovider.ProviderTypeSAML {
		return domainprovider.Provider{}, fmt.Errorf("%w: unsupported provider type", apperrors.ErrInvalidArgument)
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		if input.Enabled {
			status = domainprovider.ProviderStatusEnabled
		} else {
			status = domainprovider.ProviderStatusDisabled
		}
	}
	if status != domainprovider.ProviderStatusEnabled && status != domainprovider.ProviderStatusDisabled {
		return domainprovider.Provider{}, fmt.Errorf("%w: unsupported provider status", apperrors.ErrInvalidArgument)
	}
	if providerID == "" {
		providerID = uuid.NewString()
	}
	config := input.Config
	if config == nil {
		config = map[string]any{}
	}
	if providerType == domainprovider.ProviderTypeProxy {
		if err := validateProxyProviderConfig(config); err != nil {
			return domainprovider.Provider{}, err
		}
	}
	if providerType == domainprovider.ProviderTypeSAML {
		if err := validateSAMLProviderConfig(config); err != nil {
			return domainprovider.Provider{}, err
		}
	}
	secretRefs := input.SecretRefs
	if secretRefs == nil {
		secretRefs = map[string]any{}
	}
	if err := validateProviderSecretRefs(secretRefs); err != nil {
		return domainprovider.Provider{}, err
	}
	return domainprovider.Provider{
		ID:            providerID,
		ApplicationID: applicationID,
		Name:          name,
		Type:          providerType,
		Enabled:       input.Enabled || status == domainprovider.ProviderStatusEnabled,
		Config:        config,
		SecretRefs:    secretRefs,
		Status:        status,
		CreatedBy:     actorID(principal),
		UpdatedBy:     actorID(principal),
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

func validateProviderSecretRefs(secretRefs map[string]any) error {
	for alias, raw := range secretRefs {
		if !validSecretAlias(alias) {
			return fmt.Errorf("%w: secret reference alias must use uppercase letters, digits, and underscores", apperrors.ErrInvalidArgument)
		}
		value, ok := raw.(string)
		if !ok || !validSecretReference(value) {
			return fmt.Errorf("%w: secret reference must use soha://secrets/<name>", apperrors.ErrInvalidArgument)
		}
	}
	return nil
}

func validSecretAlias(value string) bool {
	if value == "" || (value[0] < 'A' || value[0] > 'Z') && value[0] != '_' {
		return false
	}
	for index := 1; index < len(value); index++ {
		char := value[index]
		if (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '_' {
			return false
		}
	}
	return true
}

func validSecretReference(value string) bool {
	return providerSecretRefPattern.MatchString(strings.TrimSpace(value))
}

func redactProviderSecrets(item domainprovider.Provider) domainprovider.Provider {
	aliases := make([]string, 0, len(item.SecretRefs))
	for alias := range item.SecretRefs {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	item.SecretRefs = nil
	item.ConfiguredSecretAliases = aliases
	return item
}

func validateProxyProviderConfig(config map[string]any) error {
	switch strings.ToLower(configString(config, "mode")) {
	case "", domainprovider.ProxyModeForwardAuth, domainprovider.ProxyModeForwardAuthSingleApp, domainprovider.ProxyModeForwardAuthDomain, domainprovider.ProxyModeReverseProxy:
		return nil
	default:
		return fmt.Errorf("%w: unsupported proxy mode", apperrors.ErrInvalidArgument)
	}
}

func validateSAMLProviderConfig(config map[string]any) error {
	if strings.TrimSpace(configString(config, "entityId", "entityID", "entity_id")) == "" {
		return fmt.Errorf("%w: saml entity_id is required", apperrors.ErrInvalidArgument)
	}
	acs := configStringSlice(config, "assertionConsumerServiceUrls", "acsUrls", "acs_urls")
	if len(acs) == 0 {
		return fmt.Errorf("%w: at least one saml assertion consumer service URL is required", apperrors.ErrInvalidArgument)
	}
	for _, rawURL := range acs {
		parsed, err := url.ParseRequestURI(rawURL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("%w: saml assertion consumer service URLs must use http or https", apperrors.ErrInvalidArgument)
		}
	}
	certificate := configString(config, "spCertificatePem", "signingCertificatePem", "signing_certificate_pem")
	if configBoolean(config, "wantAuthnRequestsSigned", "want_authn_requests_signed") && certificate == "" {
		return fmt.Errorf("%w: saml SP signing certificate is required when signed requests are enforced", apperrors.ErrInvalidArgument)
	}
	if certificate == "" {
		return nil
	}
	block, _ := pem.Decode([]byte(certificate))
	if block == nil || block.Type != "CERTIFICATE" {
		return fmt.Errorf("%w: invalid saml SP signing certificate", apperrors.ErrInvalidArgument)
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return fmt.Errorf("%w: invalid saml SP signing certificate", apperrors.ErrInvalidArgument)
	}
	return nil
}

func outpostFromInput(outpostID string, input domainprovider.OutpostInput, principal domainidentity.Principal, now time.Time) (domainprovider.Outpost, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || len([]rune(name)) > 200 {
		return domainprovider.Outpost{}, fmt.Errorf("%w: outpost name must contain 1 to 200 characters", apperrors.ErrInvalidArgument)
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode == "" {
		mode = domainprovider.OutpostModeEmbedded
	}
	switch mode {
	case domainprovider.OutpostModeEmbedded, domainprovider.OutpostModeAgent, domainprovider.OutpostModeKubernetes, domainprovider.OutpostModeExternal:
	default:
		return domainprovider.Outpost{}, fmt.Errorf("%w: unsupported outpost mode", apperrors.ErrInvalidArgument)
	}
	forwardAuthURL, err := normalizeOutpostForwardAuthURL(input.ForwardAuthURL)
	if err != nil {
		return domainprovider.Outpost{}, err
	}
	metadata := input.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	if outpostID == "" {
		outpostID = uuid.NewString()
	}
	return domainprovider.Outpost{
		ID:             outpostID,
		Name:           name,
		Mode:           mode,
		Endpoint:       strings.TrimSpace(input.Endpoint),
		ForwardAuthURL: forwardAuthURL,
		RuntimeStatus:  "unavailable",
		Metadata:       metadata,
		CreatedBy:      actorID(principal),
		UpdatedBy:      actorID(principal),
		CreatedAt:      now,
		UpdatedAt:      now,
	}, nil
}

func oidcClientFromInput(clientID string, input domainprovider.OIDCClientInput, plainSecret string) (domainprovider.OIDCClient, error) {
	providerID := strings.TrimSpace(input.ProviderID)
	if providerID == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: provider_id is required", apperrors.ErrInvalidArgument)
	}
	oidcClientID := strings.TrimSpace(input.ClientID)
	if oidcClientID == "" {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: client_id is required", apperrors.ErrInvalidArgument)
	}
	redirectURIs, err := normalizeRedirectURIs(input.RedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	redirectURIRegexes, err := normalizeRedirectURIRegexes(input.RedirectURIRegexes)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	if len(redirectURIs)+len(redirectURIRegexes) == 0 {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: at least one redirect_uri is required", apperrors.ErrInvalidArgument)
	}
	postLogoutRedirectURIs, err := normalizeRedirectURIs(input.PostLogoutRedirectURIs)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	clientType := strings.ToLower(firstNonEmpty(input.ClientType, domainprovider.OIDCClientTypeConfidential))
	if clientType != domainprovider.OIDCClientTypePublic && clientType != domainprovider.OIDCClientTypeConfidential {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: unsupported oidc client type", apperrors.ErrInvalidArgument)
	}
	requirePKCE := true
	if input.RequirePKCE != nil {
		requirePKCE = *input.RequirePKCE
	}
	if clientType == domainprovider.OIDCClientTypePublic && !requirePKCE {
		return domainprovider.OIDCClient{}, fmt.Errorf("%w: public clients must require PKCE", apperrors.ErrInvalidArgument)
	}
	scopes := normalizeAllowedScopes(input.AllowedScopes)
	grantTypes, err := normalizeOIDCClientGrantTypes(input.AllowedGrantTypes)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	status, err := normalizeOIDCClientStatus(input.Status)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	consentPolicy, err := normalizeOIDCConsentPolicy(input.ConsentPolicy)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	backchannelLogoutURI, err := normalizeBackchannelLogoutURI(input.BackchannelLogoutURI)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	secretHash, err := hashOIDCClientSecret(plainSecret)
	if err != nil {
		return domainprovider.OIDCClient{}, err
	}
	now := time.Now().UTC()
	if clientID == "" {
		clientID = uuid.NewString()
	}
	return domainprovider.OIDCClient{
		ID:                               clientID,
		ProviderID:                       providerID,
		ClientID:                         oidcClientID,
		ClientType:                       clientType,
		ClientSecretHash:                 secretHash,
		RedirectURIs:                     redirectURIs,
		RedirectURIRegexes:               redirectURIRegexes,
		PostLogoutRedirectURIs:           postLogoutRedirectURIs,
		AllowedScopes:                    scopes,
		AllowedGrantTypes:                grantTypes,
		RequirePKCE:                      requirePKCE,
		AccessTokenTTLSeconds:            ttlSeconds(input.AccessTokenTTLSeconds, defaultOIDCAccessTokenTTLSeconds),
		IDTokenTTLSeconds:                ttlSeconds(input.IDTokenTTLSeconds, defaultOIDCIDTokenTTLSeconds),
		RefreshTokenTTLSeconds:           ttlSeconds(input.RefreshTokenTTLSeconds, 0),
		ConsentPolicy:                    consentPolicy,
		BackchannelLogoutURI:             backchannelLogoutURI,
		BackchannelLogoutSessionRequired: input.BackchannelLogoutSessionRequired,
		Status:                           status,
		CreatedAt:                        now,
		UpdatedAt:                        now,
	}, nil
}

func normalizeRequestedScopes(scope string, allowed []string) ([]string, error) {
	requested := compactStrings(strings.Fields(scope))
	if len(requested) == 0 {
		requested = []string{"openid"}
	}
	if !containsString(requested, "openid") {
		return nil, fmt.Errorf("%w: openid scope is required", apperrors.ErrInvalidArgument)
	}
	allowed = normalizeAllowedScopes(allowed)
	for _, item := range requested {
		if !containsString(allowed, item) {
			return nil, fmt.Errorf("%w: scope is not allowed", apperrors.ErrInvalidArgument)
		}
	}
	sort.Strings(requested)
	return requested, nil
}

func normalizeAllowedScopes(values []string) []string {
	out := compactStrings(values)
	if len(out) == 0 {
		out = []string{"openid", "profile", "email"}
	}
	if !containsString(out, "openid") {
		out = append(out, "openid")
	}
	sort.Strings(out)
	return out
}

func normalizeGrantTypes(values []string) []string {
	out := compactStrings(values)
	if len(out) == 0 {
		out = []string{"authorization_code"}
	}
	sort.Strings(out)
	return out
}

func normalizeOIDCClientGrantTypes(values []string) ([]string, error) {
	grantTypes := normalizeGrantTypes(values)
	for _, grantType := range grantTypes {
		if grantType != "authorization_code" && grantType != "refresh_token" {
			return nil, fmt.Errorf("%w: unsupported grant type", apperrors.ErrInvalidArgument)
		}
	}
	if !containsString(grantTypes, "authorization_code") {
		return nil, fmt.Errorf("%w: authorization_code grant is required", apperrors.ErrInvalidArgument)
	}
	return grantTypes, nil
}

func normalizeRedirectURIs(values []string) ([]string, error) {
	out := compactStrings(values)
	for _, value := range out {
		if !validRedirectURI(value) {
			return nil, fmt.Errorf("%w: redirect_uri must be an absolute http or https URI without fragment", apperrors.ErrInvalidArgument)
		}
	}
	return out, nil
}

func fullRedirectURIRegex(pattern string) string {
	return `\A(` + pattern + `)\z`
}

func normalizeIssuer(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "http://localhost:8080"
	}
	return strings.TrimRight(value, "/")
}

func clientEnabled(client domainprovider.OIDCClient) bool {
	return client.Status == "" || client.Status == domainprovider.OIDCClientStatusEnabled
}

func providerEnabled(provider domainprovider.Provider) bool {
	return provider.Enabled && (provider.Status == "" || provider.Status == domainprovider.ProviderStatusEnabled)
}

func proxyOriginalURL(input domainprovider.ProxyAuthInput) string {
	if value := strings.TrimSpace(input.OriginalURL); value != "" {
		return value
	}
	proto := strings.ToLower(strings.TrimSpace(input.ForwardedProto))
	if proto != "http" && proto != "https" {
		proto = "https"
	}
	host := proxyRequestHost(input)
	uri := strings.TrimSpace(firstNonEmpty(input.ForwardedURI, input.RequestPath))
	if uri == "" {
		uri = "/"
	}
	if host != "" {
		return proto + "://" + host + uri
	}
	return uri
}

func proxyRequestHost(input domainprovider.ProxyAuthInput) string {
	return normalizeProxyHost(firstNonEmpty(hostFromURL(input.OriginalURL), input.ForwardedHost, input.RequestHost))
}

func canonicalProxyPathFromInput(input domainprovider.ProxyAuthInput) (string, error) {
	value := strings.TrimSpace(firstNonEmpty(rawPathFromURL(input.OriginalURL), input.ForwardedURI, input.RequestPath))
	if value == "" {
		return "/", nil
	}
	return contractauth.CanonicalizeProxyPath(value)
}

func rawPathFromURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.Contains(value, "://") {
		parsed, err := url.Parse(value)
		if err != nil {
			return value
		}
		if parsed.RawPath != "" {
			return parsed.RawPath
		}
		return parsed.Path
	}
	return value
}

func proxyPath(input domainprovider.ProxyAuthInput) string {
	canon, err := canonicalProxyPathFromInput(input)
	if err != nil {
		return "/"
	}
	return canon
}

func normalizeReverseProxyPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}

func validateReverseProxyUpstream(value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", fmt.Errorf("%w: reverse proxy upstream URL must use http or https", apperrors.ErrInvalidArgument)
	}
	if parsed.User != nil || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: reverse proxy upstream URL must not include credentials or a fragment", apperrors.ErrInvalidArgument)
	}
	return parsed.String(), nil
}

func (s *Service) proxyLoginURL(providerID, originalURL string) string {
	target := strings.TrimSpace(originalURL)
	if target == "" {
		target = "/portal"
	}
	base := ""
	if s.publicAccessURL != nil {
		base, _ = normalizeOutpostForwardAuthURL(s.publicAccessURL())
	}
	return strings.TrimRight(base, "/") + "/api/v1/provider/proxy/start?provider_id=" + url.QueryEscape(providerID) + "&return_to=" + url.QueryEscape(target)
}

func proxyHostMatches(provider domainprovider.Provider, application domainportal.Application, requestHost string) bool {
	requestHost = normalizeProxyHost(requestHost)
	if requestHost == "" {
		return false
	}
	for _, host := range proxyHostCandidates(provider, application) {
		if proxyHostsEqual(host, requestHost) {
			return true
		}
	}
	return false
}

func proxyHostCandidates(provider domainprovider.Provider, application domainportal.Application) []string {
	out := make([]string, 0)
	out = append(out, configStringSlice(provider.Config, "externalHosts", "external_hosts", "hosts")...)
	out = append(out, configString(provider.Config, "externalHost", "external_host", "host"))
	if host := hostFromURL(application.LaunchURL); host != "" {
		out = append(out, host)
	}
	return compactStrings(out)
}

func proxyCookieDomain(provider domainprovider.Provider, requestHost string) string {
	domain := normalizeCookieDomain(configString(provider.Config, "cookieDomain", "cookie_domain"))
	if domain == "" {
		return ""
	}
	host := stripHostPort(normalizeProxyHost(requestHost))
	if host == "" || strings.Contains(host, ":") {
		return ""
	}
	if host == domain || strings.HasSuffix(host, "."+domain) {
		return domain
	}
	return ""
}

func normalizeCookieDomain(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, ".")
	value = strings.TrimSuffix(value, ".")
	if value == "" || strings.ContainsAny(value, "/: \t\r\n") {
		return ""
	}
	if strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return ""
	}
	if !strings.Contains(value, ".") {
		return ""
	}
	return value
}

func proxyPathPrefix(provider domainprovider.Provider) string {
	value := strings.TrimSpace(configString(provider.Config, "pathPrefix", "path_prefix", "protectedPathPrefix", "protected_path_prefix"))
	normalized, err := contractauth.ValidateProxyPathPrefix(value)
	if err != nil || normalized == "" {
		return "/"
	}
	return normalized
}

func proxyPathSkipped(provider domainprovider.Provider, canonicalRequestPath string) bool {
	for _, prefix := range configStringSlice(provider.Config, "skipAuthPaths", "skip_auth_paths") {
		validSkip, err := contractauth.ValidateProxySkipPath(prefix)
		if err != nil {
			continue
		}
		if contractauth.ProxyPathHasPrefix(canonicalRequestPath, validSkip) {
			return true
		}
	}
	return false
}

func pathHasPrefix(requestPath, prefix string) bool {
	canonicalPath, err := contractauth.CanonicalizeProxyPath(requestPath)
	if err != nil {
		return false
	}
	canonicalPrefix, err := contractauth.ValidateProxyPathPrefix(prefix)
	if err != nil {
		return false
	}
	return contractauth.ProxyPathHasPrefix(canonicalPath, canonicalPrefix)
}

func proxyIdentityHeaders(principal domainidentity.Principal, provider domainprovider.Provider) map[string]string {
	return buildProxyIdentityHeaders(principal, principal.UserID, principal.UserName, provider)
}

func proxyHostsEqual(left, right string) bool {
	left = normalizeProxyHost(left)
	right = normalizeProxyHost(right)
	if left == "" || right == "" {
		return false
	}
	leftHost, leftPort := contractauth.SplitProxyHostPort(left)
	rightHost, rightPort := contractauth.SplitProxyHostPort(right)
	if leftHost == "" || leftHost != rightHost {
		return false
	}
	normPort := func(p string) string {
		if p == "443" || p == "80" {
			return ""
		}
		return p
	}
	return normPort(leftPort) == normPort(rightPort)
}

func normalizeProxyHost(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return ""
	}
	if strings.Contains(value, "://") {
		return hostFromURL(value)
	}
	if norm, err := contractauth.NormalizeProxyHost(value); err == nil {
		return norm
	}
	return strings.TrimSuffix(value, ".")
}

func stripHostPort(value string) string {
	host, _ := contractauth.SplitProxyHostPort(value)
	return host
}

func hostFromURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return normalizeProxyHost(parsed.Host)
}

func pathFromURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	return parsed.RequestURI()
}

func configString(config map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := config[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		}
	}
	return ""
}

func configStringSlice(config map[string]any, keys ...string) []string {
	out := make([]string, 0)
	for _, key := range keys {
		value, ok := config[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			out = append(out, strings.Split(typed, ",")...)
		case []string:
			out = append(out, typed...)
		case []any:
			for _, item := range typed {
				if text, ok := item.(string); ok {
					out = append(out, text)
				}
			}
		}
	}
	return compactStrings(out)
}

func configStringMap(config map[string]any, keys ...string) map[string]string {
	out := map[string]string{}
	for _, key := range keys {
		value, ok := config[key]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case map[string]string:
			for itemKey, itemValue := range typed {
				out[itemKey] = strings.TrimSpace(itemValue)
			}
		case map[string]any:
			for itemKey, itemValue := range typed {
				if text, ok := itemValue.(string); ok {
					out[itemKey] = strings.TrimSpace(text)
				}
			}
		}
	}
	return out
}

func configBoolean(config map[string]any, keys ...string) bool {
	for _, key := range keys {
		if value, ok := config[key].(bool); ok {
			return value
		}
	}
	return false
}

func metadataStringFromMap(metadata map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := metadata[key]
		if !ok {
			continue
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	return ""
}

func isSafeHeaderName(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, ":\r\n") {
		return false
	}
	for _, char := range value {
		if char <= 32 || char >= 127 {
			return false
		}
	}
	return true
}

func sortedMapKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, action, result string, provider domainprovider.Provider, client domainprovider.OIDCClient, metadata map[string]any) {
	if s.audit == nil {
		return
	}
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["providerId"] = provider.ID
	metadata["providerType"] = provider.Type
	if provider.ApplicationID != "" {
		metadata["applicationId"] = provider.ApplicationID
	}
	if client.ClientID != "" {
		metadata["clientId"] = client.ClientID
	}
	meta := requestctx.FromContext(ctx)
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ID:            uuid.NewString(),
		ActorID:       actorID(principal),
		ActorName:     principal.UserName,
		Roles:         append([]string(nil), principal.Roles...),
		Teams:         append([]string(nil), principal.Teams...),
		ResourceKind:  "IdentityProvider",
		ResourceName:  provider.ID,
		Action:        action,
		Result:        result,
		Summary:       action,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata:      metadata,
		CreatedAt:     time.Now().UTC(),
	})
}

func (s *Service) recordOutpostEvent(ctx context.Context, outpost domainprovider.Outpost, event domainprovider.OutpostEvent) {
	if s.audit == nil {
		return
	}
	eventType := strings.TrimSpace(event.EventType)
	if eventType == "" {
		eventType = "access"
	}
	result := strings.TrimSpace(event.Result)
	if result == "" {
		result = "reported"
	}
	providerID := strings.TrimSpace(event.ProviderID)
	providerType := domainprovider.ProviderTypeProxy
	if providerID == "" {
		providerID = outpost.ID
		providerType = "outpost"
	}
	metadata := cloneMap(event.Metadata)
	metadata["eventType"] = eventType
	metadata["outpostId"] = outpost.ID
	metadata["outpostMode"] = outpost.Mode
	if applicationID := strings.TrimSpace(event.ApplicationID); applicationID != "" {
		metadata["applicationId"] = applicationID
	}
	if originalURL := strings.TrimSpace(event.OriginalURL); originalURL != "" {
		metadata["originalUrl"] = originalURL
	}
	if reason := strings.TrimSpace(event.Reason); reason != "" {
		metadata["reason"] = reason
	}
	if userAgent := strings.TrimSpace(event.UserAgent); userAgent != "" {
		metadata["userAgent"] = userAgent
	}
	if event.CreatedAt != nil {
		metadata["reportedAt"] = event.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	meta := requestctx.FromContext(ctx)
	sourceIP := firstNonEmpty(strings.TrimSpace(event.SourceIP), meta.SourceIP)
	_ = s.audit.Record(ctx, domainaudit.Entry{
		ID:            uuid.NewString(),
		ResourceKind:  "IdentityProvider",
		ResourceName:  providerID,
		Action:        "outpost.event",
		Result:        result,
		Summary:       "outpost event",
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      sourceIP,
		Metadata: map[string]any{
			"providerId":   providerID,
			"providerType": providerType,
			"event":        metadata,
		},
		CreatedAt: time.Now().UTC(),
	})
}

func hashToken(value string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(value)))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomToken(size int) (string, error) {
	raw := make([]byte, size)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func containsString(values []string, value string) bool {
	return slices.Contains(values, strings.TrimSpace(value))
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			return value
		}
	}
	return ""
}

func compactStrings(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func cloneMap(input map[string]any) map[string]any {
	out := make(map[string]any, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func ttlSeconds(value, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func actorID(principal domainidentity.Principal) string {
	if strings.TrimSpace(principal.UserID) != "" {
		return principal.UserID
	}
	return "system"
}
