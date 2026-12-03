package assistantmesh

import (
	"time"

	"github.com/google/uuid"
)

type VisitKind string

const (
	VisitInquiry    VisitKind = "inquiry"
	VisitDelegation VisitKind = "delegation"
)

const VisitDirectionLimit = 100

// VisitPosition orders persisted creations across both source tables.
type VisitPosition struct {
	VisitedAt time.Time `json:"visitedAt"`
	Kind      VisitKind `json:"kind"`
	ID        uuid.UUID `json:"id"`
}

type VisitQuery struct {
	VisitorID    uuid.UUID
	RecipientID  uuid.UUID
	VisitorQuery string
	From         time.Time
	Until        time.Time
	Limit        int
	After        *VisitPosition
}

type VisitPerson struct {
	UserID      uuid.UUID `json:"userId"`
	DisplayName string    `json:"displayName"`
}

type VisitDirection struct {
	VisitorID   uuid.UUID `json:"visitorUserId"`
	RecipientID uuid.UUID `json:"recipientUserId"`
	Count       int       `json:"count"`
}

type VisitRecord struct {
	VisitPosition
	VisitorID   uuid.UUID `json:"visitorUserId"`
	RecipientID uuid.UUID `json:"recipientUserId"`
}

// VisitProjection contains only historical metadata from both Mesh visit owners.
type VisitProjection struct {
	People         []VisitPerson    `json:"people"`
	Directions     []VisitDirection `json:"directions"`
	Records        []VisitRecord    `json:"records"`
	GraphTruncated bool             `json:"graphTruncated"`
	HasMore        bool             `json:"hasMore"`
}
