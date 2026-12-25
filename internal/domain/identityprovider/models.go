package identityprovider

import (
	"context"
	"time"

	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainportal "github.com/opensoha/soha/internal/domain/providerportal"
)

const (
	ProviderTypeOIDC  = "oidc"
	ProviderTypeProxy = "proxy"
	ProviderTypeSAML  = "saml"

	ProviderStatusEnabled  = "enabled"
	ProviderStatusDisabled = "disabled"

	OIDCClientStatusEnabled    = "enabled"
	OIDCClientStatusDisabled   = "disabled"
	OIDCClientTypePublic       = "public"
	OIDCClientTypeConfidential = "confidential"

	OIDCConsentPolicySkip      = "skip"
	OIDCConsentPolicyFirstTime = "first_time"
	OIDCConsentPolicyAlways    = "always"

	OIDCSigningAlgRS256 = "RS256"
	OIDCSigningAlgES256 = "ES256"

	TokenTypeAccess = "access"
	TokenTypeID     = "id"

	ProxyDecisionAllow            = "allow"
	ProxyDecisionDeny             = "deny"
	ProxyDecisionLogin            = "login"
	ProxyModeForwardAuth          = "forward_auth"
	ProxyModeForwardAuthSingleApp = "forward_auth_single_app"
	ProxyModeForwardAuthDomain    = "forward_auth_domain"
	ProxyModeReverseProxy         = "reverse_proxy"

	OutpostModeEmbedded   = "embedded"
	OutpostModeAgent      = "agent"
	OutpostModeKubernetes = "kubernetes"
	OutpostModeExternal   = "external"
)

type Provider struct {
	ID                      string         `json:"id"`
	ApplicationID           string         `json:"applicationId"`
	Name                    string         `json:"name"`
	Type                    string         `json:"type"`
	Enabled                 bool           `json:"enabled"`
	Config                  map[string]any `json:"config,omitempty"`
	SecretRefs              map[string]any `json:"-"`
	ConfiguredSecretAliases []string       `json:"configuredSecretAliases,omitempty"`
	Status                  string         `json:"status"`
	CreatedBy               string         `json:"createdBy,omitempty"`
	UpdatedBy               string         `json:"updatedBy,omitempty"`
	CreatedAt               time.Time      `json:"createdAt"`
	UpdatedAt               time.Time      `json:"updatedAt"`
}

type ProviderInput struct {
	ApplicationID string         `json:"applicationId"`
	Name          string         `json:"name"`
	Type          string         `json:"type"`
	Enabled       bool           `json:"enabled"`
	Config        map[string]any `json:"config"`
	SecretRefs    map[string]any `json:"secretRefs"`
	Status        string         `json:"status"`
}

type ProviderFilter struct {
	ApplicationID string
	Type          string
	Status        string
	Limit         int
	Offset        int
}

type OIDCClient struct {
	ID                               string    `json:"id"`
	ProviderID                       string    `json:"providerId"`
	ClientID                         string    `json:"clientId"`
	ClientType                       string    `json:"clientType"`
	ClientSecretHash                 string    `json:"-"`
	ClientSecretCiphertext           string    `json:"-"`
	ClientSecretHashAtEncryption     string    `json:"-"`
	ClientSecretAvailable            bool      `json:"clientSecretAvailable"`
	RedirectURIs                     []string  `json:"redirectUris"`
	RedirectURIRegexes               []string  `json:"redirectUriRegexes"`
	PostLogoutRedirectURIs           []string  `json:"postLogoutRedirectUris"`
	AllowedScopes                    []string  `json:"allowedScopes"`
	AllowedGrantTypes                []string  `json:"allowedGrantTypes"`
	RequirePKCE                      bool      `json:"requirePkce"`
	AccessTokenTTLSeconds            int       `json:"accessTokenTtlSeconds"`
	IDTokenTTLSeconds                int       `json:"idTokenTtlSeconds"`
	RefreshTokenTTLSeconds           int       `json:"refreshTokenTtlSeconds"`
	ConsentPolicy                    string    `json:"consentPolicy,omitempty"`
	BackchannelLogoutURI             string    `json:"backchannelLogoutUri,omitempty"`
	BackchannelLogoutSessionRequired bool      `json:"backchannelLogoutSessionRequired"`
	Status                           string    `json:"status"`
	CreatedAt                        time.Time `json:"createdAt"`
	UpdatedAt                        time.Time `json:"updatedAt"`
}

type OIDCClientInput struct {
	ProviderID                       string   `json:"providerId"`
	ClientID                         string   `json:"clientId"`
	ClientType                       string   `json:"clientType"`
	ClientSecret                     string   `json:"clientSecret"`
	RedirectURIs                     []string `json:"redirectUris"`
	RedirectURIRegexes               []string `json:"redirectUriRegexes"`
	PostLogoutRedirectURIs           []string `json:"postLogoutRedirectUris"`
	AllowedScopes                    []string `json:"allowedScopes"`
	AllowedGrantTypes                []string `json:"allowedGrantTypes"`
	RequirePKCE                      *bool    `json:"requirePkce,omitempty"`
	AccessTokenTTLSeconds            int      `json:"accessTokenTtlSeconds"`
	IDTokenTTLSeconds                int      `json:"idTokenTtlSeconds"`
	RefreshTokenTTLSeconds           int      `json:"refreshTokenTtlSeconds"`
	ConsentPolicy                    string   `json:"consentPolicy,omitempty"`
	BackchannelLogoutURI             string   `json:"backchannelLogoutUri,omitempty"`
	BackchannelLogoutSessionRequired bool     `json:"backchannelLogoutSessionRequired"`
	Status                           string   `json:"status"`
}

type OIDCClientCreated struct {
	Client       OIDCClient `json:"client"`
	ClientSecret string     `json:"clientSecret,omitempty"`
}

type OIDCClientSecretReveal struct {
	ClientID     string    `json:"clientId"`
	ClientSecret string    `json:"clientSecret"`
	RevealedAt   time.Time `json:"revealedAt"`
}

type Outpost struct {
	Deployment                  *OutpostDeployment `json:"deployment,omitempty"`
	ID                          string             `json:"id"`
	Name                        string             `json:"name"`
	Mode                        string             `json:"mode"`
	Endpoint                    string             `json:"endpoint,omitempty"`
	ForwardAuthURL              string             `json:"forwardAuthUrl,omitempty"`
	Token                       string             `json:"token,omitempty"`
	TokenHash                   string             `json:"-"`
	ConfigurationVersion        int64              `json:"configurationVersion"`
	AppliedConfigurationVersion int64              `json:"appliedConfigurationVersion"`
	ConfigurationExpiresAt      *time.Time         `json:"configurationExpiresAt,omitempty"`
	RuntimeStatus               string             `json:"runtimeStatus"`
	RuntimeReason               string             `json:"runtimeReason,omitempty"`
	ClaimedAgentID              string             `json:"claimedAgentId,omitempty"`
	ProtocolVersion             string             `json:"protocolVersion,omitempty"`
	RuntimeVersion              string             `json:"runtimeVersion,omitempty"`
	LastHeartbeatAt             *time.Time         `json:"lastHeartbeatAt,omitempty"`
	Metadata                    map[string]any     `json:"metadata,omitempty"`
	CreatedBy                   string             `json:"createdBy,omitempty"`
	UpdatedBy                   string             `json:"updatedBy,omitempty"`
	CreatedAt                   time.Time          `json:"createdAt"`
	UpdatedAt                   time.Time          `json:"updatedAt"`
}

type OutpostDeployment struct {
	ControlPlaneURL string `json:"controlPlaneUrl,omitempty"`
	ProtocolVersion string `json:"protocolVersion"`
	TrustKeyID      string `json:"trustKeyId,omitempty"`
	TrustPublicKey  string `json:"trustPublicKey,omitempty"`
}

type OutpostInput struct {
	Name           string         `json:"name"`
	Mode           string         `json:"mode"`
	Endpoint       string         `json:"endpoint"`
	ForwardAuthURL string         `json:"forwardAuthUrl"`
	Metadata       map[string]any `json:"metadata"`
}

type OutpostFilter struct {
	Mode   string
	Limit  int
	Offset int
}

type OutpostCheckInput struct {
	Token          string `json:"token"`
	SourceIP       string `json:"sourceIp"`
	ProviderID     string `json:"providerId"`
	OriginalURL    string `json:"originalUrl"`
	ForwardedHost  string `json:"forwardedHost"`
	ForwardedProto string `json:"forwardedProto"`
	ForwardedURI   string `json:"forwardedUri"`
	RequestHost    string `json:"requestHost"`
	RequestPath    string `json:"requestPath"`
	Method         string `json:"method"`
	SessionToken   string `json:"sessionToken"`
}

type OutpostEvent struct {
	EventType     string         `json:"eventType"`
	ProviderID    string         `json:"providerId,omitempty"`
	ApplicationID string         `json:"applicationId,omitempty"`
	Result        string         `json:"result,omitempty"`
	Reason        string         `json:"reason,omitempty"`
	OriginalURL   string         `json:"originalUrl,omitempty"`
	SourceIP      string         `json:"sourceIp,omitempty"`
	UserAgent     string         `json:"userAgent,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
	CreatedAt     *time.Time     `json:"createdAt,omitempty"`
}

type OutpostEventsInput struct {
	Token  string         `json:"token"`
	Events []OutpostEvent `json:"events"`
}

type OutpostEventsResult struct {
	Accepted int `json:"accepted"`
}

type SigningKey struct {
	ID                  string         `json:"id"`
	ProviderID          string         `json:"providerId"`
	KeyID               string         `json:"kid"`
	Algorithm           string         `json:"alg"`
	EncryptedPrivateKey string         `json:"-"`
	PublicJWK           map[string]any `json:"publicJwk"`
	Active              bool           `json:"active"`
	CreatedAt           time.Time      `json:"createdAt"`
	RotatedAt           *time.Time     `json:"rotatedAt,omitempty"`
}

const (
	SAMLSigningKeyStageActive   = "active"
	SAMLSigningKeyStageStaged   = "staged"
	SAMLSigningKeyStageRetiring = "retiring"
)

type SAMLServiceProvider struct {
	ProviderID                   string
	EntityID                     string
	AssertionConsumerServiceURLs []string
	NameIDFormat                 string
	WantAuthnRequestsSigned      bool
	WantAssertionsSigned         bool
	SigningCertificatePEM        string
	AttributeMappings            map[string]string
	AttributeNameFormats         map[string]string
	CreatedAt                    time.Time
	UpdatedAt                    time.Time
}

type SAMLSigningKey struct {
	ID                  string
	ProviderID          string
	EncryptedPrivateKey string
	CertificatePEM      string
	FingerprintSHA256   string
	Active              bool
	Stage               string
	NotBefore           time.Time
	NotAfter            time.Time
	RetireAfter         *time.Time
	CreatedAt           time.Time
}

type SAMLCertificateInfo struct {
	ID                string     `json:"id"`
	ProviderID        string     `json:"providerId"`
	CertificatePEM    string     `json:"certificatePem"`
	FingerprintSHA256 string     `json:"fingerprintSha256"`
	Subject           string     `json:"subject,omitempty"`
	Issuer            string     `json:"issuer,omitempty"`
	Stage             string     `json:"stage"`
	Active            bool       `json:"active"`
	NotBefore         time.Time  `json:"notBefore"`
	NotAfter          time.Time  `json:"notAfter"`
	RetireAfter       *time.Time `json:"retireAfter,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
}

type SAMLPendingRequest struct {
	Token              string
	ProviderID         string
	Method             string
	Encoded            string
	RelayState         string
	RawQuery           string
	BrowserBindingHash string
	RequestID          string
	SPEntityID         string
	ACSURL             string
	ForceAuthn         bool
	IsPassive          bool
	NameIDPolicy       string
	ValidatedAt        *time.Time
	ExpiresAt          time.Time
	CreatedAt          time.Time
}

type SAMLForceAuthnError struct {
	Reason string
	Err    error
}

func (e *SAMLForceAuthnError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Reason != "" {
		return e.Reason
	}
	return "SAML ForceAuthn requires fresh authentication"
}

func (e *SAMLForceAuthnError) Unwrap() error { return e.Err }

type AuthorizationCode struct {
	ID                  string         `json:"id"`
	ProviderID          string         `json:"providerId"`
	ClientID            string         `json:"clientId"`
	UserID              string         `json:"userId"`
	CodeHash            string         `json:"-"`
	RedirectURI         string         `json:"redirectUri"`
	Scopes              []string       `json:"scopes"`
	Nonce               string         `json:"nonce,omitempty"`
	CodeChallenge       string         `json:"codeChallenge,omitempty"`
	CodeChallengeMethod string         `json:"codeChallengeMethod,omitempty"`
	ExpiresAt           time.Time      `json:"expiresAt"`
	ConsumedAt          *time.Time     `json:"consumedAt,omitempty"`
	CreatedAt           time.Time      `json:"createdAt"`
	Metadata            map[string]any `json:"metadata,omitempty"`
}

type OIDCSession struct {
	AuthorizationSourceIP string
	ID                    string
	ProviderID            string
	ClientID              string
	UserID                string
	PlatformSessionID     string
	AuthorizationCodeID   string
	PlatformSessionBound  bool
	OfflineAccess         bool
	Scopes                []string
	AuthTime              time.Time
	ExpiresAt             time.Time
	LastSeenAt            time.Time
	RevokedAt             *time.Time
	CreatedAt             time.Time
}

type OIDCRefreshToken struct {
	ID         string
	SessionID  string
	FamilyID   string
	TokenHash  string
	ParentID   string
	ExpiresAt  time.Time
	ConsumedAt *time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

type DiscoveryDocument struct {
	Issuer                                    string   `json:"issuer"`
	AuthorizationEndpoint                     string   `json:"authorization_endpoint"`
	TokenEndpoint                             string   `json:"token_endpoint"`
	UserInfoEndpoint                          string   `json:"userinfo_endpoint"`
	JWKSURI                                   string   `json:"jwks_uri"`
	RevocationEndpoint                        string   `json:"revocation_endpoint"`
	IntrospectionEndpoint                     string   `json:"introspection_endpoint"`
	EndSessionEndpoint                        string   `json:"end_session_endpoint"`
	ResponseTypesSupported                    []string `json:"response_types_supported"`
	ResponseModesSupported                    []string `json:"response_modes_supported"`
	SubjectTypesSupported                     []string `json:"subject_types_supported"`
	IDTokenSigningAlgValuesSupported          []string `json:"id_token_signing_alg_values_supported"`
	ScopesSupported                           []string `json:"scopes_supported"`
	TokenEndpointAuthMethodsSupported         []string `json:"token_endpoint_auth_methods_supported"`
	RevocationEndpointAuthMethodsSupported    []string `json:"revocation_endpoint_auth_methods_supported,omitempty"`
	IntrospectionEndpointAuthMethodsSupported []string `json:"introspection_endpoint_auth_methods_supported,omitempty"`
	ClaimsSupported                           []string `json:"claims_supported"`
	CodeChallengeMethodsSupported             []string `json:"code_challenge_methods_supported"`
	GrantTypesSupported                       []string `json:"grant_types_supported"`
	BackchannelLogoutSupported                bool     `json:"backchannel_logout_supported"`
	BackchannelLogoutSessionSupported         bool     `json:"backchannel_logout_session_supported"`
}

type JWKS struct {
	Keys []map[string]any `json:"keys"`
}

type AuthorizeInput struct {
	ResponseType        string
	ClientID            string
	RedirectURI         string
	Scope               string
	State               string
	Prompt              string
	MaxAge              string
	ResponseMode        string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	PlatformSessionID   string
	ReauthSatisfied     bool
}

type AuthorizeResult struct {
	RedirectURI  string
	Code         string
	State        string
	ResponseMode string
}

type AuthorizeRedirectError struct {
	RedirectURI  string
	State        string
	ResponseMode string
	Code         string
	Description  string
	Err          error
}

type AuthorizeReauthError struct {
	Reason string
	Err    error
}

type AuthorizeConsentError struct {
	ConsentToken string
}

func (e *AuthorizeConsentError) Error() string {
	return "user consent required"
}

type OIDCUserGrant struct {
	ID            string     `json:"id"`
	ProviderID    string     `json:"providerId"`
	ClientID      string     `json:"clientId"`
	UserID        string     `json:"userId"`
	GrantedScopes []string   `json:"grantedScopes"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	RevokedAt     *time.Time `json:"revokedAt,omitempty"`
}

type OIDCAuthorizedAppView struct {
	ID                     string    `json:"id"`
	ClientID               string    `json:"clientId"`
	ProviderID             string    `json:"providerId"`
	ApplicationID          string    `json:"applicationId"`
	ApplicationName        string    `json:"applicationName"`
	ApplicationIconURL     string    `json:"applicationIconUrl,omitempty"`
	ApplicationDescription string    `json:"applicationDescription,omitempty"`
	GrantedScopes          []string  `json:"grantedScopes"`
	ActiveSessionCount     int       `json:"activeSessionCount"`
	GrantedAt              time.Time `json:"grantedAt"`
	UpdatedAt              time.Time `json:"updatedAt"`
}

type OIDCConsentRequest struct {
	ID                    string     `json:"id"`
	TokenHash             string     `json:"-"`
	ProviderID            string     `json:"providerId"`
	ClientID              string     `json:"clientId"`
	UserID                string     `json:"userId"`
	PlatformSessionID     string     `json:"platformSessionId,omitempty"`
	Issuer                string     `json:"issuer"`
	RedirectURI           string     `json:"redirectUri"`
	ResponseMode          string     `json:"responseMode"`
	Scopes                []string   `json:"scopes"`
	State                 string     `json:"state,omitempty"`
	Nonce                 string     `json:"nonce,omitempty"`
	CodeChallenge         string     `json:"codeChallenge,omitempty"`
	CodeChallengeMethod   string     `json:"codeChallengeMethod,omitempty"`
	AuthTime              time.Time  `json:"authTime"`
	AMR                   []string   `json:"amr,omitempty"`
	AuthorizationSourceIP string     `json:"authorizationSourceIp,omitempty"`
	ExpiresAt             time.Time  `json:"expiresAt"`
	ConsumedAt            *time.Time `json:"consumedAt,omitempty"`
	CreatedAt             time.Time  `json:"createdAt"`
}

type OIDCConsentUserView struct {
	UserID      string `json:"userId"`
	UserName    string `json:"userName"`
	DisplayName string `json:"displayName,omitempty"`
	Email       string `json:"email,omitempty"`
}

type OIDCConsentView struct {
	ClientID                string              `json:"clientId"`
	ApplicationName         string              `json:"applicationName"`
	ApplicationDescription  string              `json:"applicationDescription,omitempty"`
	ApplicationIconURL      string              `json:"applicationIconUrl,omitempty"`
	RedirectHost            string              `json:"redirectHost"`
	RequestedScopes         []string            `json:"requestedScopes"`
	PreviouslyGrantedScopes []string            `json:"previouslyGrantedScopes"`
	ConsentPolicy           string              `json:"consentPolicy"`
	ExpiresAt               time.Time           `json:"expiresAt"`
	User                    OIDCConsentUserView `json:"user"`
}

type OIDCConsentDecisionInput struct {
	ConsentToken      string `json:"consentToken"`
	Decision          string `json:"decision"`
	PlatformSessionID string `json:"-"`
}

type OIDCConsentDecisionResult struct {
	Status       string            `json:"status"`
	ResponseMode string            `json:"responseMode"`
	RedirectURL  string            `json:"redirectUrl,omitempty"`
	ActionURI    string            `json:"actionUri,omitempty"`
	FormFields   map[string]string `json:"formFields,omitempty"`
}

func (e *AuthorizeReauthError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Reason != "" {
		return e.Reason
	}
	return "reauthentication required"
}

func (e *AuthorizeReauthError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type OAuthError struct {
	HTTPStatus      int
	Code            string
	Description     string
	WWWAuthenticate string
	Err             error
}

func (e *OAuthError) Error() string {
	if e == nil {
		return ""
	}
	if e.Description != "" {
		return e.Description
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Code
}

func (e *OAuthError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *AuthorizeRedirectError) Error() string {
	if e == nil {
		return ""
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	if e.Description != "" {
		return e.Description
	}
	if e.Code != "" {
		return e.Code
	}
	return "authorization request failed"
}

func (e *AuthorizeRedirectError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

type TokenInput struct {
	GrantType          string
	Code               string
	RedirectURI        string
	ClientID           string
	ClientSecret       string
	CodeVerifier       string
	RefreshToken       string
	Scope              string
	Authenticated      bool
	HasBasicAuth       bool
	HasPostSecret      bool
	BasicAuthMalformed bool
}

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope,omitempty"`
}

type EndSessionInput struct {
	IDTokenHint           string
	PostLogoutRedirectURI string
	State                 string
	CurrentUserID         string
	CurrentSessionID      string
}

type EndSessionResult struct {
	RedirectURI  string
	State        string
	ClearCookies bool
}

type ClientAuthInput struct {
	ClientID           string
	ClientSecret       string
	HasBasicAuth       bool
	HasPostSecret      bool
	BasicAuthMalformed bool
}

type IntrospectionResponse struct {
	Active    bool     `json:"active"`
	Subject   string   `json:"sub,omitempty"`
	ClientID  string   `json:"client_id,omitempty"`
	Scope     string   `json:"scope,omitempty"`
	TokenType string   `json:"token_type,omitempty"`
	Issuer    string   `json:"iss,omitempty"`
	Audience  []string `json:"aud,omitempty"`
	ExpiresAt int64    `json:"exp,omitempty"`
	IssuedAt  int64    `json:"iat,omitempty"`
	NotBefore int64    `json:"nbf,omitempty"`
	JWTID     string   `json:"jti,omitempty"`
	Username  string   `json:"username,omitempty"`
}

type UserInfoResponse struct {
	Subject           string   `json:"sub"`
	Name              string   `json:"name,omitempty"`
	PreferredUsername string   `json:"preferred_username,omitempty"`
	Email             string   `json:"email,omitempty"`
	EmailVerified     *bool    `json:"email_verified,omitempty"`
	Groups            []string `json:"groups,omitempty"`
	Roles             []string `json:"roles,omitempty"`
	Teams             []string `json:"teams,omitempty"`
	Projects          []string `json:"projects,omitempty"`
	Tags              []string `json:"tags,omitempty"`
}

type ProxyAuthInput struct {
	ProviderID                 string
	OriginalURL                string
	ForwardedHost              string
	ForwardedProto             string
	ForwardedURI               string
	RequestHost                string
	RequestPath                string
	Method                     string
	OriginalMethod             string
	Accept                     string
	SecFetchMode               string
	RequestedWith              string
	Origin                     string
	AccessControlRequestMethod string
	ProxyModeHeader            string
	Redirect                   bool
	SessionToken               string
	HostSessionToken           string
	SourceIP                   string
	MFAAuthenticated           bool
}

type ProxySession struct {
	Token     string    `json:"token,omitempty"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type ProxyTicket struct {
	TicketHash      string
	ProviderID      string
	ApplicationID   string
	Host            string
	ReturnPath      string
	StateHash       string
	UserID          string
	SourceSessionID string
	ExpiresAt       time.Time
	ConsumedAt      *time.Time
	CreatedAt       time.Time
}

type ProxyTicketIssueInput struct {
	ProviderID string
	Host       string
	ReturnPath string
	State      string
	SourceIP   string
}

type ProxyTicketIssueResult struct {
	Ticket     string
	Host       string
	ReturnPath string
	ExpiresAt  time.Time
	ProviderID string
}

type ProxyTicketExchangeInput struct {
	ProviderID string
	Host       string
	Ticket     string
	State      string
	SourceIP   string
	IsHTTPS    bool
}

type ProxyTicketExchangeResult struct {
	CookieName  string
	CookieValue string
	ExpiresAt   time.Time
	ReturnPath  string
	ProviderID  string
}

type ProxyLogoutInput struct {
	ProviderID            string
	RequestHost           string
	SessionToken          string
	HostSessionToken      string
	ReturnTo              string
	RevokePlatformSession bool
	IsHTTPS               bool
}

type ProxyLogoutResult struct {
	CookieDomain   string
	HostCookieName string
	RedirectURL    string
	Revoked        bool
}

type ProxyAuthResult struct {
	Decision             string                   `json:"decision"`
	Reason               string                   `json:"reason,omitempty"`
	LoginURL             string                   `json:"loginUrl,omitempty"`
	OriginalURL          string                   `json:"originalUrl,omitempty"`
	CookieDomain         string                   `json:"cookieDomain,omitempty"`
	ProxyMode            string                   `json:"proxyMode,omitempty"`
	HostCookieName       string                   `json:"hostCookieName,omitempty"`
	BrowserNavigation    bool                     `json:"browserNavigation,omitempty"`
	CORSPreflightAllowed bool                     `json:"corsPreflightAllowed,omitempty"`
	Provider             Provider                 `json:"provider,omitempty"`
	Application          domainportal.Application `json:"application,omitempty"`
	Headers              map[string]string        `json:"headers,omitempty"`
	Skipped              bool                     `json:"skipped,omitempty"`
}

type Repository interface {
	ListProviders(context.Context, ProviderFilter) ([]Provider, error)
	GetProvider(context.Context, string) (Provider, error)
	CreateProvider(context.Context, Provider) (Provider, error)
	UpdateProvider(context.Context, Provider) (Provider, error)
	DeleteProvider(context.Context, string) error
	GetProviderApplication(context.Context, string) (domainportal.Application, error)
	ListOutposts(context.Context, OutpostFilter) ([]Outpost, error)
	GetOutpost(context.Context, string) (Outpost, error)
	CreateOutpost(context.Context, Outpost) (Outpost, error)
	UpdateOutpost(context.Context, Outpost) (Outpost, error)
	RecordOutpostClaim(context.Context, Outpost) (Outpost, error)
	RecordOutpostHeartbeat(context.Context, Outpost) (Outpost, error)
	RotateOutpostToken(context.Context, Outpost) (Outpost, error)
	DeleteOutpost(context.Context, string) error
	ListOIDCClients(context.Context, string) ([]OIDCClient, error)
	GetOIDCClient(context.Context, string) (OIDCClient, error)
	GetOIDCClientByClientID(context.Context, string) (OIDCClient, error)
	CreateOIDCClient(context.Context, OIDCClient) (OIDCClient, error)
	UpdateOIDCClient(context.Context, OIDCClient) (OIDCClient, error)
	DeleteOIDCClient(context.Context, string) error
	GetActiveSigningKey(context.Context, string) (SigningKey, error)
	CreateSigningKey(context.Context, SigningKey) (SigningKey, error)
	RotateSigningKey(context.Context, string, SigningKey, time.Time) (SigningKey, error)
	ListActivePublicKeys(context.Context) ([]SigningKey, error)
	CreateAuthorizationCode(context.Context, AuthorizationCode) error
	GetAuthorizationCode(context.Context, string, time.Time) (AuthorizationCode, error)
	ConsumeAuthorizationCode(context.Context, string, time.Time) (AuthorizationCode, error)
	CreateOIDCSession(context.Context, OIDCSession, *OIDCRefreshToken) error
	GetOIDCSession(context.Context, string, time.Time) (OIDCSession, error)
	GetOIDCRefreshTokenByHash(context.Context, string, time.Time) (OIDCRefreshToken, OIDCSession, error)
	RotateOIDCRefreshToken(context.Context, string, string, OIDCRefreshToken, time.Time) (OIDCSession, error)
	RevokeOIDCSession(context.Context, string, string, time.Time) error
	RevokeOIDCSessionByRefreshToken(context.Context, string, string, time.Time) error
	RevokeOIDCSessionsByAuthorizationCode(context.Context, string, time.Time) error
	RevokeOIDCSessionsByPlatformSession(context.Context, string, time.Time) ([]OIDCSession, error)
	RevokeOIDCSessionsByUserAndClient(context.Context, string, string, time.Time) ([]OIDCSession, error)
	RevokeOIDCSessionsByUser(context.Context, string, time.Time) ([]OIDCSession, error)
	GetActiveOIDCUserGrant(context.Context, string, string) (OIDCUserGrant, error)
	UpsertOIDCUserGrant(context.Context, OIDCUserGrant) (OIDCUserGrant, error)
	ListActiveOIDCUserGrants(context.Context, string, time.Time) ([]OIDCAuthorizedAppView, error)
	RevokeOIDCUserGrant(context.Context, string, string, time.Time) error
	CreateOIDCConsentRequest(context.Context, OIDCConsentRequest) error
	GetOIDCConsentRequest(context.Context, string, time.Time) (OIDCConsentRequest, error)
	ConsumeOIDCConsentRequest(context.Context, string, string, time.Time) (OIDCConsentRequest, error)
}

type PrincipalLoader interface {
	GetByID(context.Context, string) (User, error)
	ListRoles(context.Context, string) ([]string, error)
	ListTeams(context.Context, string) ([]string, error)
	ListProjects(context.Context, string) ([]string, error)
	GetAuthzState(context.Context, string) (AuthzState, error)
}

type User struct {
	ID          string
	Username    string
	Email       string
	DisplayName string
	Status      string
	Tags        []string
}

type AuthzState struct {
	UserID string
	Status string
}

type AuditRecorder interface {
	Record(context.Context, string, string, domainidentity.Principal, map[string]any) error
}
