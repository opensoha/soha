package dto

import (
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsettings "github.com/opensoha/soha/internal/domain/settings"
)

type PasswordLoginRequest struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type LoginVerificationOptions struct {
	SliderEnabled bool `json:"sliderEnabled"`
}

type LoginOptionsResponse struct {
	Branding                   *domainsettings.BrandingSettings `json:"branding,omitempty"`
	Verification               LoginVerificationOptions         `json:"verification"`
	LocalPasswordLoginEnabled  bool                             `json:"localPasswordLoginEnabled"`
	AutoRedirectSingleProvider bool                             `json:"autoRedirectSingleProvider"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type LogoutRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type OIDCExchangeRequest struct {
	Code string `json:"code"`
}

type DesktopAuthAttemptCreateRequest struct {
	ProviderID          string                           `json:"providerId"`
	ClientID            string                           `json:"clientId,omitempty"`
	DeviceName          string                           `json:"deviceName,omitempty"`
	ClientVersion       string                           `json:"clientVersion,omitempty"`
	RedirectURI         string                           `json:"redirectUri"`
	CodeChallenge       string                           `json:"codeChallenge"`
	CodeChallengeMethod string                           `json:"codeChallengeMethod"`
	PermissionKeys      []string                         `json:"permissionKeys,omitempty"`
	AccessMode          string                           `json:"accessMode,omitempty"`
	GovernedAI          *domainidentity.GovernedAIBinding `json:"governedAI,omitempty"`
}

type DesktopAuthAttemptExchangeRequest struct {
	Code         string `json:"code"`
	CodeVerifier string `json:"codeVerifier"`
}

type DesktopWebConsentInspectRequest struct {
	ConsentToken string `json:"consentToken"`
}

type DesktopWebConsentDecisionRequest struct {
	ConsentToken string `json:"consentToken"`
	Decision     string `json:"decision"`
}

type UpdateProfileRequest struct {
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	AvatarURL   string `json:"avatarUrl"`
	AvatarFit   string `json:"avatarFit"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}
