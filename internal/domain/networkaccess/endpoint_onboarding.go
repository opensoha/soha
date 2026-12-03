package networkaccess

import "time"

type EndpointOnboardingPolicy struct {
	Mode               string   `json:"mode"`
	MaxDevicesPerUser  int      `json:"maxDevicesPerUser"`
	AutoApproveTeamIDs []string `json:"autoApproveTeamIds"`
}

const (
	OnboardingAutomatic        = "automatic"
	OnboardingApprovalRequired = "approval_required"
	OnboardingDisabled         = "disabled"

	OnboardingPending  = "pending"
	OnboardingApproved = "approved"
	OnboardingIssued   = "issued"
	OnboardingEnrolled = "enrolled"
	OnboardingRejected = "rejected"
	OnboardingRevoked  = "revoked"
	OnboardingRemoved  = "removed"
	OnboardingExpired  = "expired"
)

type EndpointOnboardingInput struct {
	DeviceID              string `json:"deviceId"`
	ServerOrigin          string `json:"serverOrigin"`
	WindowsSID            string `json:"windowsSid"`
	UnixUID               *int   `json:"unixUid,omitempty"`
	ControlKeyFingerprint string `json:"controlKeyFingerprint"`
	IngestKeyFingerprint  string `json:"ingestKeyFingerprint"`
	Challenge             string `json:"challenge"`
	IdempotencyKey        string `json:"idempotencyKey"`
}

type EndpointOnboardingRequest struct {
	ID                    string    `json:"id"`
	DeviceID              string    `json:"deviceId"`
	UserID                string    `json:"userId"`
	ServerOrigin          string    `json:"serverOrigin"`
	RuntimeID             string    `json:"runtimeId"`
	Status                string    `json:"status"`
	Blocked               bool      `json:"blocked"`
	ExpiresAt             time.Time `json:"expiresAt"`
	CreatedAt             time.Time `json:"createdAt"`
	UpdatedAt             time.Time `json:"updatedAt"`
	SessionID             string    `json:"-"`
	BindingDigest         string    `json:"-"`
	ChallengeDigest       string    `json:"-"`
	IdempotencyKey        string    `json:"-"`
	ControlKeyFingerprint string    `json:"-"`
	IngestKeyFingerprint  string    `json:"-"`
}

type EndpointOnboardingFacts struct {
	Policy           EndpointOnboardingPolicy
	Teams            []string
	ReservedDevices  int
	RequiresApproval bool
}
