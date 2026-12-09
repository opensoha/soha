package deliverytest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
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

const testPlanColumns = `id, application_id, service_id, plan_key, name, description, test_kind,
	execution_mode, runner_labels, repository_id, default_ref_type, default_ref_value, working_dir,
	commands, timeout_seconds, env_vars, secret_refs, endpoint_selector, report_format, report_paths,
	pass_threshold, checklist_schema, enabled, version, created_by, updated_by, created_at, updated_at`

func (r *Repository) ListTestPlans(ctx context.Context, filter domaintest.TestPlanFilter) ([]domaintest.TestPlan, error) {
	limit, offset := pageBounds(filter.Limit, filter.Offset, 100)
	query := `SELECT ` + testPlanColumns + ` FROM delivery_test_plans WHERE TRUE`
	args := make([]any, 0, 7)
	if value := strings.TrimSpace(filter.ApplicationID); value != "" {
		query += ` AND application_id = ?`
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.ServiceID); value != "" {
		query += ` AND service_id = ?`
		args = append(args, value)
	}
	if value := strings.TrimSpace(filter.TestKind); value != "" {
		query += ` AND test_kind = ?`
		args = append(args, value)
	}
	if filter.Enabled != nil {
		query += ` AND enabled = ?`
		args = append(args, *filter.Enabled)
	}
	query += ` ORDER BY updated_at DESC, id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query delivery test plans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domaintest.TestPlan, 0)
	for rows.Next() {
		item, scanErr := scanTestPlan(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate delivery test plans: %w", err)
	}
	return items, nil
}

func (r *Repository) GetTestPlan(ctx context.Context, id string) (domaintest.TestPlan, error) {
	row := dbtx.DB(ctx, r.db).Raw(`SELECT `+testPlanColumns+` FROM delivery_test_plans WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanTestPlanRow(row)
}

func (r *Repository) CreateTestPlan(ctx context.Context, plan domaintest.TestPlan) (domaintest.TestPlan, error) {
	runnerLabels, commands, envVars, secretRefs := testPlanMapAndListJSON(plan)
	reportPaths, threshold, checklist := testPlanReportJSON(plan)
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO delivery_test_plans (
			id, application_id, service_id, plan_key, name, description, test_kind, execution_mode,
			runner_labels, repository_id, default_ref_type, default_ref_value, working_dir, commands,
			timeout_seconds, env_vars, secret_refs, endpoint_selector, report_format, report_paths,
			pass_threshold, checklist_schema, enabled, version, created_by, updated_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?::jsonb, ?, ?::jsonb, ?::jsonb, ?, ?, ?::jsonb, ?::jsonb, ?::jsonb, ?, ?, ?, ?, ?, ?)
	`, plan.ID, plan.ApplicationID, plan.ServiceID, plan.Key, plan.Name, plan.Description, plan.TestKind,
		plan.ExecutionMode, runnerLabels, plan.RepositoryID, plan.DefaultRefType, plan.DefaultRefValue,
		plan.WorkingDir, commands, plan.TimeoutSeconds, envVars, secretRefs, plan.EndpointSelector,
		plan.ReportFormat, reportPaths, threshold, checklist, plan.Enabled, plan.Version, plan.CreatedBy,
		plan.UpdatedBy, plan.CreatedAt, plan.UpdatedAt)
	if result.Error != nil {
		if isUniqueViolation(result.Error) {
			return domaintest.TestPlan{}, fmt.Errorf("%w: test plan key already exists for application", apperrors.ErrConflict)
		}
		return domaintest.TestPlan{}, fmt.Errorf("insert delivery test plan: %w", result.Error)
	}
	return plan, nil
}

func (r *Repository) UpdateTestPlan(ctx context.Context, plan domaintest.TestPlan, expectedVersion int) (domaintest.TestPlan, error) {
	runnerLabels, commands, envVars, secretRefs := testPlanMapAndListJSON(plan)
	reportPaths, threshold, checklist := testPlanReportJSON(plan)
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_test_plans SET
			application_id = ?, service_id = ?, plan_key = ?, name = ?, description = ?, test_kind = ?,
			execution_mode = ?, runner_labels = ?::jsonb, repository_id = ?, default_ref_type = ?,
			default_ref_value = ?, working_dir = ?, commands = ?::jsonb, timeout_seconds = ?,
			env_vars = ?::jsonb, secret_refs = ?::jsonb, endpoint_selector = ?, report_format = ?,
			report_paths = ?::jsonb, pass_threshold = ?::jsonb, checklist_schema = ?::jsonb,
			enabled = ?, updated_by = ?, updated_at = ?, version = version + 1
		WHERE id = ? AND version = ?
	`, plan.ApplicationID, plan.ServiceID, plan.Key, plan.Name, plan.Description, plan.TestKind,
		plan.ExecutionMode, runnerLabels, plan.RepositoryID, plan.DefaultRefType, plan.DefaultRefValue,
		plan.WorkingDir, commands, plan.TimeoutSeconds, envVars, secretRefs, plan.EndpointSelector,
		plan.ReportFormat, reportPaths, threshold, checklist, plan.Enabled, plan.UpdatedBy, plan.UpdatedAt,
		plan.ID, expectedVersion)
	if result.Error != nil {
		if isUniqueViolation(result.Error) {
			return domaintest.TestPlan{}, fmt.Errorf("%w: test plan key already exists for application", apperrors.ErrConflict)
		}
		return domaintest.TestPlan{}, fmt.Errorf("update delivery test plan: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		if err := r.testPlanExists(ctx, plan.ID); err != nil {
			return domaintest.TestPlan{}, err
		}
		return domaintest.TestPlan{}, fmt.Errorf("%w: test plan version changed", apperrors.ErrConflict)
	}
	plan.Version = expectedVersion + 1
	return plan, nil
}

func (r *Repository) DeleteTestPlan(ctx context.Context, id string) error {
	result := dbtx.DB(ctx, r.db).Exec(`DELETE FROM delivery_test_plans WHERE id = ?`, strings.TrimSpace(id))
	if result.Error != nil {
		return fmt.Errorf("delete delivery test plan: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("%w: delivery test plan not found", apperrors.ErrNotFound)
	}
	return nil
}

const testRunColumns = `id, test_plan_id, test_plan_version, application_id, application_environment_id,
	service_id, release_bundle_id, bundle_artifact_digest, workflow_run_id, workflow_node_id,
	execution_task_id, execution_attempt, trigger_source, status, verdict_scope, observed_target_proof,
	invalidation_reason, total_cases, passed_cases, failed_cases, skipped_cases, duration_ms,
	failure_samples, checklist_results, report_artifact_id, report_format,
	injected_endpoints_summary, started_at, finished_at, created_by, submitted_by, created_at, updated_at`

func (r *Repository) ListTestRuns(ctx context.Context, filter domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	limit, offset := pageBounds(filter.Limit, filter.Offset, 50)
	query := `SELECT ` + testRunColumns + ` FROM delivery_test_runs WHERE TRUE`
	args := make([]any, 0, 9)
	query, args = appendTestRunFilter(query, args, "application_id", filter.ApplicationID)
	query, args = appendTestRunFilter(query, args, "application_environment_id", filter.ApplicationEnvironmentID)
	query, args = appendTestRunFilter(query, args, "service_id", filter.ServiceID)
	query, args = appendTestRunFilter(query, args, "test_plan_id", filter.TestPlanID)
	query, args = appendTestRunFilter(query, args, "release_bundle_id", filter.ReleaseBundleID)
	query, args = appendTestRunFilter(query, args, "verdict_scope", filter.VerdictScope)
	query, args = appendTestRunFilter(query, args, "status", filter.Status)
	query += ` ORDER BY created_at DESC, id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := dbtx.DB(ctx, r.db).Raw(query, args...).Rows()
	if err != nil {
		return nil, fmt.Errorf("query delivery test runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := make([]domaintest.TestRun, 0)
	for rows.Next() {
		item, scanErr := scanTestRun(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate delivery test runs: %w", err)
	}
	return items, nil
}

func (r *Repository) GetTestRun(ctx context.Context, id string) (domaintest.TestRun, error) {
	row := dbtx.DB(ctx, r.db).Raw(`SELECT `+testRunColumns+` FROM delivery_test_runs WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanTestRunRow(row)
}

func (r *Repository) GetTestRunByExecutionTaskID(ctx context.Context, taskID string) (domaintest.TestRun, error) {
	row := dbtx.DB(ctx, r.db).Raw(`SELECT `+testRunColumns+` FROM delivery_test_runs WHERE execution_task_id = ? ORDER BY created_at DESC, id ASC LIMIT 1`, strings.TrimSpace(taskID)).Row()
	return scanTestRunRow(row)
}

func (r *Repository) CreateTestRun(ctx context.Context, run domaintest.TestRun) (domaintest.TestRun, error) {
	proof, samples, checklist, endpoints := testRunJSON(run)
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO delivery_test_runs (
			id, test_plan_id, test_plan_version, application_id, application_environment_id, service_id,
			release_bundle_id, bundle_artifact_digest, workflow_run_id, workflow_node_id, execution_task_id, execution_attempt,
			trigger_source, status, verdict_scope, observed_target_proof, invalidation_reason,
			total_cases, passed_cases, failed_cases, skipped_cases, duration_ms, failure_samples,
			checklist_results, report_artifact_id, report_format, injected_endpoints_summary,
			started_at, finished_at, created_by, submitted_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::jsonb, ?, ?, ?::jsonb, ?, ?, ?, ?, ?, ?)
	`, run.ID, run.TestPlanID, run.TestPlanVersion, run.ApplicationID, run.ApplicationEnvironmentID,
		run.ServiceID, run.ReleaseBundleID, run.BundleArtifactDigest, run.WorkflowRunID, run.WorkflowNodeID,
		run.ExecutionTaskID, run.ExecutionAttempt, run.TriggerSource, run.Status, run.VerdictScope, proof, run.InvalidationReason,
		run.TotalCases, run.PassedCases, run.FailedCases, run.SkippedCases, run.DurationMs, samples,
		checklist, run.ReportArtifactID, run.ReportFormat, endpoints, run.StartedAt, run.FinishedAt,
		run.CreatedBy, run.SubmittedBy, run.CreatedAt, run.UpdatedAt)
	if result.Error != nil {
		return domaintest.TestRun{}, fmt.Errorf("insert delivery test run: %w", result.Error)
	}
	return run, nil
}

func (r *Repository) UpdateTestRun(ctx context.Context, run domaintest.TestRun) (domaintest.TestRun, error) {
	proof, samples, checklist, endpoints := testRunJSON(run)
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_test_runs SET
			test_plan_id = ?, test_plan_version = ?, application_id = ?, application_environment_id = ?,
			service_id = ?, release_bundle_id = ?, bundle_artifact_digest = ?, workflow_run_id = ?,
			workflow_node_id = ?, execution_task_id = ?, execution_attempt = ?, trigger_source = ?, status = ?, verdict_scope = ?,
			observed_target_proof = ?::jsonb, invalidation_reason = ?, total_cases = ?, passed_cases = ?,
			failed_cases = ?, skipped_cases = ?, duration_ms = ?, failure_samples = ?::jsonb,
			checklist_results = ?::jsonb, report_artifact_id = ?, report_format = ?,
			injected_endpoints_summary = ?::jsonb, started_at = ?, finished_at = ?, submitted_by = ?, updated_at = ?
		WHERE id = ?
	`, run.TestPlanID, run.TestPlanVersion, run.ApplicationID, run.ApplicationEnvironmentID, run.ServiceID,
		run.ReleaseBundleID, run.BundleArtifactDigest, run.WorkflowRunID, run.WorkflowNodeID,
		run.ExecutionTaskID, run.ExecutionAttempt, run.TriggerSource, run.Status, run.VerdictScope, proof, run.InvalidationReason,
		run.TotalCases, run.PassedCases, run.FailedCases, run.SkippedCases, run.DurationMs, samples,
		checklist, run.ReportArtifactID, run.ReportFormat, endpoints, run.StartedAt, run.FinishedAt,
		run.SubmittedBy, run.UpdatedAt, run.ID)
	if result.Error != nil {
		return domaintest.TestRun{}, fmt.Errorf("update delivery test run: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaintest.TestRun{}, fmt.Errorf("%w: delivery test run not found", apperrors.ErrNotFound)
	}
	return run, nil
}

const uploadTicketColumns = `id, execution_task_id, execution_attempt, release_bundle_id, artifact_kind, relative_path,
	content_type, max_bytes, token_hash, status, storage_key, sha256, size_bytes, artifact_id,
	expires_at, completed_at, created_at`

func (r *Repository) CreateUploadTicket(ctx context.Context, ticket domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error) {
	result := dbtx.DB(ctx, r.db).Exec(`
		INSERT INTO delivery_artifact_upload_tickets (
			id, execution_task_id, execution_attempt, release_bundle_id, artifact_kind, relative_path, content_type,
			max_bytes, token_hash, status, storage_key, sha256, size_bytes, artifact_id,
			expires_at, completed_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, ticket.ID, ticket.ExecutionTaskID, ticket.ExecutionAttempt, ticket.ReleaseBundleID, ticket.ArtifactKind, ticket.RelativePath,
		ticket.ContentType, ticket.MaxBytes, ticket.TokenHash, ticket.Status, ticket.StorageKey, ticket.SHA256,
		ticket.SizeBytes, ticket.ArtifactID, ticket.ExpiresAt, ticket.CompletedAt, ticket.CreatedAt)
	if result.Error != nil {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("insert artifact upload ticket: %w", result.Error)
	}
	return ticket, nil
}

func (r *Repository) GetUploadTicket(ctx context.Context, id string) (domaintest.ArtifactUploadTicket, error) {
	row := dbtx.DB(ctx, r.db).Raw(`SELECT `+uploadTicketColumns+` FROM delivery_artifact_upload_tickets WHERE id = ? LIMIT 1`, strings.TrimSpace(id)).Row()
	return scanUploadTicketRow(row)
}

func (r *Repository) CompleteUploadTicket(ctx context.Context, ticket domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error) {
	completedAt := ticket.CompletedAt
	if completedAt == nil {
		value := time.Now().UTC()
		completedAt = &value
	}
	result := dbtx.DB(ctx, r.db).Exec(`
		UPDATE delivery_artifact_upload_tickets SET
			status = 'completed', storage_key = ?, sha256 = ?, size_bytes = ?, artifact_id = ?, completed_at = ?
		WHERE id = ? AND status = 'issued'
	`, ticket.StorageKey, ticket.SHA256, ticket.SizeBytes, ticket.ArtifactID, completedAt, ticket.ID)
	if result.Error != nil {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("complete artifact upload ticket: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("%w: artifact upload ticket was already completed or does not exist", apperrors.ErrConflict)
	}
	ticket.Status = domaintest.UploadTicketStatusCompleted
	ticket.CompletedAt = completedAt
	return ticket, nil
}

func (r *Repository) testPlanExists(ctx context.Context, id string) error {
	var exists int
	err := dbtx.DB(ctx, r.db).Raw(`SELECT 1 FROM delivery_test_plans WHERE id = ?`, id).Row().Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: delivery test plan not found", apperrors.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("check delivery test plan existence: %w", err)
	}
	return nil
}

func pageBounds(limit, offset, defaultLimit int) (int, int) {
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func appendTestRunFilter(query string, args []any, column, value string) (string, []any) {
	value = strings.TrimSpace(value)
	if value == "" {
		return query, args
	}
	return query + ` AND ` + column + ` = ?`, append(args, value)
}

func testPlanMapAndListJSON(plan domaintest.TestPlan) (string, string, string, string) {
	return objectJSON(plan.RunnerLabels), stringSliceJSON(plan.Commands), objectJSON(plan.EnvVars), stringSliceJSON(plan.SecretRefs)
}

func testPlanReportJSON(plan domaintest.TestPlan) (string, string, string) {
	return stringSliceJSON(plan.ReportPaths), valueJSON(plan.PassThreshold, "{}"), checklistJSON(plan.ChecklistSchema)
}

func testRunJSON(run domaintest.TestRun) (string, string, string, string) {
	return valueJSON(run.ObservedTargetProof, "{}"), valueJSON(run.FailureSamples, "[]"),
		valueJSON(run.ChecklistResults, "[]"), objectJSON(run.InjectedEndpointsSummary)
}

func objectJSON(value map[string]string) string {
	if len(value) == 0 {
		return `{}`
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func stringSliceJSON(value []string) string {
	if len(value) == 0 {
		return `[]`
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func checklistJSON(value []domaintest.ChecklistItem) string {
	if len(value) == 0 {
		return `[]`
	}
	raw, _ := json.Marshal(value)
	return string(raw)
}

func valueJSON(value any, empty string) string {
	switch typed := value.(type) {
	case []domaintest.FailureSample:
		if len(typed) == 0 {
			return empty
		}
	case []domaintest.ChecklistResult:
		if len(typed) == 0 {
			return empty
		}
	}
	raw, err := json.Marshal(value)
	if err != nil || string(raw) == "null" {
		return empty
	}
	return string(raw)
}

type rowScanner interface {
	Scan(...any) error
}

func scanTestPlanRow(row rowScanner) (domaintest.TestPlan, error) {
	item, err := scanTestPlan(row)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return domaintest.TestPlan{}, fmt.Errorf("%w: delivery test plan not found", apperrors.ErrNotFound)
	}
	return item, err
}

func scanTestPlan(row rowScanner) (domaintest.TestPlan, error) {
	var item domaintest.TestPlan
	var runnerLabels, commands, envVars, secretRefs, reportPaths, threshold, checklist []byte
	err := row.Scan(&item.ID, &item.ApplicationID, &item.ServiceID, &item.Key, &item.Name, &item.Description,
		&item.TestKind, &item.ExecutionMode, &runnerLabels, &item.RepositoryID, &item.DefaultRefType,
		&item.DefaultRefValue, &item.WorkingDir, &commands, &item.TimeoutSeconds, &envVars, &secretRefs,
		&item.EndpointSelector, &item.ReportFormat, &reportPaths, &threshold, &checklist, &item.Enabled,
		&item.Version, &item.CreatedBy, &item.UpdatedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return domaintest.TestPlan{}, fmt.Errorf("scan delivery test plan: %w", err)
	}
	decoders := []struct {
		raw    []byte
		target any
		name   string
	}{
		{runnerLabels, &item.RunnerLabels, "runner labels"},
		{commands, &item.Commands, "commands"},
		{envVars, &item.EnvVars, "environment variables"},
		{secretRefs, &item.SecretRefs, "secret references"},
		{reportPaths, &item.ReportPaths, "report paths"},
		{threshold, &item.PassThreshold, "pass threshold"},
		{checklist, &item.ChecklistSchema, "checklist schema"},
	}
	for _, decoder := range decoders {
		if err := decodeJSON(decoder.raw, decoder.target); err != nil {
			return domaintest.TestPlan{}, fmt.Errorf("decode delivery test plan %s: %w", decoder.name, err)
		}
	}
	return item, nil
}

func scanTestRunRow(row rowScanner) (domaintest.TestRun, error) {
	item, err := scanTestRun(row)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return domaintest.TestRun{}, fmt.Errorf("%w: delivery test run not found", apperrors.ErrNotFound)
	}
	return item, err
}

func scanTestRun(row rowScanner) (domaintest.TestRun, error) {
	var item domaintest.TestRun
	var proof, samples, checklist, endpoints []byte
	var startedAt, finishedAt sql.NullTime
	err := row.Scan(&item.ID, &item.TestPlanID, &item.TestPlanVersion, &item.ApplicationID,
		&item.ApplicationEnvironmentID, &item.ServiceID, &item.ReleaseBundleID, &item.BundleArtifactDigest,
		&item.WorkflowRunID, &item.WorkflowNodeID, &item.ExecutionTaskID, &item.ExecutionAttempt, &item.TriggerSource,
		&item.Status, &item.VerdictScope, &proof, &item.InvalidationReason, &item.TotalCases,
		&item.PassedCases, &item.FailedCases, &item.SkippedCases, &item.DurationMs, &samples,
		&checklist, &item.ReportArtifactID, &item.ReportFormat, &endpoints, &startedAt, &finishedAt,
		&item.CreatedBy, &item.SubmittedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return domaintest.TestRun{}, fmt.Errorf("scan delivery test run: %w", err)
	}
	if err := decodeJSON(proof, &item.ObservedTargetProof); err != nil {
		return domaintest.TestRun{}, fmt.Errorf("decode delivery test run target proof: %w", err)
	}
	if err := decodeJSON(samples, &item.FailureSamples); err != nil {
		return domaintest.TestRun{}, fmt.Errorf("decode delivery test run failure samples: %w", err)
	}
	if err := decodeJSON(checklist, &item.ChecklistResults); err != nil {
		return domaintest.TestRun{}, fmt.Errorf("decode delivery test run checklist results: %w", err)
	}
	if err := decodeJSON(endpoints, &item.InjectedEndpointsSummary); err != nil {
		return domaintest.TestRun{}, fmt.Errorf("decode delivery test run endpoint summary: %w", err)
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

func scanUploadTicketRow(row rowScanner) (domaintest.ArtifactUploadTicket, error) {
	var item domaintest.ArtifactUploadTicket
	var completedAt sql.NullTime
	err := row.Scan(&item.ID, &item.ExecutionTaskID, &item.ExecutionAttempt, &item.ReleaseBundleID, &item.ArtifactKind,
		&item.RelativePath, &item.ContentType, &item.MaxBytes, &item.TokenHash, &item.Status,
		&item.StorageKey, &item.SHA256, &item.SizeBytes, &item.ArtifactID, &item.ExpiresAt,
		&completedAt, &item.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, gorm.ErrRecordNotFound) {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("%w: artifact upload ticket not found", apperrors.ErrNotFound)
	}
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, fmt.Errorf("scan artifact upload ticket: %w", err)
	}
	if completedAt.Valid {
		value := completedAt.Time
		item.CompletedAt = &value
	}
	return item, nil
}

func decodeJSON(raw []byte, target any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, target)
}

func isUniqueViolation(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) && postgresError.Code == "23505"
}
