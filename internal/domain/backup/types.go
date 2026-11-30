package backup

import (
	"encoding/json"
	"time"
)

const SnapshotMagic = "SOHABKP1"

type TriggerType string

const (
	TriggerManual     TriggerType = "manual"
	TriggerScheduled  TriggerType = "scheduled"
	TriggerPreRestore TriggerType = "pre_restore"
)

type Status string

const (
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusRestored  Status = "restored"
)

type EncryptionAlgorithm string

const EncryptionAlgorithmAES256GCM EncryptionAlgorithm = "aes-256-gcm"

type Config struct {
	Enabled             bool
	ScheduleEnabled     bool
	IntervalHours       int
	RetentionCount      int
	Endpoint            string
	Bucket              string
	Prefix              string
	Region              string
	ForcePathStyle      bool
	AccessKeyPreview    string
	HasCredentials      bool
	HasEncryptionKey    bool
	EncryptionAlgorithm EncryptionAlgorithm
	KeyFingerprint      string
	LastScheduledRunAt  *time.Time
	NextScheduledRunAt  *time.Time
	LastError           string
	UpdatedBy           string
	UpdatedAt           time.Time
}

type StoredConfig struct {
	Enabled              bool
	ScheduleEnabled      bool
	IntervalHours        int
	RetentionCount       int
	Endpoint             string
	Bucket               string
	Prefix               string
	Region               string
	ForcePathStyle       bool
	AccessKeyPreview     string
	EncryptedCredentials string
	EncryptedPassphrase  string
	KeyFingerprint       string
	LastScheduledRunAt   *time.Time
	NextScheduledRunAt   *time.Time
	LastError            string
	UpdatedBy            string
	UpdatedAt            time.Time
}

type ConfigInput struct {
	Enabled              bool
	ScheduleEnabled      bool
	IntervalHours        int
	RetentionCount       int
	Endpoint             string
	Bucket               string
	Prefix               string
	Region               string
	ForcePathStyle       bool
	AccessKeyID          string
	SecretAccessKey      string
	EncryptionPassphrase string
}

type ConfigTestInput struct {
	Endpoint             string
	Bucket               string
	Prefix               string
	Region               string
	ForcePathStyle       bool
	AccessKeyID          string
	SecretAccessKey      string
	EncryptionPassphrase string
}

type Record struct {
	ID                     string
	TriggerType            TriggerType
	Status                 Status
	ObjectKey              string
	SizeBytes              int64
	SHA256Digest           string
	EncryptionAlgorithm    EncryptionAlgorithm
	KeyFingerprint         string
	SchemaMigrationVersion int
	TableCounts            []TableCount
	Note                   string
	ErrorMessage           string
	CreatedBy              string
	StartedAt              time.Time
	CompletedAt            *time.Time
	RestoredAt             *time.Time
}

type TableCount struct {
	Table string
	Rows  int
}

type SnapshotHeader struct {
	Magic                  string    `json:"magic"`
	SchemaMigrationVersion int       `json:"schemaMigrationVersion"`
	KeyFingerprint         string    `json:"keyFingerprint"`
	CreatedAt              time.Time `json:"createdAt"`
}

type TableSnapshot struct {
	Name     string          `json:"name"`
	RowCount int             `json:"rowCount"`
	Rows     json.RawMessage `json:"rows"`
}

type Snapshot struct {
	Header SnapshotHeader  `json:"header"`
	Tables []TableSnapshot `json:"tables"`
}

func (s Snapshot) TableCounts() []TableCount {
	counts := make([]TableCount, 0, len(s.Tables))
	for _, table := range s.Tables {
		counts = append(counts, TableCount{Table: table.Name, Rows: table.RowCount})
	}
	return counts
}

func (s Snapshot) TableNames() []string {
	names := make([]string, 0, len(s.Tables))
	for _, table := range s.Tables {
		names = append(names, table.Name)
	}
	return names
}

type ConnectionTestResult struct {
	Reachable        bool
	BucketAccessible bool
	WriteVerified    bool
	EncryptionReady  bool
	CheckedAt        time.Time
	Message          string
}

type RestoreInput struct {
	DryRun          bool
	ConfirmBackupID string
}

type RestoreResult struct {
	BackupID               string
	DryRun                 bool
	VerifiedIntegrity      bool
	SchemaMigrationVersion int
	RestoredTables         []string
	PreRestoreBackupID     string
	Message                string
	CompletedAt            time.Time
}

type ObjectStoreConfig struct {
	Endpoint        string
	Bucket          string
	Prefix          string
	Region          string
	ForcePathStyle  bool
	AccessKeyID     string
	SecretAccessKey string
}

type ProbeResult struct {
	Reachable        bool
	BucketAccessible bool
	WriteVerified    bool
	Message          string
}
