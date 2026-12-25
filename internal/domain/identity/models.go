package identity

import (
	"context"
	"time"
)

type federationCtxKey int

const (
	federationTxHashKey federationCtxKey = iota + 1
	federationActorUserIDKey
)

func WithFederationTxHash(ctx context.Context, txHash string) context.Context {
	return context.WithValue(ctx, federationTxHashKey, txHash)
}

func FederationTxHashFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(federationTxHashKey).(string)
	return v
}

func WithFederationActorUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, federationActorUserIDKey, userID)
}

func FederationActorUserIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(federationActorUserIDKey).(string)
	return v
}

type Principal struct {
	UserID         string   `json:"userId"`
	UserName       string   `json:"userName"`
	Email          string   `json:"email"`
	AvatarURL      string   `json:"avatarUrl,omitempty"`
	AvatarFit      string   `json:"avatarFit,omitempty"`
	Roles          []string `json:"roles"`
	Teams          []string `json:"teams"`
	Projects       []string `json:"projects"`
	Tags           []string `json:"tags"`
	PermissionKeys []string `json:"permissionKeys,omitempty"`
	// AccessTokenID retains revocation and permission limits across async execution.
	AccessTokenID string             `json:"-"`
	GovernedAI    *GovernedAIBinding `json:"-"`
}

// User is the persistence-neutral identity record used by authentication services.
type User struct {
	ID           string
	Username     string
	Email        string
	DisplayName  string
	Status       string
	Tags         []string
	Preferences  map[string]any
	AuthzVersion int64
	CreatedAt    time.Time
}

type AuthzState struct {
	UserID       string
	Status       string
	AuthzVersion int64
}

type Session struct {
	ID              string
	UserID          string
	RefreshTokenID  string
	ProviderType    string
	Status          string
	ExpiresAt       time.Time
	AuthenticatedAt time.Time
	LastSeenAt      time.Time
	AccessMode      string
	GovernedAI      *GovernedAIBinding
	Metadata        map[string]any
	AuthzVersion    int64
}

type EphemeralToken struct {
	Token     string
	Kind      string
	Payload   map[string]any
	ExpiresAt time.Time
	CreatedAt time.Time
}

type OIDCIdentity struct {
	ID             string
	UserID         string
	ProviderType   string
	ProviderID     string
	ProviderUserID string
	Profile        map[string]any
	LastLoginAt    time.Time
}

type LinkedIdentity struct {
	ID             string     `json:"id"`
	ProviderType   string     `json:"providerType"`
	ProviderID     string     `json:"providerId"`
	ProviderUserID string     `json:"providerUserId"`
	DisplayName    string     `json:"displayName,omitempty"`
	Email          string     `json:"email,omitempty"`
	LastLoginAt    *time.Time `json:"lastLoginAt,omitempty"`
}

type UserProfile struct {
	UserID        string           `json:"userId"`
	Username      string           `json:"username"`
	DisplayName   string           `json:"displayName"`
	Email         string           `json:"email"`
	Phone         string           `json:"phone,omitempty"`
	AvatarURL     string           `json:"avatarUrl,omitempty"`
	AvatarFit     string           `json:"avatarFit,omitempty"`
	Status        string           `json:"status"`
	Roles         []string         `json:"roles"`
	Teams         []string         `json:"teams"`
	Projects      []string         `json:"projects"`
	Tags          []string         `json:"tags"`
	Identities    []LinkedIdentity `json:"identities"`
	Sessions      []SessionRecord  `json:"sessions"`
	UIPreferences *UIPreferences   `json:"uiPreferences,omitempty"`
	CreatedAt     *time.Time       `json:"createdAt,omitempty"`
	LastLoginAt   *time.Time       `json:"lastLoginAt,omitempty"`
}

type ProfileUpdate struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Phone       string `json:"phone,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
	AvatarFit   string `json:"avatarFit,omitempty"`
}

type UIPreferencesModeColors struct {
	Surface   string `json:"surface,omitempty"`
	Border    string `json:"border,omitempty"`
	NavActive string `json:"navActive,omitempty"`
	Ink       string `json:"ink,omitempty"`
	Text      string `json:"text,omitempty"`
	Muted     string `json:"muted,omitempty"`
	Success   string `json:"success,omitempty"`
	Warning   string `json:"warning,omitempty"`
	Danger    string `json:"danger,omitempty"`
	Sky1      string `json:"sky1,omitempty"`
	Sky2      string `json:"sky2,omitempty"`
	Sky3      string `json:"sky3,omitempty"`
}

type UIPreferencesThemeColors struct {
	Light UIPreferencesModeColors `json:"light,omitempty"`
	Dark  UIPreferencesModeColors `json:"dark,omitempty"`
}

type UIPreferences struct {
	ThemeMode        string                    `json:"themeMode,omitempty"`
	LocaleCode       string                    `json:"localeCode,omitempty"`
	AccentColor      string                    `json:"accentColor,omitempty"`
	LightCanvasColor string                    `json:"lightCanvasColor,omitempty"`
	DarkCanvasColor  string                    `json:"darkCanvasColor,omitempty"`
	CornerRadius     *int                      `json:"cornerRadius,omitempty"`
	ThemeColors      *UIPreferencesThemeColors `json:"themeColors,omitempty"`
}

type PasswordChange struct {
	CurrentPassword  string `json:"currentPassword"`
	NewPassword      string `json:"newPassword"`
	CurrentSessionID string `json:"-"`
}

type AccessContext struct {
	// AuthzVersion freezes the session authorization epoch for bounded streams.
	AuthzVersion int64          `json:"-"`
	TokenID      string         `json:"tokenId"`
	TokenKind    string         `json:"tokenKind,omitempty"`
	TokenPrefix  string         `json:"tokenPrefix,omitempty"`
	SessionID    string         `json:"sessionId,omitempty"`
	SubjectType  string         `json:"subjectType,omitempty"`
	SubjectID    string         `json:"subjectId,omitempty"`
	Scopes       []string       `json:"scopes,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	ExpiresAt    time.Time      `json:"expiresAt"`
}

type TokenSet struct {
	CredentialKind           string     `json:"credentialKind,omitempty"`
	ProtocolVersion          int        `json:"protocolVersion,omitempty"`
	RefreshExpiresAt         *time.Time `json:"refreshExpiresAt,omitempty"`
	SessionAbsoluteExpiresAt *time.Time `json:"sessionAbsoluteExpiresAt,omitempty"`
	SessionID                string     `json:"sessionId,omitempty"`
	AccessToken              string     `json:"accessToken"`
	RefreshToken             string     `json:"refreshToken"`
	TokenType                string     `json:"tokenType"`
	ExpiresIn                int64      `json:"expiresIn"`
	ExpiresAt                time.Time  `json:"expiresAt"`
}

type AuthResult struct {
	User   Principal `json:"user"`
	Tokens TokenSet  `json:"tokens"`
}

type DesktopAuthAttemptCreate struct {
	ProviderID          string             `json:"providerId"`
	ClientID            string             `json:"clientId,omitempty"`
	DeviceName          string             `json:"deviceName,omitempty"`
	ClientVersion       string             `json:"clientVersion,omitempty"`
	RedirectURI         string             `json:"redirectUri"`
	CodeChallenge       string             `json:"codeChallenge"`
	CodeChallengeMethod string             `json:"codeChallengeMethod"`
	PermissionKeys      []string           `json:"permissionKeys,omitempty"`
	AccessMode          string             `json:"accessMode,omitempty"`
	GovernedAI          *GovernedAIBinding `json:"governedAI,omitempty"`
}

type DesktopAuthAttempt struct {
	AttemptID        string    `json:"attemptId"`
	AuthorizationURL string    `json:"authorizationUrl"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

type DesktopWebConsentInspect struct {
	ConsentToken string `json:"consentToken"`
}

type DesktopWebConsentView struct {
	AttemptID                string             `json:"attemptId"`
	ClientID                 string             `json:"clientId"`
	DeviceName               string             `json:"deviceName"`
	ClientVersion            string             `json:"clientVersion"`
	CallbackHost             string             `json:"callbackHost"`
	User                     Principal          `json:"user"`
	ExpiresAt                time.Time          `json:"expiresAt"`
	PermissionKeys           []string           `json:"permissionKeys,omitempty"`
	AccessMode               string             `json:"accessMode,omitempty"`
	GovernedAI               *GovernedAIBinding `json:"governedAI,omitempty"`
	SessionAbsoluteExpiresIn int                `json:"sessionAbsoluteExpiresIn,omitempty"`
}

type DesktopWebConsentDecision struct {
	ConsentToken string `json:"consentToken"`
	Decision     string `json:"decision"`
}

type DesktopWebConsentDecisionResult struct {
	Status      string `json:"status"`
	RedirectURL string `json:"redirectUrl,omitempty"`
}

type StreamTicketRequest struct {
	Path     string         `json:"path"`
	Metadata map[string]any `json:"-"`
}

type StreamTicket struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type Provider struct {
	Type     string `json:"type"`
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	IconURL  string `json:"iconUrl,omitempty"`
	Enabled  bool   `json:"enabled"`
	LoginURL string `json:"loginUrl,omitempty"`
}

type SessionRecord struct {
	ID             string             `json:"id"`
	UserID         string             `json:"userId"`
	UserName       string             `json:"userName"`
	Email          string             `json:"email"`
	ProviderType   string             `json:"providerType"`
	Status         string             `json:"status"`
	ExpiresAt      time.Time          `json:"expiresAt"`
	LastSeenAt     time.Time          `json:"lastSeenAt"`
	CreatedAt      time.Time          `json:"createdAt"`
	RefreshTokenID string             `json:"refreshTokenId"`
	AccessMode     string             `json:"accessMode,omitempty"`
	GovernedAI     *GovernedAIBinding `json:"governedAI,omitempty"`
	Metadata       map[string]any     `json:"metadata,omitempty"`
}

type SAMLPostLoginForm struct {
	ActionURL      string
	EncodedRequest string
	RelayState     string
}
