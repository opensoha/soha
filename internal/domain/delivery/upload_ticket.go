package delivery

import "time"

const (
	UploadTicketStatusIssued    = "issued"
	UploadTicketStatusCompleted = "completed"
	UploadTicketStatusExpired   = "expired"

	UploadModeSingle  = "single"
	UploadModeChunked = "chunked"
)

type ArtifactUploadPart struct {
	PartNumber int       `json:"partNumber"`
	SizeBytes  int64     `json:"sizeBytes"`
	SHA256     string    `json:"sha256"`
	StorageKey string    `json:"storageKey,omitempty"`
	UploadedAt time.Time `json:"uploadedAt,omitempty"`
}

type ArtifactUploadTicket struct {
	ID                   string               `json:"id"`
	ExecutionTaskID      string               `json:"executionTaskId"`
	ExecutionAttempt     int                  `json:"executionAttempt,omitempty"`
	ReleaseBundleID      string               `json:"releaseBundleId,omitempty"`
	ArtifactKind         string               `json:"artifactKind"`
	RelativePath         string               `json:"relativePath"`
	ContentType          string               `json:"contentType"`
	MaxBytes             int64                `json:"maxBytes"`
	StorageIntegrationID string               `json:"storageIntegrationId,omitempty"`
	UploadMode           string               `json:"uploadMode,omitempty"`
	ExpectedPartCount    int                  `json:"expectedPartCount,omitempty"`
	UploadedParts        []ArtifactUploadPart `json:"uploadedParts,omitempty"`
	FileMetadata         map[string]string    `json:"fileMetadata,omitempty"`
	TokenHash            string               `json:"-"`
	UploadToken          string               `json:"uploadToken,omitempty"`
	UploadURL            string               `json:"uploadUrl,omitempty"`
	Status               string               `json:"status"`
	StorageKey           string               `json:"storageKey,omitempty"`
	SHA256               string               `json:"sha256,omitempty"`
	SizeBytes            int64                `json:"sizeBytes,omitempty"`
	ArtifactID           string               `json:"artifactId,omitempty"`
	ExpiresAt            time.Time            `json:"expiresAt"`
	CompletedAt          *time.Time           `json:"completedAt,omitempty"`
	CreatedAt            time.Time            `json:"createdAt"`
}
