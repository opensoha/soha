package work

import "time"

const (
	SeatRoleMember = "member"
	SeatRoleAdmin  = "admin"

	SeatStatusActive     = "active"
	SeatStatusSuspended  = "suspended"
	SeatStatusRevoked    = "revoked"
	SeatStatusExpired    = "expired"
	SeatStatusUnassigned = "unassigned"

	SeatSourceAdmin   = "admin"
	SeatSourceInvite  = "invite"
	SeatSourceSSOAuto = "sso_auto"

	InviteStatusActive    = "active"
	InviteStatusExhausted = "exhausted"
	InviteStatusRevoked   = "revoked"
	InviteStatusExpired   = "expired"
)

type Seat struct {
	ID          string     `json:"id"`
	UserID      string     `json:"userId"`
	DisplayName string     `json:"displayName"`
	Email       string     `json:"email"`
	OrgID       string     `json:"orgId"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	Source      string     `json:"source"`
	InviteID    string     `json:"inviteId"`
	GrantedBy   string     `json:"grantedBy"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   time.Time  `json:"updatedAt"`
}

type SeatGrantRequest struct {
	UserID      string     `json:"userId"`
	DisplayName string     `json:"displayName,omitempty"`
	Email       string     `json:"email,omitempty"`
	OrgID       string     `json:"orgId,omitempty"`
	Role        string     `json:"role,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
}

type SeatSettings struct {
	EnforceSeatCheck bool      `json:"enforceSeatCheck"`
	SeatLimit        int       `json:"seatLimit"`
	AutoProvisionSSO bool      `json:"autoProvisionSso"`
	UpdatedBy        string    `json:"updatedBy"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type SeatSettingsUpdateRequest struct {
	EnforceSeatCheck *bool `json:"enforceSeatCheck,omitempty"`
	SeatLimit        *int  `json:"seatLimit,omitempty"`
	AutoProvisionSSO *bool `json:"autoProvisionSso,omitempty"`
}

type SeatMeStatus struct {
	HasSeat   bool       `json:"hasSeat"`
	Enforced  bool       `json:"enforced"`
	Status    string     `json:"status"`
	OrgID     string     `json:"orgId"`
	Role      string     `json:"role"`
	SeatID    string     `json:"seatId,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type AdminSeatsOverview struct {
	Settings    SeatSettings `json:"settings"`
	ActiveSeats int          `json:"activeSeats"`
	Seats       []Seat       `json:"seats"`
}

type Invite struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	OrgID     string    `json:"orgId"`
	Role      string    `json:"role"`
	Note      string    `json:"note"`
	MaxUses   int       `json:"maxUses"`
	UsedCount int       `json:"usedCount"`
	Status    string    `json:"status"`
	DeepLink  string    `json:"deepLink"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type InviteCreateRequest struct {
	OrgID         string `json:"orgId,omitempty"`
	Role          string `json:"role,omitempty"`
	Note          string `json:"note,omitempty"`
	MaxUses       int    `json:"maxUses,omitempty"`
	ExpiresInDays int    `json:"expiresInDays,omitempty"`
}
