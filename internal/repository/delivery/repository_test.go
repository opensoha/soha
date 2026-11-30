package delivery

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestClaimExecutionTaskClosesSelectedRowAndUpdatesTask(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repository := New(db)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "release_bundle_id", "application_id", "application_environment_id", "task_kind", "provider_kind", "target_kind", "status", "queue_key", "lock_key",
		"max_retries", "attempt_count", "timeout_seconds", "callback_token", "claimed_by_agent_id", "runtime_endpoint", "runtime_cluster_id", "stop_transport", "secret_refs", "secret_principal", "secret_target", "payload", "result", "started_at", "last_heartbeat_at", "last_runtime_seen_at", "finished_at", "created_at", "updated_at",
	}).AddRow(
		"task-1", nil, "app-1", nil, "manifest.apply", "manifest.direct", "deployment", "queued", "queue-1", "lock-1",
		3, 0, 300, "callback-1", nil, nil, nil, nil, []byte(`[]`), []byte(`{}`), []byte(`{}`), []byte(`{"action":"apply"}`), []byte(`{}`), nil, nil, nil, nil, now, now,
	)

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id, release_bundle_id.*FOR UPDATE SKIP LOCKED`).
		WithArgs("manifest.direct", "outpost_runtime.", "proxy_deployment.", "radius_deployment.", "worker-1").
		WillReturnRows(rows).
		RowsWillBeClosed()
	mock.ExpectExec(`(?s)UPDATE execution_tasks.*WHERE id =`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	task, err := repository.ClaimExecutionTask(context.Background(), []string{"manifest.direct"}, "worker-1", "local")
	if err != nil {
		t.Fatalf("ClaimExecutionTask() error = %v", err)
	}
	if task.ID != "task-1" || task.Status != "dispatching" || task.AttemptCount != 1 {
		t.Fatalf("ClaimExecutionTask() task = %#v", task)
	}
	if task.ClaimedByAgentID != "worker-1" || task.RuntimeEndpoint != "local" {
		t.Fatalf("ClaimExecutionTask() claim = agent %q endpoint %q", task.ClaimedByAgentID, task.RuntimeEndpoint)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBuildExecutionArtifactsIgnoresMissingValues(t *testing.T) {
	if got := buildExecutionArtifacts(domaindelivery.ExecutionTask{Result: map[string]any{}}); len(got) != 0 {
		t.Fatalf("buildExecutionArtifacts() = %#v, want no artifacts", got)
	}

	item := executionArtifactFromMap(map[string]any{"kind": "image", "ref": nil})
	if item.Ref != "" || item.Digest != "" || item.Name != "" {
		t.Fatalf("executionArtifactFromMap() kept missing values: %#v", item)
	}
}

func newDeliverySQLMock(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db, mock
}

func TestListLatestReleaseBundlesForApplicationsUsesOneWindowQuery(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "application_id", "application_environment_id", "version", "source_type", "status",
		"artifact_ref", "artifact_digest", "metadata", "created_at", "updated_at",
	}).AddRow("bundle-1", "app-1", "binding-1", "v1", "build", "succeeded", nil, nil, []byte(`{}`), now, now)
	mock.ExpectQuery(`(?s)SELECT id, application_id, application_environment_id.*FROM \(.*ROW_NUMBER\(\) OVER \(PARTITION BY application_id, COALESCE.*application_id IN \(\$1,\$2\).*rn_binding = 1 OR rn_app = 1.*ORDER BY application_id`).
		WithArgs("app-1", "app-2").
		WillReturnRows(rows)

	items, err := New(db).ListLatestReleaseBundlesForApplications(context.Background(), []string{"app-1", "app-2", "app-1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "bundle-1" || items[0].ApplicationEnvironmentID != "binding-1" {
		t.Fatalf("batch bundles = %+v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListLatestExecutionTasksForApplicationsUsesOneWindowQuery(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	now := time.Now().UTC()
	rows := sqlmock.NewRows([]string{
		"id", "release_bundle_id", "application_id", "application_environment_id", "task_kind", "provider_kind", "target_kind", "status", "queue_key", "lock_key",
		"max_retries", "attempt_count", "timeout_seconds", "callback_token", "claimed_by_agent_id", "runtime_endpoint", "runtime_cluster_id", "stop_transport", "secret_refs", "secret_principal", "secret_target", "payload", "result", "started_at", "last_heartbeat_at", "last_runtime_seen_at", "finished_at", "created_at", "updated_at",
	}).AddRow(
		"task-1", nil, "app-1", "binding-1", "manifest_apply", "manifest_direct", "deployment", "succeeded", nil, nil,
		3, 1, 300, "callback-1", nil, nil, nil, nil, []byte(`[]`), []byte(`{}`), []byte(`{}`), []byte(`{}`), []byte(`{}`), nil, nil, nil, nil, now, now,
	)
	mock.ExpectQuery(`(?s)SELECT id, release_bundle_id, COALESCE\(application_id,''\).*FROM \(.*ROW_NUMBER\(\) OVER \(PARTITION BY application_id, COALESCE.*application_id IN \(\$1,\$2\).*rn_binding = 1 OR rn_app = 1.*ORDER BY application_id`).
		WithArgs("app-1", "app-2").
		WillReturnRows(rows)

	items, err := New(db).ListLatestExecutionTasksForApplications(context.Background(), []string{"app-1", "app-2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "task-1" || items[0].ApplicationEnvironmentID != "binding-1" {
		t.Fatalf("batch tasks = %+v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListReleaseBundlesAppliesStatusAndOffset(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	mock.ExpectQuery(`(?s)SELECT id, application_id, application_environment_id.*FROM release_bundles.*WHERE application_id = \$1 AND status = \$2 ORDER BY created_at DESC, id DESC LIMIT \$3 OFFSET \$4`).
		WithArgs("app-1", "succeeded", 10, 5).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := New(db).ListReleaseBundles(context.Background(), domaindelivery.ReleaseBundleFilter{
		ApplicationID: "app-1", Status: "succeeded", Limit: 10, Offset: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListExecutionTasksAppliesOffset(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	mock.ExpectQuery(`(?s)SELECT id, release_bundle_id, COALESCE\(application_id,''\).*FROM execution_tasks.*WHERE application_id = \$1 ORDER BY created_at DESC, id DESC LIMIT \$2 OFFSET \$3`).
		WithArgs("app-1", 10, 7).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := New(db).ListExecutionTasks(context.Background(), domaindelivery.ExecutionTaskFilter{
		ApplicationID: "app-1", Limit: 10, Offset: 7,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
