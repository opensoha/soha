package deliverytest

import (
	"context"
	"database/sql/driver"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var planTestColumns = []string{
	"id", "application_id", "service_id", "plan_key", "name", "description", "test_kind",
	"execution_mode", "runner_labels", "repository_id", "default_ref_type", "default_ref_value",
	"working_dir", "commands", "timeout_seconds", "env_vars", "secret_refs", "endpoint_selector",
	"report_format", "report_paths", "pass_threshold", "checklist_schema", "enabled", "version",
	"created_by", "updated_by", "created_at", "updated_at",
}

var runTestColumns = []string{
	"id", "test_plan_id", "test_plan_version", "application_id", "application_environment_id",
	"service_id", "release_bundle_id", "bundle_artifact_digest", "workflow_run_id", "workflow_node_id",
	"execution_task_id", "execution_attempt", "trigger_source", "status", "verdict_scope", "observed_target_proof",
	"invalidation_reason", "total_cases", "passed_cases", "failed_cases", "skipped_cases",
	"duration_ms", "failure_samples", "checklist_results", "report_artifact_id", "report_format",
	"injected_endpoints_summary", "started_at", "finished_at", "created_by", "submitted_by", "created_at", "updated_at",
}

var ticketTestColumns = []string{
	"id", "execution_task_id", "execution_attempt", "release_bundle_id", "artifact_kind", "relative_path", "content_type",
	"max_bytes", "token_hash", "status", "storage_key", "sha256", "size_bytes", "artifact_id",
	"expires_at", "completed_at", "created_at",
}

func TestTestPlanCRUDAndOptimisticLock(t *testing.T) {
	repo, mock := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	plan := testPlanFixture(now)

	mock.ExpectExec(`(?s)INSERT INTO delivery_test_plans.*runner_labels.*commands.*pass_threshold`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	created, err := repo.CreateTestPlan(ctx, plan)
	if err != nil {
		t.Fatalf("CreateTestPlan() error = %v", err)
	}
	if created.ID != plan.ID || created.Version != 1 {
		t.Fatalf("CreateTestPlan() = %#v", created)
	}

	mock.ExpectQuery(`(?s)SELECT id, application_id.*runner_labels.*FROM delivery_test_plans WHERE id = \$1 LIMIT 1`).
		WithArgs(plan.ID).
		WillReturnRows(sqlmock.NewRows(planTestColumns).AddRow(testPlanRow(plan)...))
	got, err := repo.GetTestPlan(ctx, plan.ID)
	if err != nil {
		t.Fatalf("GetTestPlan() error = %v", err)
	}
	assertPlanJSON(t, got)

	enabled := true
	mock.ExpectQuery(`(?s)FROM delivery_test_plans WHERE TRUE AND application_id = \$1 AND service_id = \$2 AND test_kind = \$3 AND enabled = \$4 ORDER BY updated_at DESC, id ASC LIMIT \$5 OFFSET \$6`).
		WithArgs("app-1", "service-1", "api", true, 100, 0).
		WillReturnRows(sqlmock.NewRows(planTestColumns).AddRow(testPlanRow(plan)...))
	plans, err := repo.ListTestPlans(ctx, domaintest.TestPlanFilter{
		ApplicationID: " app-1 ", ServiceID: "service-1", TestKind: "api", Enabled: &enabled,
	})
	if err != nil || len(plans) != 1 || plans[0].ID != plan.ID {
		t.Fatalf("ListTestPlans() = %#v, error = %v", plans, err)
	}

	updatedPlan := plan
	updatedPlan.Name = "Updated plan"
	updatedPlan.UpdatedAt = now.Add(time.Minute)
	mock.ExpectExec(`(?s)UPDATE delivery_test_plans SET.*version = version \+ 1.*WHERE id = \$.* AND version = \$`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := repo.UpdateTestPlan(ctx, updatedPlan, 1)
	if err != nil {
		t.Fatalf("UpdateTestPlan() error = %v", err)
	}
	if updated.Version != 2 || updated.Name != "Updated plan" {
		t.Fatalf("UpdateTestPlan() = %#v", updated)
	}

	mock.ExpectExec(`(?s)UPDATE delivery_test_plans SET.*WHERE id = \$.* AND version = \$`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT 1 FROM delivery_test_plans WHERE id = \$1`).
		WithArgs(plan.ID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
	if _, err := repo.UpdateTestPlan(ctx, updatedPlan, 1); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale UpdateTestPlan() error = %v, want conflict", err)
	}

	mock.ExpectExec(`DELETE FROM delivery_test_plans WHERE id = \$1`).
		WithArgs(plan.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := repo.DeleteTestPlan(ctx, plan.ID); err != nil {
		t.Fatalf("DeleteTestPlan() error = %v", err)
	}
	mock.ExpectExec(`DELETE FROM delivery_test_plans WHERE id = \$1`).
		WithArgs(plan.ID).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if err := repo.DeleteTestPlan(ctx, plan.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing DeleteTestPlan() error = %v, want not found", err)
	}
	assertExpectations(t, mock)
}

func TestTestPlanConflictAndNotFound(t *testing.T) {
	repo, mock := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC()
	plan := testPlanFixture(now)

	mock.ExpectExec(`INSERT INTO delivery_test_plans`).
		WillReturnError(&pgconn.PgError{Code: "23505", ConstraintName: "uq_delivery_test_plans_app_key"})
	if _, err := repo.CreateTestPlan(ctx, plan); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("duplicate CreateTestPlan() error = %v, want conflict", err)
	}

	mock.ExpectQuery(`(?s)FROM delivery_test_plans WHERE id = \$1 LIMIT 1`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows(planTestColumns))
	if _, err := repo.GetTestPlan(ctx, "missing"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing GetTestPlan() error = %v, want not found", err)
	}

	mock.ExpectExec(`(?s)UPDATE delivery_test_plans SET.*WHERE id = \$.* AND version = \$`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT 1 FROM delivery_test_plans WHERE id = \$1`).
		WithArgs(plan.ID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}))
	if _, err := repo.UpdateTestPlan(ctx, plan, 1); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing UpdateTestPlan() error = %v, want not found", err)
	}
	assertExpectations(t, mock)
}

func TestTestRunCRUDAndRoundTrip(t *testing.T) {
	repo, mock := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	run := testRunFixture(now)

	mock.ExpectExec(`(?s)INSERT INTO delivery_test_runs.*execution_attempt.*observed_target_proof.*failure_samples.*injected_endpoints_summary.*submitted_by`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if _, err := repo.CreateTestRun(ctx, run); err != nil {
		t.Fatalf("CreateTestRun() error = %v", err)
	}

	mock.ExpectQuery(`(?s)SELECT id, test_plan_id.*observed_target_proof.*FROM delivery_test_runs WHERE id = \$1 LIMIT 1`).
		WithArgs(run.ID).
		WillReturnRows(sqlmock.NewRows(runTestColumns).AddRow(testRunRow(run)...))
	got, err := repo.GetTestRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetTestRun() error = %v", err)
	}
	assertRunRoundTrip(t, got, run)

	mock.ExpectQuery(`(?s)FROM delivery_test_runs WHERE execution_task_id = \$1 ORDER BY created_at DESC, id ASC LIMIT 1`).
		WithArgs(run.ExecutionTaskID).
		WillReturnRows(sqlmock.NewRows(runTestColumns).AddRow(testRunRow(run)...))
	byTask, err := repo.GetTestRunByExecutionTaskID(ctx, run.ExecutionTaskID)
	if err != nil || byTask.ID != run.ID {
		t.Fatalf("GetTestRunByExecutionTaskID() = %#v, error = %v", byTask, err)
	}

	mock.ExpectQuery(`(?s)FROM delivery_test_runs WHERE TRUE AND application_id = \$1 AND application_environment_id = \$2 AND service_id = \$3 AND test_plan_id = \$4 AND release_bundle_id = \$5 AND verdict_scope = \$6 AND status = \$7 ORDER BY created_at DESC, id ASC LIMIT \$8 OFFSET \$9`).
		WithArgs("app-1", "env-1", "service-1", "plan-1", "bundle-1", "promotion_eligible", "passed", 50, 0).
		WillReturnRows(sqlmock.NewRows(runTestColumns).AddRow(testRunRow(run)...))
	runs, err := repo.ListTestRuns(ctx, domaintest.TestRunFilter{
		ApplicationID: "app-1", ApplicationEnvironmentID: "env-1", ServiceID: "service-1",
		TestPlanID: "plan-1", ReleaseBundleID: "bundle-1", VerdictScope: "promotion_eligible", Status: "passed",
	})
	if err != nil || len(runs) != 1 || runs[0].VerdictScope != "promotion_eligible" {
		t.Fatalf("ListTestRuns() = %#v, error = %v", runs, err)
	}

	updatedRun := run
	updatedRun.Status = domaintest.RunStatusFailed
	updatedRun.ExecutionAttempt, updatedRun.SubmittedBy = 3, "reviewer-2"
	updatedRun.InvalidationReason = "last_external_contract_ahead_of_selection"
	updatedRun.UpdatedAt = now.Add(time.Minute)
	mock.ExpectExec(`(?s)UPDATE delivery_test_runs SET.*execution_attempt.*observed_target_proof.*invalidation_reason.*submitted_by.*WHERE id = \$`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	updated, err := repo.UpdateTestRun(ctx, updatedRun)
	if err != nil || updated.Status != domaintest.RunStatusFailed || updated.InvalidationReason != updatedRun.InvalidationReason {
		t.Fatalf("UpdateTestRun() = %#v, error = %v", updated, err)
	}

	mock.ExpectExec(`(?s)UPDATE delivery_test_runs SET.*WHERE id = \$`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if _, err := repo.UpdateTestRun(ctx, updatedRun); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("missing UpdateTestRun() error = %v, want not found", err)
	}
	assertExpectations(t, mock)
}

func TestTestRunGetMissing(t *testing.T) {
	repo, mock := newRepository(t)
	mock.ExpectQuery(`(?s)FROM delivery_test_runs WHERE id = \$1 LIMIT 1`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows(runTestColumns))
	if _, err := repo.GetTestRun(context.Background(), "missing"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("GetTestRun() error = %v, want not found", err)
	}
	assertExpectations(t, mock)
}

func TestUploadTicketLifecycle(t *testing.T) {
	repo, mock := newRepository(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	completedAt := now.Add(time.Minute)
	ticket := domaintest.ArtifactUploadTicket{
		ID: "ticket-1", ExecutionTaskID: "task-1", ExecutionAttempt: 2, ReleaseBundleID: "bundle-1",
		ArtifactKind: "test_report", RelativePath: "reports/junit.xml", ContentType: "application/xml",
		MaxBytes: 4096, TokenHash: "hash-1", Status: domaintest.UploadTicketStatusIssued,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}

	mock.ExpectExec(`(?s)INSERT INTO delivery_artifact_upload_tickets.*execution_attempt.*token_hash.*expires_at`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	if _, err := repo.CreateUploadTicket(ctx, ticket); err != nil {
		t.Fatalf("CreateUploadTicket() error = %v", err)
	}

	mock.ExpectQuery(`(?s)SELECT id, execution_task_id.*FROM delivery_artifact_upload_tickets WHERE id = \$1 LIMIT 1`).
		WithArgs(ticket.ID).
		WillReturnRows(sqlmock.NewRows(ticketTestColumns).AddRow(ticketRow(ticket, nil)...))
	got, err := repo.GetUploadTicket(ctx, ticket.ID)
	if err != nil || got.TokenHash != "hash-1" || got.ExecutionAttempt != ticket.ExecutionAttempt || got.Status != domaintest.UploadTicketStatusIssued {
		t.Fatalf("GetUploadTicket() = %#v, error = %v", got, err)
	}

	completed := ticket
	completed.StorageKey = "executions/task-1/reports/junit.xml"
	completed.SHA256 = "sha256:abc"
	completed.SizeBytes = 128
	completed.ArtifactID = "artifact-1"
	completed.CompletedAt = &completedAt
	mock.ExpectExec(`(?s)UPDATE delivery_artifact_upload_tickets SET.*status = 'completed'.*WHERE id = \$.* AND status = 'issued'`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	got, err = repo.CompleteUploadTicket(ctx, completed)
	if err != nil {
		t.Fatalf("CompleteUploadTicket() error = %v", err)
	}
	if got.Status != domaintest.UploadTicketStatusCompleted || got.CompletedAt == nil || got.ExecutionAttempt != ticket.ExecutionAttempt || got.ArtifactID != "artifact-1" {
		t.Fatalf("CompleteUploadTicket() = %#v", got)
	}

	mock.ExpectExec(`(?s)UPDATE delivery_artifact_upload_tickets SET.*status = 'completed'.*WHERE id = \$.* AND status = 'issued'`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	if _, err := repo.CompleteUploadTicket(ctx, completed); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("double CompleteUploadTicket() error = %v, want conflict", err)
	}
	assertExpectations(t, mock)
}

func testPlanFixture(now time.Time) domaintest.TestPlan {
	maxFailed := 2
	return domaintest.TestPlan{
		ID: "plan-1", ApplicationID: "app-1", ServiceID: "service-1", Key: "api.smoke", Name: "API smoke",
		Description: "Smoke tests", TestKind: domaintest.TestKindAPI, ExecutionMode: domaintest.ExecutionModeCIAgentRunner,
		RunnerLabels: map[string]string{"os": "linux"}, RepositoryID: "repo-1", DefaultRefType: "branch",
		DefaultRefValue: "main", WorkingDir: "api", Commands: []string{"go test ./..."}, TimeoutSeconds: 300,
		EnvVars: map[string]string{"CI": "true"}, SecretRefs: []string{"secret/token"}, EndpointSelector: "public",
		ReportFormat: domaintest.ReportFormatJUnitXML, ReportPaths: []string{"reports/junit.xml"},
		PassThreshold:   domaintest.PassThreshold{MinPassRate: 95, MaxFailedCases: &maxFailed},
		ChecklistSchema: []domaintest.ChecklistItem{{Key: "health", Title: "Health endpoint", Required: true}},
		Enabled:         true, Version: 1, CreatedBy: "user-1", UpdatedBy: "user-1", CreatedAt: now, UpdatedAt: now,
	}
}

func testPlanRow(plan domaintest.TestPlan) []driver.Value {
	return []driver.Value{
		plan.ID, plan.ApplicationID, plan.ServiceID, plan.Key, plan.Name, plan.Description, plan.TestKind,
		plan.ExecutionMode, []byte(`{"os":"linux"}`), plan.RepositoryID, plan.DefaultRefType,
		plan.DefaultRefValue, plan.WorkingDir, []byte(`["go test ./..."]`), plan.TimeoutSeconds,
		[]byte(`{"CI":"true"}`), []byte(`["secret/token"]`), plan.EndpointSelector, plan.ReportFormat,
		[]byte(`["reports/junit.xml"]`), []byte(`{"minPassRate":95,"maxFailedCases":2}`),
		[]byte(`[{"key":"health","title":"Health endpoint","required":true}]`), plan.Enabled, plan.Version,
		plan.CreatedBy, plan.UpdatedBy, plan.CreatedAt, plan.UpdatedAt,
	}
}

func assertPlanJSON(t *testing.T, plan domaintest.TestPlan) {
	t.Helper()
	if plan.RunnerLabels["os"] != "linux" || len(plan.Commands) != 1 || plan.EnvVars["CI"] != "true" ||
		len(plan.SecretRefs) != 1 || len(plan.ReportPaths) != 1 || plan.PassThreshold.MinPassRate != 95 ||
		plan.PassThreshold.MaxFailedCases == nil || *plan.PassThreshold.MaxFailedCases != 2 || len(plan.ChecklistSchema) != 1 {
		t.Fatalf("plan JSON round trip = %#v", plan)
	}
}

func testRunFixture(now time.Time) domaintest.TestRun {
	started := now.Add(-time.Minute)
	finished := now
	return domaintest.TestRun{
		ID: "run-1", TestPlanID: "plan-1", TestPlanVersion: 1, ApplicationID: "app-1",
		ApplicationEnvironmentID: "env-1", ServiceID: "service-1", ReleaseBundleID: "bundle-1",
		BundleArtifactDigest: "sha256:bundle", WorkflowRunID: "workflow-run-1", WorkflowNodeID: "test",
		ExecutionTaskID: "task-1", ExecutionAttempt: 2, TriggerSource: domaintest.TriggerSourceWorkflow, Status: domaintest.RunStatusPassed,
		VerdictScope: domaintest.VerdictScopePromotionEligible,
		ObservedTargetProof: domaintest.ObservedTargetProof{
			SelectedBundleDigest: "sha256:bundle", ObservedDigest: "sha256:bundle", ProofComplete: true,
			PreRun: []domaintest.TargetProofSnapshot{{TargetID: "target-1", WorkloadName: "api", HelmRevision: 4}},
		},
		InvalidationReason: "", TotalCases: 10, PassedCases: 10, DurationMs: 1500,
		FailureSamples:   []domaintest.FailureSample{{Name: "unused", Message: "kept JSON"}},
		ChecklistResults: []domaintest.ChecklistResult{{Key: "health", Passed: true}},
		ReportArtifactID: "artifact-1", ReportFormat: domaintest.ReportFormatJUnitXML,
		InjectedEndpointsSummary: map[string]string{"public": "https://api.example.test"},
		StartedAt:                &started, FinishedAt: &finished, CreatedBy: "user-1", SubmittedBy: "reviewer-1", CreatedAt: now, UpdatedAt: now,
	}
}

func testRunRow(run domaintest.TestRun) []driver.Value {
	return []driver.Value{
		run.ID, run.TestPlanID, run.TestPlanVersion, run.ApplicationID, run.ApplicationEnvironmentID,
		run.ServiceID, run.ReleaseBundleID, run.BundleArtifactDigest, run.WorkflowRunID, run.WorkflowNodeID,
		run.ExecutionTaskID, run.ExecutionAttempt, run.TriggerSource, run.Status, run.VerdictScope,
		[]byte(`{"selectedBundleDigest":"sha256:bundle","observedDigest":"sha256:bundle","preRun":[{"targetId":"target-1","workloadName":"api","helmRevision":4}],"proofComplete":true}`),
		"target_redeployed_during_run", run.TotalCases, run.PassedCases, run.FailedCases, run.SkippedCases,
		run.DurationMs, []byte(`[{"name":"unused","message":"kept JSON"}]`),
		[]byte(`[{"key":"health","passed":true}]`), run.ReportArtifactID, run.ReportFormat,
		[]byte(`{"public":"https://api.example.test"}`), run.StartedAt, run.FinishedAt, run.CreatedBy, run.SubmittedBy,
		run.CreatedAt, run.UpdatedAt,
	}
}

func assertRunRoundTrip(t *testing.T, got, want domaintest.TestRun) {
	t.Helper()
	if got.ExecutionAttempt != want.ExecutionAttempt || got.SubmittedBy != want.SubmittedBy || got.VerdictScope != want.VerdictScope || !got.ObservedTargetProof.ProofComplete ||
		got.ObservedTargetProof.ObservedDigest != "sha256:bundle" || got.InvalidationReason != "target_redeployed_during_run" ||
		len(got.FailureSamples) != 1 || len(got.ChecklistResults) != 1 || len(got.ObservedTargetProof.PreRun) != 1 {
		t.Fatalf("run round trip = %#v", got)
	}
}

func ticketRow(ticket domaintest.ArtifactUploadTicket, completedAt any) []driver.Value {
	return []driver.Value{
		ticket.ID, ticket.ExecutionTaskID, ticket.ExecutionAttempt, ticket.ReleaseBundleID, ticket.ArtifactKind, ticket.RelativePath,
		ticket.ContentType, ticket.MaxBytes, ticket.TokenHash, ticket.Status, ticket.StorageKey,
		ticket.SHA256, ticket.SizeBytes, ticket.ArtifactID, ticket.ExpiresAt, completedAt, ticket.CreatedAt,
	}
}

func newRepository(t *testing.T) (*Repository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}
	return New(db), mock
}

func assertExpectations(t *testing.T, mock sqlmock.Sqlmock) {
	t.Helper()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sqlmock expectations: %v", err)
	}
}
