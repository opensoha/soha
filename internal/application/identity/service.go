package identity

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
	"github.com/opensoha/soha/internal/platform/appconfig"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

var (
	usernameSanitizer = regexp.MustCompile(`[^a-z0-9._-]+`)
	streamTicketPaths = []*regexp.Regexp{
		regexp.MustCompile(`^/api/v1/alert-events/stream$`),
		regexp.MustCompile(`^/api/v1/clusters/[^/]+/logs/stream$`),
		regexp.MustCompile(`^/api/v1/clusters/[^/]+/resources/stream$`),
		regexp.MustCompile(`^/api/v1/clusters/[^/]+/workloads/pods/[^/]+/(logs/stream|terminal)$`),
		regexp.MustCompile(`^/api/v1/virtualization/operations/[^/]+/stream$`),
		regexp.MustCompile(`^/api/v1/virtualization/ssh-sessions/[^/]+/stream$`),
		regexp.MustCompile(`^/api/v1/virtualization/vms/[^/]+/console/vnc$`),
		regexp.MustCompile(`^/api/v1/docker/projects/[^/]+/(logs/stream|runtime/terminal)$`),
		regexp.MustCompile(`^/api/v1/delivery/applications/[^/]+/environments/[^/]+/logs/stream$`),
	}
)

const (
	avatarURLPreferenceKey  = "avatarUrl"
	avatarFitPreferenceKey  = "avatarFit"
	defaultAvatarFit        = "cover"
	maxAvatarURLLength      = 700000
	defaultOAuthHTTPTimeout = 15 * time.Second
)

type UserAccountStore interface {
	FindByEmail(context.Context, string) (domainidentity.User, error)
	GetByID(context.Context, string) (domainidentity.User, error)
	UpsertUser(context.Context, domainidentity.User) error
}

type PasswordStore interface {
	FindByLogin(context.Context, string) (domainidentity.User, error)
	SetPasswordHash(context.Context, string, string) error
	GetPasswordHash(context.Context, string) (string, error)
}

type AuthorizationStore interface {
	GetAuthzState(context.Context, string) (domainidentity.AuthzState, error)
	ListRoles(context.Context, string) ([]string, error)
	ListTeams(context.Context, string) ([]string, error)
	ListProjects(context.Context, string) ([]string, error)
}

type RoleBindingStore interface {
	ReplaceRoleBindings(context.Context, string, []string) error
	ResolveRoleIDs(context.Context, []string) ([]string, error)
	SyncExternalRoleBindings(context.Context, string, string, string, []string, bool) error
}

type TeamBindingStore interface {
	ResolveTeamIDsForExternalRefs(context.Context, string, string, []string) ([]string, error)
	SyncExternalTeamBindings(context.Context, string, string, string, []string, bool) error
}

type ExternalIdentityStore interface {
	FindIdentity(context.Context, string, string, string) (domainidentity.OIDCIdentity, error)
	ListIdentitiesByUserID(context.Context, string) ([]domainidentity.OIDCIdentity, error)
	UpsertOIDCIdentity(context.Context, domainidentity.OIDCIdentity) error
}

type SessionStore interface {
	CreateSession(context.Context, domainidentity.Session) error
	GetSessionByRefreshID(context.Context, string) (domainidentity.Session, error)
	GetAuthSessionByID(context.Context, string) (domainidentity.Session, error)
	TouchSession(context.Context, string, time.Time, int64) error
	RevokeSession(context.Context, string) error
}

type SessionAdminStore interface {
	GetSessionByID(context.Context, string) (domainidentity.SessionRecord, error)
	ListSessionRecords(context.Context, int) ([]domainidentity.SessionRecord, error)
	ListSessionRecordsByUserID(context.Context, string, int) ([]domainidentity.SessionRecord, error)
	RevokeSessionByID(context.Context, string) error
}

type EphemeralTokenStore interface {
	CreateEphemeralToken(context.Context, domainidentity.EphemeralToken) error
	GetEphemeralToken(context.Context, string, string) (domainidentity.EphemeralToken, error)
	ConsumeEphemeralToken(context.Context, string, string) (domainidentity.EphemeralToken, error)
}

type GatewayTokenRepository interface {
	GetPersonalAccessTokenByHash(context.Context, string) (domainaigateway.PersonalAccessToken, error)
	GetPersonalAccessTokenByID(context.Context, string) (domainaigateway.PersonalAccessToken, error)
	TouchPersonalAccessToken(context.Context, string, time.Time) error
	GetServiceAccountTokenByHash(context.Context, string) (domainaigateway.ServiceAccountToken, error)
	GetServiceAccountTokenByID(context.Context, string) (domainaigateway.ServiceAccountToken, error)
	TouchServiceAccountToken(context.Context, string, time.Time) error
	GetServiceAccount(context.Context, string) (domainaigateway.ServiceAccount, error)
}

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type SettingsReader interface {
	ResolveLoginProviders(context.Context) ([]domainsettings.LoginProviderSettings, string, error)
	ResolveLoginProvider(context.Context, string) (domainsettings.LoginProviderSettings, error)
	LocalPasswordLoginEnabled(context.Context) (bool, error)
}

type Service struct {
	cliState            CLIStateStore
	cliSessions         CLISessionStore
	cliMFA              CLIMFAStore
	cliReceiptKeys      keyring.Ring
	cliNow              func() time.Time
	cfgMu               sync.RWMutex
	cfg                 appconfig.Auth
	accounts            UserAccountStore
	passwords           PasswordStore
	authorization       AuthorizationStore
	roleBindings        RoleBindingStore
	teamBindings        TeamBindingStore
	identities          ExternalIdentityStore
	sessions            SessionStore
	sessionAdmin        SessionAdminStore
	ephemeralTokens     EphemeralTokenStore
	audit               AuditRecorder
	operations          OperationRecorder
	settings            SettingsReader
	saml                SAMLLoginRuntime
	permissions         *appaccess.PermissionResolver
	gateway             GatewayTokenRepository
	governedAIValidator func(context.Context, *domainidentity.GovernedAIBinding) error
	httpClient          *http.Client
	providerCache       *oidcProviderCache
	appTokens           *appTokenCache
	sessionRevokedHook  func(context.Context, string, string)
}

func (s *Service) SetSessionRevocationHook(hook func(context.Context, string, string)) {
	if s == nil {
		return
	}
	s.sessionRevokedHook = hook
}

type Dependencies struct {
	CLIState            CLIStateStore
	CLISessions         CLISessionStore
	CLIMFA              CLIMFAStore
	CLIReceiptKeys      keyring.Ring
	Config              appconfig.Auth
	Accounts            UserAccountStore
	Passwords           PasswordStore
	Authorization       AuthorizationStore
	RoleBindings        RoleBindingStore
	TeamBindings        TeamBindingStore
	Identities          ExternalIdentityStore
	Sessions            SessionStore
	SessionAdmin        SessionAdminStore
	EphemeralTokens     EphemeralTokenStore
	Audit               AuditRecorder
	Operations          OperationRecorder
	Settings            SettingsReader
	SAML                SAMLLoginRuntime
	Permissions         *appaccess.PermissionResolver
	Gateway             GatewayTokenRepository
	GovernedAIValidator func(context.Context, *domainidentity.GovernedAIBinding) error
	HTTPClient          *http.Client
}

type tokenClaims struct {
	AuthzVersion *int64   `json:"authzVersion,omitempty"`
	TokenType    string   `json:"token_type"`
	SessionID    string   `json:"sid,omitempty"`
	UserName     string   `json:"name,omitempty"`
	Email        string   `json:"email,omitempty"`
	Roles        []string `json:"roles,omitempty"`
	Teams        []string `json:"teams,omitempty"`
	Projects     []string `json:"projects,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	jwt.RegisteredClaims
}

type oidcStatePayload struct {
	Nonce    string `json:"nonce"`
	ReturnTo string `json:"returnTo,omitempty"`
}

type oidcExchangePayload struct {
	Result domainidentity.AuthResult `json:"result"`
}

type streamTicketPayload struct {
	UserID    string         `json:"userId"`
	SessionID string         `json:"sessionId"`
	Path      string         `json:"path"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

type genericProfile struct {
	ID        string
	Email     string
	Name      string
	Phone     string
	AvatarURL string
	Raw       map[string]any
	Provider  string
}

type accessTokenEnvelope struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
	OpenID      string `json:"open_id"`
	UnionID     string `json:"union_id"`
	ErrCode     int    `json:"errcode"`
	ErrMsg      string `json:"errmsg"`
	Code        int    `json:"code"`
	Message     string `json:"message"`
	Data        struct {
		AccessToken string `json:"access_token"`
		OpenID      string `json:"open_id"`
		UnionID     string `json:"union_id"`
	} `json:"data"`
}

type oidcProfile struct {
	Sub               string         `json:"sub"`
	Email             string         `json:"email"`
	EmailVerified     bool           `json:"email_verified"`
	AuthorizedParty   string         `json:"azp"`
	Name              string         `json:"name"`
	PreferredUsername string         `json:"preferred_username"`
	Nonce             string         `json:"nonce"`
	Raw               map[string]any `json:"-"`
}

func New(deps Dependencies) (*Service, error) {
	if err := validateCLIDependencies(deps); err != nil {
		return nil, err
	}
	deps.Config.CLI = deps.Config.CLI.WithDefaults()
	required := []struct {
		name  string
		value any
	}{
		{"accounts", deps.Accounts},
		{"passwords", deps.Passwords},
		{"authorization", deps.Authorization},
		{"role bindings", deps.RoleBindings},
		{"team bindings", deps.TeamBindings},
		{"identities", deps.Identities},
		{"sessions", deps.Sessions},
		{"session admin", deps.SessionAdmin},
		{"ephemeral tokens", deps.EphemeralTokens},
	}
	for _, dependency := range required {
		if isNilDependency(dependency.value) {
			return nil, fmt.Errorf("identity service: %s dependency is required", dependency.name)
		}
	}
	httpClient := deps.HTTPClient
	if httpClient == nil {
		httpClient = newSafeOAuthHTTPClient()
	} else {
		httpClient = wrapFederationHTTPClient(httpClient, false)
	}
	return &Service{
		cliState: deps.CLIState, cliSessions: deps.CLISessions, cliMFA: deps.CLIMFA, cliReceiptKeys: deps.CLIReceiptKeys, cliNow: time.Now,
		cfg: deps.Config, accounts: deps.Accounts, passwords: deps.Passwords,
		authorization: deps.Authorization, roleBindings: deps.RoleBindings, teamBindings: deps.TeamBindings,
		identities: deps.Identities, sessions: deps.Sessions, sessionAdmin: deps.SessionAdmin,
		ephemeralTokens: deps.EphemeralTokens, audit: deps.Audit, operations: deps.Operations,
		settings: deps.Settings, saml: deps.SAML, permissions: deps.Permissions, gateway: deps.Gateway,
		governedAIValidator: deps.GovernedAIValidator,
		httpClient:          httpClient,
		providerCache:       newOIDCProviderCache(),
		appTokens:           newAppTokenCache(),
	}, nil
}

func (s *Service) oauthHTTPClient() *http.Client {
	if s != nil && s.httpClient != nil {
		if _, ok := s.httpClient.Transport.(federationTransport); ok {
			return s.httpClient
		}
		return wrapFederationHTTPClient(s.httpClient, true)
	}
	return newSafeOAuthHTTPClient()
}

func (s *Service) withOAuthHTTPClient(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, s.oauthHTTPClient())
}

func isNilDependency(dependency any) bool {
	if dependency == nil {
		return true
	}
	value := reflect.ValueOf(dependency)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (s *Service) ListProviders(ctx context.Context) []domainidentity.Provider {
	providers := []domainidentity.Provider{}
	passwordEnabled := true
	if s.settings != nil {
		if enabled, err := s.settings.LocalPasswordLoginEnabled(ctx); err == nil {
			passwordEnabled = enabled
		}
	}
	if passwordEnabled {
		providers = append(providers, domainidentity.Provider{ID: "password", Type: "password", Name: "Password", Enabled: true})
	}
	loginProviders, _, err := s.loginProviders(ctx)
	if err == nil {
		for _, item := range loginProviders {
			if !item.Enabled || item.Type == "saml" && s.saml == nil {
				continue
			}
			loginURL := fmt.Sprintf("/auth/login/%s/start", url.PathEscape(item.ID))
			providers = append(providers, domainidentity.Provider{
				ID:       item.ID,
				Type:     item.Type,
				Name:     item.Name,
				IconURL:  item.IconURL,
				Enabled:  item.Enabled,
				LoginURL: loginURL,
			})
		}
		return providers
	}
	return providers
}

func (s *Service) authenticatePassword(ctx context.Context, login, password string) (domainidentity.Principal, error) {
	if s.settings != nil {
		enabled, err := s.settings.LocalPasswordLoginEnabled(ctx)
		if err != nil {
			return domainidentity.Principal{}, fmt.Errorf("load password login setting: %w", err)
		}
		if !enabled {
			return domainidentity.Principal{}, fmt.Errorf("%w: local password login is disabled", apperrors.ErrUnauthorized)
		}
	}
	login = strings.TrimSpace(login)
	password = strings.TrimSpace(password)
	if login == "" || password == "" {
		return domainidentity.Principal{}, fmt.Errorf("%w: login and password are required", apperrors.ErrInvalidArgument)
	}

	user, err := s.passwords.FindByLogin(ctx, login)
	if err != nil {
		_ = s.recordAudit(ctx, domainidentity.Principal{UserName: login}, "login", "deny", "password login failed: user not found", map[string]any{"provider": "password"})
		return domainidentity.Principal{}, fmt.Errorf("%w: invalid username or password", apperrors.ErrUnauthorized)
	}
	if user.Status != "active" {
		return domainidentity.Principal{}, fmt.Errorf("%w: account is not active", apperrors.ErrUnauthorized)
	}

	hash, err := s.passwords.GetPasswordHash(ctx, user.ID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("%w: invalid username or password", apperrors.ErrUnauthorized)
	}
	if err := comparePasswordHash(hash, []byte(password)); err != nil {
		_ = s.recordAudit(ctx, domainidentity.Principal{UserID: user.ID, UserName: user.DisplayName, Email: user.Email}, "login", "deny", "password login failed: invalid password", map[string]any{"provider": "password"})
		return domainidentity.Principal{}, fmt.Errorf("%w: invalid username or password", apperrors.ErrUnauthorized)
	}

	return s.loadPrincipal(ctx, user.ID)
}

func (s *Service) LoginWithPassword(ctx context.Context, login, password string) (domainidentity.AuthResult, error) {
	principal, err := s.authenticatePassword(ctx, login, password)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	result, err := s.issueAuthResult(ctx, principal, "password")
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	_ = s.recordAudit(ctx, principal, "login", "success", "password login succeeded", map[string]any{"provider": "password"})
	return result, nil
}

func (s *Service) RefreshSession(ctx context.Context, refreshToken string) (domainidentity.AuthResult, error) {
	claims, err := s.parseToken(refreshToken, "refresh")
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	session, err := s.sessions.GetSessionByRefreshID(ctx, claims.ID)
	if err != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("%w: session not found", apperrors.ErrUnauthorized)
	}
	if session.Status != "active" || session.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.AuthResult{}, fmt.Errorf("%w: session expired", apperrors.ErrUnauthorized)
	}

	authzState, err := s.requireActiveAuthzState(ctx, claims.Subject)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	principal, err := s.loadPrincipal(ctx, claims.Subject)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	accessToken, accessClaims, err := s.signAccessToken(principal, session.ID, authzState.AuthzVersion)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	if err := s.sessions.TouchSession(ctx, claims.ID, time.Now().UTC(), authzState.AuthzVersion); err != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("touch session: %w", err)
	}
	return domainidentity.AuthResult{
		User: principal,
		Tokens: domainidentity.TokenSet{
			SessionID:    session.ID,
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(time.Until(accessClaims.ExpiresAt.Time).Seconds()),
			ExpiresAt:    accessClaims.ExpiresAt.Time,
		},
	}, nil
}

func (s *Service) Logout(ctx context.Context, accessToken, refreshToken string) error {
	var principal domainidentity.Principal
	var revokedSessionID string
	if accessToken != "" {
		parsedPrincipal, accessCtx, err := s.ParseAccessToken(ctx, accessToken)
		if err == nil {
			principal = parsedPrincipal
			revokedSessionID = accessCtx.SessionID
			if err := s.sessionAdmin.RevokeSessionByID(ctx, accessCtx.SessionID); err != nil && !errors.Is(err, apperrors.ErrNotFound) {
				return fmt.Errorf("revoke session by access token: %w", err)
			}
		}
	}
	if refreshToken != "" {
		claims, err := s.parseToken(refreshToken, "refresh")
		if err != nil {
			return err
		}
		if err := s.sessions.RevokeSession(ctx, claims.ID); err != nil {
			return fmt.Errorf("revoke session: %w", err)
		}
		if revokedSessionID == "" {
			revokedSessionID = claims.SessionID
		}
		if principal.UserID == "" {
			loadedPrincipal, err := s.loadPrincipal(ctx, claims.Subject)
			if err == nil {
				principal = loadedPrincipal
			}
		}
	}
	if principal.UserID != "" {
		if s.sessionRevokedHook != nil && revokedSessionID != "" {
			s.sessionRevokedHook(ctx, principal.UserID, revokedSessionID)
		}
		_ = s.recordAudit(ctx, principal, "logout", "success", "session revoked", nil)
	}
	return nil
}

func (s *Service) SetGovernedAIBindingValidator(validator func(context.Context, *domainidentity.GovernedAIBinding) error) {
	if s == nil {
		return
	}
	s.governedAIValidator = validator
}

func (s *Service) ParseAccessToken(ctx context.Context, accessToken string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if strings.HasPrefix(accessToken, domainaigateway.PersonalAccessTokenPrefix) {
		return s.parsePersonalAccessToken(ctx, accessToken)
	}
	if strings.HasPrefix(accessToken, domainaigateway.ServiceAccountTokenPrefix) {
		return s.parseServiceAccountToken(ctx, accessToken)
	}
	claims, err := s.parseToken(accessToken, "access")
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	session, err := s.sessions.GetAuthSessionByID(ctx, claims.SessionID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session not found", apperrors.ErrUnauthorized)
	}
	if session.Status != "active" || session.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session revoked", apperrors.ErrUnauthorized)
	}
	if (claims.TokenType == "cli_access") != (session.ProviderType == "cli_v2") {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session token type mismatch", apperrors.ErrUnauthorized)
	}
	if session.UserID != claims.Subject {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session subject mismatch", apperrors.ErrUnauthorized)
	}
	authzState, err := s.requireActiveAuthzState(ctx, claims.Subject)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	if session.AuthzVersion < authzState.AuthzVersion || claims.AuthzVersion == nil || *claims.AuthzVersion != authzState.AuthzVersion {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: authorization changed, refresh required", apperrors.ErrUnauthorized)
	}
	// Session refresh cannot make a token's embedded memberships authoritative again.
	principal, err := s.loadPrincipal(ctx, claims.Subject)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	if session.ProviderType == "cli_v2" {
		principal, err = s.cliSessionPrincipal(ctx, session)
		if err != nil {
			return domainidentity.Principal{}, domainidentity.AccessContext{}, err
		}
	}
	return principal, domainidentity.AccessContext{AuthzVersion: session.AuthzVersion, TokenID: claims.ID, TokenKind: "session_access", SessionID: claims.SessionID, SubjectType: "user", SubjectID: principal.UserID, Metadata: session.Metadata, ExpiresAt: claims.ExpiresAt.Time}, nil
}

func (s *Service) IssueStreamTicket(ctx context.Context, principal domainidentity.Principal, accessCtx domainidentity.AccessContext, req domainidentity.StreamTicketRequest) (domainidentity.StreamTicket, error) {
	if principal.UserID == "" {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	if accessCtx.TokenKind != "session_access" || accessCtx.SessionID == "" {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: stream tickets require a browser session", apperrors.ErrUnauthorized)
	}
	path := normalizeStreamTicketPath(req.Path)
	if !isAllowedStreamTicketPath(path) {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: stream ticket path is not allowed", apperrors.ErrInvalidArgument)
	}
	session, err := s.sessions.GetAuthSessionByID(ctx, accessCtx.SessionID)
	if err != nil {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: session not found", apperrors.ErrUnauthorized)
	}
	if session.Status != "active" || session.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: session revoked", apperrors.ErrUnauthorized)
	}
	if session.UserID != principal.UserID {
		return domainidentity.StreamTicket{}, fmt.Errorf("%w: session subject mismatch", apperrors.ErrUnauthorized)
	}

	expiresAt := time.Now().UTC().Add(60 * time.Second)
	ticket := domainidentity.StreamTicket{
		Ticket:    uuid.NewString(),
		ExpiresAt: expiresAt,
	}
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token: ticket.Ticket,
		Kind:  streamTicketKind,
		Payload: map[string]any{
			"userId":    principal.UserID,
			"sessionId": accessCtx.SessionID,
			"path":      path,
			"metadata":  req.Metadata,
		},
		ExpiresAt: expiresAt,
	}); err != nil {
		return domainidentity.StreamTicket{}, fmt.Errorf("store stream ticket: %w", err)
	}
	return ticket, nil
}

func (s *Service) ParseStreamTicket(ctx context.Context, ticket, requestPath string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	ticket = strings.TrimSpace(ticket)
	if ticket == "" {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: stream ticket is required", apperrors.ErrUnauthorized)
	}
	path := normalizeStreamTicketPath(requestPath)
	if !isAllowedStreamTicketPath(path) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: stream ticket path is not allowed", apperrors.ErrUnauthorized)
	}
	token, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, ticket, streamTicketKind)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: stream ticket missing or expired", apperrors.ErrUnauthorized)
	}
	var payload streamTicketPayload
	if rawPayload, marshalErr := json.Marshal(token.Payload); marshalErr != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("encode stream ticket payload: %w", marshalErr)
	} else if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("decode stream ticket payload: %w", err)
	}
	if payload.UserID == "" || payload.SessionID == "" || normalizeStreamTicketPath(payload.Path) != streamTicketRequestTarget(payload.Path, path) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: stream ticket does not match request", apperrors.ErrUnauthorized)
	}
	session, err := s.sessions.GetAuthSessionByID(ctx, payload.SessionID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session not found", apperrors.ErrUnauthorized)
	}
	if session.Status != "active" || session.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session revoked", apperrors.ErrUnauthorized)
	}
	if session.UserID != payload.UserID {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: session subject mismatch", apperrors.ErrUnauthorized)
	}
	authzState, err := s.requireActiveAuthzState(ctx, payload.UserID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	if session.AuthzVersion < authzState.AuthzVersion {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: authorization changed, refresh required", apperrors.ErrUnauthorized)
	}
	principal, err := s.loadPrincipal(ctx, payload.UserID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	return principal, domainidentity.AccessContext{
		TokenID:     token.Token,
		TokenKind:   "stream_ticket",
		SessionID:   payload.SessionID,
		SubjectType: "user",
		SubjectID:   principal.UserID,
		Metadata:    payload.Metadata,
		ExpiresAt:   token.ExpiresAt,
	}, nil
}

func (s *Service) parsePersonalAccessToken(ctx context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if s.gateway == nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: gateway token store is not configured", apperrors.ErrUnauthorized)
	}
	item, err := s.gateway.GetPersonalAccessTokenByHash(ctx, domainaigateway.HashToken(token))
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: personal access token not found", apperrors.ErrUnauthorized)
	}
	return s.personalAccessTokenPrincipal(ctx, item)
}

func isRetiredGovernedPrefix(prefix string) bool {
	return strings.HasPrefix(prefix, "soha_gpat_") || strings.HasPrefix(prefix, "soha_gsat_")
}

func (s *Service) personalAccessTokenPrincipal(ctx context.Context, item domainaigateway.PersonalAccessToken) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if isRetiredGovernedPrefix(item.TokenPrefix) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: retired token prefix", apperrors.ErrUnauthorized)
	}
	_, binding, bindingErr := domainidentity.NormalizeCredentialAccessBinding(item.AccessMode, item.GovernedAI)
	if bindingErr != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: invalid credential binding", apperrors.ErrUnauthorized)
	}
	if item.RevokedAt != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: personal access token revoked", apperrors.ErrUnauthorized)
	}
	if item.ExpiresAt != nil && item.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: personal access token expired", apperrors.ErrUnauthorized)
	}
	principal, err := s.CurrentPrincipal(ctx, item.UserID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, err
	}
	principal.PermissionKeys = append([]string(nil), item.PermissionKeys...)
	principal.AccessTokenID = item.ID
	principal.GovernedAI = binding
	_ = s.gateway.TouchPersonalAccessToken(ctx, item.ID, time.Now().UTC())
	return principal, domainidentity.AccessContext{
		TokenID:     item.ID,
		TokenKind:   "personal_access_token",
		TokenPrefix: item.TokenPrefix,
		SubjectType: "user",
		SubjectID:   principal.UserID,
		Scopes:      append([]string(nil), item.Scopes...),
		Metadata:    copyGatewayMetadata(item.Metadata),
		ExpiresAt:   timePointerValue(item.ExpiresAt),
	}, nil
}

func (s *Service) parseServiceAccountToken(ctx context.Context, token string) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if s.gateway == nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: gateway token store is not configured", apperrors.ErrUnauthorized)
	}
	item, err := s.gateway.GetServiceAccountTokenByHash(ctx, domainaigateway.HashToken(token))
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: service account token not found", apperrors.ErrUnauthorized)
	}
	return s.serviceAccountTokenPrincipal(ctx, item)
}

func (s *Service) serviceAccountTokenPrincipal(ctx context.Context, item domainaigateway.ServiceAccountToken) (domainidentity.Principal, domainidentity.AccessContext, error) {
	if isRetiredGovernedPrefix(item.TokenPrefix) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: retired token prefix", apperrors.ErrUnauthorized)
	}
	_, binding, bindingErr := domainidentity.NormalizeCredentialAccessBinding(item.AccessMode, item.GovernedAI)
	if bindingErr != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: invalid credential binding", apperrors.ErrUnauthorized)
	}
	if item.RevokedAt != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: service account token revoked", apperrors.ErrUnauthorized)
	}
	if item.ExpiresAt != nil && item.ExpiresAt.Before(time.Now().UTC()) {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: service account token expired", apperrors.ErrUnauthorized)
	}
	account, err := s.gateway.GetServiceAccount(ctx, item.ServiceAccountID)
	if err != nil {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: service account not found", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(account.Status) != "active" {
		return domainidentity.Principal{}, domainidentity.AccessContext{}, fmt.Errorf("%w: service account is not active", apperrors.ErrUnauthorized)
	}
	principal := domainidentity.Principal{
		AccessTokenID:  item.ID,
		GovernedAI:     binding,
		UserID:         "service_account:" + account.ID,
		UserName:       account.Name,
		Roles:          append([]string(nil), account.RoleIDs...),
		Teams:          append([]string(nil), account.TeamIDs...),
		PermissionKeys: append([]string(nil), item.PermissionKeys...),
	}
	_ = s.gateway.TouchServiceAccountToken(ctx, item.ID, time.Now().UTC())
	return principal, domainidentity.AccessContext{
		TokenID:     item.ID,
		TokenKind:   "service_account_token",
		TokenPrefix: item.TokenPrefix,
		SubjectType: "service_account",
		SubjectID:   account.ID,
		Scopes:      append([]string(nil), item.Scopes...),
		Metadata:    copyGatewayMetadata(item.Metadata),
		ExpiresAt:   timePointerValue(item.ExpiresAt),
	}, nil
}

func copyGatewayMetadata(metadata map[string]any) map[string]any {
	if len(metadata) == 0 {
		return nil
	}
	out := make(map[string]any, len(metadata))
	for key, value := range metadata {
		out[key] = value
	}
	return out
}

func (s *Service) ListActiveSessions(ctx context.Context, principal domainidentity.Principal, limit int) ([]domainidentity.SessionRecord, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermSystemOnlineUsersView); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	items, err := s.sessionAdmin.ListSessionRecords(ctx, limit)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	filtered := make([]domainidentity.SessionRecord, 0, len(items))
	for _, item := range items {
		if item.Status == "active" && item.ExpiresAt.After(now) {
			filtered = append(filtered, item)
		}
	}
	return filtered, nil
}

func (s *Service) RevokeSessionByID(ctx context.Context, principal domainidentity.Principal, sessionID string) error {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.ManagedActionPermission(appaccess.PermSystemOnlineUsersManage, "revoke")); err != nil {
		return err
	}
	session, err := s.sessionAdmin.GetSessionByID(ctx, strings.TrimSpace(sessionID))
	if err != nil {
		return err
	}
	if err := s.sessionAdmin.RevokeSessionByID(ctx, session.ID); err != nil {
		return err
	}
	if s.sessionRevokedHook != nil {
		s.sessionRevokedHook(ctx, session.UserID, session.ID)
	}
	_ = s.recordAudit(ctx, principal, "session_revoke", "success", "admin revoked user session", map[string]any{
		"targetUserId": session.UserID,
		"sessionId":    session.ID,
	})
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(
			ctx,
			principal,
			"system.session.revoke",
			map[string]any{
				"module":       "system",
				"resourceKind": "Session",
				"targetId":     session.ID,
				"targetLabel":  session.UserName,
				"userId":       session.UserID,
			},
			"success",
			"admin revoked user session",
			map[string]any{
				"targetUserId": session.UserID,
				"sessionId":    session.ID,
			},
		))
	}
	return nil
}

func (s *Service) CurrentPrincipal(ctx context.Context, userID string) (domainidentity.Principal, error) {
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return domainidentity.Principal{}, err
	}
	if err != nil || user.Status != "active" {
		return domainidentity.Principal{}, fmt.Errorf("%w: account is not active", apperrors.ErrUnauthorized)
	}
	return s.principalForUser(ctx, user)
}

func (s *Service) CurrentProfile(ctx context.Context, principal domainidentity.Principal) (domainidentity.UserProfile, error) {
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: current user is required", apperrors.ErrUnauthorized)
	}
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	roles, err := s.authorization.ListRoles(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("list user roles: %w", err)
	}
	teams, err := s.authorization.ListTeams(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("list user teams: %w", err)
	}
	projects, err := s.authorization.ListProjects(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("list user projects: %w", err)
	}
	identities, err := s.identities.ListIdentitiesByUserID(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("list user identities: %w", err)
	}
	sessions, err := s.sessionAdmin.ListSessionRecordsByUserID(ctx, userID, 20)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("list user sessions: %w", err)
	}

	now := time.Now().UTC()
	activeSessions := make([]domainidentity.SessionRecord, 0, len(sessions))
	for _, session := range sessions {
		if session.Status == "active" && session.ExpiresAt.After(now) {
			activeSessions = append(activeSessions, session)
		}
	}

	linkedIdentities := make([]domainidentity.LinkedIdentity, 0, len(identities)+1)
	if _, err := s.passwords.GetPasswordHash(ctx, userID); err == nil {
		linkedIdentities = append(linkedIdentities, domainidentity.LinkedIdentity{
			ID:             "password:" + userID,
			ProviderType:   "password",
			ProviderID:     "local",
			ProviderUserID: user.Username,
			DisplayName:    firstNonEmpty(user.DisplayName, user.Username),
			Email:          user.Email,
		})
	} else if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return domainidentity.UserProfile{}, fmt.Errorf("load password credential: %w", err)
	}
	for _, identity := range identities {
		linkedIdentities = append(linkedIdentities, toLinkedIdentity(identity))
	}

	var createdAt *time.Time
	if !user.CreatedAt.IsZero() {
		t := user.CreatedAt.UTC()
		createdAt = &t
	}

	return domainidentity.UserProfile{
		UserID:        user.ID,
		Username:      user.Username,
		DisplayName:   firstNonEmpty(user.DisplayName, user.Username),
		Email:         user.Email,
		Phone:         stringPreference(user.Preferences, "phone"),
		AvatarURL:     stringPreference(user.Preferences, avatarURLPreferenceKey),
		AvatarFit:     avatarFitPreference(user.Preferences),
		Status:        user.Status,
		Roles:         roles,
		Teams:         teams,
		Projects:      projects,
		Tags:          append([]string(nil), user.Tags...),
		Identities:    linkedIdentities,
		Sessions:      activeSessions,
		UIPreferences: extractUIPreferences(user.Preferences),
		CreatedAt:     createdAt,
		LastLoginAt:   latestLoginAt(linkedIdentities, activeSessions),
	}, nil
}

func (s *Service) UpdateCurrentProfile(ctx context.Context, principal domainidentity.Principal, input domainidentity.ProfileUpdate) (domainidentity.UserProfile, error) {
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: current user is required", apperrors.ErrUnauthorized)
	}
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	if email == "" {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: email is required", apperrors.ErrInvalidArgument)
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email {
		return domainidentity.UserProfile{}, fmt.Errorf("%w: email is invalid", apperrors.ErrInvalidArgument)
	}
	emailChanged := email != strings.ToLower(strings.TrimSpace(user.Email))
	if emailChanged {
		existing, err := s.accounts.FindByEmail(ctx, email)
		if err == nil && existing.ID != user.ID {
			return domainidentity.UserProfile{}, fmt.Errorf("%w: email already exists", apperrors.ErrConflict)
		}
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return domainidentity.UserProfile{}, fmt.Errorf("find profile email: %w", err)
		}
	}

	preferences := clonePreferences(user.Preferences)
	if emailChanged {
		// Mark self-edited email as unverified so it cannot be abused for email auto-link hijacking.
		preferences[emailUnverifiedPreferenceKey] = true
	}
	phone := strings.TrimSpace(input.Phone)
	if phone == "" {
		delete(preferences, "phone")
	} else {
		preferences["phone"] = phone
	}
	avatarURL, err := normalizeAvatarURL(input.AvatarURL)
	if err != nil {
		return domainidentity.UserProfile{}, err
	}
	avatarFit, err := normalizeAvatarFit(input.AvatarFit)
	if err != nil {
		return domainidentity.UserProfile{}, err
	}
	if avatarURL == "" {
		delete(preferences, avatarURLPreferenceKey)
		delete(preferences, avatarFitPreferenceKey)
	} else {
		preferences[avatarURLPreferenceKey] = avatarURL
		preferences[avatarFitPreferenceKey] = avatarFit
	}
	user.DisplayName = strings.TrimSpace(input.DisplayName)
	user.Email = email
	user.Preferences = preferences
	if err := s.accounts.UpsertUser(ctx, user); err != nil {
		return domainidentity.UserProfile{}, fmt.Errorf("update current profile: %w", err)
	}
	_ = s.recordAudit(ctx, domainidentity.Principal{
		UserID:   user.ID,
		UserName: firstNonEmpty(user.DisplayName, user.Username),
		Email:    user.Email,
		Roles:    principal.Roles,
		Teams:    principal.Teams,
		Projects: principal.Projects,
		Tags:     principal.Tags,
	}, "profile_update", "success", "current user updated profile", map[string]any{"userId": user.ID})
	return s.CurrentProfile(ctx, domainidentity.Principal{UserID: user.ID})
}

func (s *Service) ChangeCurrentPassword(ctx context.Context, principal domainidentity.Principal, input domainidentity.PasswordChange) error {
	userID := strings.TrimSpace(principal.UserID)
	if userID == "" {
		return fmt.Errorf("%w: current user is required", apperrors.ErrUnauthorized)
	}
	hash, err := s.passwords.GetPasswordHash(ctx, userID)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return fmt.Errorf("%w: current user has no local password", apperrors.ErrInvalidArgument)
		}
		return fmt.Errorf("load current password: %w", err)
	}
	if err := comparePasswordHash(hash, []byte(input.CurrentPassword)); err != nil {
		return fmt.Errorf("%w: current password is incorrect", apperrors.ErrUnauthorized)
	}
	if utf8.RuneCountInString(input.NewPassword) < 8 {
		return fmt.Errorf("%w: new password must be at least 8 characters", apperrors.ErrInvalidArgument)
	}
	nextHash, err := bcrypt.GenerateFromPassword([]byte(input.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}
	if err := s.passwords.SetPasswordHash(ctx, userID, string(nextHash)); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	if bumper, ok := s.authorization.(interface {
		BumpUserAuthzVersion(context.Context, string) error
	}); ok {
		if err := bumper.BumpUserAuthzVersion(ctx, userID); err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return fmt.Errorf("bump authz version after password change: %w", err)
		}
	}
	if revoker, ok := s.sessionAdmin.(interface {
		RevokeOtherSessionsByUserIDReturning(context.Context, string, string) ([]string, error)
	}); ok {
		revokedIDs, err := revoker.RevokeOtherSessionsByUserIDReturning(ctx, userID, input.CurrentSessionID)
		if err != nil {
			return fmt.Errorf("revoke other sessions after password change: %w", err)
		}
		if s.sessionRevokedHook != nil {
			for _, sid := range revokedIDs {
				s.sessionRevokedHook(ctx, userID, sid)
			}
		}
	} else if revoker, ok := s.sessionAdmin.(interface {
		RevokeOtherSessionsByUserID(context.Context, string, string) error
	}); ok {
		if err := revoker.RevokeOtherSessionsByUserID(ctx, userID, input.CurrentSessionID); err != nil {
			return fmt.Errorf("revoke other sessions after password change: %w", err)
		}
	}
	_ = s.recordAudit(ctx, principal, "password_change", "success", "current user changed password", map[string]any{"userId": userID})
	return nil
}

func toLinkedIdentity(identity domainidentity.OIDCIdentity) domainidentity.LinkedIdentity {
	var lastLoginAt *time.Time
	if !identity.LastLoginAt.IsZero() {
		value := identity.LastLoginAt
		lastLoginAt = &value
	}
	return domainidentity.LinkedIdentity{
		ID:             identity.ID,
		ProviderType:   identity.ProviderType,
		ProviderID:     identity.ProviderID,
		ProviderUserID: identity.ProviderUserID,
		DisplayName:    firstNonEmpty(nestedString(identity.Profile, "name"), nestedString(identity.Profile, "nick"), nestedString(identity.Profile, "preferred_username")),
		Email:          firstNonEmpty(nestedString(identity.Profile, "email"), nestedString(identity.Profile, "enterprise_email")),
		LastLoginAt:    lastLoginAt,
	}
}

func latestLoginAt(identities []domainidentity.LinkedIdentity, sessions []domainidentity.SessionRecord) *time.Time {
	var latest time.Time
	for _, identity := range identities {
		if identity.LastLoginAt != nil && identity.LastLoginAt.After(latest) {
			latest = *identity.LastLoginAt
		}
	}
	for _, session := range sessions {
		if session.CreatedAt.After(latest) {
			latest = session.CreatedAt
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

func (s *Service) BeginProviderLogin(ctx context.Context, providerID, returnTo string) (string, error) {
	return s.beginProviderAuthorization(ctx, providerID, returnTo, "", nil)
}

func (s *Service) BeginProviderLink(ctx context.Context, principal domainidentity.Principal, providerID, returnTo string) (string, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return "", fmt.Errorf("%w: authentication required", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(returnTo) == "" {
		returnTo = "/portal/profile"
	}
	return s.beginProviderAuthorization(ctx, providerID, returnTo, principal.UserID, nil)
}

func (s *Service) beginProviderAuthorization(ctx context.Context, providerID, returnTo, linkUserID string, desktop *desktopAuthCompletion) (string, error) {
	returnTo, err := normalizeLocalReturnTo(returnTo)
	if err != nil {
		return "", err
	}
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil {
		return "", err
	}
	if !provider.Enabled {
		return "", fmt.Errorf("%w: login provider is disabled", apperrors.ErrNotFound)
	}
	txHash := strings.TrimSpace(domainidentity.FederationTxHashFromContext(ctx))
	switch provider.Type {
	case "oidc":
		_, _, oauthConfig, err := s.oidcRuntimeWithProvider(ctx, provider)
		if err != nil {
			return "", fmt.Errorf("%w: oidc is disabled", apperrors.ErrNotFound)
		}
		state := uuid.NewString()
		nonce := uuid.NewString()
		verifier, err := generatePKCEVerifier()
		if err != nil {
			return "", err
		}
		if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
			Token: state,
			Kind:  oidcStateKind,
			Payload: loginStatePayload(map[string]any{
				"nonce":        nonce,
				"codeVerifier": verifier,
				"txHash":       txHash,
				"providerId":   provider.ID,
				"type":         provider.Type,
				"linkUserId":   linkUserID,
			}, returnTo, desktop),
			ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
		}); err != nil {
			return "", fmt.Errorf("store oidc state: %w", err)
		}
		return oauthConfig.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
	case "oauth2", "feishu", "dingtalk", "wecom":
		state := uuid.NewString()
		verifier := ""
		if provider.Type == "oauth2" {
			verifier, err = generatePKCEVerifier()
			if err != nil {
				return "", err
			}
		}
		if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
			Token: state,
			Kind:  oauthStateKind,
			Payload: loginStatePayload(map[string]any{
				"codeVerifier": verifier,
				"txHash":       txHash,
				"providerId":   provider.ID,
				"type":         provider.Type,
				"linkUserId":   linkUserID,
			}, returnTo, desktop),
			ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
		}); err != nil {
			return "", fmt.Errorf("store oauth state: %w", err)
		}
		if provider.Type == "wecom" {
			return buildWecomAuthorizeURL(provider, state), nil
		}
		oauthConfig := oauth2ConfigFromProvider(provider)
		if verifier != "" {
			return oauthConfig.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), nil
		}
		return oauthConfig.AuthCodeURL(state), nil
	case "saml":
		return s.beginSAMLLogin(ctx, provider, returnTo, linkUserID, desktop)
	default:
		return "", fmt.Errorf("%w: unsupported login provider type %s", apperrors.ErrInvalidArgument, provider.Type)
	}
}

func (s *Service) handleOIDCCallback(ctx context.Context, expectedProviderID, state, code string) (string, error) {
	if strings.TrimSpace(state) == "" || strings.TrimSpace(code) == "" {
		return "", fmt.Errorf("%w: missing oidc callback parameters", apperrors.ErrInvalidArgument)
	}
	stateToken, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, state, oidcStateKind)
	if err != nil {
		return "", fmt.Errorf("%w: oidc state missing or expired", apperrors.ErrUnauthorized)
	}
	if err := verifyFederationTxBinding(ctx, stateToken.Payload); err != nil {
		return "", err
	}
	providerID, _ := stateToken.Payload["providerId"].(string)
	if expectedProviderID != "" && providerID != expectedProviderID {
		return "", fmt.Errorf("%w: oidc state provider mismatch", apperrors.ErrUnauthorized)
	}
	linkUserID, _ := stateToken.Payload["linkUserId"].(string)
	if err := verifyAccountLinkActor(ctx, stateToken.Payload, linkUserID); err != nil {
		return "", err
	}
	statePayload, err := decodeOIDCStatePayload(stateToken.Payload)
	if err != nil {
		return "", err
	}
	completion, err := desktopCompletionFromState(stateToken.Payload)
	if err != nil {
		return "", err
	}

	loginProvider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil {
		return "", err
	}
	oauthCtx := s.withOAuthHTTPClient(ctx)
	provider, verifier, oauthConfig, err := s.oidcRuntimeWithProvider(oauthCtx, loginProvider)
	if err != nil {
		return "", fmt.Errorf("%w: oidc is disabled", apperrors.ErrNotFound)
	}
	exchangeOpts := make([]oauth2.AuthCodeOption, 0, 1)
	if codeVerifier, _ := stateToken.Payload["codeVerifier"].(string); strings.TrimSpace(codeVerifier) != "" {
		exchangeOpts = append(exchangeOpts, oauth2.VerifierOption(strings.TrimSpace(codeVerifier)))
	}
	oauthToken, err := oauthConfig.Exchange(oauthCtx, code, exchangeOpts...)
	if err != nil {
		return "", fmt.Errorf("exchange oidc code: %w", err)
	}
	profile, err := verifiedOIDCProfile(oauthCtx, verifier, oauthToken, statePayload.Nonce, loginProvider.ClientID)
	if err != nil {
		return "", err
	}
	profile = enrichOIDCProfile(oauthCtx, provider, oauthToken, loginProvider, profile)
	if strings.TrimSpace(linkUserID) != "" {
		if err := s.linkOIDCIdentity(ctx, linkUserID, loginProvider, profile); err != nil {
			return "", err
		}
		return linkedIdentityRedirect(statePayload.ReturnTo, loginProvider.ID)
	}
	principal, err := s.reconcileOIDCUser(ctx, profile, loginProvider)
	if err != nil {
		return "", err
	}
	redirectURL, desktop, err := s.completeFederatedLogin(ctx, principal, loginProvider, completion)
	if err != nil {
		return "", err
	}
	if !desktop {
		_ = s.recordAudit(ctx, principal, "login", "success", "oidc login succeeded", map[string]any{"provider": firstNonEmpty(strings.TrimSpace(loginProvider.Name), loginProvider.ID)})
	}
	return redirectURL, nil
}

func decodeOIDCStatePayload(payload map[string]any) (oidcStatePayload, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return oidcStatePayload{}, fmt.Errorf("encode oidc state: %w", err)
	}
	var statePayload oidcStatePayload
	if err := json.Unmarshal(raw, &statePayload); err != nil {
		return oidcStatePayload{}, fmt.Errorf("decode oidc state: %w", err)
	}
	return statePayload, nil
}

func verifiedOIDCProfile(ctx context.Context, verifier *oidc.IDTokenVerifier, oauthToken *oauth2.Token, expectedNonce, expectedClientID string) (oidcProfile, error) {
	rawIDToken, ok := oauthToken.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return oidcProfile{}, fmt.Errorf("%w: oidc id_token is missing", apperrors.ErrUnauthorized)
	}
	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return oidcProfile{}, fmt.Errorf("verify oidc id_token: %w", err)
	}
	var profile oidcProfile
	if err := idToken.Claims(&profile); err != nil {
		return oidcProfile{}, fmt.Errorf("decode oidc claims: %w", err)
	}
	var rawClaims map[string]any
	if err := idToken.Claims(&rawClaims); err == nil {
		profile.Raw = rawClaims
	}
	// OIDC Core §3.1.3.7: validate azp when multiple audiences exist or azp is present.
	if expectedClientID != "" {
		if (len(idToken.Audience) > 1 && profile.AuthorizedParty == "") ||
			(profile.AuthorizedParty != "" && profile.AuthorizedParty != expectedClientID) {
			return oidcProfile{}, fmt.Errorf("%w: oidc authorized party mismatch", apperrors.ErrUnauthorized)
		}
	}
	if err := validateOIDCNonce(expectedNonce, profile.Nonce); err != nil {
		return oidcProfile{}, err
	}
	return profile, nil
}

func validateOIDCNonce(expected, actual string) error {
	if expected == "" || actual == "" || len(actual) != len(expected) || subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) != 1 {
		return fmt.Errorf("%w: oidc nonce mismatch", apperrors.ErrUnauthorized)
	}
	return nil
}

func enrichOIDCProfile(ctx context.Context, provider *oidc.Provider, oauthToken *oauth2.Token, loginProvider domainsettings.LoginProviderSettings, profile oidcProfile) oidcProfile {
	if profile.Email != "" && profile.Name != "" && !loginProviderNeedsUserInfo(loginProvider) {
		return profile
	}
	userInfo, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(oauthToken))
	if err != nil {
		return profile
	}
	// OIDC Core §5.3.4: UserInfo sub MUST exactly match ID Token sub.
	if strings.TrimSpace(userInfo.Subject) == "" || userInfo.Subject != profile.Sub {
		return profile
	}
	var info oidcProfile
	if err := userInfo.Claims(&info); err == nil {
		if profile.Email == "" && info.Email != "" {
			profile.Email = info.Email
			profile.EmailVerified = info.EmailVerified
		}
		if profile.Name == "" {
			profile.Name = info.Name
		}
		if profile.PreferredUsername == "" {
			profile.PreferredUsername = info.PreferredUsername
		}
	}
	var rawInfo map[string]any
	if err := userInfo.Claims(&rawInfo); err == nil {
		profile.Raw = mergeRawMaps(profile.Raw, rawInfo)
	}
	return profile
}

func (s *Service) storeOIDCExchange(ctx context.Context, result domainidentity.AuthResult) (string, error) {
	exchangeCode := uuid.NewString()
	payload, err := json.Marshal(oidcExchangePayload{Result: result})
	if err != nil {
		return "", fmt.Errorf("marshal oidc exchange payload: %w", err)
	}
	var payloadMap map[string]any
	if err := json.Unmarshal(payload, &payloadMap); err != nil {
		return "", fmt.Errorf("decode oidc exchange payload: %w", err)
	}
	if err := s.ephemeralTokens.CreateEphemeralToken(ctx, domainidentity.EphemeralToken{
		Token:     exchangeCode,
		Kind:      oidcExchangeKind,
		Payload:   payloadMap,
		ExpiresAt: time.Now().UTC().Add(2 * time.Minute),
	}); err != nil {
		return "", fmt.Errorf("store oidc exchange payload: %w", err)
	}
	return exchangeCode, nil
}

func (s *Service) ConsumeOIDCExchange(ctx context.Context, code string) (domainidentity.AuthResult, error) {
	if strings.TrimSpace(code) == "" {
		return domainidentity.AuthResult{}, fmt.Errorf("%w: exchange code is required", apperrors.ErrInvalidArgument)
	}
	token, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, code, oidcExchangeKind)
	if err != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("%w: exchange code expired", apperrors.ErrUnauthorized)
	}
	var payload oidcExchangePayload
	if rawPayload, marshalErr := json.Marshal(token.Payload); marshalErr != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("encode oidc exchange payload: %w", marshalErr)
	} else if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("decode oidc exchange payload: %w", err)
	}
	return payload.Result, nil
}

func (s *Service) loginProviders(ctx context.Context) ([]domainsettings.LoginProviderSettings, string, error) {
	if s.settings != nil {
		return s.settings.ResolveLoginProviders(ctx)
	}
	return nil, "", nil
}

func (s *Service) resolveLoginProvider(ctx context.Context, providerID string) (domainsettings.LoginProviderSettings, error) {
	if s.settings != nil {
		return s.settings.ResolveLoginProvider(ctx, providerID)
	}
	return domainsettings.LoginProviderSettings{}, fmt.Errorf("%w: login provider not found", apperrors.ErrNotFound)
}

func (s *Service) HandleProviderCallback(ctx context.Context, providerID, state, code string) (string, error) {
	provider, err := s.resolveLoginProvider(ctx, providerID)
	if err != nil {
		return "", err
	}
	switch provider.Type {
	case "oidc":
		return s.handleOIDCCallback(ctx, provider.ID, state, code)
	case "oauth2", "feishu", "dingtalk", "wecom":
		return s.handleOAuth2Callback(ctx, provider, state, code)
	case "saml":
		return "", fmt.Errorf("%w: saml login runtime is not enabled", apperrors.ErrInvalidArgument)
	default:
		return "", fmt.Errorf("%w: unsupported login provider type %s", apperrors.ErrInvalidArgument, provider.Type)
	}
}

func (s *Service) issueAuthResult(ctx context.Context, principal domainidentity.Principal, providerType string) (domainidentity.AuthResult, error) {
	return s.issueAuthResultWithMetadata(ctx, principal, providerType, nil)
}

func (s *Service) issueAuthResultWithMetadata(ctx context.Context, principal domainidentity.Principal, providerType string, extraMetadata map[string]any) (domainidentity.AuthResult, error) {
	return s.issueAuthResultAt(ctx, principal, providerType, extraMetadata, time.Now().UTC())
}

func (s *Service) issueAuthResultAt(ctx context.Context, principal domainidentity.Principal, providerType string, extraMetadata map[string]any, authenticatedAt time.Time) (domainidentity.AuthResult, error) {
	meta := requestctx.FromContext(ctx)
	authzState, err := s.requireActiveAuthzState(ctx, principal.UserID)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	principal, err = s.loadPrincipal(ctx, principal.UserID)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	sessionID := uuid.NewString()
	refreshID := uuid.NewString()
	accessToken, accessClaims, err := s.signAccessToken(principal, sessionID, authzState.AuthzVersion)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	refreshToken, refreshClaims, err := s.signRefreshToken(principal.UserID, sessionID, refreshID)
	if err != nil {
		return domainidentity.AuthResult{}, err
	}
	now := time.Now().UTC()
	sessionMeta := map[string]any{
		"roles":     principal.Roles,
		"source":    meta.Source,
		"sourceIp":  meta.SourceIP,
		"userAgent": meta.UserAgent,
	}
	for k, v := range extraMetadata {
		sessionMeta[k] = v
	}
	session := domainidentity.Session{
		ID:              sessionID,
		UserID:          principal.UserID,
		RefreshTokenID:  refreshID,
		ProviderType:    providerType,
		Status:          "active",
		ExpiresAt:       refreshClaims.ExpiresAt.Time,
		AuthenticatedAt: authenticatedAt,
		LastSeenAt:      now,
		AuthzVersion:    authzState.AuthzVersion,
		Metadata:        sessionMeta,
	}
	if err := s.sessions.CreateSession(ctx, session); err != nil {
		return domainidentity.AuthResult{}, fmt.Errorf("create session: %w", err)
	}
	return domainidentity.AuthResult{
		User: principal,
		Tokens: domainidentity.TokenSet{
			SessionID:    session.ID,
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(time.Until(accessClaims.ExpiresAt.Time).Seconds()),
			ExpiresAt:    accessClaims.ExpiresAt.Time,
		},
	}, nil
}

func (s *Service) loadPrincipal(ctx context.Context, userID string) (domainidentity.Principal, error) {
	user, err := s.accounts.GetByID(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	return s.principalForUser(ctx, user)
}

func (s *Service) principalForUser(ctx context.Context, user domainidentity.User) (domainidentity.Principal, error) {
	userID := user.ID
	roles, err := s.authorization.ListRoles(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user roles: %w", err)
	}
	teams, err := s.authorization.ListTeams(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user teams: %w", err)
	}
	projects, err := s.authorization.ListProjects(ctx, userID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("list user projects: %w", err)
	}
	userName := strings.TrimSpace(user.DisplayName)
	if userName == "" {
		userName = user.Username
	}
	return domainidentity.Principal{
		UserID:    user.ID,
		UserName:  userName,
		Email:     user.Email,
		AvatarURL: stringPreference(user.Preferences, avatarURLPreferenceKey),
		AvatarFit: avatarFitPreference(user.Preferences),
		Roles:     roles,
		Teams:     teams,
		Projects:  projects,
		Tags:      append([]string(nil), user.Tags...),
	}, nil
}

func (s *Service) requireActiveAuthzState(ctx context.Context, userID string) (domainidentity.AuthzState, error) {
	state, err := s.authorization.GetAuthzState(ctx, userID)
	if err != nil {
		return domainidentity.AuthzState{}, fmt.Errorf("%w: user not found", apperrors.ErrUnauthorized)
	}
	if strings.TrimSpace(state.Status) != "active" {
		return domainidentity.AuthzState{}, fmt.Errorf("%w: account is not active", apperrors.ErrUnauthorized)
	}
	if state.AuthzVersion < 1 {
		state.AuthzVersion = 1
	}
	return state, nil
}

func (s *Service) reconcileOIDCUser(ctx context.Context, profile oidcProfile, provider domainsettings.LoginProviderSettings) (domainidentity.Principal, error) {
	if profile.Sub == "" {
		return domainidentity.Principal{}, fmt.Errorf("%w: oidc subject is missing", apperrors.ErrUnauthorized)
	}
	profile = normalizeOIDCProfile(profile, provider)
	providerID := firstNonEmpty(strings.TrimSpace(provider.ID), strings.TrimSpace(provider.Name))
	user, err := s.resolveFederatedAccount(ctx, provider, federatedAccountCandidate{
		ProviderType:      "oidc",
		ProviderID:        providerID,
		Subject:           profile.Sub,
		Email:             profile.Email,
		EmailVerified:     profile.EmailVerified,
		DisplayName:       profile.Name,
		PreferredUsername: profile.PreferredUsername,
	})
	if err != nil {
		return domainidentity.Principal{}, err
	}

	if err := s.upsertOIDCIdentity(ctx, user.ID, providerID, profile); err != nil {
		return domainidentity.Principal{}, fmt.Errorf("upsert oidc identity: %w", err)
	}

	roles, err := s.authorization.ListRoles(ctx, user.ID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("load oidc user roles: %w", err)
	}
	if len(roles) == 0 && len(provider.DefaultRoles) > 0 && !provider.SyncRolesOnLogin {
		if err := s.roleBindings.ReplaceRoleBindings(ctx, user.ID, provider.DefaultRoles); err != nil {
			return domainidentity.Principal{}, fmt.Errorf("assign default oidc roles: %w", err)
		}
	}
	if err := s.syncLoginProviderBindings(ctx, user.ID, provider, profile.Raw); err != nil {
		return domainidentity.Principal{}, err
	}
	return s.loadPrincipal(ctx, user.ID)
}

func normalizeOIDCProfile(profile oidcProfile, provider domainsettings.LoginProviderSettings) oidcProfile {
	if profile.Email == "" {
		providerSlug := firstNonEmpty(strings.TrimSpace(provider.Name), strings.TrimSpace(provider.ID), "oidc")
		profile.Email = fmt.Sprintf("%s@%s.oidc.local", profile.Sub, strings.ReplaceAll(providerSlug, " ", "-"))
	}
	if profile.Name == "" {
		profile.Name = firstNonEmpty(profile.PreferredUsername, profile.Email, profile.Sub)
	}
	return profile
}

func (s *Service) upsertOIDCIdentity(ctx context.Context, userID, providerID string, profile oidcProfile) error {
	return s.identities.UpsertOIDCIdentity(ctx, domainidentity.OIDCIdentity{
		ID:             uuid.NewString(),
		UserID:         userID,
		ProviderType:   "oidc",
		ProviderID:     providerID,
		ProviderUserID: profile.Sub,
		Profile:        loginProfilePayload(profile.Raw, profile.Email, profile.Name),
		LastLoginAt:    time.Now().UTC(),
	})
}

func (s *Service) linkOIDCIdentity(ctx context.Context, userID string, provider domainsettings.LoginProviderSettings, profile oidcProfile) error {
	if strings.TrimSpace(profile.Sub) == "" {
		return fmt.Errorf("%w: oidc subject is missing", apperrors.ErrUnauthorized)
	}
	if err := s.ensureIdentityCanLink(ctx, userID, "oidc", provider.ID, profile.Sub); err != nil {
		return err
	}
	if err := s.upsertOIDCIdentity(ctx, userID, provider.ID, profile); err != nil {
		return fmt.Errorf("link oidc identity: %w", err)
	}
	return nil
}

func (s *Service) linkExternalIdentity(ctx context.Context, userID string, provider domainsettings.LoginProviderSettings, profile genericProfile) error {
	if strings.TrimSpace(profile.ID) == "" {
		return fmt.Errorf("%w: external subject is missing", apperrors.ErrUnauthorized)
	}
	if err := s.ensureIdentityCanLink(ctx, userID, provider.Type, provider.ID, profile.ID); err != nil {
		return err
	}
	if err := s.identities.UpsertOIDCIdentity(ctx, domainidentity.OIDCIdentity{
		ID: uuid.NewString(), UserID: userID, ProviderType: provider.Type, ProviderID: provider.ID,
		ProviderUserID: profile.ID, Profile: profile.Raw, LastLoginAt: time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("link external identity: %w", err)
	}
	return nil
}

func (s *Service) ensureIdentityCanLink(ctx context.Context, userID, providerType, providerID, providerUserID string) error {
	identity, err := s.identities.FindIdentity(ctx, providerType, providerID, providerUserID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find external identity: %w", err)
	}
	if identity.UserID != userID {
		return fmt.Errorf("%w: external identity is already linked to another account", apperrors.ErrConflict)
	}
	return nil
}

func linkedIdentityRedirect(returnTo, providerID string) (string, error) {
	if strings.TrimSpace(returnTo) == "" {
		returnTo = "/portal/profile"
	}
	return addQueryValue(returnTo, "linked", providerID)
}

func (s *Service) reconcileExternalUser(ctx context.Context, provider domainsettings.LoginProviderSettings, profile genericProfile) (domainidentity.Principal, error) {
	if strings.TrimSpace(profile.ID) == "" {
		return domainidentity.Principal{}, fmt.Errorf("%w: external subject is missing", apperrors.ErrUnauthorized)
	}
	if profile.Email == "" {
		profile.Email = fmt.Sprintf("%s@%s.login.local", profile.ID, strings.ReplaceAll(provider.ID, " ", "-"))
	}
	if profile.Name == "" {
		profile.Name = firstNonEmpty(profile.Email, profile.ID)
	}
	user, err := s.resolveFederatedAccount(ctx, provider, federatedAccountCandidate{
		ProviderType:      provider.Type,
		ProviderID:        provider.ID,
		Subject:           profile.ID,
		Email:             profile.Email,
		EmailVerified:     extractBoolClaim(profile.Raw, "email_verified") && strings.EqualFold(profile.Email, nestedString(profile.Raw, "email")),
		DisplayName:       profile.Name,
		PreferredUsername: strings.TrimSpace(profile.ID),
	})
	if err != nil {
		return domainidentity.Principal{}, err
	}

	if err := s.identities.UpsertOIDCIdentity(ctx, domainidentity.OIDCIdentity{
		ID:             uuid.NewString(),
		UserID:         user.ID,
		ProviderType:   provider.Type,
		ProviderID:     provider.ID,
		ProviderUserID: profile.ID,
		Profile:        profile.Raw,
		LastLoginAt:    time.Now().UTC(),
	}); err != nil {
		return domainidentity.Principal{}, fmt.Errorf("upsert external login identity: %w", err)
	}
	if err := s.syncExternalUserProfile(ctx, &user, profile); err != nil {
		return domainidentity.Principal{}, err
	}

	roles, err := s.authorization.ListRoles(ctx, user.ID)
	if err != nil {
		return domainidentity.Principal{}, fmt.Errorf("load external user roles: %w", err)
	}
	if len(roles) == 0 && len(provider.DefaultRoles) > 0 && !provider.SyncRolesOnLogin {
		if err := s.roleBindings.ReplaceRoleBindings(ctx, user.ID, provider.DefaultRoles); err != nil {
			return domainidentity.Principal{}, fmt.Errorf("assign default external login roles: %w", err)
		}
	}
	if err := s.syncLoginProviderBindings(ctx, user.ID, provider, profile.Raw); err != nil {
		return domainidentity.Principal{}, err
	}
	return s.loadPrincipal(ctx, user.ID)
}

func (s *Service) oidcRuntimeWithProvider(ctx context.Context, item domainsettings.LoginProviderSettings) (*oidc.Provider, *oidc.IDTokenVerifier, *oauth2.Config, error) {
	if !item.Enabled {
		return nil, nil, nil, fmt.Errorf("%w: oidc is disabled", apperrors.ErrNotFound)
	}
	cacheKey := item.ID + "|" + strings.TrimSpace(item.Issuer)
	now := time.Now().UTC()
	provider, ok := s.providerCache.get(cacheKey, now)
	if !ok {
		var err error
		provider, err = oidc.NewProvider(s.withOAuthHTTPClient(ctx), item.Issuer)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("build oidc provider: %w", err)
		}
		s.providerCache.set(cacheKey, provider, now)
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: item.ClientID})
	oauthConfig := &oauth2.Config{
		ClientID:     item.ClientID,
		ClientSecret: item.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  item.RedirectURL,
		Scopes:       append([]string(nil), item.Scopes...),
	}
	return provider, verifier, oauthConfig, nil
}

func (s *Service) authConfig() appconfig.Auth {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

func (s *Service) RuntimeAuthConfig() appconfig.Auth {
	return s.authConfig()
}

func (s *Service) UpdateRuntimeAuthConfig(sliderEnabled, autoRedirectSingleProvider bool, jwtAccessTTL, jwtRefreshTTL time.Duration, cli appconfig.CLIAuth) error {
	cli = cli.WithDefaults()
	if err := cli.Validate(); err != nil {
		return err
	}
	if jwtAccessTTL < time.Minute || jwtRefreshTTL < jwtAccessTTL {
		return fmt.Errorf("jwt refresh TTL must be at least equal to access TTL")
	}
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	s.cfg.LoginVerification.SliderEnabled = sliderEnabled
	s.cfg.Login.AutoRedirectSingleProvider = autoRedirectSingleProvider
	s.cfg.JWT.AccessTTL = jwtAccessTTL
	s.cfg.JWT.RefreshTTL = jwtRefreshTTL
	s.cfg.CLI = cli
	return nil
}

func (s *Service) signAccessToken(principal domainidentity.Principal, sessionID string, authzVersion int64) (string, *tokenClaims, error) {
	return s.signSessionAccessToken(principal, sessionID, authzVersion, s.authConfig().JWT.AccessTTL, "access")
}

func (s *Service) signSessionAccessToken(principal domainidentity.Principal, sessionID string, authzVersion int64, ttl time.Duration, tokenType string) (string, *tokenClaims, error) {
	if authzVersion < 1 {
		return "", nil, fmt.Errorf("%w: invalid authorization version", apperrors.ErrUnauthorized)
	}
	cfg := s.authConfig()
	now := time.Now().UTC()
	claims := &tokenClaims{
		AuthzVersion: &authzVersion,
		TokenType:    tokenType,
		SessionID:    sessionID,
		UserName:     principal.UserName,
		Email:        principal.Email,
		Roles:        append([]string(nil), principal.Roles...),
		Teams:        append([]string(nil), principal.Teams...),
		Projects:     append([]string(nil), principal.Projects...),
		Tags:         append([]string(nil), principal.Tags...),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    cfg.JWT.Issuer,
			Subject:   principal.UserID,
			ID:        uuid.NewString(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	signingKeys, err := s.jwtKeyring()
	if err != nil {
		return "", nil, fmt.Errorf("build jwt signing keyring: %w", err)
	}
	active := signingKeys.Active()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = active.ID()
	signed, err := token.SignedString([]byte(active.Secret()))
	if err != nil {
		return "", nil, fmt.Errorf("sign access token: %w", err)
	}
	return signed, claims, nil
}

func (s *Service) signRefreshToken(userID, sessionID, refreshID string) (string, *tokenClaims, error) {
	cfg := s.authConfig()
	now := time.Now().UTC()
	claims := &tokenClaims{
		TokenType: "refresh",
		SessionID: sessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    cfg.JWT.Issuer,
			Subject:   userID,
			ID:        refreshID,
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(cfg.JWT.RefreshTTL)),
		},
	}
	signingKeys, err := s.jwtKeyring()
	if err != nil {
		return "", nil, fmt.Errorf("build jwt signing keyring: %w", err)
	}
	active := signingKeys.Active()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = active.ID()
	signed, err := token.SignedString([]byte(active.Secret()))
	if err != nil {
		return "", nil, fmt.Errorf("sign refresh token: %w", err)
	}
	return signed, claims, nil
}

func (s *Service) parseToken(tokenString, expectedType string) (*tokenClaims, error) {
	tokenString = strings.TrimSpace(strings.TrimPrefix(tokenString, "Bearer "))
	if tokenString == "" {
		return nil, fmt.Errorf("%w: token is required", apperrors.ErrUnauthorized)
	}
	keys, err := s.jwtVerificationCandidates(tokenString)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid token", apperrors.ErrUnauthorized)
	}
	for _, key := range keys {
		claims := &tokenClaims{}
		token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
			}
			return []byte(key.Secret()), nil
		})
		if err == nil && token.Valid {
			if claims.TokenType != expectedType && (expectedType != "access" || claims.TokenType != "cli_access") {
				return nil, fmt.Errorf("%w: unexpected token type", apperrors.ErrUnauthorized)
			}
			return claims, nil
		}
	}
	return nil, fmt.Errorf("%w: invalid token", apperrors.ErrUnauthorized)
}

func (s *Service) jwtKeyring() (keyring.Ring, error) {
	cfg := s.authConfig()
	if cfg.JWT.Keys.Active().ID() != "" {
		return cfg.JWT.Keys, nil
	}
	legacy, err := keyring.NewKey(
		"legacy-config-key",
		cfg.JWT.Secret,
		time.Unix(0, 0).UTC(),
		nil,
	)
	if err != nil {
		return keyring.Ring{}, err
	}
	return keyring.New(legacy, nil)
}

func (s *Service) jwtVerificationCandidates(tokenString string) ([]keyring.Key, error) {
	ring, err := s.jwtKeyring()
	if err != nil {
		return nil, err
	}
	unverified, _, err := jwt.NewParser().ParseUnverified(tokenString, &tokenClaims{})
	if err != nil {
		return nil, err
	}
	kid, _ := unverified.Header["kid"].(string)
	if strings.TrimSpace(kid) == "" {
		return ring.ValidKeys(time.Now().UTC()), nil
	}
	key, ok := ring.Find(kid, time.Now().UTC())
	if !ok {
		return nil, errors.New("jwt key id is unknown or expired")
	}
	return []keyring.Key{key}, nil
}

func (s *Service) recordAudit(ctx context.Context, principal domainidentity.Principal, action, result, summary string, metadata map[string]any) error {
	if s.audit == nil {
		return nil
	}
	meta := requestctx.FromContext(ctx)
	if metadata == nil {
		metadata = map[string]any{}
	}
	return s.audit.Record(ctx, domainaudit.Entry{
		ActorID:       principal.UserID,
		ActorName:     principal.UserName,
		Roles:         principal.Roles,
		Teams:         principal.Teams,
		Action:        action,
		Result:        result,
		Summary:       summary,
		RequestPath:   meta.Path,
		RequestMethod: meta.Method,
		RequestID:     meta.RequestID,
		SourceIP:      meta.SourceIP,
		Metadata:      metadata,
	})
}

func normalizeUsername(value string) string {
	candidate := strings.ToLower(strings.TrimSpace(value))
	candidate = strings.ReplaceAll(candidate, "@", ".")
	candidate = usernameSanitizer.ReplaceAllString(candidate, "-")
	candidate = strings.Trim(candidate, "-.")
	if candidate == "" {
		return fmt.Sprintf("user-%s", strings.ToLower(uuid.NewString()[:8]))
	}
	return candidate
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func stringPreference(preferences map[string]any, key string) string {
	if preferences == nil {
		return ""
	}
	value, ok := preferences[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

func avatarFitPreference(preferences map[string]any) string {
	value, err := normalizeAvatarFit(stringPreference(preferences, avatarFitPreferenceKey))
	if err != nil {
		return defaultAvatarFit
	}
	return value
}

func normalizeAvatarFit(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return defaultAvatarFit, nil
	}
	switch value {
	case "cover", "contain", "fill":
		return value, nil
	default:
		return "", fmt.Errorf("%w: avatar fit is invalid", apperrors.ErrInvalidArgument)
	}
}

func normalizeAvatarURL(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len(value) > maxAvatarURLLength {
		return "", fmt.Errorf("%w: avatar image is too large", apperrors.ErrInvalidArgument)
	}
	lower := strings.ToLower(value)
	if strings.HasPrefix(lower, "data:image/") {
		if !strings.Contains(lower, ";base64,") {
			return "", fmt.Errorf("%w: avatar data url must be base64 image data", apperrors.ErrInvalidArgument)
		}
		return value, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("%w: avatar url is invalid", apperrors.ErrInvalidArgument)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("%w: avatar url must use http or https", apperrors.ErrInvalidArgument)
	}
	return value, nil
}

func clonePreferences(preferences map[string]any) map[string]any {
	out := make(map[string]any, len(preferences))
	for key, value := range preferences {
		out[key] = value
	}
	return out
}

func addQueryValue(rawURL, key, value string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse redirect url: %w", err)
	}
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func addReturnToQuery(rawURL, returnTo string) (string, error) {
	returnTo, err := normalizeLocalReturnTo(returnTo)
	if err != nil {
		return "", err
	}
	if returnTo == "" {
		return rawURL, nil
	}
	return addQueryValue(rawURL, "return_to", returnTo)
}

func loginStatePayload(payload map[string]any, returnTo string, desktop *desktopAuthCompletion) map[string]any {
	if returnTo != "" {
		payload["returnTo"] = returnTo
	}
	return addDesktopCompletion(payload, desktop)
}

func stateReturnTo(payload map[string]any) (string, error) {
	returnTo, _ := payload["returnTo"].(string)
	return normalizeLocalReturnTo(returnTo)
}

func normalizeLocalReturnTo(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if value != strings.TrimSpace(value) ||
		hasControlCharacter(value) ||
		strings.Contains(value, "\\") ||
		!strings.HasPrefix(value, "/") ||
		strings.HasPrefix(value, "//") {
		return "", fmt.Errorf("%w: return_to must be a local absolute path", apperrors.ErrInvalidArgument)
	}

	parsed, err := url.Parse(value)
	if err != nil {
		return "", fmt.Errorf("%w: return_to must be a local absolute path", apperrors.ErrInvalidArgument)
	}
	decodedQuery, queryErr := url.QueryUnescape(parsed.RawQuery)
	if queryErr != nil ||
		parsed.IsAbs() ||
		parsed.Host != "" ||
		parsed.Path == "" ||
		!strings.HasPrefix(parsed.Path, "/") ||
		strings.HasPrefix(parsed.Path, "//") ||
		strings.Contains(parsed.Path, "\\") ||
		hasControlCharacter(parsed.Path) ||
		hasControlCharacter(decodedQuery) ||
		hasControlCharacter(parsed.Fragment) {
		return "", fmt.Errorf("%w: return_to must be a local absolute path", apperrors.ErrInvalidArgument)
	}
	return parsed.String(), nil
}

func hasControlCharacter(value string) bool {
	for _, item := range value {
		if item < 0x20 || item == 0x7f {
			return true
		}
	}
	return false
}

func oauth2ConfigFromProvider(provider domainsettings.LoginProviderSettings) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     provider.ClientID,
		ClientSecret: provider.ClientSecret,
		RedirectURL:  provider.RedirectURL,
		Scopes:       append([]string(nil), provider.Scopes...),
		Endpoint: oauth2.Endpoint{
			AuthURL:  provider.AuthorizeURL,
			TokenURL: provider.TokenURL,
		},
	}
}

func buildWecomAuthorizeURL(provider domainsettings.LoginProviderSettings, state string) string {
	authorizeURL := strings.TrimSpace(provider.AuthorizeURL)
	if authorizeURL == "" {
		authorizeURL = "https://open.weixin.qq.com/connect/oauth2/authorize"
	}
	parsed, err := url.Parse(authorizeURL)
	if err != nil {
		return authorizeURL
	}
	query := parsed.Query()
	query.Set("appid", provider.ClientID)
	if strings.TrimSpace(provider.AgentID) != "" {
		query.Set("agentid", strings.TrimSpace(provider.AgentID))
	}
	query.Set("redirect_uri", provider.RedirectURL)
	query.Set("response_type", "code")
	query.Set("scope", firstNonEmpty(provider.Scopes...))
	query.Set("state", state)
	parsed.RawQuery = query.Encode()
	value := parsed.String()
	if !strings.Contains(value, "#wechat_redirect") {
		value += "#wechat_redirect"
	}
	return value
}

func (s *Service) exchangeOAuth2Code(ctx context.Context, provider domainsettings.LoginProviderSettings, code, codeVerifier string) (*oauth2.Token, error) {
	switch provider.Type {
	case "wecom":
		corporateToken, err := s.fetchWecomAccessToken(ctx, provider)
		if err != nil {
			return nil, err
		}
		userID, err := s.fetchWecomUserID(ctx, provider, corporateToken, code)
		if err != nil {
			return nil, err
		}
		token := &oauth2.Token{
			AccessToken: corporateToken,
			TokenType:   "Bearer",
			Expiry:      time.Now().UTC().Add(1 * time.Hour),
		}
		return token.WithExtra(map[string]any{
			"user_id": userID,
		}), nil
	case "feishu":
		return s.exchangeFeishuCode(ctx, provider, code)
	case "dingtalk":
		return s.exchangeDingTalkCode(ctx, provider, code)
	}
	oauthConfig := oauth2ConfigFromProvider(provider)
	opts := make([]oauth2.AuthCodeOption, 0, 1)
	if strings.TrimSpace(codeVerifier) != "" {
		opts = append(opts, oauth2.VerifierOption(strings.TrimSpace(codeVerifier)))
	}
	return oauthConfig.Exchange(s.withOAuthHTTPClient(ctx), code, opts...)
}

func (s *Service) exchangeFeishuCode(ctx context.Context, provider domainsettings.LoginProviderSettings, code string) (*oauth2.Token, error) {
	payload := map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"client_id":     provider.ClientID,
		"client_secret": provider.ClientSecret,
		"redirect_uri":  provider.RedirectURL,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.TokenURL, strings.NewReader(string(encoded)))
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
		return nil, fmt.Errorf("provider returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var token accessTokenEnvelope
	if err := readBoundedJSON(resp.Body, &token); err != nil {
		return nil, err
	}
	if token.Code != 0 {
		return nil, fmt.Errorf("feishu token failed: code=%d message=%s", token.Code, token.Message)
	}
	accessToken := firstNonEmpty(token.AccessToken, token.Data.AccessToken)
	if accessToken == "" {
		return nil, fmt.Errorf("provider response missing access_token")
	}
	tokenValue := &oauth2.Token{
		AccessToken: accessToken,
		TokenType:   firstNonEmpty(token.TokenType, "Bearer"),
		Expiry:      time.Now().UTC().Add(time.Duration(token.ExpiresIn) * time.Second),
	}
	return tokenValue.WithExtra(map[string]any{
		"open_id":  firstNonEmpty(token.OpenID, token.Data.OpenID),
		"union_id": firstNonEmpty(token.UnionID, token.Data.UnionID),
	}), nil
}

func (s *Service) fetchWecomAccessToken(ctx context.Context, provider domainsettings.LoginProviderSettings) (string, error) {
	cacheKey := "wecom:" + provider.ID + ":" + provider.ClientID
	now := time.Now().UTC()
	if cached, ok := s.appTokens.get(cacheKey, now); ok {
		return cached, nil
	}
	parsed, err := url.Parse(provider.TokenURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("corpid", provider.ClientID)
	query.Set("corpsecret", provider.ClientSecret)
	parsed.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := s.oauthHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("provider returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var token accessTokenEnvelope
	if err := readBoundedJSON(resp.Body, &token); err != nil {
		return "", err
	}
	if token.ErrCode != 0 {
		return "", fmt.Errorf("provider returned errcode=%d errmsg=%s", token.ErrCode, token.ErrMsg)
	}
	if strings.TrimSpace(token.AccessToken) == "" {
		return "", fmt.Errorf("provider response missing access_token")
	}
	ttl := time.Duration(token.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	s.appTokens.set(cacheKey, strings.TrimSpace(token.AccessToken), ttl, now)
	return strings.TrimSpace(token.AccessToken), nil
}

func (s *Service) fetchWecomUserID(ctx context.Context, provider domainsettings.LoginProviderSettings, accessToken, code string) (string, error) {
	parsed, err := url.Parse(provider.UserInfoURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("access_token", accessToken)
	query.Set("code", code)
	parsed.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := s.oauthHTTPClient().Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("provider returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var payload map[string]any
	if err := readBoundedJSON(resp.Body, &payload); err != nil {
		return "", err
	}
	if errCode, ok := payload["errcode"].(float64); ok && int(errCode) != 0 {
		return "", fmt.Errorf("provider returned errcode=%d errmsg=%s", int(errCode), strings.TrimSpace(fmt.Sprint(payload["errmsg"])))
	}
	userID := firstNonEmpty(nestedString(payload, "UserId"), nestedString(payload, "OpenId"))
	if userID == "" {
		return "", fmt.Errorf("provider response missing UserId")
	}
	return userID, nil
}

func (s *Service) handleOAuth2Callback(ctx context.Context, provider domainsettings.LoginProviderSettings, state, code string) (string, error) {
	if strings.TrimSpace(state) == "" || strings.TrimSpace(code) == "" {
		return "", fmt.Errorf("%w: missing oauth2 callback parameters", apperrors.ErrInvalidArgument)
	}
	stateToken, err := s.ephemeralTokens.ConsumeEphemeralToken(ctx, state, oauthStateKind)
	if err != nil {
		return "", fmt.Errorf("%w: oauth state missing or expired", apperrors.ErrUnauthorized)
	}
	if err := verifyFederationTxBinding(ctx, stateToken.Payload); err != nil {
		return "", err
	}
	if payloadProviderID, _ := stateToken.Payload["providerId"].(string); payloadProviderID != "" && payloadProviderID != provider.ID {
		return "", fmt.Errorf("%w: oauth provider mismatch", apperrors.ErrUnauthorized)
	}
	linkUserID, _ := stateToken.Payload["linkUserId"].(string)
	if err := verifyAccountLinkActor(ctx, stateToken.Payload, linkUserID); err != nil {
		return "", err
	}
	completion, err := desktopCompletionFromState(stateToken.Payload)
	if err != nil {
		return "", err
	}
	codeVerifier, _ := stateToken.Payload["codeVerifier"].(string)
	oauthToken, err := s.exchangeOAuth2Code(ctx, provider, code, codeVerifier)
	if err != nil {
		return "", fmt.Errorf("exchange oauth2 code: %w", err)
	}
	profile, err := s.fetchOAuth2Profile(ctx, provider, oauthToken)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(linkUserID) != "" {
		if err := s.linkExternalIdentity(ctx, linkUserID, provider, profile); err != nil {
			return "", err
		}
		return linkedIdentityRedirect(completion.ReturnTo, provider.ID)
	}
	principal, err := s.reconcileExternalUser(ctx, provider, profile)
	if err != nil {
		return "", err
	}
	redirectURL, desktop, err := s.completeFederatedLogin(ctx, principal, provider, completion)
	if err != nil {
		return "", err
	}
	if !desktop {
		_ = s.recordAudit(ctx, principal, "login", "success", "oauth2 login succeeded", map[string]any{"provider": provider.ID, "providerType": provider.Type})
	}
	return redirectURL, nil
}

func (s *Service) fetchOAuth2Profile(ctx context.Context, provider domainsettings.LoginProviderSettings, oauthToken *oauth2.Token) (genericProfile, error) {
	profileURL := firstNonEmpty(provider.UserInfoURL, provider.ProfileURL)
	if strings.TrimSpace(profileURL) == "" {
		return genericProfile{}, fmt.Errorf("%w: oauth2 user info url is required", apperrors.ErrInvalidArgument)
	}
	if provider.Type == "wecom" {
		return s.fetchWecomProfile(ctx, provider, oauthToken)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileURL, nil)
	if err != nil {
		return genericProfile{}, err
	}
	if provider.Type == "dingtalk" {
		req.Header.Set("x-acs-dingtalk-access-token", oauthToken.AccessToken)
	} else {
		req.Header.Set("Authorization", "Bearer "+oauthToken.AccessToken)
	}
	httpClient := s.oauthHTTPClient()
	resp, err := httpClient.Do(req)
	if err != nil {
		return genericProfile{}, fmt.Errorf("request oauth2 user info: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return genericProfile{}, fmt.Errorf("oauth2 user info returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var raw map[string]any
	if err := readBoundedJSON(resp.Body, &raw); err != nil {
		return genericProfile{}, fmt.Errorf("decode oauth2 user info: %w", err)
	}
	if provider.Type == "feishu" {
		if codeVal, ok := raw["code"].(float64); ok && int(codeVal) != 0 {
			return genericProfile{}, fmt.Errorf("feishu user info failed: code=%d msg=%s", int(codeVal), strings.TrimSpace(fmt.Sprint(raw["msg"])))
		}
		if data, ok := raw["data"].(map[string]any); ok {
			raw = data
		}
		if provider.SyncOrgsOnLogin && strings.TrimSpace(provider.OrganizationField) != "" {
			raw, err = s.enrichFeishuOrganizationProfile(ctx, httpClient, provider, raw)
			if err != nil {
				return genericProfile{}, err
			}
		}
	}
	return buildGenericProfile(provider, oauthToken, raw), nil
}

func buildGenericProfile(provider domainsettings.LoginProviderSettings, oauthToken *oauth2.Token, raw map[string]any) genericProfile {
	id := nestedString(raw, provider.UserIDField)
	if id == "" && provider.Type == "feishu" {
		id = firstNonEmpty(
			nestedString(raw, "open_id"),
			nestedString(raw, "union_id"),
			nestedString(map[string]any{"open_id": oauthToken.Extra("open_id")}, "open_id"),
			nestedString(map[string]any{"union_id": oauthToken.Extra("union_id")}, "union_id"),
		)
	}
	if id == "" && provider.Type == "dingtalk" {
		id = firstNonEmpty(
			nestedString(raw, "unionId"),
			nestedString(raw, "openId"),
			nestedString(raw, "unionid"),
			nestedString(raw, "openid"),
		)
	}
	if id == "" {
		id = nestedString(raw, "sub")
	}
	name := nestedString(raw, provider.UserNameField)
	if name == "" {
		name = firstNonEmpty(nestedString(raw, "name"), nestedString(raw, "nick"), nestedString(raw, "preferred_username"))
	}
	email := nestedString(raw, provider.EmailField)
	if email == "" {
		email = firstNonEmpty(nestedString(raw, "email"), nestedString(raw, "enterprise_email"))
	}
	return genericProfile{
		ID:        id,
		Email:     email,
		Name:      name,
		Phone:     nestedString(raw, provider.PhoneField),
		AvatarURL: nestedString(raw, provider.AvatarField),
		Raw:       raw,
		Provider:  provider.ID,
	}
}

func (s *Service) enrichFeishuOrganizationProfile(ctx context.Context, httpClient *http.Client, provider domainsettings.LoginProviderSettings, raw map[string]any) (map[string]any, error) {
	openID := strings.TrimSpace(nestedString(raw, "open_id"))
	if openID == "" {
		return nil, fmt.Errorf("fetch Feishu organization profile: open_id is missing")
	}
	baseURL, err := url.Parse(firstNonEmpty(provider.UserInfoURL, provider.ProfileURL))
	if err != nil {
		return nil, fmt.Errorf("parse Feishu user info url: %w", err)
	}
	baseURL.Path = "/open-apis/contact/v3/users/" + url.PathEscape(openID)
	query := baseURL.Query()
	query.Set("user_id_type", "open_id")
	query.Set("department_id_type", "open_department_id")
	baseURL.RawQuery = query.Encode()
	tenantToken, err := s.fetchFeishuTenantAccessToken(ctx, httpClient, baseURL, provider)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tenantToken)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request Feishu organization profile: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("Feishu organization profile returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var payload struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			User map[string]any `json:"user"`
		} `json:"data"`
	}
	if err := readBoundedJSON(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("decode Feishu organization profile: %w", err)
	}
	if payload.Code != 0 {
		return nil, fmt.Errorf("Feishu organization profile failed: code=%d message=%q", payload.Code, payload.Msg)
	}
	return mergeRawMaps(raw, payload.Data.User), nil
}

func (s *Service) fetchFeishuTenantAccessToken(ctx context.Context, httpClient *http.Client, baseURL *url.URL, provider domainsettings.LoginProviderSettings) (string, error) {
	cacheKey := "feishu:" + provider.ID + ":" + provider.ClientID
	now := time.Now().UTC()
	if cached, ok := s.appTokens.get(cacheKey, now); ok {
		return cached, nil
	}
	tokenURL := *baseURL
	tokenURL.Path = "/open-apis/auth/v3/tenant_access_token/internal"
	tokenURL.RawQuery = ""
	payload, err := json.Marshal(map[string]string{"app_id": provider.ClientID, "app_secret": provider.ClientSecret})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL.String(), bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request Feishu tenant access token: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var result struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		Expire            int64  `json:"expire"`
		TenantAccessToken string `json:"tenant_access_token"`
	}
	if err := readBoundedJSON(resp.Body, &result); err != nil {
		return "", fmt.Errorf("decode Feishu tenant access token: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest || result.Code != 0 || strings.TrimSpace(result.TenantAccessToken) == "" {
		return "", fmt.Errorf("Feishu tenant access token failed: code=%d message=%q", result.Code, result.Msg)
	}
	ttl := time.Duration(result.Expire) * time.Second
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	s.appTokens.set(cacheKey, result.TenantAccessToken, ttl, now)
	return result.TenantAccessToken, nil
}

func (s *Service) fetchWecomProfile(ctx context.Context, provider domainsettings.LoginProviderSettings, oauthToken *oauth2.Token) (genericProfile, error) {
	userID := nestedString(map[string]any{"user_id": oauthToken.Extra("user_id")}, "user_id")
	raw := map[string]any{"user_id": userID, "UserId": userID}
	if strings.TrimSpace(provider.ProfileURL) != "" {
		parsed, err := url.Parse(provider.ProfileURL)
		if err != nil {
			return genericProfile{}, err
		}
		query := parsed.Query()
		query.Set("access_token", oauthToken.AccessToken)
		query.Set("userid", userID)
		parsed.RawQuery = query.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
		if err != nil {
			return genericProfile{}, err
		}
		resp, err := s.oauthHTTPClient().Do(req)
		if err != nil {
			return genericProfile{}, fmt.Errorf("request wecom user profile: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode >= http.StatusBadRequest {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			return genericProfile{}, fmt.Errorf("wecom user profile returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
		}
		if err := readBoundedJSON(resp.Body, &raw); err != nil {
			return genericProfile{}, fmt.Errorf("decode wecom user profile: %w", err)
		}
		if errCode, ok := raw["errcode"].(float64); ok && int(errCode) != 0 {
			return genericProfile{}, fmt.Errorf("provider returned errcode=%d errmsg=%s", int(errCode), strings.TrimSpace(fmt.Sprint(raw["errmsg"])))
		}
	}
	return genericProfile{
		ID:        firstNonEmpty(nestedString(raw, provider.UserIDField), userID),
		Name:      firstNonEmpty(nestedString(raw, provider.UserNameField), userID),
		Email:     nestedString(raw, provider.EmailField),
		Phone:     nestedString(raw, provider.PhoneField),
		AvatarURL: nestedString(raw, provider.AvatarField),
		Raw:       raw,
		Provider:  provider.ID,
	}, nil
}

func (s *Service) syncExternalUserProfile(ctx context.Context, user *domainidentity.User, profile genericProfile) error {
	preferences := clonePreferences(user.Preferences)
	changed := false
	// Never overwrite an existing immutable username.
	if strings.TrimSpace(user.Username) == "" {
		if username := strings.TrimSpace(profile.ID); username != "" {
			user.Username = username
			changed = true
		}
	}
	if displayName := strings.TrimSpace(profile.Name); displayName != "" && user.DisplayName != displayName {
		user.DisplayName = displayName
		changed = true
	}
	// Never replace a real email address with a synthetic *.login.local / *.oidc.local address.
	if email := strings.ToLower(strings.TrimSpace(profile.Email)); email != "" && user.Email != email {
		if !isSyntheticFederationEmail(email) || strings.TrimSpace(user.Email) == "" || isSyntheticFederationEmail(user.Email) {
			user.Email = email
			changed = true
		}
	}
	if phone := strings.TrimSpace(profile.Phone); phone != "" && stringPreference(preferences, "phone") != phone {
		preferences["phone"] = phone
		changed = true
	}
	if rawAvatarURL := strings.TrimSpace(profile.AvatarURL); rawAvatarURL != "" {
		avatarURL, err := normalizeAvatarURL(rawAvatarURL)
		if err != nil {
			return fmt.Errorf("normalize external avatar: %w", err)
		}
		if stringPreference(preferences, avatarURLPreferenceKey) != avatarURL {
			preferences[avatarURLPreferenceKey] = avatarURL
			preferences[avatarFitPreferenceKey] = "cover"
			changed = true
		}
	}
	if !changed {
		return nil
	}
	user.Preferences = preferences
	if err := s.accounts.UpsertUser(ctx, *user); err != nil {
		return fmt.Errorf("update external login profile: %w", err)
	}
	return nil
}

func (s *Service) syncLoginProviderBindings(ctx context.Context, userID string, provider domainsettings.LoginProviderSettings, raw map[string]any) error {
	source := strings.TrimSpace(provider.Type)
	providerID := strings.TrimSpace(provider.ID)
	if provider.SyncRolesOnLogin {
		externalRefs := nestedStrings(raw, provider.RoleField)
		externalRoleIDs, err := s.roleBindings.ResolveRoleIDs(ctx, externalRefs)
		if err != nil {
			return fmt.Errorf("resolve external login roles: %w", err)
		}
		allowedExternal := filterAllowedSyncRoleIDs(externalRoleIDs, provider)
		defaultRoleIDs, err := s.roleBindings.ResolveRoleIDs(ctx, provider.DefaultRoles)
		if err != nil {
			return fmt.Errorf("resolve default login roles: %w", err)
		}
		roleIDs := normalizeClaimStrings(append(defaultRoleIDs, allowedExternal...))
		if err := s.roleBindings.SyncExternalRoleBindings(ctx, userID, source, providerID, roleIDs, provider.RoleSyncMode == "replace_external"); err != nil {
			return fmt.Errorf("sync external login roles: %w", err)
		}
	}
	if provider.SyncOrgsOnLogin && strings.TrimSpace(provider.OrganizationField) != "" {
		orgRefs := nestedStrings(raw, provider.OrganizationField)
		teamIDs, err := s.teamBindings.ResolveTeamIDsForExternalRefs(ctx, provider.Type, provider.ID, orgRefs)
		if err != nil {
			return fmt.Errorf("resolve external login organizations: %w", err)
		}
		if err := s.teamBindings.SyncExternalTeamBindings(ctx, userID, source, providerID, teamIDs, provider.OrgSyncMode == "replace_external"); err != nil {
			return fmt.Errorf("sync external login organizations: %w", err)
		}
	}
	return nil
}

func loginProviderNeedsUserInfo(provider domainsettings.LoginProviderSettings) bool {
	return provider.SyncRolesOnLogin && strings.TrimSpace(provider.RoleField) != "" ||
		provider.SyncOrgsOnLogin && strings.TrimSpace(provider.OrganizationField) != ""
}

func loginProfilePayload(raw map[string]any, email, name string) map[string]any {
	payload := mergeRawMaps(nil, raw)
	if payload == nil {
		payload = map[string]any{}
	}
	payload["email"] = email
	payload["name"] = name
	return payload
}

func mergeRawMaps(left, right map[string]any) map[string]any {
	if len(left) == 0 && len(right) == 0 {
		return nil
	}
	merged := make(map[string]any, len(left)+len(right))
	for key, value := range left {
		merged[key] = value
	}
	for key, value := range right {
		merged[key] = value
	}
	return merged
}

func nestedString(raw map[string]any, field string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return ""
	}
	current := any(raw)
	for _, part := range strings.Split(field, ".") {
		record, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current, ok = record[part]
		if !ok {
			return ""
		}
	}
	value := strings.TrimSpace(fmt.Sprint(current))
	if value == "<nil>" {
		return ""
	}
	return value
}

func nestedStrings(raw map[string]any, field string) []string {
	value, ok := nestedValue(raw, field)
	if !ok {
		return []string{}
	}
	return stringValuesFromAny(value)
}

func nestedValue(raw map[string]any, field string) (any, bool) {
	field = strings.TrimSpace(field)
	if field == "" {
		return nil, false
	}
	current := any(raw)
	for _, part := range strings.Split(field, ".") {
		record, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = record[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func stringValuesFromAny(value any) []string {
	switch current := value.(type) {
	case nil:
		return []string{}
	case []string:
		return normalizeClaimStrings(current)
	case []any:
		out := make([]string, 0, len(current))
		for _, item := range current {
			out = append(out, stringValuesFromAny(item)...)
		}
		return normalizeClaimStrings(out)
	case string:
		current = strings.TrimSpace(current)
		if current == "" {
			return []string{}
		}
		parts := []string{current}
		if strings.ContainsAny(current, ",;") {
			parts = strings.FieldsFunc(current, func(r rune) bool {
				return r == ',' || r == ';'
			})
		}
		return normalizeClaimStrings(parts)
	default:
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "<nil>" {
			return []string{}
		}
		return []string{text}
	}
}

func normalizeClaimStrings(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || item == "<nil>" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

func timePointerValue(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return *value
}

func streamTicketRequestTarget(savedPath, requestPath string) string {
	saved, _ := url.Parse(savedPath)
	if saved != nil && !saved.Query().Has("expectedUid") {
		request, err := url.Parse(requestPath)
		if err == nil {
			return normalizeStreamTicketPath(request.Path)
		}
	}
	return requestPath
}

func normalizeStreamTicketPath(value string) string {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Path == "" {
		return ""
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return ""
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if !query.Has("expectedUid") {
		return path
	}
	target := url.Values{}
	for _, key := range []string{"expectedUid", "namespace", "container", "shell"} {
		if values := query[key]; len(values) > 0 {
			if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
				return ""
			}
			target.Set(key, values[0])
		}
	}
	return path + "?" + target.Encode()
}

func isAllowedStreamTicketPath(target string) bool {
	parsed, err := url.Parse(normalizeStreamTicketPath(target))
	if err != nil {
		return false
	}
	for _, pattern := range streamTicketPaths {
		if pattern.MatchString(parsed.Path) {
			return true
		}
	}
	return false
}

const (
	oidcStateKind    = "oidc_state"
	oauthStateKind   = "oauth_state"
	oidcExchangeKind = "oidc_exchange"
	streamTicketKind = "stream_ticket"
)
