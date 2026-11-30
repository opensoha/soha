package build

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	repoworkflow "github.com/opensoha/soha/internal/repository/workflow"
	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) List(ctx context.Context, filter domainbuild.Filter) ([]domainbuild.Record, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `
		SELECT id, project_id, source_system, status, metadata, started_at, finished_at, created_at
		FROM build_records WHERE TRUE
	`
	args := []any{}
	if filter.ApplicationID != "" {
		query += ` AND project_id = ?`
		args = append(args, filter.ApplicationID)
	}
	if filter.BuildSourceID != "" {
		query += ` AND COALESCE(NULLIF(metadata->>'buildSourceId', ''), 'default:' || project_id) = ?`
		args = append(args, filter.BuildSourceID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query build records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainbuild.Record, 0, limit)
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListLatestForApplications returns the newest build per application
// environment plus the newest application-level build for each requested
// application in one query.
func (r *Repository) ListLatestForApplications(ctx context.Context, applicationIDs []string) ([]domainbuild.Record, error) {
	applicationIDs = uniqueBuildApplicationIDs(applicationIDs)
	if len(applicationIDs) == 0 {
		return []domainbuild.Record{}, nil
	}
	query := `
		SELECT id, project_id, source_system, status, metadata, started_at, finished_at, created_at
		FROM (
			SELECT id, project_id, source_system, status, metadata, started_at, finished_at, created_at,
			       ROW_NUMBER() OVER (PARTITION BY project_id, COALESCE(NULLIF(BTRIM(metadata->>'applicationEnvironmentId'), ''), '__app__') ORDER BY created_at DESC, id DESC) AS rn_binding,
			       ROW_NUMBER() OVER (PARTITION BY project_id ORDER BY created_at DESC, id DESC) AS rn_app
			FROM build_records
			WHERE project_id IN ?
		) latest
		WHERE rn_binding = 1 OR rn_app = 1
		ORDER BY project_id, created_at DESC, id DESC
	`
	rows, err := r.db.WithContext(ctx).Raw(query, applicationIDs).Rows()
	if err != nil {
		return nil, fmt.Errorf("query latest build records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainbuild.Record, 0, len(applicationIDs)*2)
	for rows.Next() {
		item, scanErr := scanRecord(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func uniqueBuildApplicationIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func (r *Repository) Create(ctx context.Context, input domainbuild.TriggerInput, metadata map[string]any) (domainbuild.Record, error) {
	if node, ok := domainworkflow.NodeExecutionFrom(ctx); ok {
		var record domainbuild.Record
		err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := repoworkflow.LockDeliveryNode(ctx, tx, input.ApplicationID, input.ApplicationEnvironmentID); err != nil {
				return err
			}
			repo := New(tx)
			existing, err := repo.Get(ctx, node.ResourceID("build"))
			if err == nil {
				record = existing
				return nil
			}
			if !errors.Is(err, apperrors.ErrNotFound) {
				return err
			}
			record, err = repo.create(ctx, input, node.Metadata(metadata), node.ResourceID("build"))
			return err
		})
		return record, err
	}
	return r.create(ctx, input, metadata, fmt.Sprintf("build:%s:%d", input.ApplicationID, time.Now().UTC().UnixNano()))
}

func (r *Repository) create(ctx context.Context, input domainbuild.TriggerInput, metadata map[string]any, id string) (domainbuild.Record, error) {
	if metadata == nil {
		metadata = map[string]any{}
	}
	record := domainbuild.Record{
		ID:            id,
		ApplicationID: input.ApplicationID,
		SourceSystem:  "manual",
		Status:        "queued",
		Metadata:      metadata,
		CreatedAt:     time.Now().UTC(),
	}
	payload, err := json.Marshal(record.Metadata)
	if err != nil {
		return domainbuild.Record{}, fmt.Errorf("marshal build metadata: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO build_records (id, project_id, source_system, status, metadata, started_at, finished_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, record.ID, record.ApplicationID, record.SourceSystem, record.Status, string(payload), nil, nil, record.CreatedAt, record.CreatedAt).Error; err != nil {
		return domainbuild.Record{}, fmt.Errorf("create build record: %w", err)
	}
	return record, nil
}

func (r *Repository) Get(ctx context.Context, id string) (domainbuild.Record, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, project_id, source_system, status, metadata, started_at, finished_at, created_at
		FROM build_records
		WHERE id = ?
		LIMIT 1
	`, id).Row()
	return scanRecordRow(row)
}

func (r *Repository) GetByExecutionTaskID(ctx context.Context, executionTaskID string) (domainbuild.Record, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, project_id, source_system, status, metadata, started_at, finished_at, created_at
		FROM build_records
		WHERE metadata ->> 'executionTaskId' = ?
		ORDER BY created_at DESC
		LIMIT 1
	`, executionTaskID).Row()
	return scanRecordRow(row)
}

func (r *Repository) Update(ctx context.Context, record domainbuild.Record) (domainbuild.Record, error) {
	return r.update(ctx, record, false)
}

func (r *Repository) UpdateUnlinked(ctx context.Context, record domainbuild.Record) (domainbuild.Record, error) {
	return r.update(ctx, record, true)
}

func (r *Repository) update(ctx context.Context, record domainbuild.Record, unlinked bool) (domainbuild.Record, error) {
	payload, err := json.Marshal(record.Metadata)
	if err != nil {
		return domainbuild.Record{}, fmt.Errorf("marshal build metadata: %w", err)
	}
	query := `
		UPDATE build_records
		SET status = ?, metadata = ?, started_at = ?, finished_at = ?, updated_at = ?
		WHERE id = ?
	`
	if unlinked {
		query += ` AND COALESCE(metadata ->> 'executionTaskId', '') = ''`
	}
	result := dbtx.DB(ctx, r.db).Exec(query, record.Status, string(payload), record.StartedAt, record.FinishedAt, time.Now().UTC(), record.ID)
	if result.Error != nil {
		return domainbuild.Record{}, fmt.Errorf("update build record: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		if unlinked {
			return domainbuild.Record{}, apperrors.ErrConflict
		}
		return domainbuild.Record{}, apperrors.ErrNotFound
	}
	return record, nil
}

func scanRecord(rows *sql.Rows) (domainbuild.Record, error) {
	var item domainbuild.Record
	var payload []byte
	var startedAt sql.NullTime
	var finishedAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.ApplicationID, &item.SourceSystem, &item.Status, &payload, &startedAt, &finishedAt, &item.CreatedAt); err != nil {
		return domainbuild.Record{}, fmt.Errorf("scan build record: %w", err)
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &item.Metadata)
	}
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		item.FinishedAt = &value
	}
	return item, nil
}

func scanRecordRow(row *sql.Row) (domainbuild.Record, error) {
	var item domainbuild.Record
	var payload []byte
	var startedAt sql.NullTime
	var finishedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.ApplicationID, &item.SourceSystem, &item.Status, &payload, &startedAt, &finishedAt, &item.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainbuild.Record{}, fmt.Errorf("%w: build record not found", apperrors.ErrNotFound)
		}
		return domainbuild.Record{}, fmt.Errorf("scan build record row: %w", err)
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &item.Metadata)
	}
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if finishedAt.Valid {
		value := finishedAt.Time
		item.FinishedAt = &value
	}
	return item, nil
}
