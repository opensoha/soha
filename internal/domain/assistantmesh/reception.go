package assistantmesh

import (
	"errors"
	"fmt"
	"time"
)

var ErrInquiryRateLimited = errors.New("inquiry rate limited")
var ErrInquiryInboxFull = errors.New("inquiry inbox full")

const DefaultInquiryPendingLimit = 20

type Profile struct {
	OwnerID string `json:"-"`
	Open    bool   `json:"open"`
	Away    bool   `json:"away"`
	Intro   string `json:"intro"`
}

type Citation struct {
	AssetID    string    `json:"assetId"`
	Version    int       `json:"version"`
	Title      string    `json:"title"`
	ObservedAt time.Time `json:"observedAt"`
}

type Inquiry struct {
	ID                   string         `json:"id"`
	CallerID             string         `json:"callerId"`
	OwnerID              string         `json:"ownerId"`
	RequestID            string         `json:"-"`
	QuestionKey          string         `json:"-"`
	Question             string         `json:"question"`
	Status               string         `json:"status"`
	Answer               string         `json:"answer,omitempty"`
	Citations            []Citation     `json:"citations,omitempty"`
	ReuseFeedback        *ReuseFeedback `json:"-"`
	SharedExperienceCard bool           `json:"-"`
	CreatedAt            time.Time      `json:"createdAt"`
	DueAt                time.Time      `json:"dueAt"`
	ClosedAt             *time.Time     `json:"closedAt,omitempty"`
	PurgeAfter           *time.Time     `json:"-"`
}

const (
	ReuseFeedbackResolved          = "resolved"
	ReuseFeedbackNotApplicable     = "not_applicable"
	ReuseFeedbackMissingDiagnostic = "missing_diagnostic"
)

type ReuseFeedback struct {
	Outcome     string    `json:"outcome"`
	Independent *bool     `json:"independent,omitempty"`
	ReportedAt  time.Time `json:"reportedAt"`
}

type ReuseFeedbackInput struct {
	Outcome     string `json:"outcome"`
	Independent *bool  `json:"independent,omitempty"`
}

func (in ReuseFeedbackInput) Validate() (ReuseFeedback, error) {
	switch in.Outcome {
	case ReuseFeedbackResolved:
		if in.Independent == nil {
			return ReuseFeedback{}, fmt.Errorf("%w: independent is required for resolved feedback", ErrInvalidInput)
		}
	case ReuseFeedbackNotApplicable, ReuseFeedbackMissingDiagnostic:
		if in.Independent != nil {
			return ReuseFeedback{}, fmt.Errorf("%w: independent is forbidden for this outcome", ErrInvalidInput)
		}
	default:
		return ReuseFeedback{}, fmt.Errorf("%w: unsupported reuse feedback outcome", ErrInvalidInput)
	}
	return ReuseFeedback{Outcome: in.Outcome, Independent: in.Independent}, nil
}

const (
	InquiryAnswered    = "answered"
	InquiryProcessing  = "processing"
	InquiryPending     = "pending"
	InquiryReplied     = "replied"
	InquiryExpired     = "expired"
	InquiryInvalidated = "invalidated"
)

type InquiryLimits struct {
	PairPerHour  int
	CallerPerDay int
	OwnerPending int
	MergeWindow  time.Duration
	Retention    time.Duration
}
