package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	domainwork "github.com/opensoha/soha/internal/domain/work"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type MemoryRepository struct {
	mu           sync.Mutex
	devices      map[string]domainwork.Device
	cursors      map[string]int64
	events       map[string]domainwork.SyncEventRecord
	seqsByDev    map[string]map[int64]struct{}
	sessions     map[string]struct{}
	messages     map[string]struct{}
	traces       map[string]struct{}
	artifacts    map[string]domainwork.ArtifactRecord
	feedback     map[string]domainwork.FeedbackRecord
	catalog      map[string]domainwork.CatalogAsset
	threads      map[string]domainwork.ProjectThread
	memories     map[string]domainwork.MemoryItem
	sessionRecs  map[string]domainwork.AdminSessionSummary
	messageRecs  map[string][]domainwork.RawSessionMessage
	traceRecs    map[string][]domainwork.AdminSessionToolTrace
	extractions  map[string][]domainwork.ExtractionRecord
	seenMsgIDs   map[string]struct{}
	seenTraceIDs map[string]struct{}
	seatSettings *domainwork.SeatSettings
	seats        map[string]domainwork.Seat
	invites      map[string]domainwork.Invite
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		devices:      make(map[string]domainwork.Device),
		cursors:      make(map[string]int64),
		events:       make(map[string]domainwork.SyncEventRecord),
		seqsByDev:    make(map[string]map[int64]struct{}),
		sessions:     make(map[string]struct{}),
		messages:     make(map[string]struct{}),
		traces:       make(map[string]struct{}),
		artifacts:    make(map[string]domainwork.ArtifactRecord),
		feedback:     make(map[string]domainwork.FeedbackRecord),
		catalog:      make(map[string]domainwork.CatalogAsset),
		threads:      make(map[string]domainwork.ProjectThread),
		memories:     make(map[string]domainwork.MemoryItem),
		sessionRecs:  make(map[string]domainwork.AdminSessionSummary),
		messageRecs:  make(map[string][]domainwork.RawSessionMessage),
		traceRecs:    make(map[string][]domainwork.AdminSessionToolTrace),
		extractions:  make(map[string][]domainwork.ExtractionRecord),
		seenMsgIDs:   make(map[string]struct{}),
		seenTraceIDs: make(map[string]struct{}),
		seats:        make(map[string]domainwork.Seat),
		invites:      make(map[string]domainwork.Invite),
	}
}

func deviceKey(userID, deviceID string) string { return userID + "\x00" + deviceID }
func eventKey(userID, deviceID string, seq int64) string {
	return fmt.Sprintf("%s\x00%s\x00%d", userID, deviceID, seq)
}

func (r *MemoryRepository) UpsertDevice(_ context.Context, userID string, req domainwork.DeviceRegisterRequest, now time.Time) (domainwork.Device, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := deviceKey(userID, req.DeviceID)
	existing, found := r.devices[k]
	if found {
		existing.Hostname = req.Hostname
		existing.OS = req.OS
		existing.Arch = req.Arch
		existing.AppVersion = req.AppVersion
		existing.DeviceFingerprint = req.DeviceFingerprint
		existing.LastSeenAt = now
		existing.UpdatedAt = now
		r.devices[k] = existing
		return existing, false, nil
	}
	dev := domainwork.Device{
		ID:                uuid.NewString(),
		UserID:            userID,
		DeviceID:          req.DeviceID,
		Hostname:          req.Hostname,
		OS:                req.OS,
		Arch:              req.Arch,
		AppVersion:        req.AppVersion,
		DeviceFingerprint: req.DeviceFingerprint,
		Status:            domainwork.DeviceStatusActive,
		LastSeenAt:        now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	r.devices[k] = dev
	return dev, true, nil
}

func (r *MemoryRepository) GetDevice(_ context.Context, userID, deviceID string) (domainwork.Device, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dev, ok := r.devices[deviceKey(userID, deviceID)]
	return dev, ok, nil
}

func (r *MemoryRepository) RecordOutboxEvent(_ context.Context, record domainwork.SyncEventRecord) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recordOutboxEventLocked(record), nil
}

func (r *MemoryRepository) RecordOutboxBatch(_ context.Context, records []domainwork.SyncEventRecord) (int, int, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	accepted, duplicates := 0, 0
	var maxSeq int64
	var userID, deviceID string
	for _, record := range records {
		userID, deviceID = record.UserID, record.DeviceID
		if r.recordOutboxEventLocked(record) {
			duplicates++
		} else {
			accepted++
		}
		if record.LocalSeq > maxSeq {
			maxSeq = record.LocalSeq
		}
	}
	if userID != "" && deviceID != "" {
		if cur := r.cursors[deviceKey(userID, deviceID)]; cur > maxSeq {
			maxSeq = cur
		}
	}
	return accepted, duplicates, maxSeq, nil
}

func (r *MemoryRepository) recordOutboxEventLocked(record domainwork.SyncEventRecord) bool {
	ek := eventKey(record.UserID, record.DeviceID, record.LocalSeq)
	if _, exists := r.events[ek]; exists {
		return true
	}
	r.events[ek] = record
	dk := deviceKey(record.UserID, record.DeviceID)
	if record.LocalSeq > r.cursors[dk] {
		r.cursors[dk] = record.LocalSeq
	}
	if r.seqsByDev[dk] == nil {
		r.seqsByDev[dk] = make(map[int64]struct{})
	}
	r.seqsByDev[dk][record.LocalSeq] = struct{}{}
	switch record.EntityType {
	case domainwork.EntitySession:
		r.sessions[record.UserID+"\x00"+record.EntityID] = struct{}{}
	case domainwork.EntityMessage:
		r.messages[record.UserID+"\x00"+record.EntityID] = struct{}{}
	case domainwork.EntityToolTrace:
		r.traces[record.UserID+"\x00"+record.EntityID] = struct{}{}
	}
	r.projectMemoryEntityLocked(record)
	return false
}

func (r *MemoryRepository) GetSyncStats(_ context.Context, userID, deviceID string, _ *time.Time) (domainwork.SyncStats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dk := deviceKey(userID, deviceID)
	seqs := make([]int64, 0, len(r.seqsByDev[dk]))
	for seq := range r.seqsByDev[dk] {
		seqs = append(seqs, seq)
	}
	slices.Sort(seqs)
	stats := domainwork.SyncStats{
		AckedSeq:    r.cursors[dk],
		PresentSeqs: seqs,
	}
	for _, ev := range r.events {
		if ev.UserID != userID {
			continue
		}
		switch ev.EntityType {
		case domainwork.EntitySession:
			stats.SessionCount++
		case domainwork.EntityMessage:
			stats.MessageCount++
		}
	}
	return stats, nil
}

func (r *MemoryRepository) GetUsageStats(_ context.Context, userID string) (domainwork.SyncStats, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var stats domainwork.SyncStats
	for _, dev := range r.devices {
		if dev.UserID == userID {
			stats.DeviceCount++
		}
	}
	for _, ev := range r.events {
		if ev.UserID != userID {
			continue
		}
		switch ev.EntityType {
		case domainwork.EntitySession:
			stats.SessionCount++
		case domainwork.EntityMessage:
			stats.MessageCount++
		case domainwork.EntityToolTrace:
			stats.ToolTraceCount++
		}
		if ev.DLPStatus == "matched" {
			stats.DLPMatchedCount++
		}
	}
	for _, art := range r.artifacts {
		if art.UserID == userID {
			stats.ArtifactCount++
		}
	}
	return stats, nil
}

func (r *MemoryRepository) CreateArtifact(_ context.Context, record domainwork.ArtifactRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.artifacts[record.ID] = record
	return nil
}

func (r *MemoryRepository) CreateFeedback(_ context.Context, record domainwork.FeedbackRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.feedback[record.ID] = record
	return nil
}

type GORMRepository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

type deviceRow struct {
	ID                string    `gorm:"column:id;primaryKey"`
	UserID            string    `gorm:"column:user_id"`
	DeviceID          string    `gorm:"column:device_id"`
	Hostname          string    `gorm:"column:hostname"`
	OS                string    `gorm:"column:os"`
	Arch              string    `gorm:"column:arch"`
	AppVersion        string    `gorm:"column:app_version"`
	DeviceFingerprint string    `gorm:"column:device_fingerprint"`
	Status            string    `gorm:"column:status"`
	LastSeenAt        time.Time `gorm:"column:last_seen_at"`
	CreatedAt         time.Time `gorm:"column:created_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at"`
}

func (deviceRow) TableName() string { return "work_devices" }

type syncCursorRow struct {
	UserID           string     `gorm:"column:user_id;primaryKey"`
	DeviceID         string     `gorm:"column:device_id;primaryKey"`
	AckedSeq         int64      `gorm:"column:acked_seq"`
	LastReconciledAt *time.Time `gorm:"column:last_reconciled_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

func (syncCursorRow) TableName() string { return "work_sync_cursors" }

type syncEventRow struct {
	ID              string    `gorm:"column:id;primaryKey"`
	UserID          string    `gorm:"column:user_id"`
	DeviceID        string    `gorm:"column:device_id"`
	LocalSeq        int64     `gorm:"column:local_seq"`
	EntityType      string    `gorm:"column:entity_type"`
	EntityID        string    `gorm:"column:entity_id"`
	SessionID       string    `gorm:"column:session_id"`
	PayloadJSON     string    `gorm:"column:payload_json"`
	ContentSHA256   string    `gorm:"column:content_sha256"`
	DLPStatus       string    `gorm:"column:dlp_status"`
	DLPDataLevel    string    `gorm:"column:dlp_data_level"`
	DLPMatchedRules string    `gorm:"column:dlp_matched_rules"`
	OccurredAt      time.Time `gorm:"column:occurred_at"`
	IngestedAt      time.Time `gorm:"column:ingested_at"`
}

func (syncEventRow) TableName() string { return "work_sync_events" }

type artifactRow struct {
	ID                string    `gorm:"column:id;primaryKey"`
	UserID            string    `gorm:"column:user_id"`
	DeviceID          string    `gorm:"column:device_id"`
	ExternalSessionID string    `gorm:"column:external_session_id"`
	ExternalMessageID string    `gorm:"column:external_message_id"`
	SourceMessageID   string    `gorm:"column:source_message_id"`
	FileName          string    `gorm:"column:file_name"`
	MimeType          string    `gorm:"column:mime_type"`
	SizeBytes         int64     `gorm:"column:size_bytes"`
	ContentSHA256     string    `gorm:"column:content_sha256"`
	UploadMode        string    `gorm:"column:upload_mode"`
	StorageKey        string    `gorm:"column:storage_key"`
	SpaceName         string    `gorm:"column:space_name"`
	Category          string    `gorm:"column:category"`
	Favorite          bool      `gorm:"column:favorite"`
	DLPStatus         string    `gorm:"column:dlp_status"`
	CreatedAt         time.Time `gorm:"column:created_at"`
}

func (artifactRow) TableName() string { return "work_artifacts" }

type feedbackRow struct {
	ID                   string    `gorm:"column:id;primaryKey"`
	UserID               string    `gorm:"column:user_id"`
	DeviceID             string    `gorm:"column:device_id"`
	AppVersion           string    `gorm:"column:app_version"`
	Category             string    `gorm:"column:category"`
	Summary              string    `gorm:"column:summary"`
	Details              string    `gorm:"column:details"`
	DiagnosticLogExcerpt string    `gorm:"column:diagnostic_log_excerpt"`
	SessionID            string    `gorm:"column:session_id"`
	Status               string    `gorm:"column:status"`
	CreatedAt            time.Time `gorm:"column:created_at"`
}

func (feedbackRow) TableName() string { return "work_feedback_reports" }

func (r *GORMRepository) UpsertDevice(ctx context.Context, userID string, req domainwork.DeviceRegisterRequest, now time.Time) (domainwork.Device, bool, error) {
	created := false
	var row deviceRow
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Where("user_id = ? AND device_id = ?", userID, req.DeviceID).First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			created = true
			row = deviceRow{
				ID:                uuid.NewString(),
				UserID:            userID,
				DeviceID:          req.DeviceID,
				Hostname:          req.Hostname,
				OS:                req.OS,
				Arch:              req.Arch,
				AppVersion:        req.AppVersion,
				DeviceFingerprint: req.DeviceFingerprint,
				Status:            domainwork.DeviceStatusActive,
				LastSeenAt:        now,
				CreatedAt:         now,
				UpdatedAt:         now,
			}
			return tx.Create(&row).Error
		}
		if err != nil {
			return err
		}
		row.Hostname = req.Hostname
		row.OS = req.OS
		row.Arch = req.Arch
		row.AppVersion = req.AppVersion
		row.DeviceFingerprint = req.DeviceFingerprint
		row.LastSeenAt = now
		row.UpdatedAt = now
		return tx.Save(&row).Error
	})
	if err != nil {
		return domainwork.Device{}, false, err
	}
	return domainwork.Device{
		ID: row.ID, UserID: row.UserID, DeviceID: row.DeviceID, Hostname: row.Hostname,
		OS: row.OS, Arch: row.Arch, AppVersion: row.AppVersion, DeviceFingerprint: row.DeviceFingerprint,
		Status: row.Status, LastSeenAt: row.LastSeenAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, created, nil
}

func (r *GORMRepository) GetDevice(ctx context.Context, userID, deviceID string) (domainwork.Device, bool, error) {
	var row deviceRow
	err := r.db.WithContext(ctx).Where("user_id = ? AND device_id = ?", userID, deviceID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domainwork.Device{}, false, nil
	}
	if err != nil {
		return domainwork.Device{}, false, err
	}
	return domainwork.Device{
		ID: row.ID, UserID: row.UserID, DeviceID: row.DeviceID, Hostname: row.Hostname,
		OS: row.OS, Arch: row.Arch, AppVersion: row.AppVersion, DeviceFingerprint: row.DeviceFingerprint,
		Status: row.Status, LastSeenAt: row.LastSeenAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}, true, nil
}

func (r *GORMRepository) RecordOutboxEvent(ctx context.Context, record domainwork.SyncEventRecord) (bool, error) {
	duplicate := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		dup, err := recordOutboxEventTx(tx, record)
		duplicate = dup
		return err
	})
	return duplicate, err
}

func (r *GORMRepository) RecordOutboxBatch(ctx context.Context, records []domainwork.SyncEventRecord) (int, int, int64, error) {
	if len(records) == 0 {
		return 0, 0, 0, nil
	}
	accepted, duplicates := 0, 0
	var ackedSeq int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, record := range records {
			dup, err := recordOutboxEventTx(tx, record)
			if err != nil {
				return err
			}
			if dup {
				duplicates++
			} else {
				accepted++
			}
			if record.LocalSeq > ackedSeq {
				ackedSeq = record.LocalSeq
			}
		}
		last := records[len(records)-1]
		var cursor syncCursorRow
		err := tx.Where("user_id = ? AND device_id = ?", last.UserID, last.DeviceID).First(&cursor).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if cursor.AckedSeq > ackedSeq {
			ackedSeq = cursor.AckedSeq
		}
		return nil
	})
	return accepted, duplicates, ackedSeq, err
}

func recordOutboxEventTx(tx *gorm.DB, record domainwork.SyncEventRecord) (bool, error) {
	rulesJSON, _ := json.Marshal(record.DLPMatchedRules)
	ev := syncEventRow{
		ID: record.ID, UserID: record.UserID, DeviceID: record.DeviceID, LocalSeq: record.LocalSeq,
		EntityType: record.EntityType, EntityID: record.EntityID, SessionID: record.SessionID,
		PayloadJSON: record.PayloadJSON, ContentSHA256: record.ContentSHA256,
		DLPStatus: record.DLPStatus, DLPDataLevel: record.DLPDataLevel, DLPMatchedRules: string(rulesJSON),
		OccurredAt: record.OccurredAt, IngestedAt: record.IngestedAt,
	}
	res := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "device_id"}, {Name: "local_seq"}},
		DoNothing: true,
	}).Create(&ev)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return true, nil
	}
	if err := tx.Exec(`
		INSERT INTO public.work_sync_cursors (user_id, device_id, acked_seq, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, device_id) DO UPDATE
		SET acked_seq = GREATEST(work_sync_cursors.acked_seq, EXCLUDED.acked_seq),
		    updated_at = EXCLUDED.updated_at`,
		record.UserID, record.DeviceID, record.LocalSeq, record.IngestedAt,
	).Error; err != nil {
		return false, err
	}
	if err := projectEntity(tx, record); err != nil {
		return false, err
	}
	return false, nil
}

func projectEntity(tx *gorm.DB, record domainwork.SyncEventRecord) error {
	payload := map[string]any{}
	_ = json.Unmarshal([]byte(record.PayloadJSON), &payload)
	str := func(key string) string {
		if v, ok := payload[key].(string); ok {
			return v
		}
		return ""
	}
	tagsJSON, _ := json.Marshal(nonNilStrings(record.Tags))
	teamIDsJSON, _ := json.Marshal(nonNilStrings(record.TeamIDs))
	switch record.EntityType {
	case domainwork.EntitySession:
		return tx.Exec(`
			INSERT INTO public.work_sessions (id, user_id, device_id, external_session_id, title, workspace_path, tags_json, team_ids_json, dlp_status, dlp_data_level, status, last_activity_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?)
			ON CONFLICT (user_id, external_session_id) DO UPDATE
			SET title = CASE WHEN EXCLUDED.title <> '' THEN EXCLUDED.title ELSE work_sessions.title END,
			    workspace_path = CASE WHEN EXCLUDED.workspace_path <> '' THEN EXCLUDED.workspace_path ELSE work_sessions.workspace_path END,
			    tags_json = CASE WHEN EXCLUDED.tags_json <> '[]' THEN EXCLUDED.tags_json ELSE work_sessions.tags_json END,
			    team_ids_json = CASE WHEN EXCLUDED.team_ids_json <> '[]' THEN EXCLUDED.team_ids_json ELSE work_sessions.team_ids_json END,
			    dlp_status = CASE WHEN EXCLUDED.dlp_status = 'matched' THEN 'matched' ELSE work_sessions.dlp_status END,
			    dlp_data_level = CASE WHEN EXCLUDED.dlp_status = 'matched' AND EXCLUDED.dlp_data_level <> '' THEN EXCLUDED.dlp_data_level ELSE work_sessions.dlp_data_level END,
			    last_activity_at = GREATEST(work_sessions.last_activity_at, EXCLUDED.last_activity_at),
			    updated_at = EXCLUDED.updated_at`,
			uuid.NewString(), record.UserID, record.DeviceID, record.EntityID,
			str("title"), record.WorkspacePath, string(tagsJSON), string(teamIDsJSON), record.DLPStatus, record.DLPDataLevel,
			record.OccurredAt, record.IngestedAt, record.IngestedAt,
		).Error
	case domainwork.EntityMessage:
		res := tx.Exec(`
			INSERT INTO public.work_messages (id, user_id, device_id, external_session_id, external_message_id, role, content_preview, model_id, feedback_kind, dlp_status, dlp_data_level, occurred_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (user_id, external_message_id) DO NOTHING`,
			uuid.NewString(), record.UserID, record.DeviceID, record.SessionID, record.EntityID,
			str("role"), truncateRunes(str("content"), 500), str("modelId"), str("feedbackKind"),
			record.DLPStatus, record.DLPDataLevel, record.OccurredAt, record.IngestedAt,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		return tx.Exec(`
			INSERT INTO public.work_sessions (id, user_id, device_id, external_session_id, title, workspace_path, tags_json, team_ids_json, dlp_status, dlp_data_level, status, message_count, tool_trace_count, last_activity_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, '', '', ?, ?, ?, ?, 'active', 1, 0, ?, ?, ?)
			ON CONFLICT (user_id, external_session_id) DO UPDATE
			SET message_count = work_sessions.message_count + 1,
			    tags_json = CASE WHEN work_sessions.tags_json = '[]' AND EXCLUDED.tags_json <> '[]' THEN EXCLUDED.tags_json ELSE work_sessions.tags_json END,
			    team_ids_json = CASE WHEN work_sessions.team_ids_json = '[]' AND EXCLUDED.team_ids_json <> '[]' THEN EXCLUDED.team_ids_json ELSE work_sessions.team_ids_json END,
			    dlp_status = CASE WHEN EXCLUDED.dlp_status = 'matched' THEN 'matched' ELSE work_sessions.dlp_status END,
			    dlp_data_level = CASE WHEN EXCLUDED.dlp_status = 'matched' AND EXCLUDED.dlp_data_level <> '' THEN EXCLUDED.dlp_data_level ELSE work_sessions.dlp_data_level END,
			    last_activity_at = GREATEST(work_sessions.last_activity_at, EXCLUDED.last_activity_at),
			    updated_at = EXCLUDED.updated_at`,
			uuid.NewString(), record.UserID, record.DeviceID, record.SessionID,
			string(tagsJSON), string(teamIDsJSON), record.DLPStatus, record.DLPDataLevel,
			record.OccurredAt, record.IngestedAt, record.IngestedAt,
		).Error
	case domainwork.EntityToolTrace:
		dur := int64(0)
		if v, ok := payload["durationMs"].(float64); ok {
			dur = int64(v)
		}
		res := tx.Exec(`
			INSERT INTO public.work_tool_traces (id, user_id, device_id, external_session_id, external_trace_id, tool_name, permission_mode, status, duration_ms, dlp_status, occurred_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (user_id, external_trace_id) DO NOTHING`,
			uuid.NewString(), record.UserID, record.DeviceID, record.SessionID, record.EntityID,
			str("toolName"), str("permissionMode"), str("status"), dur,
			record.DLPStatus, record.OccurredAt, record.IngestedAt,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		return tx.Exec(`
			INSERT INTO public.work_sessions (id, user_id, device_id, external_session_id, title, workspace_path, tags_json, team_ids_json, dlp_status, dlp_data_level, status, message_count, tool_trace_count, last_activity_at, created_at, updated_at)
			VALUES (?, ?, ?, ?, '', '', ?, ?, ?, ?, 'active', 0, 1, ?, ?, ?)
			ON CONFLICT (user_id, external_session_id) DO UPDATE
			SET tool_trace_count = work_sessions.tool_trace_count + 1,
			    tags_json = CASE WHEN work_sessions.tags_json = '[]' AND EXCLUDED.tags_json <> '[]' THEN EXCLUDED.tags_json ELSE work_sessions.tags_json END,
			    team_ids_json = CASE WHEN work_sessions.team_ids_json = '[]' AND EXCLUDED.team_ids_json <> '[]' THEN EXCLUDED.team_ids_json ELSE work_sessions.team_ids_json END,
			    dlp_status = CASE WHEN EXCLUDED.dlp_status = 'matched' THEN 'matched' ELSE work_sessions.dlp_status END,
			    dlp_data_level = CASE WHEN EXCLUDED.dlp_status = 'matched' AND EXCLUDED.dlp_data_level <> '' THEN EXCLUDED.dlp_data_level ELSE work_sessions.dlp_data_level END,
			    last_activity_at = GREATEST(work_sessions.last_activity_at, EXCLUDED.last_activity_at),
			    updated_at = EXCLUDED.updated_at`,
			uuid.NewString(), record.UserID, record.DeviceID, record.SessionID,
			string(tagsJSON), string(teamIDsJSON), record.DLPStatus, record.DLPDataLevel,
			record.OccurredAt, record.IngestedAt, record.IngestedAt,
		).Error
	default:
		return nil
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func (r *GORMRepository) GetSyncStats(ctx context.Context, userID, deviceID string, reconciledAt *time.Time) (domainwork.SyncStats, error) {
	var stats domainwork.SyncStats
	var cursor syncCursorRow
	if err := r.db.WithContext(ctx).Where("user_id = ? AND device_id = ?", userID, deviceID).First(&cursor).Error; err == nil {
		stats.AckedSeq = cursor.AckedSeq
		if reconciledAt != nil {
			if updErr := r.db.WithContext(ctx).Model(&syncCursorRow{}).
				Where("user_id = ? AND device_id = ?", userID, deviceID).
				Update("last_reconciled_at", *reconciledAt).Error; updErr != nil {
				return stats, updErr
			}
		}
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return stats, err
	}
	var seqs []int64
	if err := r.db.WithContext(ctx).Model(&syncEventRow{}).
		Where("user_id = ? AND device_id = ?", userID, deviceID).
		Order("local_seq ASC").Pluck("local_seq", &seqs).Error; err != nil {
		return stats, err
	}
	stats.PresentSeqs = seqs
	var sessionCount, messageCount int64
	if err := r.db.WithContext(ctx).Table("work_sessions").Where("user_id = ?", userID).Count(&sessionCount).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_messages").Where("user_id = ?", userID).Count(&messageCount).Error; err != nil {
		return stats, err
	}
	stats.SessionCount = int(sessionCount)
	stats.MessageCount = int(messageCount)
	return stats, nil
}

func (r *GORMRepository) GetUsageStats(ctx context.Context, userID string) (domainwork.SyncStats, error) {
	var stats domainwork.SyncStats
	var sc, mc, tc, ac, dc, dlp int64
	if err := r.db.WithContext(ctx).Table("work_sessions").Where("user_id = ?", userID).Count(&sc).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_messages").Where("user_id = ?", userID).Count(&mc).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_tool_traces").Where("user_id = ?", userID).Count(&tc).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_artifacts").Where("user_id = ?", userID).Count(&ac).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_devices").Where("user_id = ?", userID).Count(&dc).Error; err != nil {
		return stats, err
	}
	if err := r.db.WithContext(ctx).Table("work_sync_events").Where("user_id = ? AND dlp_status = ?", userID, "matched").Count(&dlp).Error; err != nil {
		return stats, err
	}
	stats.SessionCount = int(sc)
	stats.MessageCount = int(mc)
	stats.ToolTraceCount = int(tc)
	stats.ArtifactCount = int(ac)
	stats.DeviceCount = int(dc)
	stats.DLPMatchedCount = int(dlp)
	return stats, nil
}

func (r *GORMRepository) CreateArtifact(ctx context.Context, record domainwork.ArtifactRecord) error {
	spaceName := record.SpaceName
	if spaceName == "" {
		spaceName = "default"
	}
	category := record.Category
	if category == "" {
		category = "document"
	}
	sourceMsgID := record.SourceMessageID
	if sourceMsgID == "" {
		sourceMsgID = record.ExternalMessageID
	}
	row := artifactRow{
		ID: record.ID, UserID: record.UserID, DeviceID: record.DeviceID,
		ExternalSessionID: record.ExternalSessionID, ExternalMessageID: record.ExternalMessageID,
		SourceMessageID: sourceMsgID,
		FileName:        record.FileName, MimeType: record.MimeType, SizeBytes: record.SizeBytes,
		ContentSHA256: record.ContentSHA256, UploadMode: record.UploadMode, StorageKey: record.StorageKey,
		SpaceName: spaceName, Category: category, Favorite: record.Favorite,
		DLPStatus: record.DLPStatus, CreatedAt: record.CreatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}

func (r *GORMRepository) CreateFeedback(ctx context.Context, record domainwork.FeedbackRecord) error {
	row := feedbackRow{
		ID: record.ID, UserID: record.UserID, DeviceID: record.DeviceID, AppVersion: record.AppVersion,
		Category: record.Category, Summary: record.Summary, Details: record.Details,
		DiagnosticLogExcerpt: record.DiagnosticLogExcerpt, SessionID: record.SessionID,
		Status: record.Status, CreatedAt: record.CreatedAt,
	}
	return r.db.WithContext(ctx).Create(&row).Error
}
