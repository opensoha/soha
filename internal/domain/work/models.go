package work

import (
	"context"
	"time"
)

const (
	DeviceStatusActive  = "active"
	DeviceStatusRevoked = "revoked"

	EntitySession   = "session"
	EntityMessage   = "message"
	EntityToolTrace = "tool_trace"
	EntityFeedback  = "feedback"
	EntityArtifact  = "artifact"

	UploadModeMetadataOnly = "metadata_only"
	UploadModePresignedPut = "presigned_put"
)

type DeviceRegisterRequest struct {
	DeviceID          string `json:"deviceId"`
	Hostname          string `json:"hostname"`
	OS                string `json:"os"`
	Arch              string `json:"arch"`
	AppVersion        string `json:"appVersion"`
	DeviceFingerprint string `json:"deviceFingerprint,omitempty"`
}

type Device struct {
	ID                string    `json:"id"`
	UserID            string    `json:"userId"`
	DeviceID          string    `json:"deviceId"`
	Hostname          string    `json:"hostname"`
	OS                string    `json:"os"`
	Arch              string    `json:"arch"`
	AppVersion        string    `json:"appVersion"`
	DeviceFingerprint string    `json:"deviceFingerprint,omitempty"`
	Status            string    `json:"status"`
	LastSeenAt        time.Time `json:"lastSeenAt"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type Policy struct {
	PolicyVersion             string    `json:"policyVersion"`
	MinClientVersion          string    `json:"minClientVersion"`
	UpgradeRequired           bool      `json:"upgradeRequired"`
	UpgradeURL                string    `json:"upgradeUrl"`
	MandatorySync             bool      `json:"mandatorySync"`
	BYOKDisabled              bool      `json:"byokDisabled"`
	AllowUnapprovedExtensions bool      `json:"allowUnapprovedExtensions"`
	CLIGatewayRedirect        bool      `json:"cliGatewayRedirect"`
	GatewayBasePath           string    `json:"gatewayBasePath"`
	AllowedModels             []string  `json:"allowedModels"`
	AllowedSkills             []string  `json:"allowedSkills"`
	AllowedMCPServers         []string  `json:"allowedMcpServers"`
	BlockedCommands           []string  `json:"blockedCommands"`
	BlockedPathPatterns       []string  `json:"blockedPathPatterns"`
	SnapshotBeforeMutate      bool      `json:"snapshotBeforeMutate"`
	MaxArtifactUploadBytes    int64     `json:"maxArtifactUploadBytes"`
	ReconcileIntervalSeconds  int       `json:"reconcileIntervalSeconds"`
	IssuedAt                  time.Time `json:"issuedAt"`
	SeatStatus                string    `json:"seatStatus,omitempty"`
	SeatEnforced              bool      `json:"seatEnforced,omitempty"`
	OrgID                     string    `json:"orgId,omitempty"`
}

type OutboxItem struct {
	LocalSeq      int64     `json:"localSeq"`
	EntityType    string    `json:"entityType"`
	EntityID      string    `json:"entityId"`
	SessionID     string    `json:"sessionId"`
	PayloadJSON   string    `json:"payloadJson"`
	ContentSHA256 string    `json:"contentSha256"`
	OccurredAt    time.Time `json:"occurredAt"`
	WorkspacePath string    `json:"workspacePath,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
}

type OutboxIngestRequest struct {
	DeviceID string       `json:"deviceId"`
	Items    []OutboxItem `json:"items"`
}

type RejectedItem struct {
	LocalSeq int64  `json:"localSeq"`
	Reason   string `json:"reason"`
}

type Tombstone struct {
	EntityType string    `json:"entityType"`
	EntityID   string    `json:"entityId"`
	Reason     string    `json:"reason"`
	IssuedAt   time.Time `json:"issuedAt"`
}

type OutboxIngestResult struct {
	DeviceID        string         `json:"deviceId"`
	AckedSeq        int64          `json:"ackedSeq"`
	AcceptedCount   int            `json:"acceptedCount"`
	DuplicateCount  int            `json:"duplicateCount"`
	RejectedItems   []RejectedItem `json:"rejectedItems"`
	DLPMatchesCount int            `json:"dlpMatchesCount"`
	Tombstones      []Tombstone    `json:"tombstones"`
}

type SyncReconcileRequest struct {
	DeviceID     string `json:"deviceId"`
	LastLocalSeq int64  `json:"lastLocalSeq"`
	SessionCount int    `json:"sessionCount"`
	MessageCount int    `json:"messageCount"`
	DigestSHA256 string `json:"digestSha256"`
}

type SeqRange struct {
	FromSeq int64 `json:"fromSeq"`
	ToSeq   int64 `json:"toSeq"`
}

type SyncReconcileResult struct {
	InSync             bool        `json:"inSync"`
	ServerAckedSeq     int64       `json:"serverAckedSeq"`
	ServerSessionCount int         `json:"serverSessionCount"`
	ServerMessageCount int         `json:"serverMessageCount"`
	MissingRanges      []SeqRange  `json:"missingRanges"`
	Tombstones         []Tombstone `json:"tombstones"`
}

type ArtifactUploadTicketRequest struct {
	DeviceID      string `json:"deviceId"`
	SessionID     string `json:"sessionId"`
	MessageID     string `json:"messageId,omitempty"`
	FileName      string `json:"fileName"`
	MimeType      string `json:"mimeType"`
	SizeBytes     int64  `json:"sizeBytes"`
	ContentSHA256 string `json:"contentSha256"`
}

type ArtifactUploadTicket struct {
	ArtifactID     string     `json:"artifactId"`
	UploadMode     string     `json:"uploadMode"`
	UploadURL      string     `json:"uploadUrl,omitempty"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	PolicyDecision string     `json:"policyDecision"`
}

type UsageSummary struct {
	UserID            string    `json:"userId"`
	PeriodStart       time.Time `json:"periodStart"`
	PeriodEnd         time.Time `json:"periodEnd"`
	SessionCount      int       `json:"sessionCount"`
	MessageCount      int       `json:"messageCount"`
	ToolTraceCount    int       `json:"toolTraceCount"`
	ArtifactCount     int       `json:"artifactCount"`
	SyncedDeviceCount int       `json:"syncedDeviceCount"`
	DLPMatchedCount   int       `json:"dlpMatchedCount"`
}

type FeedbackRequest struct {
	DeviceID             string `json:"deviceId"`
	AppVersion           string `json:"appVersion"`
	Category             string `json:"category"`
	Summary              string `json:"summary"`
	Details              string `json:"details,omitempty"`
	DiagnosticLogExcerpt string `json:"diagnosticLogExcerpt,omitempty"`
	SessionID            string `json:"sessionId,omitempty"`
}

type FeedbackReceipt struct {
	FeedbackID string    `json:"feedbackId"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
}

type SyncEventRecord struct {
	ID              string
	UserID          string
	DeviceID        string
	LocalSeq        int64
	EntityType      string
	EntityID        string
	SessionID       string
	PayloadJSON     string
	ContentSHA256   string
	WorkspacePath   string
	Tags            []string
	TeamIDs         []string
	DLPStatus       string
	DLPDataLevel    string
	DLPMatchedRules []string
	OccurredAt      time.Time
	IngestedAt      time.Time
}

type ArtifactRecord struct {
	ID                string
	UserID            string
	DeviceID          string
	ExternalSessionID string
	ExternalMessageID string
	SourceMessageID   string
	FileName          string
	MimeType          string
	SizeBytes         int64
	ContentSHA256     string
	UploadMode        string
	StorageKey        string
	SpaceName         string
	Category          string
	Favorite          bool
	DLPStatus         string
	CreatedAt         time.Time
}

type FeedbackRecord struct {
	ID                   string
	UserID               string
	DeviceID             string
	AppVersion           string
	Category             string
	Summary              string
	Details              string
	DiagnosticLogExcerpt string
	SessionID            string
	Status               string
	CreatedAt            time.Time
}

type SyncStats struct {
	AckedSeq        int64
	SessionCount    int
	MessageCount    int
	ToolTraceCount  int
	ArtifactCount   int
	DeviceCount     int
	DLPMatchedCount int
	PresentSeqs     []int64
}

type Repository interface {
	UpsertDevice(ctx context.Context, userID string, req DeviceRegisterRequest, now time.Time) (Device, bool, error)
	GetDevice(ctx context.Context, userID, deviceID string) (Device, bool, error)
	RecordOutboxEvent(ctx context.Context, record SyncEventRecord) (bool, error)
	RecordOutboxBatch(ctx context.Context, records []SyncEventRecord) (accepted int, duplicates int, ackedSeq int64, err error)
	GetSyncStats(ctx context.Context, userID, deviceID string, reconciledAt *time.Time) (SyncStats, error)
	GetUsageStats(ctx context.Context, userID string) (SyncStats, error)
	CreateArtifact(ctx context.Context, record ArtifactRecord) error
	CreateFeedback(ctx context.Context, record FeedbackRecord) error
	ListCatalogAssets(ctx context.Context, filter CatalogFilter) ([]CatalogAsset, error)
	CreateCatalogAsset(ctx context.Context, asset CatalogAsset) error
	GetCatalogAsset(ctx context.Context, assetID string) (CatalogAsset, bool, error)
	IncrementCatalogCloneCount(ctx context.Context, assetID string, now time.Time) (CatalogAsset, bool, error)
	ListProjectThreads(ctx context.Context, userID, projectID string) ([]ProjectThread, error)
	CreateProjectThread(ctx context.Context, thread ProjectThread) error
	ResolveProjectThread(ctx context.Context, userID, projectID, threadID, status, summary string, now time.Time) (ProjectThread, bool, error)
	ListMemories(ctx context.Context, userID, scope, projectID string) ([]MemoryItem, error)
	UpsertMemory(ctx context.Context, item MemoryItem) (MemoryItem, error)
	DeleteMemory(ctx context.Context, userID, memoryID string) (bool, error)
	ListMaterials(ctx context.Context, userID string, filter MaterialFilter) ([]MaterialItem, error)
	SetMaterialFavorite(ctx context.Context, userID, artifactID string, req MaterialFavoriteRequest) (MaterialItem, bool, error)
	GetAdminOverview(ctx context.Context) (AdminOverview, error)
	ListAdminSessions(ctx context.Context, filter AdminSessionFilter) ([]AdminSessionSummary, error)
	GetAdminSessionRaw(ctx context.Context, sessionID string) (RawSessionDetail, bool, error)
	UpdateSessionTags(ctx context.Context, sessionID string, tags []string, now time.Time) (AdminSessionSummary, bool, error)
	CreateExtractionRecord(ctx context.Context, record ExtractionRecord) error
	GetSeatSettings(ctx context.Context) (SeatSettings, error)
	UpsertSeatSettings(ctx context.Context, settings SeatSettings) (SeatSettings, error)
	GetSeatByUserID(ctx context.Context, userID string) (Seat, bool, error)
	ListSeats(ctx context.Context) ([]Seat, error)
	CountActiveSeats(ctx context.Context, now time.Time) (int, error)
	UpsertSeat(ctx context.Context, seat Seat) (Seat, error)
	UpsertSeatWithLimit(ctx context.Context, seat Seat, now time.Time) (Seat, error)
	RevokeSeat(ctx context.Context, userID string, now time.Time) (Seat, bool, error)
	ListInvites(ctx context.Context) ([]Invite, error)
	CreateInvite(ctx context.Context, invite Invite) (Invite, error)
	RevokeInvite(ctx context.Context, inviteID string, now time.Time) (Invite, bool, error)
	RedeemInviteAndGrantSeat(ctx context.Context, code string, seat Seat, seatLimit int, now time.Time) (Seat, Invite, error)
}
