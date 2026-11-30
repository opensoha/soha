package release

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	domainrelease "github.com/opensoha/soha/internal/domain/release"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) List(ctx context.Context, filter domainrelease.Filter) ([]domainrelease.Record, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at
		FROM deploy_records
	`
	args := []any{}
	clauses := make([]string, 0, 2)
	if filter.ApplicationID != "" {
		clauses = append(clauses, "project_id = ?")
		args = append(args, filter.ApplicationID)
	}
	if filter.ClusterID != "" {
		clauses = append(clauses, "cluster_id = ?")
		args = append(args, filter.ClusterID)
	}
	if len(clauses) > 0 {
		query += " WHERE " + clauses[0]
		for i := 1; i < len(clauses); i++ {
			query += " AND " + clauses[i]
		}
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)

	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query release records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainrelease.Record, 0, limit)
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListLatestForApplications returns the newest release for every application
// target partition across the requested applications in one query.
func (r *Repository) ListLatestForApplications(ctx context.Context, applicationIDs []string) ([]domainrelease.Record, error) {
	applicationIDs = uniqueReleaseApplicationIDs(applicationIDs)
	if len(applicationIDs) == 0 {
		return []domainrelease.Record{}, nil
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at
		FROM (
			SELECT id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at,
			       ROW_NUMBER() OVER (PARTITION BY project_id, cluster_id, namespace, release_name ORDER BY created_at DESC, id DESC) AS rn
			FROM deploy_records
			WHERE project_id IN ?
		) latest
		WHERE rn = 1
		ORDER BY project_id, created_at DESC, id DESC
	`, applicationIDs).Rows()
	if err != nil {
		return nil, fmt.Errorf("query latest release records: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domainrelease.Record, 0, len(applicationIDs)*2)
	for rows.Next() {
		item, scanErr := scanRecord(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func uniqueReleaseApplicationIDs(values []string) []string {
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

func (r *Repository) Create(ctx context.Context, record domainrelease.Record) (domainrelease.Record, error) {
	payload, err := json.Marshal(record.Metadata)
	if err != nil {
		return domainrelease.Record{}, fmt.Errorf("marshal release metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO deploy_records (id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, record.ID, record.ApplicationID, record.ClusterID, record.Namespace, record.DeploymentName, record.Status, string(payload), record.DeployedAt, record.CreatedAt).Error; err != nil {
		return domainrelease.Record{}, fmt.Errorf("create release record: %w", err)
	}
	return record, nil
}

func (r *Repository) Get(ctx context.Context, id string) (domainrelease.Record, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at
		FROM deploy_records
		WHERE id = ?
		LIMIT 1
	`, id).Row()
	return scanRecordRow(row)
}

func (r *Repository) GetByExecutionTaskID(ctx context.Context, executionTaskID string) (domainrelease.Record, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, project_id, cluster_id, namespace, release_name, status, metadata, deployed_at, created_at
		FROM deploy_records
		WHERE metadata ->> 'executionTaskId' = ?
		ORDER BY created_at DESC
		LIMIT 1
	`, executionTaskID).Row()
	return scanRecordRow(row)
}

func (r *Repository) Update(ctx context.Context, record domainrelease.Record) (domainrelease.Record, error) {
	payload, err := json.Marshal(record.Metadata)
	if err != nil {
		return domainrelease.Record{}, fmt.Errorf("marshal release metadata: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE deploy_records
		SET status = ?, metadata = ?, deployed_at = ?
		WHERE id = ?
	`, record.Status, string(payload), record.DeployedAt, record.ID)
	if result.Error != nil {
		return domainrelease.Record{}, fmt.Errorf("update release record: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domainrelease.Record{}, apperrors.ErrNotFound
	}
	return record, nil
}

func (r *Repository) DeleteByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).Exec(`DELETE FROM deploy_records WHERE id IN ?`, ids).Error; err != nil {
		return fmt.Errorf("delete release records: %w", err)
	}
	return nil
}

func scanRecord(rows *sql.Rows) (domainrelease.Record, error) {
	var item domainrelease.Record
	var payload []byte
	var deployedAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.ApplicationID, &item.ClusterID, &item.Namespace, &item.DeploymentName, &item.Status, &payload, &deployedAt, &item.CreatedAt); err != nil {
		return domainrelease.Record{}, fmt.Errorf("scan release record: %w", err)
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &item.Metadata)
	}
	if deployedAt.Valid {
		value := deployedAt.Time
		item.DeployedAt = &value
	}
	return item, nil
}

func scanRecordRow(row *sql.Row) (domainrelease.Record, error) {
	var item domainrelease.Record
	var payload []byte
	var deployedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.ApplicationID, &item.ClusterID, &item.Namespace, &item.DeploymentName, &item.Status, &payload, &deployedAt, &item.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainrelease.Record{}, fmt.Errorf("%w: release record not found", apperrors.ErrNotFound)
		}
		return domainrelease.Record{}, fmt.Errorf("scan release record row: %w", err)
	}
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &item.Metadata)
	}
	if deployedAt.Valid {
		value := deployedAt.Time
		item.DeployedAt = &value
	}
	return item, nil
}
