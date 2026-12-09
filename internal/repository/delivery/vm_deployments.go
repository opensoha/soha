package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/dbtx"
	"gorm.io/gorm"
)

const vmDeploymentColumns = `id, application_id, application_environment_id, service_id, target_id,
	release_bundle_id, delivery_plan_id, action, source_deployment_id, manifest_digest, artifact_path, artifact_sha256,
	deploy_dir, command_revision, command_revision_digest, sanitized_command_diff, status, wave_size,
	stop_on_wave_failure, summary, error_message, metadata, created_by, created_at, updated_at, finished_at`

const vmHostExecutionColumns = `id, deployment_id, application_id, application_environment_id, service_id, target_id,
	vm_id, vm_name, host_address, wave_index, group_key, frozen_transport_mode, agent_id, ssh_binding_revision, lock_key,
	execution_task_id, ssh_command_id, execution_status, target_effective_status, verification_status,
	previous_release_digest, target_release_digest, observed_release_digest, release_dir, last_probe_at, started_at,
	finished_at, error_message, logs_summary, metadata, created_at, updated_at`

const selectVMDeployments = `SELECT ` + vmDeploymentColumns + ` FROM public.delivery_vm_deployments`
const selectVMHostExecutions = `SELECT ` + vmHostExecutionColumns + ` FROM public.delivery_vm_host_executions`

func (r *Repository) CreateVMDeployment(ctx context.Context, dep domaindelivery.VMDeployment) (domaindelivery.VMDeployment, error) {
	diff, err := marshalJSONArray(dep.SanitizedCommandDiff)
	if err != nil {
		return domaindelivery.VMDeployment{}, fmt.Errorf("encode VM deployment command diff: %w", err)
	}
	summary, metadata, err := vmDeploymentStateJSON(dep)
	if err != nil {
		return domaindelivery.VMDeployment{}, err
	}
	row := dbtx.DB(ctx, r.db).Raw(`INSERT INTO public.delivery_vm_deployments (`+vmDeploymentColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?::jsonb, ?, ?::jsonb, ?, ?, ?, ?)
		RETURNING `+vmDeploymentColumns,
		dep.ID, dep.ApplicationID, dep.ApplicationEnvironmentID, dep.ServiceID, dep.TargetID,
		dep.ReleaseBundleID, dep.DeliveryPlanID, dep.Action, dep.SourceDeploymentID, dep.ManifestDigest, dep.ArtifactPath, dep.ArtifactSHA256,
		dep.DeployDir, dep.CommandRevision, dep.CommandRevisionDigest, diff, dep.Status, dep.WaveSize, dep.StopOnWaveFailure,
		summary, dep.ErrorMessage, metadata, dep.CreatedBy, dep.CreatedAt, dep.UpdatedAt, nullableTime(dep.FinishedAt)).Row()
	return scanVMDeployment(row)
}

func (r *Repository) GetVMDeployment(ctx context.Context, id string) (domaindelivery.VMDeployment, error) {
	dep, err := scanVMDeployment(dbtx.DB(ctx, r.db).Raw(selectVMDeployments+` WHERE id = ?`, strings.TrimSpace(id)).Row())
	if err != nil {
		return domaindelivery.VMDeployment{}, err
	}
	dep.Hosts, err = r.ListVMHostExecutions(ctx, dep.ID)
	if err != nil {
		return domaindelivery.VMDeployment{}, err
	}
	return dep, nil
}

func (r *Repository) UpdateVMDeployment(ctx context.Context, dep domaindelivery.VMDeployment) (domaindelivery.VMDeployment, error) {
	summary, metadata, err := vmDeploymentStateJSON(dep)
	if err != nil {
		return domaindelivery.VMDeployment{}, err
	}
	row := dbtx.DB(ctx, r.db).Raw(`UPDATE public.delivery_vm_deployments SET
		delivery_plan_id = ?, status = ?, summary = ?::jsonb, error_message = ?, metadata = ?::jsonb, finished_at = ?,
		updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond')
		WHERE id = ? AND updated_at = ? RETURNING `+vmDeploymentColumns,
		dep.DeliveryPlanID, dep.Status, summary, dep.ErrorMessage, metadata, nullableTime(dep.FinishedAt), dep.ID, dep.UpdatedAt).Row()
	updated, err := scanVMDeployment(row)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaindelivery.VMDeployment{}, fmt.Errorf("%w: VM deployment changed", apperrors.ErrConflict)
	}
	return updated, err
}

func (r *Repository) ListVMDeployments(ctx context.Context, filter domaindelivery.VMDeploymentFilter) ([]domaindelivery.VMDeployment, error) {
	fields := []struct{ predicate, value string }{
		{"application_id = ?", filter.ApplicationID},
		{"application_environment_id = ?", filter.ApplicationEnvironmentID},
		{"service_id = ?", filter.ServiceID},
		{"status = ?", filter.Status},
	}
	query := selectVMDeployments
	clauses := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields)+2)
	for _, field := range fields {
		if value := strings.TrimSpace(field.value); value != "" {
			clauses = append(clauses, field.predicate)
			args = append(args, value)
		}
	}
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	limit := min(filter.Limit, 200)
	if limit <= 0 {
		limit = 50
	}
	items, err := r.queryVMDeployments(ctx, query+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, max(filter.Offset, 0))...)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].Hosts, err = r.ListVMHostExecutions(ctx, items[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (r *Repository) queryVMDeployments(ctx context.Context, query string, args ...any) ([]domaindelivery.VMDeployment, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query VM deployments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.VMDeployment{}
	for rows.Next() {
		item, err := scanVMDeployment(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *Repository) CreateVMHostExecutions(ctx context.Context, hosts []domaindelivery.VMHostExecution) ([]domaindelivery.VMHostExecution, error) {
	items := make([]domaindelivery.VMHostExecution, 0, len(hosts))
	if len(hosts) == 0 {
		return items, nil
	}
	err := dbtx.DB(ctx, r.db).Transaction(func(tx *gorm.DB) error {
		for _, host := range hosts {
			item, err := insertVMHostExecution(tx, host)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		return nil
	})
	if err != nil {
		return nil, vmHostLockError(err)
	}
	return items, nil
}

func insertVMHostExecution(tx *gorm.DB, host domaindelivery.VMHostExecution) (domaindelivery.VMHostExecution, error) {
	metadata, err := marshalVMMetadata(host.Metadata)
	if err != nil {
		return domaindelivery.VMHostExecution{}, err
	}
	row := tx.Raw(`INSERT INTO public.delivery_vm_host_executions (`+vmHostExecutionColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?)
		RETURNING `+vmHostExecutionColumns,
		host.ID, host.DeploymentID, host.ApplicationID, host.ApplicationEnvironmentID, host.ServiceID, host.TargetID,
		host.VMID, host.VMName, host.HostAddress, host.WaveIndex, host.GroupKey, host.FrozenTransportMode, host.AgentID, host.SSHBindingRevision,
		host.LockKey, host.ExecutionTaskID, host.SSHCommandID, host.ExecutionStatus, host.TargetEffectiveStatus, host.VerificationStatus,
		host.PreviousReleaseDigest, host.TargetReleaseDigest, host.ObservedReleaseDigest, host.ReleaseDir,
		nullableTime(host.LastProbeAt), nullableTime(host.StartedAt), nullableTime(host.FinishedAt), host.ErrorMessage, host.LogsSummary,
		metadata, host.CreatedAt, host.UpdatedAt).Row()
	return scanVMHostExecution(row)
}

func (r *Repository) ListVMHostExecutions(ctx context.Context, deploymentID string) ([]domaindelivery.VMHostExecution, error) {
	return r.queryVMHostExecutions(ctx, selectVMHostExecutions+` WHERE deployment_id = ? ORDER BY wave_index ASC, vm_id ASC, id ASC`, strings.TrimSpace(deploymentID))
}

func (r *Repository) UpdateVMHostExecution(ctx context.Context, host domaindelivery.VMHostExecution) (domaindelivery.VMHostExecution, error) {
	metadata, err := marshalVMMetadata(host.Metadata)
	if err != nil {
		return domaindelivery.VMHostExecution{}, err
	}
	row := dbtx.DB(ctx, r.db).Raw(`UPDATE public.delivery_vm_host_executions SET
		execution_task_id = ?, ssh_command_id = ?, execution_status = ?, target_effective_status = ?, verification_status = ?,
		previous_release_digest = ?, target_release_digest = ?, observed_release_digest = ?, release_dir = ?, last_probe_at = ?,
		started_at = ?, finished_at = ?, error_message = ?, logs_summary = ?, metadata = ?::jsonb,
		updated_at = GREATEST(clock_timestamp(), updated_at + interval '1 microsecond')
		WHERE id = ? AND updated_at = ? RETURNING `+vmHostExecutionColumns,
		host.ExecutionTaskID, host.SSHCommandID, host.ExecutionStatus, host.TargetEffectiveStatus, host.VerificationStatus,
		host.PreviousReleaseDigest, host.TargetReleaseDigest, host.ObservedReleaseDigest, host.ReleaseDir, nullableTime(host.LastProbeAt),
		nullableTime(host.StartedAt), nullableTime(host.FinishedAt), host.ErrorMessage, host.LogsSummary, metadata, host.ID, host.UpdatedAt).Row()
	updated, err := scanVMHostExecution(row)
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaindelivery.VMHostExecution{}, fmt.Errorf("%w: VM host execution changed", apperrors.ErrConflict)
	}
	return updated, vmHostLockError(err)
}

func (r *Repository) ListLatestVMHostExecutionsByTarget(ctx context.Context, applicationEnvironmentID, targetID string) ([]domaindelivery.VMHostExecution, error) {
	return r.queryVMHostExecutions(ctx, `SELECT DISTINCT ON (vm_id) `+vmHostExecutionColumns+` FROM public.delivery_vm_host_executions
		WHERE application_environment_id = ? AND target_id = ? ORDER BY vm_id ASC, updated_at DESC, id DESC`,
		strings.TrimSpace(applicationEnvironmentID), strings.TrimSpace(targetID))
}

func (r *Repository) HasActiveVMHostLock(ctx context.Context, lockKey string) (bool, error) {
	if lockKey == "" {
		return false, nil
	}
	var active bool
	err := dbtx.DB(ctx, r.db).Raw(`SELECT EXISTS(SELECT 1 FROM public.delivery_vm_host_executions
		WHERE lock_key = ? AND execution_status IN ('queued', 'running', 'cancel_requested'))`, lockKey).Row().Scan(&active)
	if err != nil {
		return false, fmt.Errorf("check active VM host lock: %w", err)
	}
	return active, nil
}

func (r *Repository) GetVMHostExecutionByTaskID(ctx context.Context, executionTaskID string) (domaindelivery.VMHostExecution, error) {
	executionTaskID = strings.TrimSpace(executionTaskID)
	if executionTaskID == "" {
		return domaindelivery.VMHostExecution{}, ErrNotFound
	}
	return scanVMHostExecution(dbtx.DB(ctx, r.db).Raw(selectVMHostExecutions+` WHERE execution_task_id = ?`, executionTaskID).Row())
}

func (r *Repository) queryVMHostExecutions(ctx context.Context, query string, args ...any) ([]domaindelivery.VMHostExecution, error) {
	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query VM host executions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := []domaindelivery.VMHostExecution{}
	for rows.Next() {
		item, err := scanVMHostExecution(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func vmDeploymentStateJSON(dep domaindelivery.VMDeployment) (string, string, error) {
	summary, err := json.Marshal(dep.Summary)
	if err != nil {
		return "", "", fmt.Errorf("encode VM deployment summary: %w", err)
	}
	metadata, err := marshalVMMetadata(dep.Metadata)
	return string(summary), metadata, err
}

func marshalVMMetadata(metadata map[string]any) (string, error) {
	if len(metadata) == 0 {
		return "{}", nil
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return "", fmt.Errorf("encode VM delivery metadata: %w", err)
	}
	return string(encoded), nil
}

func scanVMDeployment(row deliveryRowScanner) (domaindelivery.VMDeployment, error) {
	var dep domaindelivery.VMDeployment
	var diff, summary, metadata []byte
	err := row.Scan(&dep.ID, &dep.ApplicationID, &dep.ApplicationEnvironmentID, &dep.ServiceID, &dep.TargetID,
		&dep.ReleaseBundleID, &dep.DeliveryPlanID, &dep.Action, &dep.SourceDeploymentID, &dep.ManifestDigest, &dep.ArtifactPath, &dep.ArtifactSHA256,
		&dep.DeployDir, &dep.CommandRevision, &dep.CommandRevisionDigest, &diff, &dep.Status, &dep.WaveSize, &dep.StopOnWaveFailure,
		&summary, &dep.ErrorMessage, &metadata, &dep.CreatedBy, &dep.CreatedAt, &dep.UpdatedAt, &dep.FinishedAt)
	if err != nil {
		return domaindelivery.VMDeployment{}, deliveryScanError("scan VM deployment", err)
	}
	if err := json.Unmarshal(diff, &dep.SanitizedCommandDiff); err != nil {
		return domaindelivery.VMDeployment{}, fmt.Errorf("decode VM deployment command diff: %w", err)
	}
	if err := json.Unmarshal(summary, &dep.Summary); err != nil {
		return domaindelivery.VMDeployment{}, fmt.Errorf("decode VM deployment summary: %w", err)
	}
	if err := json.Unmarshal(metadata, &dep.Metadata); err != nil {
		return domaindelivery.VMDeployment{}, fmt.Errorf("decode VM deployment metadata: %w", err)
	}
	return dep, nil
}

func scanVMHostExecution(row deliveryRowScanner) (domaindelivery.VMHostExecution, error) {
	var host domaindelivery.VMHostExecution
	var metadata []byte
	err := row.Scan(&host.ID, &host.DeploymentID, &host.ApplicationID, &host.ApplicationEnvironmentID, &host.ServiceID, &host.TargetID,
		&host.VMID, &host.VMName, &host.HostAddress, &host.WaveIndex, &host.GroupKey, &host.FrozenTransportMode, &host.AgentID, &host.SSHBindingRevision,
		&host.LockKey, &host.ExecutionTaskID, &host.SSHCommandID, &host.ExecutionStatus, &host.TargetEffectiveStatus, &host.VerificationStatus,
		&host.PreviousReleaseDigest, &host.TargetReleaseDigest, &host.ObservedReleaseDigest, &host.ReleaseDir,
		&host.LastProbeAt, &host.StartedAt, &host.FinishedAt, &host.ErrorMessage, &host.LogsSummary, &metadata, &host.CreatedAt, &host.UpdatedAt)
	if err != nil {
		return domaindelivery.VMHostExecution{}, deliveryScanError("scan VM host execution", err)
	}
	if err := json.Unmarshal(metadata, &host.Metadata); err != nil {
		return domaindelivery.VMHostExecution{}, fmt.Errorf("decode VM host execution metadata: %w", err)
	}
	return host, nil
}

func vmHostLockError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_delivery_vm_host_active_lock" {
		return fmt.Errorf("%w: VM host deployment lock already held", apperrors.ErrConflict)
	}
	return err
}
