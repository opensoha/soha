package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	domain "github.com/opensoha/soha/internal/domain/collaboration"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func New(db *gorm.DB) (*Repository, error) {
	if db == nil {
		return nil, fmt.Errorf("collaboration repository requires db")
	}
	return &Repository{db: db}, nil
}

func (r *Repository) ListBindings(ctx context.Context) ([]domain.Binding, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, display_name, enabled, capabilities,
		       COALESCE(directory_connection_id, ''), config, COALESCE(secret_ref_id, ''),
		       COALESCE(webhook_verify_key_ref, ''), last_health_status, last_health_checked_at,
		       created_at, updated_at
		FROM collaboration_bindings
		ORDER BY created_at ASC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("list collaboration bindings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Binding, 0)
	for rows.Next() {
		item, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) GetBinding(ctx context.Context, id string) (domain.Binding, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, provider_id, display_name, enabled, capabilities,
		       COALESCE(directory_connection_id, ''), config, COALESCE(secret_ref_id, ''),
		       COALESCE(webhook_verify_key_ref, ''), last_health_status, last_health_checked_at,
		       created_at, updated_at
		FROM collaboration_bindings
		WHERE id = ?
	`, id).Row()
	item, err := scanBinding(row)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			return domain.Binding{}, err
		}
		return domain.Binding{}, fmt.Errorf("get collaboration binding: %w", err)
	}
	return item, nil
}

func (r *Repository) CreateBinding(ctx context.Context, item domain.Binding) (domain.Binding, error) {
	if item.ID == "" {
		item.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	item.CreatedAt, item.UpdatedAt = now, now
	if item.LastHealthStatus == "" {
		item.LastHealthStatus = "unknown"
	}
	capsJSON, _ := json.Marshal(item.Capabilities)
	cfgJSON, _ := json.Marshal(nonNilStringMap(item.Config))
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO collaboration_bindings (
			id, provider_id, display_name, enabled, capabilities,
			directory_connection_id, config, secret_ref_id, webhook_verify_key_ref,
			last_health_status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?::jsonb, NULLIF(?, ''), ?::jsonb, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
	`, item.ID, item.ProviderID, item.DisplayName, item.Enabled, string(capsJSON),
		item.DirectoryConnectionID, string(cfgJSON), item.SecretRefID, item.WebhookVerifyKeyRef,
		item.LastHealthStatus, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domain.Binding{}, fmt.Errorf("create collaboration binding: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateBinding(ctx context.Context, item domain.Binding) (domain.Binding, error) {
	item.UpdatedAt = time.Now().UTC()
	capsJSON, _ := json.Marshal(item.Capabilities)
	cfgJSON, _ := json.Marshal(nonNilStringMap(item.Config))
	res := r.db.WithContext(ctx).Exec(`
		UPDATE collaboration_bindings
		SET display_name = ?, enabled = ?, capabilities = ?::jsonb,
		    directory_connection_id = NULLIF(?, ''), config = ?::jsonb,
		    secret_ref_id = NULLIF(?, ''), webhook_verify_key_ref = NULLIF(?, ''),
		    updated_at = ?
		WHERE id = ?
	`, item.DisplayName, item.Enabled, string(capsJSON), item.DirectoryConnectionID, string(cfgJSON),
		item.SecretRefID, item.WebhookVerifyKeyRef, item.UpdatedAt, item.ID)
	if res.Error != nil {
		return domain.Binding{}, fmt.Errorf("update collaboration binding: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Binding{}, apperrors.ErrNotFound
	}
	return item, nil
}

func (r *Repository) UpdateBindingHealth(ctx context.Context, id, status string, checkedAt time.Time) error {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE collaboration_bindings
		SET last_health_status = ?, last_health_checked_at = ?, updated_at = ?
		WHERE id = ?
	`, status, checkedAt.UTC(), checkedAt.UTC(), id)
	if res.Error != nil {
		return fmt.Errorf("update binding health: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

func (r *Repository) DeleteBinding(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE asset_approval_rules
			SET approval_mode = 'soha_native', binding_id = NULL, external_template_code = '', updated_at = now()
			WHERE binding_id = ?::uuid
		`, id).Error; err != nil {
			return fmt.Errorf("reset asset approval rules for deleted binding: %w", err)
		}
		res := tx.Exec(`DELETE FROM collaboration_bindings WHERE id = ?`, id)
		if res.Error != nil {
			return fmt.Errorf("delete collaboration binding: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return apperrors.ErrNotFound
		}
		return nil
	})
}

func (r *Repository) RecordWebhookEvent(ctx context.Context, providerID, bindingID, eventID, kind string, payload []byte) (alreadyProcessed bool, err error) {
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	err = r.db.WithContext(ctx).Exec(`
		INSERT INTO collaboration_webhook_events (id, provider_id, binding_id, event_id, kind, payload, processed_at)
		VALUES (?, ?, ?, ?, ?, ?::jsonb, now())
	`, uuid.NewString(), providerID, bindingID, eventID, kind, string(payload)).Error
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return true, nil
		}
		return false, fmt.Errorf("record webhook event: %w", err)
	}
	return false, nil
}

func (r *Repository) DeleteWebhookEvent(ctx context.Context, providerID, bindingID, eventID string) error {
	return r.db.WithContext(ctx).Exec(`
		DELETE FROM collaboration_webhook_events
		WHERE provider_id = ? AND binding_id = ? AND event_id = ?
	`, providerID, bindingID, eventID).Error
}

func (r *Repository) ListApprovalRules(ctx context.Context) ([]domain.ApprovalRule, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, request_kind, approval_mode, COALESCE(binding_id::text, ''),
		       external_template_code, field_mapping, require_signoff, approver_role_ids,
		       updated_by, updated_at
		FROM asset_approval_rules
		ORDER BY request_kind ASC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("list asset approval rules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.ApprovalRule, 0)
	for rows.Next() {
		var item domain.ApprovalRule
		var fieldMapRaw, rolesRaw []byte
		if err := rows.Scan(&item.ID, &item.RequestKind, &item.ApprovalMode, &item.BindingID,
			&item.ExternalTemplateCode, &fieldMapRaw, &item.RequireSignoff, &rolesRaw,
			&item.UpdatedBy, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan asset approval rule: %w", err)
		}
		item.FieldMapping = map[string]string{}
		_ = json.Unmarshal(fieldMapRaw, &item.FieldMapping)
		item.ApproverRoleIDs = []string{}
		_ = json.Unmarshal(rolesRaw, &item.ApproverRoleIDs)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *Repository) UpsertApprovalRule(ctx context.Context, rule domain.ApprovalRule) (domain.ApprovalRule, error) {
	if rule.ID == "" {
		rule.ID = uuid.NewString()
	}
	rule.UpdatedAt = time.Now().UTC()
	fieldMapJSON, _ := json.Marshal(nonNilStringMap(rule.FieldMapping))
	if rule.ApproverRoleIDs == nil {
		rule.ApproverRoleIDs = []string{}
	}
	rolesJSON, _ := json.Marshal(rule.ApproverRoleIDs)
	row := r.db.WithContext(ctx).Raw(`
		INSERT INTO asset_approval_rules (
			id, request_kind, approval_mode, binding_id, external_template_code,
			field_mapping, require_signoff, approver_role_ids, updated_by, updated_at
		) VALUES (?, ?, ?, NULLIF(?, '')::uuid, ?, ?::jsonb, ?, ?::jsonb, ?, ?)
		ON CONFLICT (request_kind) DO UPDATE SET
			approval_mode = EXCLUDED.approval_mode,
			binding_id = EXCLUDED.binding_id,
			external_template_code = EXCLUDED.external_template_code,
			field_mapping = EXCLUDED.field_mapping,
			require_signoff = EXCLUDED.require_signoff,
			approver_role_ids = EXCLUDED.approver_role_ids,
			updated_by = EXCLUDED.updated_by,
			updated_at = EXCLUDED.updated_at
		RETURNING id
	`, rule.ID, rule.RequestKind, rule.ApprovalMode, rule.BindingID, rule.ExternalTemplateCode,
		string(fieldMapJSON), rule.RequireSignoff, string(rolesJSON), rule.UpdatedBy, rule.UpdatedAt).Row()
	if err := row.Scan(&rule.ID); err != nil {
		return domain.ApprovalRule{}, fmt.Errorf("upsert asset approval rule: %w", err)
	}
	return rule, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanBinding(row scanner) (domain.Binding, error) {
	var item domain.Binding
	var capsRaw, cfgRaw []byte
	if err := row.Scan(&item.ID, &item.ProviderID, &item.DisplayName, &item.Enabled, &capsRaw,
		&item.DirectoryConnectionID, &cfgRaw, &item.SecretRefID, &item.WebhookVerifyKeyRef,
		&item.LastHealthStatus, &item.LastHealthCheckedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return domain.Binding{}, apperrors.ErrNotFound
		}
		return domain.Binding{}, err
	}
	_ = json.Unmarshal(capsRaw, &item.Capabilities)
	item.Config = map[string]string{}
	_ = json.Unmarshal(cfgRaw, &item.Config)
	if item.Capabilities == nil {
		item.Capabilities = []domain.Capability{}
	}
	return item, nil
}

func nonNilStringMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}
