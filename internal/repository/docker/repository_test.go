package docker

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSafeTableNameAllowsKnownDockerTables(t *testing.T) {
	for _, tableName := range []string{
		"docker_hosts",
		"docker_projects",
		"docker_services",
		"docker_port_mappings",
		"docker_operations",
	} {
		got, err := safeTableName(tableName)
		if err != nil {
			t.Fatalf("safeTableName(%q) error = %v", tableName, err)
		}
		if got != tableName {
			t.Fatalf("safeTableName(%q) = %q", tableName, got)
		}
	}
}

func TestSafeTableNameRejectsUnknownDockerTables(t *testing.T) {
	if _, err := safeTableName("docker_hosts; DROP TABLE docker_hosts"); err == nil {
		t.Fatal("safeTableName accepted unsafe table name")
	}
}

func TestErrNotFoundWrapsAppErrorSentinel(t *testing.T) {
	if !errors.Is(ErrNotFound, apperrors.ErrNotFound) {
		t.Fatal("ErrNotFound should wrap apperrors.ErrNotFound")
	}
}

func TestUpdateOperationRejectsStaleWrite(t *testing.T) {
	repository, mock := newDockerRepository(t)
	mock.ExpectExec(`UPDATE docker_operations[\s\S]+WHERE id = \$[0-9]+ AND updated_at = \$[0-9]+`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	_, err := repository.UpdateOperation(context.Background(), domaindocker.Operation{
		ID:            "operation-1",
		OperationKind: "project_deploy",
		Status:        "running",
		UpdatedAt:     time.Date(2026, 8, 7, 8, 0, 0, 0, time.UTC),
	})
	if !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("UpdateOperation() error = %v, want conflict", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestClaimOperationUpdatesSelectedOperation(t *testing.T) {
	repository, mock := newDockerRepository(t)
	now := time.Date(2026, 8, 8, 8, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id,[\s\S]+FROM docker_operations[\s\S]+FOR UPDATE SKIP LOCKED`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "host_id", "project_id", "service_id", "operation_kind", "status", "requested_by", "claimed_by_worker_id",
			"callback_token", "attempt_count", "max_retries", "timeout_seconds", "payload", "result", "started_at", "last_heartbeat_at", "finished_at", "created_at", "updated_at",
		}).AddRow("operation-1", "host-1", "project-1", "", "project_deploy", "queued", "user-1", "", "", 0, 1, 1800, []byte(`{"executionAuthorizationCredential":"private-proof","action":"deploy"}`), []byte(`{}`), nil, nil, nil, now, now))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs("docker-project:project-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM docker_operations WHERE project_id`).WithArgs("project-1", "operation-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`UPDATE docker_operations[\s\S]+WHERE id = \$[0-9]+ AND`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	claimed, err := repository.ClaimOperation(context.Background(), "worker-1", "agent-1", []string{"host-1"}, []string{"project_deploy"}, "callback-token", now)
	if err != nil {
		t.Fatalf("ClaimOperation() error = %v", err)
	}
	if claimed.ID != "operation-1" || claimed.Status != "running" || claimed.ClaimedByWorkerID != "worker-1" || claimed.CallbackToken != "callback-token" {
		t.Fatalf("ClaimOperation() = %#v", claimed)
	}
	raw, _ := json.Marshal(claimed)
	stored, err := marshalOperationPayload(claimed)
	if err != nil || claimed.ExecutionAuthorization != "private-proof" || strings.Contains(string(raw), "private-proof") || !strings.Contains(string(stored), "private-proof") {
		t.Fatalf("private proof not preserved across claim: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestConsumeHostAgentInstallTicketLocksAndConsumesOnce(t *testing.T) {
	repository, mock := newDockerRepository(t)
	now := time.Date(2026, 8, 15, 8, 0, 0, 0, time.UTC)
	expiresAt := now.Add(time.Minute)
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT operation_id,[\s\S]+FROM docker_host_agent_installations WHERE operation_id = \$1 FOR UPDATE`).
		WithArgs("operation-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"operation_id", "host_id", "download_token_hash", "download_expires_at", "downloaded_at",
			"enrollment_token_hash", "enrollment_expires_at", "enrolled_at", "agent_id",
			"agent_token_ciphertext", "runtime_token_hash", "revoked_at", "created_at", "updated_at",
		}).AddRow(
			"operation-1", "host-1", "download-hash", expiresAt, nil,
			"", nil, nil, "", "", "", nil, now, now,
		))
	mock.ExpectExec(`UPDATE docker_host_agent_installations[\s\S]+WHERE operation_id = \$[0-9]+ AND downloaded_at IS NULL`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	state, err := repository.ConsumeHostAgentInstallTicket(
		context.Background(), "operation-1", "download-hash", "enrollment-hash", now.Add(15*time.Minute), now,
	)
	if err != nil {
		t.Fatalf("ConsumeHostAgentInstallTicket() error = %v", err)
	}
	if state.DownloadedAt == nil || state.EnrollmentTokenHash != "enrollment-hash" || state.HostID != "host-1" {
		t.Fatalf("consumed installation = %#v", state)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestHostAndProjectClausesSupportMultiTokenFuzzySearch(t *testing.T) {
	hClauses, hArgs := hostClauses(domaindocker.HostFilter{Search: "独立主机 x86_64 SN-123"})
	if len(hClauses) != 3 {
		t.Fatalf("expected 3 host token clauses, got %d: %#v", len(hClauses), hClauses)
	}
	if !strings.Contains(hClauses[0], "COALESCE(vm_id, '') = ''") {
		t.Fatalf("expected standalone carrier clause, got %s", hClauses[0])
	}
	if strings.Contains(hClauses[2], "CAST(config AS TEXT)") {
		t.Fatalf("unexpected raw config search oracle, got %s", hClauses[2])
	}
	if !strings.Contains(hClauses[2], `ESCAPE '\'`) {
		t.Fatalf("expected LIKE ESCAPE clause, got %s", hClauses[2])
	}
	foundAMD64 := false
	for _, arg := range hArgs {
		if arg == "%amd64%" {
			foundAMD64 = true
			break
		}
	}
	if !foundAMD64 {
		t.Fatalf("expected x86_64 synonym %%amd64%% in host search args")
	}

	vmClauses, _ := hostClauses(domaindocker.HostFilter{Search: "VM承载"})
	if len(vmClauses) != 1 || !strings.Contains(vmClauses[0], "COALESCE(vm_id, '') <> ''") {
		t.Fatalf("expected VM-backed carrier clause, got %#v", vmClauses)
	}

	pClauses, pArgs := projectClauses(domaindocker.ProjectFilter{Search: "单容器 orbstack"})
	if len(pClauses) != 2 || !strings.Contains(pClauses[0], "docker_hosts") {
		t.Fatalf("expected project search to include docker_hosts name EXISTS, got %#v", pClauses)
	}
	foundSingle := false
	for _, arg := range pArgs {
		if arg == `%single\_container%` {
			foundSingle = true
			break
		}
	}
	if !foundSingle {
		t.Fatalf(`expected 单容器 synonym %%single\_container%% in project search args`)
	}
}

func TestBuildDockerOrderByWhitelistsColumnsAndSeverity(t *testing.T) {
	hostStatus := buildDockerOrderBy("hosts", "status", "asc")
	if !strings.Contains(hostStatus, "CASE") || !strings.Contains(hostStatus, "'agent_failed'") || !strings.Contains(hostStatus, "END ASC") {
		t.Fatalf("unexpected host status order: %s", hostStatus)
	}
	hostCarrier := buildDockerOrderBy("hosts", "carrier", "desc")
	if !strings.Contains(hostCarrier, "COALESCE(vm_id, '') <> ''") || !strings.Contains(hostCarrier, "DESC") {
		t.Fatalf("unexpected host carrier order: %s", hostCarrier)
	}
	projectHost := buildDockerOrderBy("projects", "hostId", "asc")
	if !strings.Contains(projectHost, "docker_hosts") || !strings.Contains(projectHost, "ASC") {
		t.Fatalf("unexpected project hostId order: %s", projectHost)
	}
	fallback := buildDockerOrderBy("hosts", "name; DROP TABLE docker_hosts", "asc")
	if fallback != "updated_at DESC" {
		t.Fatalf("expected safe fallback on unknown sortBy, got %s", fallback)
	}
	opStatus := buildDockerOrderBy("operations", "status", "asc")
	if !strings.Contains(opStatus, "'callback_timeout'") || !strings.Contains(opStatus, "END ASC") {
		t.Fatalf("unexpected operation status order: %s", opStatus)
	}
	portDefault := buildDockerOrderBy("ports", "invalid", "desc")
	if portDefault != "host_port ASC, updated_at DESC" {
		t.Fatalf("unexpected port default order: %s", portDefault)
	}
	if got := buildDockerOrderBy("hosts", "latestTask", "desc"); got != "updated_at DESC" {
		t.Fatalf("expected removed hosts.latestTask to fall back to default, got %s", got)
	}
	if got := buildDockerOrderBy("projects", "latestTask", "desc"); got != "updated_at DESC" {
		t.Fatalf("expected removed projects.latestTask to fall back to default, got %s", got)
	}
	if got := buildDockerOrderBy("services", "lastSeenAt", "desc"); got != "updated_at DESC" {
		t.Fatalf("expected removed services.lastSeenAt to fall back to default, got %s", got)
	}
	projSvc := buildDockerOrderBy("projects", "serviceName", "asc")
	projImg := buildDockerOrderBy("projects", "image", "asc")
	projPorts := buildDockerOrderBy("projects", "ports", "asc")
	svcNet := buildDockerOrderBy("services", "network", "desc")
	svcProj := buildDockerOrderBy("services", "projectId", "asc")
	svcHost := buildDockerOrderBy("services", "hostId", "asc")
	portURL := buildDockerOrderBy("ports", "accessUrl", "asc")
	portOwner := buildDockerOrderBy("ports", "owner", "asc")
	portExp := buildDockerOrderBy("ports", "expiresAt", "asc")
	opRel := buildDockerOrderBy("operations", "relatedResource", "asc")
	opAttempt := buildDockerOrderBy("operations", "attemptCount", "desc")
	opWorker := buildDockerOrderBy("operations", "claimedByWorkerId", "asc")
	opFin := buildDockerOrderBy("operations", "finishedAt", "desc")
	for name, sqlExpr := range map[string]string{
		"projects.serviceName": projSvc, "projects.image": projImg,
		"projects.ports": projPorts, "services.network": svcNet,
		"services.projectId": svcProj, "services.hostId": svcHost, "ports.accessUrl": portURL,
		"ports.owner": portOwner, "ports.expiresAt": portExp, "operations.relatedResource": opRel,
		"operations.attemptCount": opAttempt, "operations.claimedByWorkerId": opWorker, "operations.finishedAt": opFin,
	} {
		if sqlExpr == "updated_at DESC" || sqlExpr == "created_at DESC" || sqlExpr == "host_port ASC, updated_at DESC" {
			t.Fatalf("expected non-default SQL ORDER BY for %s, got %s", name, sqlExpr)
		}
	}
}

func newDockerRepository(t *testing.T) (*Repository, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return New(db), mock
}
