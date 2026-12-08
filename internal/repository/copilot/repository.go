package copilot

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"maps"
	"sort"
	"strings"
	"time"

	domaincopilot "github.com/opensoha/soha/internal/domain/copilot"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"gorm.io/gorm"
)

type Repository struct {
	db          *gorm.DB
	storageKeys keyring.Ring
}

const maxAgentRunWorkbenchEvents = 200

func New(db *gorm.DB, keys ...keyring.Ring) *Repository {
	r := &Repository{db: db}
	if len(keys) > 0 {
		r.storageKeys = keys[0]
	}
	return r
}

func (r *Repository) ListSessions(ctx context.Context, createdBy string, limit int) ([]domaincopilot.Session, error) {
	return r.listWorkspaceSessions(ctx, createdBy, limit, false)
}

func (r *Repository) ListPersonalSessions(ctx context.Context, createdBy string, limit int) ([]domaincopilot.Session, error) {
	return r.listWorkspaceSessions(ctx, createdBy, limit, true)
}

func (r *Repository) listWorkspaceSessions(ctx context.Context, createdBy string, limit int, personal bool) ([]domaincopilot.Session, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, title, created_by, metadata, created_at, updated_at
		FROM ai_sessions
		WHERE created_by = ? AND deleted_at IS NULL AND (COALESCE(metadata->>'conversationKind','') IN ('personal_main','personal_side')) = ?
		ORDER BY updated_at DESC, created_at DESC
		LIMIT ?
	`, createdBy, personal, limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query ai sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.Session, 0, limit)
	for rows.Next() {
		item, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetSession(ctx context.Context, createdBy, sessionID string) (domaincopilot.Session, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, title, created_by, metadata, created_at, updated_at
		FROM ai_sessions
		WHERE created_by = ? AND id = ? AND deleted_at IS NULL
		LIMIT 1
	`, createdBy, sessionID).Row()
	return scanSessionRow(row, sessionID)
}

func (r *Repository) CreateSession(ctx context.Context, session domaincopilot.Session) (domaincopilot.Session, error) {
	metadata, err := json.Marshal(session.Metadata)
	if err != nil {
		return domaincopilot.Session{}, fmt.Errorf("marshal ai session metadata: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_sessions (id, title, created_by, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, session.ID, session.Title, session.CreatedBy, string(metadata), session.CreatedAt, session.UpdatedAt).Error; err != nil {
		return domaincopilot.Session{}, fmt.Errorf("create ai session: %w", err)
	}
	return session, nil
}

const mainSessionByOwner = `SELECT id, title, created_by, metadata, created_at, updated_at FROM ai_sessions
        WHERE created_by = ? AND deleted_at IS NULL AND metadata->>'conversationKind' = ?
        LIMIT 1`

// GetOrCreateMainSession relies on the partial unique index to serialize first entry across servers.
func (r *Repository) GetOrCreateMainSession(ctx context.Context, session domaincopilot.Session) (domaincopilot.Session, bool, error) {
	metadata, err := json.Marshal(session.Metadata)
	if err != nil {
		return domaincopilot.Session{}, false, fmt.Errorf("marshal main chat: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
        INSERT INTO ai_sessions (id, title, created_by, metadata, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, ?)
        ON CONFLICT DO NOTHING
    `, session.ID, session.Title, session.CreatedBy, string(metadata), session.CreatedAt, session.UpdatedAt)
	if result.Error != nil {
		return domaincopilot.Session{}, false, fmt.Errorf("ensure main chat: %w", result.Error)
	}
	kind := session.Metadata["conversationKind"]
	if result.RowsAffected == 0 && kind == "main" {
		item, err := r.reopenMainSession(ctx, session.CreatedBy, session.ID)
		return item, false, err
	}
	row := r.db.WithContext(ctx).Raw(mainSessionByOwner, session.CreatedBy, kind).Row()
	item, err := scanSessionRow(row, session.ID)
	return item, result.RowsAffected > 0, err
}

func (r *Repository) reopenMainSession(ctx context.Context, owner, candidateID string) (domaincopilot.Session, error) {
	var item domaincopilot.Session
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		item, err = scanSessionRow(tx.Raw(mainSessionByOwner+` FOR UPDATE`, owner, "main").Row(), candidateID)
		if err != nil {
			return err
		}
		archivedAt, _ := item.Metadata["archivedAt"].(string)
		if archivedAt == "" && item.Metadata["status"] != "archived" {
			return nil
		}
		item, err = scanSessionRow(tx.Raw(`
			UPDATE ai_sessions
			SET metadata = ((metadata::jsonb - 'archivedAt') || '{"status":"active"}'::jsonb)::json,
			    updated_at = NOW()
			WHERE id = ?
			RETURNING id, title, created_by, metadata, created_at, updated_at
		`, item.ID).Row(), item.ID)
		return err
	})
	return item, err
}

func (r *Repository) UpdateSession(ctx context.Context, createdBy, sessionID string, session domaincopilot.Session) (domaincopilot.Session, error) {
	// The selection is owned by SelectSessionRuntimeProfile, including when the caller holds stale metadata.
	if _, present := session.Metadata["runtimeProfileId"]; present {
		session.Metadata = maps.Clone(session.Metadata)
		delete(session.Metadata, "runtimeProfileId")
	}
	metadata, err := json.Marshal(session.Metadata)
	if err != nil {
		return domaincopilot.Session{}, fmt.Errorf("marshal ai session metadata: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_sessions
		SET title = ?, metadata = CASE WHEN metadata::jsonb->'runtimeProfileId' IS NULL THEN ?::json
			ELSE jsonb_set(COALESCE(NULLIF(?::jsonb, 'null'::jsonb), '{}'::jsonb), '{runtimeProfileId}', metadata::jsonb->'runtimeProfileId')::json END,
		updated_at = ?
		WHERE created_by = ? AND id = ? AND deleted_at IS NULL
	`, session.Title, string(metadata), string(metadata), session.UpdatedAt, createdBy, sessionID)
	if result.Error != nil {
		return domaincopilot.Session{}, fmt.Errorf("update ai session: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.Session{}, copilotNotFound("ai session", sessionID)
	}
	return r.GetSession(ctx, createdBy, sessionID)
}

func (r *Repository) DeleteSession(ctx context.Context, createdBy, sessionID string) error {
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_sessions
		SET deleted_at = ?, updated_at = ?
		WHERE created_by = ? AND id = ? AND deleted_at IS NULL
	`, time.Now().UTC(), time.Now().UTC(), createdBy, sessionID)
	if result.Error != nil {
		return fmt.Errorf("delete ai session: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return copilotNotFound("ai session", sessionID)
	}
	return nil
}

func (r *Repository) ListMessages(ctx context.Context, sessionID string, limit int) ([]domaincopilot.Message, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, session_id, role, content, metadata, created_at
		FROM ai_messages
		WHERE session_id = ?
		ORDER BY created_at ASC
		LIMIT ?
	`, sessionID, limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query ai messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.Message, 0, limit)
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) UpdateMessageMetadata(ctx context.Context, sessionID, messageID string, metadata map[string]any) (domaincopilot.Message, error) {
	payload, err := json.Marshal(metadata)
	if err != nil {
		return domaincopilot.Message{}, fmt.Errorf("marshal ai message metadata: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_messages
		SET metadata = ?
		WHERE session_id = ? AND id = ?
	`, string(payload), sessionID, messageID)
	if result.Error != nil {
		return domaincopilot.Message{}, fmt.Errorf("update ai message metadata: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.Message{}, copilotNotFound("ai message", messageID)
	}
	return r.GetMessage(ctx, sessionID, messageID)
}

func (r *Repository) ListRecentMessages(ctx context.Context, sessionID string, limit int) ([]domaincopilot.Message, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, session_id, role, content, metadata, created_at
		FROM (
			SELECT id, session_id, role, content, metadata, created_at
			FROM ai_messages
			WHERE session_id = ?
			ORDER BY created_at DESC
			LIMIT ?
		) recent_messages
		ORDER BY created_at ASC
	`, sessionID, limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query recent ai messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.Message, 0, limit)
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetMessage(ctx context.Context, sessionID, messageID string) (domaincopilot.Message, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, session_id, role, content, metadata, created_at
		FROM ai_messages
		WHERE session_id = ? AND id = ?
		LIMIT 1
	`, sessionID, messageID).Row()
	var item domaincopilot.Message
	var metadata []byte
	if err := row.Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.Message{}, copilotNotFound("ai message", messageID)
		}
		return domaincopilot.Message{}, fmt.Errorf("scan ai message row: %w", err)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func (r *Repository) CreateMessage(ctx context.Context, message domaincopilot.Message) (domaincopilot.Message, error) {
	metadata, err := json.Marshal(message.Metadata)
	if err != nil {
		return domaincopilot.Message{}, fmt.Errorf("marshal ai message metadata: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_messages (id, session_id, role, content, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, message.ID, message.SessionID, message.Role, message.Content, string(metadata), message.CreatedAt).Error; err != nil {
		return domaincopilot.Message{}, fmt.Errorf("create ai message: %w", err)
	}
	if message.Role == "assistant" || message.Role == "user" {
		_ = r.db.WithContext(ctx).Exec(`UPDATE ai_sessions SET updated_at = ? WHERE id = ?`, time.Now().UTC(), message.SessionID).Error
	}
	return message, nil
}

func (r *Repository) ListDataSources(ctx context.Context) ([]domaincopilot.DataSource, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, name, source_kind, backend_type, enabled, credential_ref, scope, query_budget, redaction_policy, mcp_adapter, config,
			validation_status, validation_message, last_validated_at, created_at, updated_at
		FROM ai_data_sources
		ORDER BY updated_at DESC, created_at DESC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("query data sources: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.DataSource, 0)
	for rows.Next() {
		item, err := scanDataSource(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetDataSource(ctx context.Context, dataSourceID string) (domaincopilot.DataSource, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, name, source_kind, backend_type, enabled, credential_ref, scope, query_budget, redaction_policy, mcp_adapter, config,
			validation_status, validation_message, last_validated_at, created_at, updated_at
		FROM ai_data_sources
		WHERE id = ?
		LIMIT 1
	`, dataSourceID).Row()
	return scanDataSourceRow(row, dataSourceID)
}

func (r *Repository) CreateDataSource(ctx context.Context, item domaincopilot.DataSource) (domaincopilot.DataSource, error) {
	scope, err := json.Marshal(item.Scope)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source scope: %w", err)
	}
	queryBudget, err := json.Marshal(item.QueryBudget)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source query budget: %w", err)
	}
	redactionPolicy, err := json.Marshal(item.RedactionPolicy)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source redaction policy: %w", err)
	}
	config, err := json.Marshal(item.Config)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source config: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_data_sources (
			id, name, source_type, source_kind, backend_type, enabled, credential_ref, scope, query_budget, redaction_policy, mcp_adapter, config,
			validation_status, validation_message, last_validated_at, created_at, updated_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, item.BackendType, item.SourceKind, item.BackendType, item.Enabled, nullableString(item.CredentialRef), string(scope), string(queryBudget), string(redactionPolicy), item.MCPAdapter, string(config), nil, nil, nil, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("create data source: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateDataSource(ctx context.Context, dataSourceID string, input domaincopilot.DataSourceInput) (domaincopilot.DataSource, error) {
	scope, err := json.Marshal(input.Scope)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source scope: %w", err)
	}
	queryBudget, err := json.Marshal(input.QueryBudget)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source query budget: %w", err)
	}
	redactionPolicy, err := json.Marshal(input.RedactionPolicy)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source redaction policy: %w", err)
	}
	config, err := json.Marshal(input.Config)
	if err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("marshal data source config: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_data_sources
		SET name = ?, source_type = ?, source_kind = ?, backend_type = ?, enabled = ?, credential_ref = ?, scope = ?, query_budget = ?, redaction_policy = ?, mcp_adapter = ?, config = ?,
			validation_status = NULL, validation_message = NULL, last_validated_at = NULL, updated_at = ?
		WHERE id = ?
	`, input.Name, input.BackendType, input.SourceKind, input.BackendType, input.Enabled, nullableString(input.CredentialRef), string(scope), string(queryBudget), string(redactionPolicy), input.MCPAdapter, string(config), time.Now().UTC(), dataSourceID)
	if result.Error != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("update data source: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.DataSource{}, copilotNotFound("data source", dataSourceID)
	}
	return r.GetDataSource(ctx, dataSourceID)
}

func (r *Repository) UpdateDataSourceValidation(ctx context.Context, dataSourceID, status, message string, validatedAt time.Time) (domaincopilot.DataSource, error) {
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_data_sources
		SET validation_status = ?, validation_message = ?, last_validated_at = ?, updated_at = ?
		WHERE id = ?
	`, nullableString(status), nullableString(message), validatedAt, time.Now().UTC(), dataSourceID)
	if result.Error != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("update data source validation: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.DataSource{}, copilotNotFound("data source", dataSourceID)
	}
	return r.GetDataSource(ctx, dataSourceID)
}

func (r *Repository) ListAnalysisProfiles(ctx context.Context) ([]domaincopilot.AnalysisProfile, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, name, mode, enabled_sources, enabled_playbooks, query_budgets, output_style, remediation_policy, default_time_range_minutes, timeout_seconds, enabled, created_at, updated_at
		FROM ai_analysis_profiles
		ORDER BY updated_at DESC, created_at DESC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("query analysis profiles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.AnalysisProfile, 0)
	for rows.Next() {
		item, err := scanAnalysisProfile(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateAnalysisProfile(ctx context.Context, item domaincopilot.AnalysisProfile) (domaincopilot.AnalysisProfile, error) {
	enabledSources, err := json.Marshal(item.EnabledSources)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal enabled sources: %w", err)
	}
	enabledPlaybooks, err := json.Marshal(item.EnabledPlaybooks)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal enabled playbooks: %w", err)
	}
	queryBudgets, err := json.Marshal(item.QueryBudgets)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal query budgets: %w", err)
	}
	outputStyle, err := json.Marshal(item.OutputStyle)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal output style: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_analysis_profiles (id, name, mode, enabled_sources, enabled_playbooks, query_budgets, output_style, remediation_policy, default_time_range_minutes, timeout_seconds, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, item.Mode, string(enabledSources), string(enabledPlaybooks), string(queryBudgets), string(outputStyle), item.RemediationPolicy, item.DefaultTimeRangeMinutes, item.TimeoutSeconds, item.Enabled, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("create analysis profile: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateAnalysisProfile(ctx context.Context, profileID string, input domaincopilot.AnalysisProfileInput) (domaincopilot.AnalysisProfile, error) {
	enabledSources, err := json.Marshal(input.EnabledSources)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal enabled sources: %w", err)
	}
	enabledPlaybooks, err := json.Marshal(input.EnabledPlaybooks)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal enabled playbooks: %w", err)
	}
	queryBudgets, err := json.Marshal(input.QueryBudgets)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal query budgets: %w", err)
	}
	outputStyle, err := json.Marshal(input.OutputStyle)
	if err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("marshal output style: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_analysis_profiles
		SET name = ?, mode = ?, enabled_sources = ?, enabled_playbooks = ?, query_budgets = ?, output_style = ?, remediation_policy = ?, default_time_range_minutes = ?, timeout_seconds = ?, enabled = ?, updated_at = ?
		WHERE id = ?
	`, input.Name, input.Mode, string(enabledSources), string(enabledPlaybooks), string(queryBudgets), string(outputStyle), input.RemediationPolicy, input.DefaultTimeRangeMinutes, input.TimeoutSeconds, input.Enabled, time.Now().UTC(), profileID)
	if result.Error != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("update analysis profile: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.AnalysisProfile{}, copilotNotFound("analysis profile", profileID)
	}
	return r.getAnalysisProfile(ctx, profileID)
}

func (r *Repository) ListAutomationPolicies(ctx context.Context) ([]domaincopilot.AutomationPolicy, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT id, name, enabled, trigger_type, analysis_kinds, agent_provider_id, trigger_conditions, dedup_window_seconds, analysis_profile_id, remediation_policy, approval_policy, cooldown_seconds, created_at, updated_at
		FROM ai_automation_policies
		ORDER BY updated_at DESC, created_at DESC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("query automation policies: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.AutomationPolicy, 0)
	for rows.Next() {
		item, err := scanAutomationPolicy(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateAutomationPolicy(ctx context.Context, item domaincopilot.AutomationPolicy) (domaincopilot.AutomationPolicy, error) {
	analysisKinds, err := json.Marshal(item.AnalysisKinds)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal analysis kinds: %w", err)
	}
	triggerConditions, err := json.Marshal(item.TriggerConditions)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal trigger conditions: %w", err)
	}
	approvalPolicy, err := json.Marshal(item.ApprovalPolicy)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal approval policy: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_automation_policies (id, name, enabled, trigger_type, analysis_kinds, agent_provider_id, trigger_conditions, dedup_window_seconds, analysis_profile_id, remediation_policy, approval_policy, cooldown_seconds, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.Name, item.Enabled, item.TriggerType, string(analysisKinds), item.AgentProviderID, string(triggerConditions), item.DedupWindowSeconds, item.AnalysisProfileID, item.RemediationPolicy, string(approvalPolicy), item.CooldownSeconds, item.CreatedAt, item.UpdatedAt).Error; err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("create automation policy: %w", err)
	}
	return item, nil
}

func (r *Repository) UpdateAutomationPolicy(ctx context.Context, policyID string, input domaincopilot.AutomationPolicyInput) (domaincopilot.AutomationPolicy, error) {
	analysisKinds, err := json.Marshal(input.AnalysisKinds)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal analysis kinds: %w", err)
	}
	triggerConditions, err := json.Marshal(input.TriggerConditions)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal trigger conditions: %w", err)
	}
	approvalPolicy, err := json.Marshal(input.ApprovalPolicy)
	if err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("marshal approval policy: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_automation_policies
		SET name = ?, enabled = ?, trigger_type = ?, analysis_kinds = ?, agent_provider_id = ?, trigger_conditions = ?, dedup_window_seconds = ?, analysis_profile_id = ?, remediation_policy = ?, approval_policy = ?, cooldown_seconds = ?, updated_at = ?
		WHERE id = ?
	`, input.Name, input.Enabled, input.TriggerType, string(analysisKinds), input.AgentProviderID, string(triggerConditions), input.DedupWindowSeconds, input.AnalysisProfileID, input.RemediationPolicy, string(approvalPolicy), input.CooldownSeconds, time.Now().UTC(), policyID)
	if result.Error != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("update automation policy: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.AutomationPolicy{}, copilotNotFound("automation policy", policyID)
	}
	return r.getAutomationPolicy(ctx, policyID)
}

func (r *Repository) DeleteAutomationPolicy(ctx context.Context, policyID string) error {
	result := r.db.WithContext(ctx).Exec(`
		DELETE FROM ai_automation_policies
		WHERE id = ?
	`, policyID)
	if result.Error != nil {
		return fmt.Errorf("delete automation policy: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return copilotNotFound("automation policy", policyID)
	}
	return nil
}

func (r *Repository) ListRootCauseRuns(ctx context.Context, createdBy string, filter domaincopilot.RootCauseRunFilter) ([]domaincopilot.RootCauseRun, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}
	query := `
		SELECT id, kind, session_id, title, created_by, analysis_profile_id, trigger_type, status, severity, summary, cluster_id, namespace, workload_kind, workload_name, alert_id,
			time_range_minutes, question, evidence, hypotheses, recommendations, tool_executions, data_source_snapshot, playbook_results, remediation_plan, dedup_key, created_at, updated_at
		FROM ai_root_cause_runs
		WHERE created_by = ?
	`
	args := []any{createdBy}
	if filter.ClusterID != "" {
		query += ` AND cluster_id = ?`
		args = append(args, filter.ClusterID)
	}
	if filter.AlertID != "" {
		query += ` AND alert_id = ?`
		args = append(args, filter.AlertID)
	}
	if filter.TriggerType != "" {
		query += ` AND trigger_type = ?`
		args = append(args, filter.TriggerType)
	}
	if filter.DedupKey != "" {
		query += ` AND dedup_key = ?`
		args = append(args, filter.DedupKey)
	}
	if filter.DedupKeyPrefix != "" {
		query += ` AND dedup_key LIKE ? ESCAPE '!'`
		args = append(args, escapeSQLLikePattern(filter.DedupKeyPrefix)+"%")
	}
	query += ` ORDER BY updated_at DESC, created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query root cause runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.RootCauseRun, 0, limit)
	for rows.Next() {
		item, err := scanRootCauseRun(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetRootCauseRun(ctx context.Context, createdBy, runID string) (domaincopilot.RootCauseRun, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, kind, session_id, title, created_by, analysis_profile_id, trigger_type, status, severity, summary, cluster_id, namespace, workload_kind, workload_name, alert_id,
			time_range_minutes, question, evidence, hypotheses, recommendations, tool_executions, data_source_snapshot, playbook_results, remediation_plan, dedup_key, created_at, updated_at
		FROM ai_root_cause_runs
		WHERE created_by = ? AND id = ?
		LIMIT 1
	`, createdBy, runID).Row()
	return scanRootCauseRunRow(row, runID)
}

func (r *Repository) CreateRootCauseRun(ctx context.Context, run domaincopilot.RootCauseRun) (domaincopilot.RootCauseRun, error) {
	evidence, err := json.Marshal(run.Evidence)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause evidence: %w", err)
	}
	hypotheses, err := json.Marshal(run.Hypotheses)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause hypotheses: %w", err)
	}
	recommendations, err := json.Marshal(run.Recommendations)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause recommendations: %w", err)
	}
	toolExecutions, err := json.Marshal(run.ToolExecutions)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause tool executions: %w", err)
	}
	dataSourceSnapshot, err := json.Marshal(run.DataSourceSnapshot)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause data source snapshot: %w", err)
	}
	playbookResults, err := json.Marshal(run.PlaybookResults)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause playbook results: %w", err)
	}
	remediationPlan, err := json.Marshal(run.RemediationPlan)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause remediation plan: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_root_cause_runs (
			id, kind, session_id, title, created_by, analysis_profile_id, trigger_type, status, severity, summary, cluster_id, namespace, workload_kind, workload_name, alert_id,
			time_range_minutes, question, evidence, hypotheses, recommendations, tool_executions, data_source_snapshot, playbook_results, remediation_plan, dedup_key, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		run.ID,
		run.Kind,
		nullableString(run.SessionID),
		run.Title,
		run.CreatedBy,
		nullableString(run.AnalysisProfileID),
		nullableString(run.TriggerType),
		run.Status,
		run.Severity,
		run.Summary,
		nullableString(run.ClusterID),
		nullableString(run.Namespace),
		nullableString(run.WorkloadKind),
		nullableString(run.WorkloadName),
		nullableString(run.AlertID),
		run.TimeRangeMinutes,
		nullableString(run.Question),
		string(evidence),
		string(hypotheses),
		string(recommendations),
		string(toolExecutions),
		string(dataSourceSnapshot),
		string(playbookResults),
		string(remediationPlan),
		nullableString(run.DedupKey),
		run.CreatedAt,
		run.UpdatedAt,
	).Error; err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("create root cause run: %w", err)
	}
	return run, nil
}

func (r *Repository) UpdateRootCauseRun(ctx context.Context, run domaincopilot.RootCauseRun) (domaincopilot.RootCauseRun, error) {
	evidence, err := json.Marshal(run.Evidence)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause evidence: %w", err)
	}
	hypotheses, err := json.Marshal(run.Hypotheses)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause hypotheses: %w", err)
	}
	recommendations, err := json.Marshal(run.Recommendations)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause recommendations: %w", err)
	}
	toolExecutions, err := json.Marshal(run.ToolExecutions)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause tool executions: %w", err)
	}
	dataSourceSnapshot, err := json.Marshal(run.DataSourceSnapshot)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause data source snapshot: %w", err)
	}
	playbookResults, err := json.Marshal(run.PlaybookResults)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause playbook results: %w", err)
	}
	remediationPlan, err := json.Marshal(run.RemediationPlan)
	if err != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("marshal root cause remediation plan: %w", err)
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_root_cause_runs
		SET kind = ?, session_id = ?, title = ?, analysis_profile_id = ?, trigger_type = ?, status = ?, severity = ?, summary = ?,
			cluster_id = ?, namespace = ?, workload_kind = ?, workload_name = ?, alert_id = ?, time_range_minutes = ?, question = ?,
			evidence = ?, hypotheses = ?, recommendations = ?, tool_executions = ?, data_source_snapshot = ?, playbook_results = ?,
			remediation_plan = ?, dedup_key = ?, updated_at = ?
		WHERE id = ? AND created_by = ?
	`, run.Kind, nullableString(run.SessionID), run.Title, nullableString(run.AnalysisProfileID), nullableString(run.TriggerType), run.Status, run.Severity, run.Summary,
		nullableString(run.ClusterID), nullableString(run.Namespace), nullableString(run.WorkloadKind), nullableString(run.WorkloadName), nullableString(run.AlertID), run.TimeRangeMinutes, nullableString(run.Question),
		string(evidence), string(hypotheses), string(recommendations), string(toolExecutions), string(dataSourceSnapshot), string(playbookResults), string(remediationPlan), nullableString(run.DedupKey), run.UpdatedAt, run.ID, run.CreatedBy)
	if result.Error != nil {
		return domaincopilot.RootCauseRun{}, fmt.Errorf("update root cause run: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.RootCauseRun{}, copilotNotFound("root cause run", run.ID)
	}
	return r.GetRootCauseRun(ctx, run.CreatedBy, run.ID)
}

func (r *Repository) ListAgentRuns(ctx context.Context, filter domaincopilot.AgentRunFilter) ([]domaincopilot.AgentRun, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	query := agentRunSelect()
	clauses := make([]string, 0, 8)
	args := make([]any, 0, 8)
	if value := strings.TrimSpace(filter.CreatedBy); value != "" {
		clauses = append(clauses, "created_by = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.SessionID); value != "" {
		clauses = append(clauses, "session_id = ?")
		args = append(args, value)
	}
	if filter.NativeRequestID != "" {
		clauses = append(clauses, "native_request_id = ? AND provider_kind IN ('native','dsh')")
		args = append(args, filter.NativeRequestID)
	}
	if filter.PersonalSessionsOnly {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM ai_sessions s WHERE s.id=ai_agent_runs.session_id AND s.created_by=ai_agent_runs.created_by AND s.deleted_at IS NULL AND s.metadata->>'conversationKind' IN ('personal_main','personal_side'))`)
	}
	if filter.ExcludePersonalSessions {
		clauses = append(clauses, `NOT EXISTS (SELECT 1 FROM ai_sessions s WHERE s.id=ai_agent_runs.session_id AND s.metadata->>'conversationKind' IN ('personal_main','personal_side'))`)
	}
	if filter.ExcludeArchivedSessions {
		clauses = append(clauses, `NOT EXISTS (SELECT 1 FROM ai_sessions s WHERE s.id = ai_agent_runs.session_id AND s.deleted_at IS NOT NULL)`)
	}
	if value := strings.TrimSpace(filter.Status); value != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ProviderID); value != "" {
		clauses = append(clauses, "provider_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.CapabilityID); value != "" {
		clauses = append(clauses, "capability_id = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.TriggerType); value != "" {
		clauses = append(clauses, "input ->> 'triggerType' = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.DedupKey); value != "" {
		clauses = append(clauses, "input ->> 'dedupKey' = ?")
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.DedupKeyPrefix); value != "" {
		clauses = append(clauses, "input ->> 'dedupKey' LIKE ? ESCAPE '!'")
		args = append(args, escapeSQLLikePattern(value)+"%")
	}
	if len(clauses) > 0 {
		query += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	query += `
		ORDER BY updated_at DESC, created_at DESC
		LIMIT ?
	`
	args = append(args, limit)
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query ai agent runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.AgentRun, 0, limit)
	for rows.Next() {
		item, err := scanAgentRun(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetAgentRun(ctx context.Context, createdBy, runID string) (domaincopilot.AgentRun, error) {
	query := agentRunSelect() + ` WHERE id = ?`
	args := []any{strings.TrimSpace(runID)}
	if strings.TrimSpace(createdBy) != "" {
		query += ` AND created_by = ?`
		args = append(args, strings.TrimSpace(createdBy))
	}
	query += ` LIMIT 1`
	row := dbtx.DB(ctx, r.db).Raw(query, args...).Row()
	return scanAgentRunRow(row, runID)
}

func (r *Repository) CreateAgentRun(ctx context.Context, run domaincopilot.AgentRun) (domaincopilot.AgentRun, error) {
	if execution, ok := domainsecret.ExecutionContextFrom(ctx); ok {
		run.SecretRefs = execution.References
		run.SecretPrincipal = execution.Principal
		run.SecretTarget = execution.Target
	}
	skillIDs, err := json.Marshal(run.SkillIDs)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run skills: %w", err)
	}
	scope, err := json.Marshal(run.Scope)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run scope: %w", err)
	}
	toolset, err := json.Marshal(run.Toolset)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run toolset: %w", err)
	}
	toolBindings, err := json.Marshal(run.ToolBindings)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run tool bindings: %w", err)
	}
	skillBindings, err := json.Marshal(run.SkillBindings)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run skill bindings: %w", err)
	}
	input, err := json.Marshal(run.Input)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run input: %w", err)
	}
	output, err := json.Marshal(run.Output)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run output: %w", err)
	}
	toolExecutions, err := json.Marshal(run.ToolExecutions)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run tool executions: %w", err)
	}
	analysisArtifacts, err := json.Marshal(run.AnalysisArtifacts)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run artifacts: %w", err)
	}
	secretRefs, err := json.Marshal(run.SecretRefs)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run secret refs: %w", err)
	}
	secretPrincipal, err := json.Marshal(run.SecretPrincipal)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run secret principal: %w", err)
	}
	secretTarget, err := json.Marshal(run.SecretTarget)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run secret target: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO ai_agent_runs (
			id, provider_id, provider_kind, capability_id, skill_ids, session_id, root_cause_run_id, created_by, status, scope, toolset, tool_bindings, skill_bindings, input, output,
			tool_executions, analysis_artifacts, callback_token, secret_refs, secret_principal, secret_target, claimed_by_agent_id, external_run_id, error_message, timeout_seconds,
			queued_at, started_at, last_heartbeat_at, completed_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		run.ID,
		run.ProviderID,
		run.ProviderKind,
		run.CapabilityID,
		string(skillIDs),
		nullableString(run.SessionID),
		nullableString(run.RootCauseRunID),
		run.CreatedBy,
		run.Status,
		string(scope),
		string(toolset),
		string(toolBindings),
		string(skillBindings),
		string(input),
		string(output),
		string(toolExecutions),
		string(analysisArtifacts),
		run.CallbackToken,
		string(secretRefs),
		string(secretPrincipal),
		string(secretTarget),
		nullableString(run.ClaimedByAgentID),
		nullableString(run.ExternalRunID),
		nullableString(run.ErrorMessage),
		run.TimeoutSeconds,
		run.QueuedAt,
		run.StartedAt,
		run.LastHeartbeatAt,
		run.CompletedAt,
		run.CreatedAt,
		run.UpdatedAt,
	).Error; err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("create ai agent run: %w", err)
	}
	return run, nil
}

func (r *Repository) ClaimAgentRun(ctx context.Context, input domaincopilot.AgentRunClaimInput) (domaincopilot.AgentRun, error) {
	agentID := strings.TrimSpace(input.AgentID)
	if agentID == "" {
		return domaincopilot.AgentRun{}, fmt.Errorf("%w: agentId is required", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	var claimed domaincopilot.AgentRun
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		clauses := []string{"status = ?", "provider_kind NOT IN ('native','dsh')"}
		args := []any{domaincopilot.AgentRunStatusQueued}
		if values := compactStringValues(input.ProviderIDs); len(values) > 0 {
			clauses = append(clauses, fmt.Sprintf("provider_id IN (%s)", placeholders(len(values))))
			for _, value := range values {
				args = append(args, value)
			}
		}
		if values := compactStringValues(input.Kinds); len(values) > 0 {
			clauses = append(clauses, fmt.Sprintf("provider_kind IN (%s)", placeholders(len(values))))
			for _, value := range values {
				args = append(args, value)
			}
		}
		rows, queryErr := tx.Raw(agentRunSelect()+" WHERE "+strings.Join(clauses, " AND ")+`
			ORDER BY created_at ASC
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		`, args...).Rows()
		if queryErr != nil {
			return fmt.Errorf("claim ai agent run query: %w", queryErr)
		}
		defer func() { _ = rows.Close() }()
		if !rows.Next() {
			return apperrors.ErrNotFound
		}
		item, scanErr := scanAgentRun(rows)
		if scanErr != nil {
			return scanErr
		}
		if closeErr := rows.Close(); closeErr != nil {
			return fmt.Errorf("close claimed ai agent run cursor: %w", closeErr)
		}
		result := tx.Exec(`
			UPDATE ai_agent_runs
			SET status = ?, claimed_by_agent_id = ?, started_at = COALESCE(started_at, ?), last_heartbeat_at = ?, updated_at = ?
			WHERE id = ? AND status = ?
		`, domaincopilot.AgentRunStatusRunning, agentID, now, now, now, item.ID, domaincopilot.AgentRunStatusQueued)
		if result.Error != nil {
			return fmt.Errorf("claim ai agent run update: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			return apperrors.ErrNotFound
		}
		item.Status = domaincopilot.AgentRunStatusRunning
		item.ClaimedByAgentID = agentID
		item.StartedAt = &now
		item.LastHeartbeatAt = &now
		item.UpdatedAt = now
		claimed = item
		return nil
	})
	if err != nil {
		return domaincopilot.AgentRun{}, err
	}
	return claimed, nil
}

func (r *Repository) UpdateAgentRunCallback(ctx context.Context, input domaincopilot.AgentRunCallbackInput) (domaincopilot.AgentRun, error) {
	return r.withLockedAgentRun(ctx, input.RunID, func(repo *Repository, current domaincopilot.AgentRun) (domaincopilot.AgentRun, error) {
		return repo.updateAgentRunCallback(ctx, current, input)
	})
}

func (r *Repository) updateAgentRunCallback(ctx context.Context, current domaincopilot.AgentRun, input domaincopilot.AgentRunCallbackInput) (domaincopilot.AgentRun, error) {
	if current.ProviderKind == "dsh" {
		return domaincopilot.AgentRun{}, fmt.Errorf("%w: run requires Core-owned execution", apperrors.ErrAccessDenied)
	}
	input = domaincopilot.SanitizeAgentRunCallbackInput(input)
	if strings.TrimSpace(current.CallbackToken) == "" || strings.TrimSpace(current.CallbackToken) != strings.TrimSpace(input.CallbackToken) {
		return domaincopilot.AgentRun{}, fmt.Errorf("%w: invalid ai agent callback token", apperrors.ErrAccessDenied)
	}
	if agentRunTerminal(current.Status) {
		current.CallbackTransition = domaincopilot.AgentRunCallbackTransitionNoopTerminal
		return r.acknowledgeAgentCancellation(ctx, current, input)
	}
	delete(input.Payload, "cancellationPending")
	delete(input.Payload, "cancellationAcknowledgedAt")
	status := normalizeAgentRunStatus(input.Status)
	if status == "" {
		status = domaincopilot.AgentRunStatusRunning
	}
	now := time.Now().UTC()
	output := mergeAgentRunOutput(current.Output, input.Payload)
	callbackEvents := append([]domaincopilot.WorkbenchStreamEvent{}, input.Events...)
	callbackEvents = append(callbackEvents, agentRunCallbackPayloadWorkbenchEvents(input.Payload)...)
	if events := normalizeAgentRunCallbackEvents(current, callbackEvents, now); len(events) > 0 {
		output["workbenchEvents"] = mergeAgentRunWorkbenchEventSnapshot(output["workbenchEvents"], events, maxAgentRunWorkbenchEvents)
	}
	toolExecutions := mergeAgentRunToolExecutions(current.ToolExecutions, input.ToolExecutions)
	if agentRunTerminal(status) {
		toolExecutions = finishInterruptedAgentTools(toolExecutions, now)
	}
	analysisArtifacts := mergeAgentRunAnalysisArtifacts(current.AnalysisArtifacts, input.AnalysisArtifacts)
	outputBytes, err := json.Marshal(output)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run callback output: %w", err)
	}
	toolBytes, err := json.Marshal(toolExecutions)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run callback tools: %w", err)
	}
	artifactBytes, err := json.Marshal(analysisArtifacts)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal agent run callback artifacts: %w", err)
	}
	completedAt := current.CompletedAt
	transition := domaincopilot.AgentRunCallbackTransitionApplied
	if agentRunTerminal(status) {
		completedAt = &now
		transition = domaincopilot.AgentRunCallbackTransitionTerminal
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_agent_runs
		SET status = ?, output = ?, tool_executions = ?, analysis_artifacts = ?, claimed_by_agent_id = COALESCE(NULLIF(?, ''), claimed_by_agent_id),
			external_run_id = COALESCE(NULLIF(?, ''), external_run_id), error_message = COALESCE(NULLIF(?, ''), error_message),
			last_heartbeat_at = ?, completed_at = ?, updated_at = ?
		WHERE id = ? AND callback_token = ? AND status NOT IN (?, ?, ?, ?)
	`, status, string(outputBytes), string(toolBytes), string(artifactBytes), strings.TrimSpace(input.AgentID), strings.TrimSpace(input.ExternalRunID), strings.TrimSpace(input.ErrorMessage), now, completedAt, now, strings.TrimSpace(input.RunID), strings.TrimSpace(input.CallbackToken), domaincopilot.AgentRunStatusCompleted, domaincopilot.AgentRunStatusFailed, domaincopilot.AgentRunStatusCanceled, domaincopilot.AgentRunStatusCallbackTimeout)
	if result.Error != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("update ai agent run callback: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		latest, latestErr := r.GetAgentRun(ctx, "", input.RunID)
		if latestErr == nil && agentRunTerminal(latest.Status) {
			latest.CallbackTransition = domaincopilot.AgentRunCallbackTransitionNoopTerminal
			return latest, nil
		}
		if latestErr != nil {
			return domaincopilot.AgentRun{}, latestErr
		}
		return domaincopilot.AgentRun{}, copilotNotFound("ai agent run", input.RunID)
	}
	updated, err := r.GetAgentRun(ctx, "", input.RunID)
	if err != nil {
		return domaincopilot.AgentRun{}, err
	}
	updated.CallbackTransition = transition
	return updated, nil
}

func (r *Repository) CancelAgentRun(ctx context.Context, input domaincopilot.AgentRunCancelInput) (domaincopilot.AgentRun, error) {
	return r.withLockedAgentRun(ctx, input.RunID, func(repo *Repository, current domaincopilot.AgentRun) (domaincopilot.AgentRun, error) {
		return repo.cancelAgentRun(ctx, current, input)
	})
}

func (r *Repository) cancelAgentRun(ctx context.Context, current domaincopilot.AgentRun, input domaincopilot.AgentRunCancelInput) (domaincopilot.AgentRun, error) {
	if agentRunTerminal(current.Status) {
		return current, nil
	}
	now := time.Now().UTC()
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "canceled by user"
	}
	requestedBy := strings.TrimSpace(input.RequestedBy)
	output := mergeAgentRunOutput(current.Output, map[string]any{
		"agentRunStatus": domaincopilot.AgentRunStatusCanceled,
		"cancelReason":   reason,
		"canceledBy":     requestedBy,
		"canceledAt":     now.Format(time.RFC3339),
	})
	output["cancellationPending"] = current.ClaimedByAgentID != ""
	delete(output, "cancellationAcknowledgedAt")
	if current.ClaimedByAgentID == "" {
		output["cancellationAcknowledgedAt"] = now.Format(time.RFC3339Nano)
	}
	outputBytes, err := json.Marshal(output)
	if err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("marshal canceled agent run output: %w", err)
	}
	toolBytes, err := json.Marshal(finishInterruptedAgentTools(current.ToolExecutions, now))
	if err != nil {
		return domaincopilot.AgentRun{}, err
	}
	errorMessage := strings.TrimSpace(current.ErrorMessage)
	if errorMessage == "" {
		errorMessage = reason
	}
	result := r.db.WithContext(ctx).Exec(`
		UPDATE ai_agent_runs
		SET status = ?, output = ?, tool_executions = ?, error_message = ?, completed_at = ?, updated_at = ?
		WHERE id = ? AND status NOT IN (?, ?, ?, ?)
	`, domaincopilot.AgentRunStatusCanceled, string(outputBytes), string(toolBytes), errorMessage, now, now, strings.TrimSpace(input.RunID), domaincopilot.AgentRunStatusCompleted, domaincopilot.AgentRunStatusFailed, domaincopilot.AgentRunStatusCanceled, domaincopilot.AgentRunStatusCallbackTimeout)
	if result.Error != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("cancel ai agent run: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return r.GetAgentRun(ctx, "", input.RunID)
	}
	return r.GetAgentRun(ctx, "", input.RunID)
}

func (r *Repository) GetAnalysisProfile(ctx context.Context, profileID string) (domaincopilot.AnalysisProfile, error) {
	return r.getAnalysisProfile(ctx, profileID)
}

func (r *Repository) ListInspectionTasks(ctx context.Context, createdBy string, limit int) ([]domaincopilot.InspectionTask, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, title, scope_type, cluster_id, namespace, checks, enabled, interval_minutes, metadata, created_by, last_run_at, created_at, updated_at, capability_config, revision, execution_token_id
		FROM ai_inspection_tasks
		WHERE created_by = ?
		ORDER BY updated_at DESC, created_at DESC
		LIMIT ?
	`, createdBy, limit).Rows()
	if err != nil {
		return nil, fmt.Errorf("query inspection tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.InspectionTask, 0, limit)
	for rows.Next() {
		item, err := scanInspectionTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) GetInspectionTask(ctx context.Context, createdBy, taskID string) (domaincopilot.InspectionTask, error) {
	row := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, title, scope_type, cluster_id, namespace, checks, enabled, interval_minutes, metadata, created_by, last_run_at, created_at, updated_at, capability_config, revision, execution_token_id
		FROM ai_inspection_tasks
		WHERE created_by = ? AND id = ?
		LIMIT 1
	`, createdBy, taskID).Row()
	return scanInspectionTaskRow(row, taskID)
}

func (r *Repository) ListDueInspectionTasks(ctx context.Context, now time.Time, limit int) ([]domaincopilot.InspectionTask, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := dbtx.DB(ctx, r.db).Raw(`
		SELECT id, title, scope_type, cluster_id, namespace, checks, enabled, interval_minutes, metadata, created_by, last_run_at, created_at, updated_at, capability_config, revision, execution_token_id
		FROM ai_inspection_tasks
		WHERE enabled = TRUE
		  AND interval_minutes > 0
		ORDER BY updated_at ASC, created_at ASC
	`).Rows()
	if err != nil {
		return nil, fmt.Errorf("query due inspection tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.InspectionTask, 0, limit)
	for rows.Next() {
		item, err := scanInspectionTask(rows)
		if err != nil {
			return nil, err
		}
		if item.LastRunAt == nil || item.LastRunAt.Add(time.Duration(item.IntervalMinutes)*time.Minute).Before(now) || item.LastRunAt.Add(time.Duration(item.IntervalMinutes)*time.Minute).Equal(now) {
			items = append(items, item)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool {
		left := items[i].LastRunAt
		right := items[j].LastRunAt
		switch {
		case left == nil && right == nil:
			return items[i].UpdatedAt.Before(items[j].UpdatedAt)
		case left == nil:
			return true
		case right == nil:
			return false
		case !left.Equal(*right):
			return left.Before(*right)
		default:
			return items[i].UpdatedAt.Before(items[j].UpdatedAt)
		}
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

func (r *Repository) CreateInspectionTask(ctx context.Context, task domaincopilot.InspectionTask) (domaincopilot.InspectionTask, error) {
	config, err := json.Marshal(task.InspectionCapability)
	if err != nil {
		return task, err
	}
	task.Revision = 1
	checks, err := json.Marshal(task.Checks)
	if err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("marshal inspection checks: %w", err)
	}
	metadata, err := json.Marshal(task.Metadata)
	if err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("marshal inspection task metadata: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO ai_inspection_tasks (
			id, title, scope_type, cluster_id, namespace, checks, enabled, interval_minutes, metadata, created_by, last_run_at, created_at, updated_at, capability_config, revision, execution_token_id
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, 1, ?)
         ON CONFLICT (id) DO NOTHING
	`, task.ID, task.Title, task.ScopeType, nullableString(task.ClusterID), nullableString(task.Namespace), string(checks), task.Enabled, task.IntervalMinutes, string(metadata), task.CreatedBy, task.LastRunAt, task.CreatedAt, task.UpdatedAt, string(config), task.ExecutionTokenID)
	if err := result.Error; err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("create inspection task: %w", err)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.InspectionTask{}, fmt.Errorf("%w: inspection ID already exists; read the original registration", apperrors.ErrConflict)
	}
	return task, nil
}

func (r *Repository) UpdateInspectionTask(ctx context.Context, createdBy, taskID string, input domaincopilot.InspectionTaskInput) (domaincopilot.InspectionTask, error) {
	config, err := json.Marshal(input.InspectionCapability)
	if err != nil {
		return domaincopilot.InspectionTask{}, err
	}
	checks, err := json.Marshal(input.Checks)
	if err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("marshal inspection checks: %w", err)
	}
	metadata, err := json.Marshal(input.Metadata)
	if err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("marshal inspection task metadata: %w", err)
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE ai_inspection_tasks
		SET title = ?, scope_type = ?, cluster_id = ?, namespace = ?, checks = ?, enabled = ?, interval_minutes = ?, metadata = ?, updated_at = ?, capability_config = ?::jsonb, revision = revision + 1, execution_token_id = ?
        WHERE created_by = ? AND id = ? AND (revision = ? OR (? = 0 AND capability_config->'capabilityPlan' IS NULL AND ?::jsonb->'capabilityPlan' IS NULL))
	`, input.Title, input.ScopeType, nullableString(input.ClusterID), nullableString(input.Namespace), string(checks), input.Enabled, input.IntervalMinutes, string(metadata), time.Now().UTC(), string(config), input.ExecutionTokenID, createdBy, taskID, input.ExpectedRevision, input.ExpectedRevision, string(config))
	if result.Error != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("update inspection task: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaincopilot.InspectionTask{}, fmt.Errorf("%w: inspection registration changed or unavailable", apperrors.ErrConflict)
	}
	return r.GetInspectionTask(ctx, createdBy, taskID)
}

func (r *Repository) DeleteInspectionTask(ctx context.Context, createdBy, taskID string) error {
	return dbtx.Within(ctx, r.db, func(ctx context.Context) error {
		db := dbtx.DB(ctx, r.db)
		task, err := scanInspectionTaskRow(db.Raw(`SELECT `+inspectionTaskColumns+` FROM ai_inspection_tasks WHERE created_by=? AND id=? FOR UPDATE`, createdBy, taskID).Row(), taskID)
		if err != nil {
			return err
		}
		if task.CapabilityPlan != nil {
			var history bool
			if err := db.Raw(`SELECT EXISTS(SELECT 1 FROM ai_inspection_runs WHERE task_id=?)`, taskID).Scan(&history).Error; err != nil {
				return err
			}
			if history {
				return fmt.Errorf("%w: disable registrations with execution history instead of deleting them", apperrors.ErrConflict)
			}
		}
		return db.Exec(`DELETE FROM ai_inspection_tasks WHERE created_by=? AND id=?`, createdBy, taskID).Error
	})
}

func (r *Repository) TouchInspectionTaskRun(ctx context.Context, taskID string, runAt time.Time) error {
	return dbtx.DB(ctx, r.db).Exec(`
		UPDATE ai_inspection_tasks
		SET last_run_at = ?, updated_at = ?
		WHERE id = ?
	`, runAt, time.Now().UTC(), taskID).Error
}

func (r *Repository) ListInspectionRuns(ctx context.Context, createdBy string, filter domaincopilot.InspectionRunFilter) ([]domaincopilot.InspectionRun, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	query := `
		SELECT
			r.id, r.task_id, r.triggered_by, r.status, r.severity, r.summary, r.findings, r.report, r.started_at, r.completed_at, r.created_at,
			t.cluster_id, t.namespace, t.checks
		FROM ai_inspection_runs r
		INNER JOIN ai_inspection_tasks t ON t.id = r.task_id
		WHERE t.created_by = ?
	`
	args := []any{createdBy}
	if filter.TaskID != "" {
		query += ` AND r.task_id = ?`
		args = append(args, filter.TaskID)
	}
	if len(filter.RunIDs) > 0 {
		query += " AND r.id IN (" + placeholders(len(filter.RunIDs)) + ")"
		for _, id := range filter.RunIDs {
			args = append(args, id)
		}
	}
	query += ` ORDER BY r.created_at DESC`
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query inspection runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaincopilot.InspectionRun, 0, limit)
	for rows.Next() {
		item, runClusterID, runNamespace, runChecks, err := scanInspectionRunWithTask(rows)
		if err != nil {
			return nil, err
		}
		if filter.ClusterID != "" && runClusterID != filter.ClusterID {
			continue
		}
		if filter.Namespace != "" && runNamespace != filter.Namespace {
			continue
		}
		if filter.Check != "" && !containsString(runChecks, filter.Check) {
			continue
		}
		items = append(items, item)
		if len(items) >= limit {
			break
		}
	}
	return items, rows.Err()
}

func (r *Repository) CreateInspectionRun(ctx context.Context, run domaincopilot.InspectionRun) (domaincopilot.InspectionRun, error) {
	findings, err := json.Marshal(run.Findings)
	if err != nil {
		return domaincopilot.InspectionRun{}, fmt.Errorf("marshal inspection findings: %w", err)
	}
	report, err := json.Marshal(run.Report)
	if err != nil {
		return domaincopilot.InspectionRun{}, fmt.Errorf("marshal inspection report: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO ai_inspection_runs (
			id, task_id, triggered_by, status, severity, summary, findings, report, started_at, completed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, run.ID, run.TaskID, run.TriggeredBy, run.Status, run.Severity, run.Summary, string(findings), string(report), run.StartedAt, run.CompletedAt, run.CreatedAt).Error; err != nil {
		return domaincopilot.InspectionRun{}, fmt.Errorf("create inspection run: %w", err)
	}
	return run, nil
}

func scanSession(rows *sql.Rows) (domaincopilot.Session, error) {
	var item domaincopilot.Session
	var metadata []byte
	if err := rows.Scan(&item.ID, &item.Title, &item.CreatedBy, &metadata, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaincopilot.Session{}, fmt.Errorf("scan ai session: %w", err)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func scanSessionRow(row *sql.Row, sessionID string) (domaincopilot.Session, error) {
	var item domaincopilot.Session
	var metadata []byte
	if err := row.Scan(&item.ID, &item.Title, &item.CreatedBy, &metadata, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.Session{}, copilotNotFound("ai session", sessionID)
		}
		return domaincopilot.Session{}, fmt.Errorf("scan ai session row: %w", err)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func scanMessage(rows *sql.Rows) (domaincopilot.Message, error) {
	var item domaincopilot.Message
	var metadata []byte
	if err := rows.Scan(&item.ID, &item.SessionID, &item.Role, &item.Content, &metadata, &item.CreatedAt); err != nil {
		return domaincopilot.Message{}, fmt.Errorf("scan ai message: %w", err)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	return item, nil
}

func scanDataSource(rows *sql.Rows) (domaincopilot.DataSource, error) {
	var item domaincopilot.DataSource
	var backendType string
	var credentialRef sql.NullString
	var scope []byte
	var queryBudget []byte
	var redactionPolicy []byte
	var config []byte
	var validationStatus sql.NullString
	var validationMessage sql.NullString
	var lastValidatedAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Name, &item.SourceKind, &backendType, &item.Enabled, &credentialRef, &scope, &queryBudget, &redactionPolicy, &item.MCPAdapter, &config, &validationStatus, &validationMessage, &lastValidatedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaincopilot.DataSource{}, fmt.Errorf("scan data source: %w", err)
	}
	item.BackendType = backendType
	if credentialRef.Valid {
		item.CredentialRef = credentialRef.String
	}
	if len(scope) > 0 {
		_ = json.Unmarshal(scope, &item.Scope)
	}
	if len(queryBudget) > 0 {
		_ = json.Unmarshal(queryBudget, &item.QueryBudget)
	}
	if len(redactionPolicy) > 0 {
		_ = json.Unmarshal(redactionPolicy, &item.RedactionPolicy)
	}
	if len(config) > 0 {
		_ = json.Unmarshal(config, &item.Config)
	}
	if validationStatus.Valid {
		item.ValidationStatus = validationStatus.String
	}
	if validationMessage.Valid {
		item.ValidationMessage = validationMessage.String
	}
	if lastValidatedAt.Valid {
		value := lastValidatedAt.Time
		item.LastValidatedAt = &value
	}
	return item, nil
}

func scanDataSourceRow(row *sql.Row, dataSourceID string) (domaincopilot.DataSource, error) {
	var item domaincopilot.DataSource
	var backendType string
	var credentialRef sql.NullString
	var scope []byte
	var queryBudget []byte
	var redactionPolicy []byte
	var config []byte
	var validationStatus sql.NullString
	var validationMessage sql.NullString
	var lastValidatedAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Name, &item.SourceKind, &backendType, &item.Enabled, &credentialRef, &scope, &queryBudget, &redactionPolicy, &item.MCPAdapter, &config, &validationStatus, &validationMessage, &lastValidatedAt, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.DataSource{}, copilotNotFound("data source", dataSourceID)
		}
		return domaincopilot.DataSource{}, fmt.Errorf("scan data source: %w", err)
	}
	item.BackendType = backendType
	if credentialRef.Valid {
		item.CredentialRef = credentialRef.String
	}
	if len(scope) > 0 {
		_ = json.Unmarshal(scope, &item.Scope)
	}
	if len(queryBudget) > 0 {
		_ = json.Unmarshal(queryBudget, &item.QueryBudget)
	}
	if len(redactionPolicy) > 0 {
		_ = json.Unmarshal(redactionPolicy, &item.RedactionPolicy)
	}
	if len(config) > 0 {
		_ = json.Unmarshal(config, &item.Config)
	}
	if validationStatus.Valid {
		item.ValidationStatus = validationStatus.String
	}
	if validationMessage.Valid {
		item.ValidationMessage = validationMessage.String
	}
	if lastValidatedAt.Valid {
		value := lastValidatedAt.Time
		item.LastValidatedAt = &value
	}
	return item, nil
}

func scanAnalysisProfile(rows *sql.Rows) (domaincopilot.AnalysisProfile, error) {
	var item domaincopilot.AnalysisProfile
	var enabledSources []byte
	var enabledPlaybooks []byte
	var queryBudgets []byte
	var outputStyle []byte
	if err := rows.Scan(&item.ID, &item.Name, &item.Mode, &enabledSources, &enabledPlaybooks, &queryBudgets, &outputStyle, &item.RemediationPolicy, &item.DefaultTimeRangeMinutes, &item.TimeoutSeconds, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("scan analysis profile: %w", err)
	}
	if len(enabledSources) > 0 {
		_ = json.Unmarshal(enabledSources, &item.EnabledSources)
	}
	if len(enabledPlaybooks) > 0 {
		_ = json.Unmarshal(enabledPlaybooks, &item.EnabledPlaybooks)
	}
	if len(queryBudgets) > 0 {
		_ = json.Unmarshal(queryBudgets, &item.QueryBudgets)
	}
	if len(outputStyle) > 0 {
		_ = json.Unmarshal(outputStyle, &item.OutputStyle)
	}
	return item, nil
}

func scanAnalysisProfileRow(row *sql.Row, profileID string) (domaincopilot.AnalysisProfile, error) {
	var item domaincopilot.AnalysisProfile
	var enabledSources []byte
	var enabledPlaybooks []byte
	var queryBudgets []byte
	var outputStyle []byte
	if err := row.Scan(&item.ID, &item.Name, &item.Mode, &enabledSources, &enabledPlaybooks, &queryBudgets, &outputStyle, &item.RemediationPolicy, &item.DefaultTimeRangeMinutes, &item.TimeoutSeconds, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.AnalysisProfile{}, copilotNotFound("analysis profile", profileID)
		}
		return domaincopilot.AnalysisProfile{}, fmt.Errorf("scan analysis profile: %w", err)
	}
	if len(enabledSources) > 0 {
		_ = json.Unmarshal(enabledSources, &item.EnabledSources)
	}
	if len(enabledPlaybooks) > 0 {
		_ = json.Unmarshal(enabledPlaybooks, &item.EnabledPlaybooks)
	}
	if len(queryBudgets) > 0 {
		_ = json.Unmarshal(queryBudgets, &item.QueryBudgets)
	}
	if len(outputStyle) > 0 {
		_ = json.Unmarshal(outputStyle, &item.OutputStyle)
	}
	return item, nil
}

func scanAutomationPolicy(rows *sql.Rows) (domaincopilot.AutomationPolicy, error) {
	var item domaincopilot.AutomationPolicy
	var triggerConditions []byte
	var approvalPolicy []byte
	var analysisKinds []byte
	var agentProviderID sql.NullString
	if err := rows.Scan(&item.ID, &item.Name, &item.Enabled, &item.TriggerType, &analysisKinds, &agentProviderID, &triggerConditions, &item.DedupWindowSeconds, &item.AnalysisProfileID, &item.RemediationPolicy, &approvalPolicy, &item.CooldownSeconds, &item.CreatedAt, &item.UpdatedAt); err != nil {
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("scan automation policy: %w", err)
	}
	item.AgentProviderID = "internal"
	if agentProviderID.Valid && strings.TrimSpace(agentProviderID.String) != "" {
		item.AgentProviderID = agentProviderID.String
	}
	if len(analysisKinds) > 0 {
		_ = json.Unmarshal(analysisKinds, &item.AnalysisKinds)
	}
	if len(triggerConditions) > 0 {
		_ = json.Unmarshal(triggerConditions, &item.TriggerConditions)
	}
	if len(approvalPolicy) > 0 {
		_ = json.Unmarshal(approvalPolicy, &item.ApprovalPolicy)
	}
	return item, nil
}

func scanAutomationPolicyRow(row *sql.Row, policyID string) (domaincopilot.AutomationPolicy, error) {
	var item domaincopilot.AutomationPolicy
	var triggerConditions []byte
	var approvalPolicy []byte
	var analysisKinds []byte
	var agentProviderID sql.NullString
	if err := row.Scan(&item.ID, &item.Name, &item.Enabled, &item.TriggerType, &analysisKinds, &agentProviderID, &triggerConditions, &item.DedupWindowSeconds, &item.AnalysisProfileID, &item.RemediationPolicy, &approvalPolicy, &item.CooldownSeconds, &item.CreatedAt, &item.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.AutomationPolicy{}, copilotNotFound("automation policy", policyID)
		}
		return domaincopilot.AutomationPolicy{}, fmt.Errorf("scan automation policy: %w", err)
	}
	item.AgentProviderID = "internal"
	if agentProviderID.Valid && strings.TrimSpace(agentProviderID.String) != "" {
		item.AgentProviderID = agentProviderID.String
	}
	if len(analysisKinds) > 0 {
		_ = json.Unmarshal(analysisKinds, &item.AnalysisKinds)
	}
	if len(triggerConditions) > 0 {
		_ = json.Unmarshal(triggerConditions, &item.TriggerConditions)
	}
	if len(approvalPolicy) > 0 {
		_ = json.Unmarshal(approvalPolicy, &item.ApprovalPolicy)
	}
	return item, nil
}

func (r *Repository) getAnalysisProfile(ctx context.Context, profileID string) (domaincopilot.AnalysisProfile, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, name, mode, enabled_sources, enabled_playbooks, query_budgets, output_style, remediation_policy, default_time_range_minutes, timeout_seconds, enabled, created_at, updated_at
		FROM ai_analysis_profiles
		WHERE id = ?
		LIMIT 1
	`, profileID).Row()
	return scanAnalysisProfileRow(row, profileID)
}

func (r *Repository) getAutomationPolicy(ctx context.Context, policyID string) (domaincopilot.AutomationPolicy, error) {
	row := r.db.WithContext(ctx).Raw(`
		SELECT id, name, enabled, trigger_type, analysis_kinds, agent_provider_id, trigger_conditions, dedup_window_seconds, analysis_profile_id, remediation_policy, approval_policy, cooldown_seconds, created_at, updated_at
		FROM ai_automation_policies
		WHERE id = ?
		LIMIT 1
	`, policyID).Row()
	return scanAutomationPolicyRow(row, policyID)
}

type rootCauseScanner interface {
	Scan(dest ...any) error
}

func scanRootCauseRun(rows *sql.Rows) (domaincopilot.RootCauseRun, error) {
	return scanRootCause(rows, "")
}

func scanRootCause(scanner rootCauseScanner, runID string) (domaincopilot.RootCauseRun, error) {
	var item domaincopilot.RootCauseRun
	var kind string
	var sessionID sql.NullString
	var analysisProfileID sql.NullString
	var triggerType sql.NullString
	var clusterID sql.NullString
	var namespace sql.NullString
	var workloadKind sql.NullString
	var workloadName sql.NullString
	var alertID sql.NullString
	var question sql.NullString
	var evidence []byte
	var hypotheses []byte
	var recommendations []byte
	var toolExecutions []byte
	var dataSourceSnapshot []byte
	var playbookResults []byte
	var remediationPlan []byte
	var dedupKey sql.NullString
	if err := scanner.Scan(
		&item.ID,
		&kind,
		&sessionID,
		&item.Title,
		&item.CreatedBy,
		&analysisProfileID,
		&triggerType,
		&item.Status,
		&item.Severity,
		&item.Summary,
		&clusterID,
		&namespace,
		&workloadKind,
		&workloadName,
		&alertID,
		&item.TimeRangeMinutes,
		&question,
		&evidence,
		&hypotheses,
		&recommendations,
		&toolExecutions,
		&dataSourceSnapshot,
		&playbookResults,
		&remediationPlan,
		&dedupKey,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		if runID != "" && errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.RootCauseRun{}, copilotNotFound("root cause run", runID)
		}
		return domaincopilot.RootCauseRun{}, fmt.Errorf("scan root cause run: %w", err)
	}
	item.Kind = kind
	if sessionID.Valid {
		item.SessionID = sessionID.String
	}
	if analysisProfileID.Valid {
		item.AnalysisProfileID = analysisProfileID.String
	}
	if triggerType.Valid {
		item.TriggerType = triggerType.String
	}
	if clusterID.Valid {
		item.ClusterID = clusterID.String
	}
	if namespace.Valid {
		item.Namespace = namespace.String
	}
	if workloadKind.Valid {
		item.WorkloadKind = workloadKind.String
	}
	if workloadName.Valid {
		item.WorkloadName = workloadName.String
	}
	if alertID.Valid {
		item.AlertID = alertID.String
	}
	if question.Valid {
		item.Question = question.String
	}
	if dedupKey.Valid {
		item.DedupKey = dedupKey.String
	}
	decodeRootCauseJSON(&item, evidence, hypotheses, recommendations, toolExecutions, dataSourceSnapshot, playbookResults, remediationPlan)
	return item, nil
}

func decodeRootCauseJSON(item *domaincopilot.RootCauseRun, evidence, hypotheses, recommendations, toolExecutions, dataSourceSnapshot, playbookResults, remediationPlan []byte) {
	decodeJSONIfPresent(evidence, &item.Evidence)
	decodeJSONIfPresent(hypotheses, &item.Hypotheses)
	decodeJSONIfPresent(recommendations, &item.Recommendations)
	decodeJSONIfPresent(toolExecutions, &item.ToolExecutions)
	decodeJSONIfPresent(dataSourceSnapshot, &item.DataSourceSnapshot)
	decodeJSONIfPresent(playbookResults, &item.PlaybookResults)
	decodeJSONIfPresent(remediationPlan, &item.RemediationPlan)
}

func decodeJSONIfPresent(raw []byte, destination any) {
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, destination)
	}
}

func scanRootCauseRunRow(row *sql.Row, runID string) (domaincopilot.RootCauseRun, error) {
	return scanRootCause(row, runID)
}

const agentRunColumns = `id, provider_id, provider_kind, capability_id, skill_ids, session_id, root_cause_run_id, created_by, status, scope, toolset, tool_bindings, skill_bindings, input, output,
			tool_executions, analysis_artifacts, callback_token, secret_refs, secret_principal, secret_target, claimed_by_agent_id, external_run_id, error_message, timeout_seconds,
			queued_at, started_at, last_heartbeat_at, completed_at, created_at, updated_at`

func agentRunSelect() string {
	return `
		SELECT ` + agentRunColumns + `
		FROM ai_agent_runs
	`
}

func scanAgentRun(rows *sql.Rows) (domaincopilot.AgentRun, error) {
	var item domaincopilot.AgentRun
	var skillIDs []byte
	var sessionID sql.NullString
	var rootCauseRunID sql.NullString
	var scope []byte
	var toolset []byte
	var toolBindings []byte
	var skillBindings []byte
	var input []byte
	var output []byte
	var toolExecutions []byte
	var analysisArtifacts []byte
	var secretRefs []byte
	var secretPrincipal []byte
	var secretTarget []byte
	var claimedByAgentID sql.NullString
	var externalRunID sql.NullString
	var errorMessage sql.NullString
	var startedAt sql.NullTime
	var lastHeartbeatAt sql.NullTime
	var completedAt sql.NullTime
	if err := rows.Scan(
		&item.ID,
		&item.ProviderID,
		&item.ProviderKind,
		&item.CapabilityID,
		&skillIDs,
		&sessionID,
		&rootCauseRunID,
		&item.CreatedBy,
		&item.Status,
		&scope,
		&toolset,
		&toolBindings,
		&skillBindings,
		&input,
		&output,
		&toolExecutions,
		&analysisArtifacts,
		&item.CallbackToken,
		&secretRefs,
		&secretPrincipal,
		&secretTarget,
		&claimedByAgentID,
		&externalRunID,
		&errorMessage,
		&item.TimeoutSeconds,
		&item.QueuedAt,
		&startedAt,
		&lastHeartbeatAt,
		&completedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		return domaincopilot.AgentRun{}, fmt.Errorf("scan ai agent run: %w", err)
	}
	decodeAgentRunFields(&item, skillIDs, sessionID, rootCauseRunID, scope, toolset, toolBindings, skillBindings, input, output, toolExecutions, analysisArtifacts, secretRefs, secretPrincipal, secretTarget, claimedByAgentID, externalRunID, errorMessage, startedAt, lastHeartbeatAt, completedAt)
	return domaincopilot.NativeRunProjection(item), nil
}

func scanAgentRunRow(row *sql.Row, runID string, extra ...any) (domaincopilot.AgentRun, error) {
	var item domaincopilot.AgentRun
	var skillIDs []byte
	var sessionID sql.NullString
	var rootCauseRunID sql.NullString
	var scope []byte
	var toolset []byte
	var toolBindings []byte
	var skillBindings []byte
	var input []byte
	var output []byte
	var toolExecutions []byte
	var analysisArtifacts []byte
	var secretRefs []byte
	var secretPrincipal []byte
	var secretTarget []byte
	var claimedByAgentID sql.NullString
	var externalRunID sql.NullString
	var errorMessage sql.NullString
	var startedAt sql.NullTime
	var lastHeartbeatAt sql.NullTime
	var completedAt sql.NullTime
	columns := []any{
		&item.ID,
		&item.ProviderID,
		&item.ProviderKind,
		&item.CapabilityID,
		&skillIDs,
		&sessionID,
		&rootCauseRunID,
		&item.CreatedBy,
		&item.Status,
		&scope,
		&toolset,
		&toolBindings,
		&skillBindings,
		&input,
		&output,
		&toolExecutions,
		&analysisArtifacts,
		&item.CallbackToken,
		&secretRefs,
		&secretPrincipal,
		&secretTarget,
		&claimedByAgentID,
		&externalRunID,
		&errorMessage,
		&item.TimeoutSeconds,
		&item.QueuedAt,
		&startedAt,
		&lastHeartbeatAt,
		&completedAt,
		&item.CreatedAt,
		&item.UpdatedAt,
	}
	if err := row.Scan(append(columns, extra...)...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.AgentRun{}, copilotNotFound("ai agent run", runID)
		}
		return domaincopilot.AgentRun{}, fmt.Errorf("scan ai agent run row: %w", err)
	}
	decodeAgentRunFields(&item, skillIDs, sessionID, rootCauseRunID, scope, toolset, toolBindings, skillBindings, input, output, toolExecutions, analysisArtifacts, secretRefs, secretPrincipal, secretTarget, claimedByAgentID, externalRunID, errorMessage, startedAt, lastHeartbeatAt, completedAt)
	return item, nil
}

func decodeAgentRunFields(item *domaincopilot.AgentRun, skillIDs []byte, sessionID sql.NullString, rootCauseRunID sql.NullString, scope []byte, toolset []byte, toolBindings []byte, skillBindings []byte, input []byte, output []byte, toolExecutions []byte, analysisArtifacts []byte, secretRefs []byte, secretPrincipal []byte, secretTarget []byte, claimedByAgentID sql.NullString, externalRunID sql.NullString, errorMessage sql.NullString, startedAt sql.NullTime, lastHeartbeatAt sql.NullTime, completedAt sql.NullTime) {
	if len(skillIDs) > 0 {
		_ = json.Unmarshal(skillIDs, &item.SkillIDs)
	}
	_ = json.Unmarshal(secretRefs, &item.SecretRefs)
	_ = json.Unmarshal(secretPrincipal, &item.SecretPrincipal)
	_ = json.Unmarshal(secretTarget, &item.SecretTarget)
	if sessionID.Valid {
		item.SessionID = sessionID.String
	}
	if rootCauseRunID.Valid {
		item.RootCauseRunID = rootCauseRunID.String
	}
	if len(scope) > 0 {
		_ = json.Unmarshal(scope, &item.Scope)
	}
	if len(toolset) > 0 {
		_ = json.Unmarshal(toolset, &item.Toolset)
	}
	if len(toolBindings) > 0 {
		_ = json.Unmarshal(toolBindings, &item.ToolBindings)
	}
	if len(skillBindings) > 0 {
		_ = json.Unmarshal(skillBindings, &item.SkillBindings)
	}
	if len(input) > 0 {
		_ = json.Unmarshal(input, &item.Input)
		item.ParentRunID, _ = item.Input["_sohaParentRunId"].(string)
	}
	if len(output) > 0 {
		_ = json.Unmarshal(output, &item.Output)
	}
	if len(toolExecutions) > 0 {
		_ = json.Unmarshal(toolExecutions, &item.ToolExecutions)
	}
	if len(analysisArtifacts) > 0 {
		_ = json.Unmarshal(analysisArtifacts, &item.AnalysisArtifacts)
	}
	if claimedByAgentID.Valid {
		item.ClaimedByAgentID = claimedByAgentID.String
	}
	if externalRunID.Valid {
		item.ExternalRunID = externalRunID.String
	}
	if errorMessage.Valid {
		item.ErrorMessage = errorMessage.String
	}
	if startedAt.Valid {
		value := startedAt.Time
		item.StartedAt = &value
	}
	if lastHeartbeatAt.Valid {
		value := lastHeartbeatAt.Time
		item.LastHeartbeatAt = &value
	}
	if completedAt.Valid {
		value := completedAt.Time
		item.CompletedAt = &value
	}
	*item = domaincopilot.NativeRunProjection(*item)
}

func scanInspectionTask(rows *sql.Rows) (domaincopilot.InspectionTask, error) {
	var item domaincopilot.InspectionTask
	var config []byte
	var checks []byte
	var metadata []byte
	var clusterID sql.NullString
	var namespace sql.NullString
	var lastRunAt sql.NullTime
	if err := rows.Scan(&item.ID, &item.Title, &item.ScopeType, &clusterID, &namespace, &checks, &item.Enabled, &item.IntervalMinutes, &metadata, &item.CreatedBy, &lastRunAt, &item.CreatedAt, &item.UpdatedAt, &config, &item.Revision, &item.ExecutionTokenID); err != nil {
		return domaincopilot.InspectionTask{}, fmt.Errorf("scan inspection task: %w", err)
	}
	if err := json.Unmarshal(config, &item.InspectionCapability); err != nil {
		return item, fmt.Errorf("decode inspection capability: %w", err)
	}
	if clusterID.Valid {
		item.ClusterID = clusterID.String
	}
	if namespace.Valid {
		item.Namespace = namespace.String
	}
	if len(checks) > 0 {
		_ = json.Unmarshal(checks, &item.Checks)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if lastRunAt.Valid {
		value := lastRunAt.Time
		item.LastRunAt = &value
	}
	return item, nil
}

func scanInspectionTaskRow(row *sql.Row, taskID string) (domaincopilot.InspectionTask, error) {
	var item domaincopilot.InspectionTask
	var config []byte
	var checks []byte
	var metadata []byte
	var clusterID sql.NullString
	var namespace sql.NullString
	var lastRunAt sql.NullTime
	if err := row.Scan(&item.ID, &item.Title, &item.ScopeType, &clusterID, &namespace, &checks, &item.Enabled, &item.IntervalMinutes, &metadata, &item.CreatedBy, &lastRunAt, &item.CreatedAt, &item.UpdatedAt, &config, &item.Revision, &item.ExecutionTokenID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domaincopilot.InspectionTask{}, copilotNotFound("inspection task", taskID)
		}
		return domaincopilot.InspectionTask{}, fmt.Errorf("scan inspection task row: %w", err)
	}
	if err := json.Unmarshal(config, &item.InspectionCapability); err != nil {
		return item, fmt.Errorf("decode inspection capability: %w", err)
	}
	if clusterID.Valid {
		item.ClusterID = clusterID.String
	}
	if namespace.Valid {
		item.Namespace = namespace.String
	}
	if len(checks) > 0 {
		_ = json.Unmarshal(checks, &item.Checks)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	if lastRunAt.Valid {
		value := lastRunAt.Time
		item.LastRunAt = &value
	}
	return item, nil
}

func scanInspectionRunWithTask(rows *sql.Rows) (domaincopilot.InspectionRun, string, string, []string, error) {
	var item domaincopilot.InspectionRun
	var findings []byte
	var report []byte
	var completedAt sql.NullTime
	var clusterID sql.NullString
	var namespace sql.NullString
	var checks []byte
	if err := rows.Scan(
		&item.ID,
		&item.TaskID,
		&item.TriggeredBy,
		&item.Status,
		&item.Severity,
		&item.Summary,
		&findings,
		&report,
		&item.StartedAt,
		&completedAt,
		&item.CreatedAt,
		&clusterID,
		&namespace,
		&checks,
	); err != nil {
		return domaincopilot.InspectionRun{}, "", "", nil, fmt.Errorf("scan inspection run with task: %w", err)
	}
	if len(findings) > 0 {
		_ = json.Unmarshal(findings, &item.Findings)
	}
	if len(report) > 0 {
		_ = json.Unmarshal(report, &item.Report)
	}
	if completedAt.Valid {
		value := completedAt.Time
		item.CompletedAt = &value
	}
	runChecks := []string{}
	if len(checks) > 0 {
		_ = json.Unmarshal(checks, &runChecks)
	}
	return item, clusterID.String, namespace.String, runChecks, nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func compactStringValues(items []string) []string {
	values := make([]string, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		value := strings.TrimSpace(item)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	return values
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	items := make([]string, count)
	for i := range items {
		items[i] = "?"
	}
	return strings.Join(items, ",")
}

func normalizeAgentRunStatus(status string) string {
	switch strings.TrimSpace(status) {
	case domaincopilot.AgentRunStatusQueued:
		return domaincopilot.AgentRunStatusQueued
	case domaincopilot.AgentRunStatusRunning, "":
		return domaincopilot.AgentRunStatusRunning
	case domaincopilot.AgentRunStatusCompleted, "succeeded", "success":
		return domaincopilot.AgentRunStatusCompleted
	case domaincopilot.AgentRunStatusFailed, "error":
		return domaincopilot.AgentRunStatusFailed
	case domaincopilot.AgentRunStatusCanceled, "cancelled":
		return domaincopilot.AgentRunStatusCanceled
	case domaincopilot.AgentRunStatusCallbackTimeout:
		return domaincopilot.AgentRunStatusCallbackTimeout
	default:
		return domaincopilot.AgentRunStatusFailed
	}
}

func agentRunTerminal(status string) bool {
	switch strings.TrimSpace(status) {
	case domaincopilot.AgentRunStatusCompleted, domaincopilot.AgentRunStatusFailed, domaincopilot.AgentRunStatusCanceled, domaincopilot.AgentRunStatusCallbackTimeout:
		return true
	default:
		return false
	}
}

func mergeAgentRunOutput(current map[string]any, patch map[string]any) map[string]any {
	merged := map[string]any{}
	for key, value := range current {
		merged[key] = value
	}
	for key, value := range patch {
		if strings.EqualFold(strings.TrimSpace(key), "workbenchEvents") {
			continue
		}
		merged[key] = value
	}
	return merged
}

func agentRunCallbackPayloadWorkbenchEvents(payload map[string]any) []domaincopilot.WorkbenchStreamEvent {
	if payload == nil {
		return nil
	}
	return workbenchEventsFromRepositoryValue(payload["workbenchEvents"])
}

func normalizeAgentRunCallbackEvents(run domaincopilot.AgentRun, events []domaincopilot.WorkbenchStreamEvent, now time.Time) []domaincopilot.WorkbenchStreamEvent {
	events = domaincopilot.SanitizeWorkbenchStreamEvents(events)
	if len(events) == 0 {
		return nil
	}
	sessionID := strings.TrimSpace(run.SessionID)
	allowedRunIDs := map[string]struct{}{strings.TrimSpace(run.ID): {}}
	if rootRunID := strings.TrimSpace(run.RootCauseRunID); rootRunID != "" && rootRunID != sessionID && strings.TrimSpace(run.CapabilityID) == "root_cause" {
		allowedRunIDs[rootRunID] = struct{}{}
	}
	out := make([]domaincopilot.WorkbenchStreamEvent, 0, len(events))
	for _, event := range events {
		eventRunID := strings.TrimSpace(event.RunID)
		if eventRunID != "" {
			if _, ok := allowedRunIDs[eventRunID]; !ok {
				continue
			}
		} else {
			eventRunID = strings.TrimSpace(run.ID)
		}
		if id := strings.TrimSpace(event.ID); id != "" && len(id) <= 160 {
			digest := sha256.Sum256([]byte(run.ID + "\x00" + id))
			event.ID = fmt.Sprintf("evt:%x", digest[:16])
		} else {
			event.ID = ""
		}
		event.SessionID = sessionID
		event.RunID = eventRunID
		event.Sequence = 0
		event.CreatedAt = now
		if strings.TrimSpace(event.ProviderID) == "" {
			event.ProviderID = run.ProviderID
		}
		if strings.TrimSpace(event.ProviderKind) == "" {
			event.ProviderKind = run.ProviderKind
		}
		if strings.TrimSpace(event.Type) == "agent.status" {
			event.Status = domaincopilot.AgentRunStatusToWorkbenchStatus(event.Status)
		}
		if strings.TrimSpace(event.Type) == "" {
			continue
		}
		out = append(out, event)
	}
	return out
}

func mergeAgentRunWorkbenchEventSnapshot(current any, patch []domaincopilot.WorkbenchStreamEvent, limit int) []domaincopilot.WorkbenchStreamEvent {
	merged := workbenchEventsFromRepositoryValue(current)
	seen := make(map[string]bool, len(merged)+len(patch))
	nextSequence := 0
	for _, event := range merged {
		seen[event.ID] = true
		nextSequence = max(nextSequence, event.Sequence)
	}
	for _, event := range patch {
		if event.ID != "" && seen[event.ID] {
			continue
		}
		nextSequence++
		event.Sequence = nextSequence
		if event.ID == "" {
			anchor := firstNonEmptyRepositoryString(event.RunID, event.SessionID, "agent-run")
			event.ID = fmt.Sprintf("evt:%s:%06d", anchor, nextSequence)
		}
		if event.CreatedAt.IsZero() {
			event.CreatedAt = time.Now().UTC()
		}
		seen[event.ID] = true
		merged = append(merged, event)
	}
	if limit <= 0 {
		limit = maxAgentRunWorkbenchEvents
	}
	if len(merged) > limit {
		merged = merged[len(merged)-limit:]
	}
	return merged
}

func workbenchEventsFromRepositoryValue(value any) []domaincopilot.WorkbenchStreamEvent {
	var out []domaincopilot.WorkbenchStreamEvent
	if value == nil {
		return nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func firstNonEmptyRepositoryString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func mergeAgentRunToolExecutions(current []domaincopilot.ToolExecution, patch []domaincopilot.ToolExecution) []domaincopilot.ToolExecution {
	if len(current) == 0 {
		return append([]domaincopilot.ToolExecution(nil), patch...)
	}
	if len(patch) == 0 {
		return append([]domaincopilot.ToolExecution(nil), current...)
	}
	merged := append([]domaincopilot.ToolExecution(nil), current...)
	indexByID := map[string]int{}
	for index, item := range merged {
		if trimmed := strings.TrimSpace(item.ID); trimmed != "" {
			indexByID[trimmed] = index
		}
	}
	for _, item := range patch {
		id := strings.TrimSpace(item.ID)
		if id != "" {
			if index, ok := indexByID[id]; ok {
				merged[index] = item
				continue
			}
			indexByID[id] = len(merged)
		}
		merged = append(merged, item)
	}
	return merged
}

func mergeAgentRunAnalysisArtifacts(current []domaincopilot.AnalysisArtifact, patch []domaincopilot.AnalysisArtifact) []domaincopilot.AnalysisArtifact {
	if len(current) == 0 {
		return append([]domaincopilot.AnalysisArtifact(nil), patch...)
	}
	if len(patch) == 0 {
		return append([]domaincopilot.AnalysisArtifact(nil), current...)
	}
	merged := append([]domaincopilot.AnalysisArtifact(nil), current...)
	indexByKey := map[string]int{}
	for index, item := range merged {
		if key := agentRunAnalysisArtifactKey(item); key != "" {
			indexByKey[key] = index
		}
	}
	for _, item := range patch {
		key := agentRunAnalysisArtifactKey(item)
		if key != "" {
			if index, ok := indexByKey[key]; ok {
				merged[index] = item
				continue
			}
			indexByKey[key] = len(merged)
		}
		merged = append(merged, item)
	}
	return merged
}

func agentRunAnalysisArtifactKey(item domaincopilot.AnalysisArtifact) string {
	runID := strings.TrimSpace(item.RunID)
	kind := strings.TrimSpace(item.Kind)
	title := strings.TrimSpace(item.Title)
	if kind == "" && title == "" {
		return ""
	}
	if runID != "" {
		return strings.Join([]string{runID, kind, title}, "\x00")
	}
	return strings.Join([]string{kind, title}, "\x00")
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func escapeSQLLikePattern(value string) string {
	value = strings.ReplaceAll(value, "!", "!!")
	value = strings.ReplaceAll(value, "%", "!%")
	value = strings.ReplaceAll(value, "_", "!_")
	return value
}
