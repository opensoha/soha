package delivery

import "time"

const (
	UploadTicketStatusIssued    = "issued"
	UploadTicketStatusCompleted = "completed"
	UploadTicketStatusExpired   = "expired"
)

type ArtifactUploadTicket struct {
	ID               string     `json:"id"`
	ExecutionTaskID  string     `json:"executionTaskId"`
	ExecutionAttempt int        `json:"executionAttempt,omitempty"`
	ReleaseBundleID  string     `json:"releaseBundleId,omitempty"`
	ArtifactKind     string     `json:"artifactKind"`
	RelativePath     string     `json:"relativePath"`
	ContentType      string     `json:"contentType"`
	MaxBytes         int64      `json:"maxBytes"`
	TokenHash        string     `json:"-"`
	UploadToken      string     `json:"uploadToken,omitempty"`
	UploadURL        string     `json:"uploadUrl,omitempty"`
	Status           string     `json:"status"`
	StorageKey       string     `json:"storageKey,omitempty"`
	SHA256           string     `json:"sha256,omitempty"`
	SizeBytes        int64      `json:"sizeBytes,omitempty"`
	ArtifactID       string     `json:"artifactId,omitempty"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	CompletedAt      *time.Time `json:"completedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
}
