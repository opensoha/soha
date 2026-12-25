package portalinbox

import "time"

type Category string

const (
	CategoryDelivery      Category = "delivery"
	CategoryAppHosting    Category = "app_hosting"
	CategoryNetworkAccess Category = "network_access"
	CategoryHeya          Category = "heya"
	CategoryAIGateway     Category = "ai_gateway"
	CategoryAsset         Category = "asset"
)

func (c Category) Valid() bool {
	switch c {
	case CategoryDelivery, CategoryAppHosting, CategoryNetworkAccess, CategoryHeya, CategoryAIGateway, CategoryAsset:
		return true
	default:
		return false
	}
}

type View string

const (
	ViewActionable View = "actionable"
	ViewSubmitted  View = "submitted"
	ViewAll        View = "all"
)

func (v View) Valid() bool {
	switch v {
	case ViewActionable, ViewSubmitted, ViewAll:
		return true
	default:
		return false
	}
}

type Priority string

const (
	PriorityUrgent Priority = "urgent"
	PriorityHigh   Priority = "high"
	PriorityNormal Priority = "normal"
)

func (p Priority) Valid() bool {
	switch p {
	case PriorityUrgent, PriorityHigh, PriorityNormal:
		return true
	default:
		return false
	}
}

type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

func (r RiskLevel) Valid() bool {
	switch r {
	case RiskLow, RiskMedium, RiskHigh, RiskCritical:
		return true
	default:
		return false
	}
}

type Status string

const (
	StatusPending     Status = "pending"
	StatusApproved    Status = "approved"
	StatusRejected    Status = "rejected"
	StatusReplied     Status = "replied"
	StatusExpired     Status = "expired"
	StatusInvalidated Status = "invalidated"
)

func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusReplied, StatusExpired, StatusInvalidated:
		return true
	default:
		return false
	}
}

type Decision string

const (
	DecisionApprove Decision = "approve"
	DecisionReject  Decision = "reject"
	DecisionReply   Decision = "reply"
)

func (d Decision) Valid() bool {
	switch d {
	case DecisionApprove, DecisionReject, DecisionReply:
		return true
	default:
		return false
	}
}

type MetadataEntry struct {
	Key   string
	Label string
	Value string
}

type Item struct {
	ID                     string
	Category               Category
	SubKind                string
	SourceID               string
	Status                 Status
	Priority               Priority
	CreatedAt              time.Time
	ExpiresAt              *time.Time
	Title                  string
	Summary                string
	ResourceName           string
	EnvironmentOrScope     string
	RequesterUserID        string
	RequesterName          string
	RequesterDepartment    string
	RiskLevel              RiskLevel
	ExpectedDigest         string
	TargetPath             string
	CanApprove             bool
	CanReject              bool
	CanReply               bool
	RequiresReasonOnReject bool
	Metadata               []MetadataEntry
}

func (i Item) Actionable() bool {
	return i.CanApprove || i.CanReject || i.CanReply
}

func (i Item) SubmittedBy(userID string) bool {
	return userID != "" && i.RequesterUserID == userID && !i.Actionable()
}

// Category counters include only actionable items; SubmittedPending excludes actionable ones.
type Counts struct {
	TotalActionable  int
	SubmittedPending int
	Delivery         int
	AppHosting       int
	NetworkAccess    int
	Heya             int
	AIGateway        int
	Asset            int
}

type DegradedSource struct {
	Category Category
	Reason   string
}

type ListResult struct {
	Items           []Item
	Counts          Counts
	DegradedSources []DegradedSource
}

// Counts are always computed before Filter is applied.
type Filter struct {
	Category Category
	View     View
	Query    string
	Limit    int
}

type DecisionInput struct {
	Decision       Decision
	Reason         string
	ReplyContent   string
	ExpectedDigest string
}

type DecisionResult struct {
	ID        string
	Category  Category
	Decision  Decision
	Status    Status
	Message   string
	DecidedAt time.Time
}
