// Package portalinbox defines the persistence-neutral models used by the
// unified provider portal inbox. It depends on the Go standard library only so
// that application services and transport adapters can share it freely.
package portalinbox

import "time"

// Category identifies the owning module of an inbox item.
type Category string

const (
	CategoryDelivery      Category = "delivery"
	CategoryAppHosting    Category = "app_hosting"
	CategoryNetworkAccess Category = "network_access"
	CategoryHeya          Category = "heya"
	CategoryAIGateway     Category = "ai_gateway"
)

// Valid reports whether the category is one of the supported inbox sources.
func (c Category) Valid() bool {
	switch c {
	case CategoryDelivery, CategoryAppHosting, CategoryNetworkAccess, CategoryHeya, CategoryAIGateway:
		return true
	default:
		return false
	}
}

// View selects which slice of the inbox a caller wants to read.
type View string

const (
	ViewActionable View = "actionable"
	ViewSubmitted  View = "submitted"
	ViewAll        View = "all"
)

// Valid reports whether the view is supported.
func (v View) Valid() bool {
	switch v {
	case ViewActionable, ViewSubmitted, ViewAll:
		return true
	default:
		return false
	}
}

// Priority controls the deterministic inbox ordering.
type Priority string

const (
	PriorityUrgent Priority = "urgent"
	PriorityHigh   Priority = "high"
	PriorityNormal Priority = "normal"
)

// Valid reports whether the priority is supported.
func (p Priority) Valid() bool {
	switch p {
	case PriorityUrgent, PriorityHigh, PriorityNormal:
		return true
	default:
		return false
	}
}

// RiskLevel mirrors the public risk classification of an inbox item.
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

// Valid reports whether the risk level is supported.
func (r RiskLevel) Valid() bool {
	switch r {
	case RiskLow, RiskMedium, RiskHigh, RiskCritical:
		return true
	default:
		return false
	}
}

// Status is the lifecycle state of an inbox item.
type Status string

const (
	StatusPending     Status = "pending"
	StatusApproved    Status = "approved"
	StatusRejected    Status = "rejected"
	StatusReplied     Status = "replied"
	StatusExpired     Status = "expired"
	StatusInvalidated Status = "invalidated"
)

// Valid reports whether the status is supported.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusApproved, StatusRejected, StatusReplied, StatusExpired, StatusInvalidated:
		return true
	default:
		return false
	}
}

// Decision is the action a reviewer applies to an inbox item.
type Decision string

const (
	DecisionApprove Decision = "approve"
	DecisionReject  Decision = "reject"
	DecisionReply   Decision = "reply"
)

// Valid reports whether the decision is supported.
func (d Decision) Valid() bool {
	switch d {
	case DecisionApprove, DecisionReject, DecisionReply:
		return true
	default:
		return false
	}
}

// MetadataEntry is a labelled key/value pair rendered next to an inbox item.
type MetadataEntry struct {
	Key   string
	Label string
	Value string
}

// Item is one normalized, cross-module pending approval or task.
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

// Actionable reports whether the item currently exposes a decision to the
// caller. Items owned by the caller but awaiting someone else are not
// actionable.
func (i Item) Actionable() bool {
	return i.CanApprove || i.CanReject || i.CanReply
}

// SubmittedBy reports whether the item was submitted by userID and is still
// awaiting a decision from someone else.
func (i Item) SubmittedBy(userID string) bool {
	return userID != "" && i.RequesterUserID == userID && !i.Actionable()
}

// Counts holds tab badge and summary counters. Category counters only include
// actionable items; submittedPending counts the caller's own pending
// submissions that are not actionable for them.
type Counts struct {
	TotalActionable  int
	SubmittedPending int
	Delivery         int
	AppHosting       int
	NetworkAccess    int
	Heya             int
	AIGateway        int
}

// DegradedSource records a module that could not contribute to the inbox.
type DegradedSource struct {
	Category Category
	Reason   string
}

// ListResult is the normalized result of aggregating every inbox source.
type ListResult struct {
	Items           []Item
	Counts          Counts
	DegradedSources []DegradedSource
}

// Filter narrows the items returned to the caller. Counts are always computed
// before this filter is applied.
type Filter struct {
	Category Category
	View     View
	Query    string
	Limit    int
}

// DecisionInput is the caller-supplied decision payload.
type DecisionInput struct {
	Decision       Decision
	Reason         string
	ReplyContent   string
	ExpectedDigest string
}

// DecisionResult is the outcome of applying a decision to an inbox item.
type DecisionResult struct {
	ID        string
	Category  Category
	Decision  Decision
	Status    Status
	Message   string
	DecidedAt time.Time
}
