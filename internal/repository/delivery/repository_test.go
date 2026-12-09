package delivery

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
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
		"max_retries", "attempt_count", "timeout_seconds", "callback_token", "claimed_by_agent_id", "runtime_endpoint", "runtime_cluster_id", "stop_transport", "secret_refs", "secret_principal", "secret_target", "payload", "result", "started_at", "last_heartbeat_at", "last_runtime_seen_at", "finished_at", "created_at", "updated_at", "required_runner_labels",
	}).AddRow(
		"task-1", nil, "app-1", nil, "manifest.apply", "manifest.direct", "deployment", "queued", "queue-1", "lock-1",
		3, 0, 300, "callback-1", nil, nil, nil, nil, []byte(`[]`), []byte(`{}`), []byte(`{}`), []byte(`{"action":"apply"}`), []byte(`{}`), nil, nil, nil, nil, now, now, []byte(`{}`),
	)

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT id, release_bundle_id.*FOR UPDATE SKIP LOCKED`).
		WithArgs("manifest.direct", "outpost_runtime.", "proxy_deployment.", "radius_deployment.", "worker-1", `{}`, false, `{}`).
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
		"artifact_kind", "manifest_digest", "package_files", "signature_status", "signature_key_id", "signature_payload",
	}).AddRow("bundle-1", "app-1", "binding-1", "v1", "build", "succeeded", nil, nil, []byte(`{}`), now, now,
		"oci_image", "", "[]", "unsigned", "", "")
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
		"max_retries", "attempt_count", "timeout_seconds", "callback_token", "claimed_by_agent_id", "runtime_endpoint", "runtime_cluster_id", "stop_transport", "secret_refs", "secret_principal", "secret_target", "payload", "result", "started_at", "last_heartbeat_at", "last_runtime_seen_at", "finished_at", "created_at", "updated_at", "required_runner_labels",
	}).AddRow(
		"task-1", nil, "app-1", "binding-1", "manifest_apply", "manifest_direct", "deployment", "succeeded", nil, nil,
		3, 1, 300, "callback-1", nil, nil, nil, nil, []byte(`[]`), []byte(`{}`), []byte(`{}`), []byte(`{}`), []byte(`{}`), nil, nil, nil, nil, now, now, []byte(`{"os":"linux"}`),
	)
	mock.ExpectQuery(`(?s)SELECT id, release_bundle_id, COALESCE\(application_id,''\).*FROM \(.*ROW_NUMBER\(\) OVER \(PARTITION BY application_id, COALESCE.*application_id IN \(\$1,\$2\).*rn_binding = 1 OR rn_app = 1.*ORDER BY application_id`).
		WithArgs("app-1", "app-2").
		WillReturnRows(rows)

	items, err := New(db).ListLatestExecutionTasksForApplications(context.Background(), []string{"app-1", "app-2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "task-1" || items[0].ApplicationEnvironmentID != "binding-1" || items[0].RequiredRunnerLabels["os"] != "linux" {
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

func TestClaimExecutionTaskWithLabelsFiltersInQueue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		labels map[string]string
		json   string
	}{
		{"legacy runner", nil, `{}`},
		{"runner with capabilities", map[string]string{" os ": " linux ", "browser": "chromium", "ignored": " "}, `{"browser":"chromium","os":"linux"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newDeliverySQLMock(t)
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)WHERE status = 'queued' AND provider_kind IN .*AND \(COALESCE\(required_runner_labels, '\{\}'::jsonb\) = '\{\}'::jsonb OR required_runner_labels <@ \$6::jsonb\).*FOR UPDATE SKIP LOCKED`).
				WithArgs("test_runner", "outpost_runtime.", "proxy_deployment.", "radius_deployment.", "runner", tc.json, false, "{}").
				WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectRollback()
			_, err := New(db).ClaimExecutionTaskWithLabels(t.Context(), []string{"test_runner"}, "runner", "local", tc.labels)
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("claim error = %v, want not found", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClaimVMExecutionTaskBindsFrozenAgentInSelection(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)WHERE status = 'queued'.*provider_kind <> 'vm_agent'.*COALESCE\(NULLIF\(payload->>'executionAgentId', ''\), payload->>'agentId', ''\) = ''.*CASE WHEN provider_kind = 'vm_agent'.*THEN COALESCE\(NULLIF\(payload->>'executionAgentId', ''\), payload->>'agentId'\).*END\) = \$5.*FOR UPDATE SKIP LOCKED`).
		WithArgs("vm_agent", "outpost_runtime.", "proxy_deployment.", "radius_deployment.", "frozen-runner", "{}", true, `{"transport":"vm_agent","vm_id":"vm1"}`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()
	_, err := New(db).ClaimExecutionTaskWithTrust(t.Context(), []string{"vm_agent"}, " frozen-runner ", "", nil, true, map[string]string{
		"vm_id": "vm1", "transport": "vm_agent",
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim error = %v, want not found", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUploadTicketRoundTripAndConditionalCompletion(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	now := time.Now().UTC()
	ticket := domaindelivery.ArtifactUploadTicket{
		ID: "ticket", ExecutionTaskID: "task", ExecutionAttempt: 3, ReleaseBundleID: "bundle",
		ArtifactKind: "test_report", RelativePath: "out.xml", ContentType: "application/xml",
		MaxBytes: 12, TokenHash: "hash", Status: domaindelivery.UploadTicketStatusIssued,
		ExpiresAt: now.Add(time.Minute), CreatedAt: now, UploadMode: domaindelivery.UploadModeSingle,
		FileMetadata: map[string]string{}, UploadedParts: []domaindelivery.ArtifactUploadPart{},
	}
	mock.ExpectExec(`INSERT INTO delivery_artifact_upload_tickets \(id, execution_task_id, execution_attempt, release_bundle_id`).
		WithArgs("ticket", "task", 3, "bundle", "test_report", "out.xml", "application/xml", int64(12),
			"hash", "issued", "", "", int64(0), "", ticket.ExpiresAt, nil, now, "", "single", 0, "[]", "{}").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if _, err := repo.CreateUploadTicket(t.Context(), ticket); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT id, execution_task_id, execution_attempt, release_bundle_id, .* FROM delivery_artifact_upload_tickets WHERE id = \$1`).
		WithArgs(ticket.ID).
		WillReturnRows(sqlmock.NewRows(strings.Fields(strings.ReplaceAll(uploadTicketColumns, ",", ""))).
			AddRow("ticket", "task", 3, "bundle", "test_report", "out.xml", "application/xml", 12, "hash", "issued",
				"", "", 0, "", ticket.ExpiresAt, nil, now, "", "single", 0, "[]", "{}"))
	got, err := repo.GetUploadTicket(t.Context(), ticket.ID)
	if err != nil || !reflect.DeepEqual(got, ticket) {
		t.Fatalf("stored = %+v, want %+v, err = %v", got, ticket, err)
	}

	ticket.StorageKey, ticket.SHA256, ticket.SizeBytes, ticket.ArtifactID, ticket.CompletedAt = "key", "digest", 9, "artifact", &now
	for _, rows := range []int64{1, 0} {
		returned := sqlmock.NewRows(strings.Fields(strings.ReplaceAll(uploadTicketColumns, ",", "")))
		if rows == 1 {
			returned.AddRow("ticket", "task", 3, "bundle", "test_report", "out.xml", "application/xml", 12,
				"hash", "completed", "key", "digest", 9, "artifact", ticket.ExpiresAt, now, now, "", "single", 0, "[]", "{}")
		}
		mock.ExpectQuery(`UPDATE delivery_artifact_upload_tickets SET .* WHERE id = \$6 AND status = 'issued' RETURNING`).
			WithArgs("key", "digest", int64(9), "artifact", now, "ticket").
			WillReturnRows(returned)
		got, err = repo.CompleteUploadTicket(t.Context(), ticket)
		if rows == 1 && (err != nil || got.Status != domaindelivery.UploadTicketStatusCompleted || got.ExecutionAttempt != 3) ||
			rows == 0 && !errors.Is(err, apperrors.ErrConflict) {
			t.Fatalf("rows = %d, ticket = %+v, err = %v", rows, got, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
