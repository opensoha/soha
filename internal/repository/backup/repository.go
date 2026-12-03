package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

const defaultTenantID = "default"

var ErrNotFound = fmt.Errorf("%w: control-plane backup not found", apperrors.ErrNotFound)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) GetSettings(ctx context.Context) (domainbackup.StoredConfig, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT enabled, schedule_enabled, interval_hours, retention_count,
		       endpoint, bucket, prefix, region, force_path_style,
		       access_key_preview, encrypted_credentials_blob, encrypted_passphrase_blob,
		       key_fingerprint, last_scheduled_run_at, next_scheduled_run_at, last_error,
		       updated_by, updated_at
		FROM public.control_plane_backup_settings
		WHERE tenant_id = ?
		LIMIT 1
	`, defaultTenantID).Row()

	var (
		item            domainbackup.StoredConfig
		lastScheduledAt sql.NullTime
		nextScheduledAt sql.NullTime
	)
	err := row.Scan(
		&item.Enabled, &item.ScheduleEnabled, &item.IntervalHours, &item.RetentionCount,
		&item.Endpoint, &item.Bucket, &item.Prefix, &item.Region, &item.ForcePathStyle,
		&item.AccessKeyPreview, &item.EncryptedCredentials, &item.EncryptedPassphrase,
		&item.KeyFingerprint, &lastScheduledAt, &nextScheduledAt, &item.LastError,
		&item.UpdatedBy, &item.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domainbackup.StoredConfig{}, fmt.Errorf("%w: control-plane backup settings are not initialized", apperrors.ErrNotFound)
	}
	if err != nil {
		return domainbackup.StoredConfig{}, fmt.Errorf("load control-plane backup settings: %w", err)
	}
	item.LastScheduledRunAt = nullableTime(lastScheduledAt)
	item.NextScheduledRunAt = nullableTime(nextScheduledAt)
	return item, nil
}

func (r *Repository) SaveSettings(ctx context.Context, item domainbackup.StoredConfig) error {
	err := r.db.WithContext(ctx).Exec(`
		INSERT INTO public.control_plane_backup_settings (
			tenant_id, enabled, schedule_enabled, interval_hours, retention_count,
			endpoint, bucket, prefix, region, force_path_style,
			access_key_preview, encrypted_credentials_blob, encrypted_passphrase_blob,
			key_fingerprint, last_scheduled_run_at, next_scheduled_run_at, last_error,
			updated_by, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			schedule_enabled = EXCLUDED.schedule_enabled,
			interval_hours = EXCLUDED.interval_hours,
			retention_count = EXCLUDED.retention_count,
			endpoint = EXCLUDED.endpoint,
			bucket = EXCLUDED.bucket,
			prefix = EXCLUDED.prefix,
			region = EXCLUDED.region,
			force_path_style = EXCLUDED.force_path_style,
			access_key_preview = EXCLUDED.access_key_preview,
			encrypted_credentials_blob = EXCLUDED.encrypted_credentials_blob,
			encrypted_passphrase_blob = EXCLUDED.encrypted_passphrase_blob,
			key_fingerprint = EXCLUDED.key_fingerprint,
			last_scheduled_run_at = EXCLUDED.last_scheduled_run_at,
			next_scheduled_run_at = EXCLUDED.next_scheduled_run_at,
			last_error = EXCLUDED.last_error,
			updated_by = EXCLUDED.updated_by,
			updated_at = EXCLUDED.updated_at
	`, defaultTenantID, item.Enabled, item.ScheduleEnabled, item.IntervalHours, item.RetentionCount,
		item.Endpoint, item.Bucket, item.Prefix, item.Region, item.ForcePathStyle,
		item.AccessKeyPreview, item.EncryptedCredentials, item.EncryptedPassphrase,
		item.KeyFingerprint, item.LastScheduledRunAt, item.NextScheduledRunAt, item.LastError,
		item.UpdatedBy, item.UpdatedAt).Error
	if err != nil {
		return fmt.Errorf("save control-plane backup settings: %w", err)
	}
	return nil
}

func (r *Repository) CreateRecord(ctx context.Context, item domainbackup.Record) error {
	counts, err := json.Marshal(tableCounts(item.TableCounts))
	if err != nil {
		return fmt.Errorf("encode backup table counts: %w", err)
	}
	err = r.db.WithContext(ctx).Exec(`
		INSERT INTO public.control_plane_backup_records (
			id, trigger_type, status, object_key, size_bytes, sha256_digest,
			encryption_algorithm, key_fingerprint, schema_migration_version,
			table_counts_json, note, error_message, created_by, started_at, completed_at, restored_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?)
	`, item.ID, string(item.TriggerType), string(item.Status), item.ObjectKey, item.SizeBytes, item.SHA256Digest,
		string(item.EncryptionAlgorithm), item.KeyFingerprint, item.SchemaMigrationVersion,
		string(counts), item.Note, item.ErrorMessage, item.CreatedBy, item.StartedAt, item.CompletedAt, item.RestoredAt).Error
	if err != nil {
		return fmt.Errorf("create control-plane backup record: %w", err)
	}
	return nil
}

func (r *Repository) UpdateRecord(ctx context.Context, item domainbackup.Record) error {
	counts, err := json.Marshal(tableCounts(item.TableCounts))
	if err != nil {
		return fmt.Errorf("encode backup table counts: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE public.control_plane_backup_records
		SET status = ?, object_key = ?, size_bytes = ?, sha256_digest = ?,
		    encryption_algorithm = ?, key_fingerprint = ?, schema_migration_version = ?,
		    table_counts_json = ?::jsonb, note = ?, error_message = ?, completed_at = ?, restored_at = ?
		WHERE id = ?
	`, string(item.Status), item.ObjectKey, item.SizeBytes, item.SHA256Digest,
		string(item.EncryptionAlgorithm), item.KeyFingerprint, item.SchemaMigrationVersion,
		string(counts), item.Note, item.ErrorMessage, item.CompletedAt, item.RestoredAt, item.ID)
	if result.Error != nil {
		return fmt.Errorf("update control-plane backup record: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetRecord(ctx context.Context, id string) (domainbackup.Record, error) {
	rows, err := r.db.WithContext(ctx).Raw(recordSelectSQL+` WHERE id = ? LIMIT 1`, id).Rows()
	if err != nil {
		return domainbackup.Record{}, fmt.Errorf("load control-plane backup record: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return domainbackup.Record{}, ErrNotFound
	}
	item, err := scanRecord(rows)
	if err != nil {
		return domainbackup.Record{}, err
	}
	return item, nil
}

func (r *Repository) ListRecords(ctx context.Context, limit int) ([]domainbackup.Record, error) {
	return r.queryRecords(ctx, recordSelectSQL+` ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
}

func (r *Repository) ListScheduledRecords(ctx context.Context) ([]domainbackup.Record, error) {
	return r.queryRecords(ctx, recordSelectSQL+` WHERE trigger_type = 'scheduled' ORDER BY started_at ASC, id ASC`)
}

func (r *Repository) DeleteRecord(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Exec(`DELETE FROM public.control_plane_backup_records WHERE id = ?`, id)
	if result.Error != nil {
		return fmt.Errorf("delete control-plane backup record: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) queryRecords(ctx context.Context, query string, args ...any) ([]domainbackup.Record, error) {
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("list control-plane backup records: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainbackup.Record, 0)
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list control-plane backup records: %w", err)
	}
	return items, nil
}

const recordSelectSQL = `
	SELECT id, trigger_type, status, object_key, size_bytes, sha256_digest,
	       encryption_algorithm, key_fingerprint, schema_migration_version, table_counts_json,
	       note, error_message, created_by, started_at, completed_at, restored_at
	FROM public.control_plane_backup_records`

type rowScanner interface {
	Scan(...any) error
}

func scanRecord(row rowScanner) (domainbackup.Record, error) {
	var (
		item        domainbackup.Record
		triggerType string
		status      string
		algorithm   string
		rawCounts   []byte
		completedAt sql.NullTime
		restoredAt  sql.NullTime
	)
	err := row.Scan(
		&item.ID, &triggerType, &status, &item.ObjectKey, &item.SizeBytes, &item.SHA256Digest,
		&algorithm, &item.KeyFingerprint, &item.SchemaMigrationVersion, &rawCounts,
		&item.Note, &item.ErrorMessage, &item.CreatedBy, &item.StartedAt, &completedAt, &restoredAt,
	)
	if err != nil {
		return domainbackup.Record{}, fmt.Errorf("scan control-plane backup record: %w", err)
	}
	item.TriggerType = domainbackup.TriggerType(triggerType)
	item.Status = domainbackup.Status(status)
	item.EncryptionAlgorithm = domainbackup.EncryptionAlgorithm(algorithm)
	item.CompletedAt = nullableTime(completedAt)
	item.RestoredAt = nullableTime(restoredAt)
	if len(rawCounts) > 0 {
		if err := json.Unmarshal(rawCounts, &item.TableCounts); err != nil {
			return domainbackup.Record{}, fmt.Errorf("decode control-plane backup table counts: %w", err)
		}
	}
	return item, nil
}

type tableCount struct {
	Table string `json:"table"`
	Rows  int    `json:"rows"`
}

func tableCounts(items []domainbackup.TableCount) []tableCount {
	counts := make([]tableCount, 0, len(items))
	for _, item := range items {
		counts = append(counts, tableCount{Table: item.Table, Rows: item.Rows})
	}
	return counts
}

func nullableTime(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	utc := value.Time.UTC()
	return &utc
}
