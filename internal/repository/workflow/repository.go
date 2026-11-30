package workflow

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/protectedpayload"
	"gorm.io/gorm"
)

type Repository struct {
	db          *gorm.DB
	storageKeys keyring.Ring
}

const workflowColumns = `id, application_id, workflow_name, cluster_id, namespace, deployment_name, status, steps, metadata, created_at, updated_at,
    scope, COALESCE(delivery_batch_id, ''), version, lease_owner, lease_until, fencing_token, stop_reason, stop_summary`

func New(db *gorm.DB, keys ...keyring.Ring) *Repository {
	r := &Repository{db: db}
	if len(keys) > 0 {
		r.storageKeys = keys[0]
	}
	return r
}

func (r *Repository) List(ctx context.Context, applicationID, applicationEnvironmentID string, limit int) ([]domainworkflow.Run, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT ` + workflowColumns + ` FROM workflow_runs WHERE scope = 'application'`
	args := []any{}
	if applicationID != "" {
		query += ` AND application_id = ?`
		args = append(args, applicationID)
	}
	if applicationEnvironmentID != "" {
		query += ` AND metadata->>'bindingId' = ?`
		args = append(args, applicationEnvironmentID)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	return r.listWorkflowRuns(ctx, query, limit, args...)
}

func (r *Repository) ListPendingApprovalRuns(ctx context.Context, limit int) ([]domainworkflow.Run, error) {
	const query = `SELECT ` + workflowColumns + ` FROM workflow_runs
		WHERE scope = 'application' AND status = 'waiting_approval'
		ORDER BY updated_at DESC, id DESC LIMIT ?`
	return r.listWorkflowRuns(ctx, query, limit, limit)
}

func (r *Repository) listWorkflowRuns(ctx context.Context, query string, limit int, args ...any) ([]domainworkflow.Run, error) {
	rows, err := r.db.WithContext(ctx).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query workflow runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainworkflow.Run, 0, limit)
	for rows.Next() {
		item, err := r.scanWorkflow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ListLatestForApplications returns the newest run for every application
// binding/target partition across the requested applications in one query.
func (r *Repository) ListLatestForApplications(ctx context.Context, applicationIDs []string) ([]domainworkflow.Run, error) {
	applicationIDs = uniqueWorkflowApplicationIDs(applicationIDs)
	if len(applicationIDs) == 0 {
		return []domainworkflow.Run{}, nil
	}
	query := `SELECT ` + workflowColumns + ` FROM (
		SELECT ` + workflowColumns + `,
		       ROW_NUMBER() OVER (
		           PARTITION BY application_id, COALESCE(NULLIF(BTRIM(metadata->>'bindingId'), ''), COALESCE(cluster_id, '') || '/' || COALESCE(namespace, '') || '/' || COALESCE(deployment_name, ''))
		           ORDER BY created_at DESC, id DESC
		       ) AS rn
		FROM workflow_runs
		WHERE scope = 'application' AND application_id IN ?
	) latest
	WHERE rn = 1
	ORDER BY application_id, created_at DESC, id DESC`
	rows, err := r.db.WithContext(ctx).Raw(query, applicationIDs).Rows()
	if err != nil {
		return nil, fmt.Errorf("query latest workflow runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domainworkflow.Run, 0, len(applicationIDs)*2)
	for rows.Next() {
		item, scanErr := r.scanWorkflow(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func uniqueWorkflowApplicationIDs(values []string) []string {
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

func (r *Repository) Get(ctx context.Context, runID string) (domainworkflow.Run, error) {
	row := r.db.WithContext(ctx).Raw(`SELECT `+workflowColumns+` FROM workflow_runs
		WHERE id = ?
		LIMIT 1
	`, runID).Row()
	return r.scanWorkflowRow(row)
}

func (r *Repository) Create(ctx context.Context, item domainworkflow.Run) (domainworkflow.Run, error) {
	if item.Scope != "" && item.Scope != domainworkflow.ScopeApplication {
		return domainworkflow.Run{}, fmt.Errorf("%w: batch runs require atomic batch creation", apperrors.ErrInvalidArgument)
	}
	return r.createRun(ctx, item)
}

func (r *Repository) createRun(ctx context.Context, item domainworkflow.Run) (domainworkflow.Run, error) {
	if item.Scope == "" {
		item.Scope = domainworkflow.ScopeApplication
	}
	item.Version = 1
	storedMetadata := persistWorkflowMetadata(item.Metadata, item.NodeRuns, item.GatewayAuthorization)
	steps, err := json.Marshal(item.Steps)
	if err != nil {
		return domainworkflow.Run{}, fmt.Errorf("marshal workflow steps: %w", err)
	}
	metadata, err := r.marshalWorkflowMetadata(item)
	item.Metadata = storedMetadata
	delete(item.Metadata, "gatewayAuthorizationCredential")
	if err != nil {
		return domainworkflow.Run{}, fmt.Errorf("marshal workflow metadata: %w", err)
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO workflow_runs (id, application_id, workflow_name, cluster_id, namespace, deployment_name, status, steps, metadata, created_at, updated_at, scope, delivery_batch_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, item.ID, item.ApplicationID, item.WorkflowName, nullable(item.ClusterID), nullable(item.Namespace), nullable(item.DeploymentName), item.Status, string(steps), string(metadata), parseTime(item.CreatedAt), parseTime(item.UpdatedAt), item.Scope, nullable(item.DeliveryBatchID)).Error; err != nil {
		return domainworkflow.Run{}, fmt.Errorf("create workflow run: %w", err)
	}
	return item, nil
}

func (r *Repository) Update(ctx context.Context, item domainworkflow.Run) (domainworkflow.Run, error) {
	return r.updateApplicationRun(ctx, item, "")
}

// UpdateApplicationRunIfCurrent gives one caller ownership of the Run's next transition.
func (r *Repository) UpdateApplicationRunIfCurrent(ctx context.Context, item domainworkflow.Run, expectedStatus string, approval *domainworkflow.Approval) (domainworkflow.Run, error) {
	switch expectedStatus {
	case "running", "waiting_execution", "waiting_approval":
	default:
		return domainworkflow.Run{}, apperrors.ErrInvalidArgument
	}
	if approval == nil {
		return r.updateApplicationRun(ctx, item, expectedStatus)
	}
	var updated domainworkflow.Run
	err := dbtx.Within(ctx, r.db, func(txCtx context.Context) error {
		var err error
		updated, err = r.updateApplicationRun(txCtx, item, expectedStatus)
		if err != nil {
			return err
		}
		return r.createApproval(txCtx, *approval)
	})
	return updated, err
}

func (r *Repository) updateApplicationRun(ctx context.Context, item domainworkflow.Run, expectedStatus string) (domainworkflow.Run, error) {
	if item.Scope != "" && item.Scope != domainworkflow.ScopeApplication {
		return domainworkflow.Run{}, fmt.Errorf("%w: batch runs require a current execution lease", apperrors.ErrConflict)
	}
	storedMetadata := persistWorkflowMetadata(item.Metadata, item.NodeRuns, item.GatewayAuthorization)
	steps, err := json.Marshal(item.Steps)
	if err != nil {
		return domainworkflow.Run{}, fmt.Errorf("marshal workflow steps: %w", err)
	}
	metadata, err := r.marshalWorkflowMetadata(item)
	item.Metadata = storedMetadata
	delete(item.Metadata, "gatewayAuthorizationCredential")
	if err != nil {
		return domainworkflow.Run{}, fmt.Errorf("marshal workflow metadata: %w", err)
	}
	query := `
		UPDATE workflow_runs
		SET status = ?, steps = ?, metadata = ?, updated_at = ?, version = version + 1
		WHERE id = ? AND scope = 'application'
	`
	args := []any{item.Status, string(steps), string(metadata), parseTime(item.UpdatedAt), item.ID}
	if expectedStatus != "" {
		query += ` AND status = ? AND version = ?`
		args = append(args, expectedStatus, item.Version)
	}
	err = dbtx.DB(ctx, r.db).Raw(query+` RETURNING version`, args...).Row().Scan(&item.Version)
	if errors.Is(err, sql.ErrNoRows) && expectedStatus != "" {
		return domainworkflow.Run{}, fmt.Errorf("%w: application workflow run has changed", apperrors.ErrConflict)
	}
	if err != nil {
		return domainworkflow.Run{}, fmt.Errorf("update workflow run: %w", err)
	}
	return item, nil
}

func (r *Repository) createApproval(ctx context.Context, item domainworkflow.Approval) error {
	if item.Metadata == nil {
		item.Metadata = map[string]any{}
	}
	metadata, err := json.Marshal(item.Metadata)
	if err != nil {
		return fmt.Errorf("marshal workflow approval metadata: %w", err)
	}
	if err := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO workflow_approvals (id, workflow_run_id, node_id, action, comment, actor_id, actor_name, metadata, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?)
	`, item.ID, item.WorkflowRunID, item.NodeID, item.Action, nullable(item.Comment), item.ActorID, nullable(item.ActorName), string(metadata), item.CreatedAt).Error; err != nil {
		return fmt.Errorf("create workflow approval: %w", err)
	}
	return nil
}

func (r *Repository) DeleteByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := r.db.WithContext(ctx).Exec(`DELETE FROM workflow_runs WHERE id IN ? AND scope = 'application'`, ids).Error; err != nil {
		return fmt.Errorf("delete workflow runs: %w", err)
	}
	return nil
}

func scanWorkflow(rows *sql.Rows) (domainworkflow.Run, error) {
	var item domainworkflow.Run
	var clusterID sql.NullString
	var namespace sql.NullString
	var deploymentName sql.NullString
	var steps []byte
	var metadata []byte
	var createdAt time.Time
	var updatedAt time.Time
	if err := rows.Scan(&item.ID, &item.ApplicationID, &item.WorkflowName, &clusterID, &namespace, &deploymentName, &item.Status, &steps, &metadata, &createdAt, &updatedAt, &item.Scope, &item.DeliveryBatchID, &item.Version, &item.LeaseOwner, &item.LeaseUntil, &item.FencingToken, &item.StopReason, &item.StopSummary); err != nil {
		return domainworkflow.Run{}, fmt.Errorf("scan workflow run: %w", err)
	}
	if clusterID.Valid {
		item.ClusterID = clusterID.String
	}
	if namespace.Valid {
		item.Namespace = namespace.String
	}
	if deploymentName.Valid {
		item.DeploymentName = deploymentName.String
	}
	if len(steps) > 0 {
		_ = json.Unmarshal(steps, &item.Steps)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	item.GatewayAuthorization, _ = item.Metadata["gatewayAuthorizationCredential"].(string)
	delete(item.Metadata, "gatewayAuthorizationCredential")
	item.NodeRuns = extractWorkflowNodeRuns(item.Metadata)
	item.CreatedAt = createdAt.Format(time.RFC3339)
	item.UpdatedAt = updatedAt.Format(time.RFC3339)
	return item, nil
}

func scanWorkflowRow(row *sql.Row) (domainworkflow.Run, error) {
	var item domainworkflow.Run
	var clusterID sql.NullString
	var namespace sql.NullString
	var deploymentName sql.NullString
	var steps []byte
	var metadata []byte
	var createdAt time.Time
	var updatedAt time.Time
	if err := row.Scan(&item.ID, &item.ApplicationID, &item.WorkflowName, &clusterID, &namespace, &deploymentName, &item.Status, &steps, &metadata, &createdAt, &updatedAt, &item.Scope, &item.DeliveryBatchID, &item.Version, &item.LeaseOwner, &item.LeaseUntil, &item.FencingToken, &item.StopReason, &item.StopSummary); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domainworkflow.Run{}, fmt.Errorf("%w: workflow run not found", apperrors.ErrNotFound)
		}
		return domainworkflow.Run{}, fmt.Errorf("scan workflow run row: %w", err)
	}
	if clusterID.Valid {
		item.ClusterID = clusterID.String
	}
	if namespace.Valid {
		item.Namespace = namespace.String
	}
	if deploymentName.Valid {
		item.DeploymentName = deploymentName.String
	}
	if len(steps) > 0 {
		_ = json.Unmarshal(steps, &item.Steps)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &item.Metadata)
	}
	item.GatewayAuthorization, _ = item.Metadata["gatewayAuthorizationCredential"].(string)
	delete(item.Metadata, "gatewayAuthorizationCredential")
	item.NodeRuns = extractWorkflowNodeRuns(item.Metadata)
	item.CreatedAt = createdAt.Format(time.RFC3339)
	item.UpdatedAt = updatedAt.Format(time.RFC3339)
	return item, nil
}

func persistWorkflowMetadata(metadata map[string]any, nodeRuns []domainworkflow.NodeRun, gatewayAuthorization string) map[string]any {
	next := make(map[string]any, len(metadata)+2)
	for key, value := range metadata {
		next[key] = value
	}
	delete(next, "gatewayAuthorizationCredential")
	if gatewayAuthorization != "" {
		next["gatewayAuthorizationCredential"] = gatewayAuthorization
	}
	if len(nodeRuns) > 0 {
		next["nodeRuns"] = nodeRuns
		statuses := make(map[string]string, len(nodeRuns))
		for _, item := range nodeRuns {
			statuses[item.NodeID] = item.Status
		}
		next["nodeStatus"] = statuses
	}
	return next
}

func extractWorkflowNodeRuns(metadata map[string]any) []domainworkflow.NodeRun {
	if len(metadata) == 0 {
		return nil
	}
	raw, ok := metadata["nodeRuns"]
	if !ok || raw == nil {
		return nil
	}
	switch value := raw.(type) {
	case []domainworkflow.NodeRun:
		return append([]domainworkflow.NodeRun(nil), value...)
	case []any:
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil
		}
		var items []domainworkflow.NodeRun
		if err := protectedpayload.Decode(encoded, &items); err != nil {
			return nil
		}
		return items
	default:
		return nil
	}
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func parseTime(value string) time.Time {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed
	}
	return time.Now().UTC()
}
