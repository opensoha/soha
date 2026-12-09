package delivery

import (
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

func TestVMDeploymentRepositoryPersistence(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	dep, values := vmDeploymentFixture()
	columns := b3ColumnNames(vmDeploymentColumns)
	mock.ExpectQuery(`INSERT INTO public.delivery_vm_deployments .*\$16::jsonb.*\$20::jsonb.*\$22::jsonb.*RETURNING id,`).
		WithArgs(values...).WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
	created, err := repo.CreateVMDeployment(t.Context(), dep)
	require.NoError(t, err)
	require.Equal(t, dep, created)

	updatedAt := dep.UpdatedAt.Add(time.Second)
	dep.Status, dep.FinishedAt, dep.DeliveryPlanID = "completed", &updatedAt, "plan-2"
	dep.Summary = domaindelivery.VMDeploymentSummary{TotalHosts: 2, SwitchedCount: 2, VerifiedCount: 2}
	dep.Metadata = map[string]any{"release": "v2"}
	newSummary := `{"totalHosts":2,"switchedCount":2,"unchangedCount":0,"unknownCount":0,"failedCount":0,"verifiedCount":2}`
	values[6], values[16], values[19], values[21], values[24], values[25] = "plan-2", "completed", newSummary, `{"release":"v2"}`, updatedAt, updatedAt
	expectUpdate := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery(`UPDATE public.delivery_vm_deployments SET .*GREATEST\(clock_timestamp\(\), updated_at \+ interval '1 microsecond'\) WHERE id = \$7 AND updated_at = \$8 RETURNING id,`).
			WithArgs("plan-2", "completed", newSummary, "", `{"release":"v2"}`, updatedAt, "dep", dep.UpdatedAt)
	}
	expectUpdate().WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
	updated, err := repo.UpdateVMDeployment(t.Context(), dep)
	require.NoError(t, err)
	expectUpdate().WillReturnRows(sqlmock.NewRows(columns))
	_, err = repo.UpdateVMDeployment(t.Context(), dep)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	dep.UpdatedAt = updatedAt
	require.Equal(t, dep, updated)
	checkB3Mock(t, mock)
}

func TestVMDeploymentRepositoryHydratesHosts(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	dep, values := vmDeploymentFixture()
	host, hostValues := vmHostExecutionFixture()
	dep.Hosts = []domaindelivery.VMHostExecution{host}
	columns := b3ColumnNames(vmDeploymentColumns)
	expectHosts := func() {
		mock.ExpectQuery(`FROM public.delivery_vm_host_executions WHERE deployment_id = \$1 ORDER BY wave_index ASC, vm_id ASC, id ASC`).
			WithArgs(dep.ID).WillReturnRows(vmHostRows().AddRow(hostValues...))
	}
	mock.ExpectQuery(`FROM public.delivery_vm_deployments WHERE id = \$1`).WithArgs(dep.ID).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
	expectHosts()
	got, err := repo.GetVMDeployment(t.Context(), " dep ")
	require.NoError(t, err)
	require.Equal(t, dep, got)
	mock.ExpectQuery(`FROM public.delivery_vm_deployments WHERE id = \$1`).WithArgs("missing").WillReturnRows(sqlmock.NewRows(columns))
	_, err = repo.GetVMDeployment(t.Context(), "missing")
	require.ErrorIs(t, err, apperrors.ErrNotFound)

	mock.ExpectQuery(`FROM public.delivery_vm_deployments WHERE application_id = \$1 AND application_environment_id = \$2 AND service_id = \$3 AND status = \$4 ORDER BY created_at DESC, id DESC LIMIT \$5 OFFSET \$6`).
		WithArgs("app", "binding", "service", "running", 200, 4).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(values...)).RowsWillBeClosed()
	expectHosts()
	items, err := repo.ListVMDeployments(t.Context(), domaindelivery.VMDeploymentFilter{
		ApplicationID: " app ", ApplicationEnvironmentID: "binding", ServiceID: "service", Status: "running", Limit: 300, Offset: 4,
	})
	require.NoError(t, err)
	require.Equal(t, []domaindelivery.VMDeployment{dep}, items)
	mock.ExpectQuery(`FROM public.delivery_vm_deployments ORDER BY created_at DESC, id DESC LIMIT \$1 OFFSET \$2`).
		WithArgs(50, 0).WillReturnRows(sqlmock.NewRows(columns))
	items, err = repo.ListVMDeployments(t.Context(), domaindelivery.VMDeploymentFilter{Offset: -4})
	require.NoError(t, err)
	require.Empty(t, items)
	checkB3Mock(t, mock)
}

func TestVMHostExecutionRepositoryCreatesHostsAtomically(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	host, values := vmHostExecutionFixture()
	const insert = `INSERT INTO public.delivery_vm_host_executions .*\$30::jsonb.*RETURNING id,`
	mock.ExpectBegin()
	mock.ExpectQuery(insert).WithArgs(values...).WillReturnRows(vmHostRows().AddRow(values...))
	mock.ExpectCommit()
	created, err := repo.CreateVMHostExecutions(t.Context(), []domaindelivery.VMHostExecution{host})
	require.NoError(t, err)
	require.Equal(t, []domaindelivery.VMHostExecution{host}, created)

	other := host
	other.ID = "other"
	otherValues := append([]driver.Value(nil), values...)
	otherValues[0] = other.ID
	for _, constraint := range []string{"idx_delivery_vm_host_active_lock", "delivery_vm_host_executions_pkey"} {
		t.Run(constraint, func(t *testing.T) {
			pgErr := &pgconn.PgError{Code: "23505", ConstraintName: constraint}
			mock.ExpectBegin()
			mock.ExpectQuery(insert).WithArgs(values...).WillReturnRows(vmHostRows().AddRow(values...))
			mock.ExpectQuery(insert).WithArgs(otherValues...).WillReturnError(pgErr)
			mock.ExpectRollback()
			items, err := repo.CreateVMHostExecutions(t.Context(), []domaindelivery.VMHostExecution{host, other})
			require.Nil(t, items)
			if constraint == "idx_delivery_vm_host_active_lock" {
				require.ErrorIs(t, err, apperrors.ErrConflict)
			} else {
				require.ErrorIs(t, err, pgErr)
			}
			checkB3Mock(t, mock)
		})
	}
	checkB3Mock(t, mock)
}

func TestVMHostExecutionRepositoryUpdatesWithVersion(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	host, values := vmHostExecutionFixture()
	updatedAt := host.UpdatedAt.Add(time.Second)
	host.ExecutionStatus, host.TargetEffectiveStatus, host.VerificationStatus = "completed", "switched", "passed"
	host.LastProbeAt, host.FinishedAt = &updatedAt, &updatedAt
	host.ObservedReleaseDigest = "next"
	values[17], values[18], values[19], values[22] = "completed", "switched", "passed", "next"
	values[24], values[26], values[31] = updatedAt, updatedAt, updatedAt
	expectUpdate := func() *sqlmock.ExpectedQuery {
		return mock.ExpectQuery(`UPDATE public.delivery_vm_host_executions SET .*WHERE id = \$16 AND updated_at = \$17 RETURNING id,`).
			WithArgs("task", "ssh", "completed", "switched", "passed", "previous", "next", "next", "/release",
				updatedAt, *host.StartedAt, updatedAt, "", "switch log", `{"node":"blue"}`, "host", host.UpdatedAt)
	}
	expectUpdate().WillReturnRows(vmHostRows().AddRow(values...))
	updated, err := repo.UpdateVMHostExecution(t.Context(), host)
	require.NoError(t, err)
	expectUpdate().WillReturnRows(vmHostRows())
	_, err = repo.UpdateVMHostExecution(t.Context(), host)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	host.UpdatedAt = updatedAt
	require.Equal(t, host, updated)
	checkB3Mock(t, mock)
}

func TestVMHostExecutionRepositoryLockAndLookups(t *testing.T) {
	db, mock := newDeliverySQLMock(t)
	repo := New(db)
	host, values := vmHostExecutionFixture()
	for _, active := range []bool{true, false} {
		mock.ExpectQuery(`SELECT EXISTS\(SELECT 1 FROM public.delivery_vm_host_executions WHERE lock_key = \$1 AND execution_status IN \('queued', 'running', 'cancel_requested'\)\)`).
			WithArgs(host.LockKey).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(active))
		locked, err := repo.HasActiveVMHostLock(t.Context(), host.LockKey)
		require.NoError(t, err)
		require.Equal(t, active, locked)
	}
	mock.ExpectQuery(`SELECT DISTINCT ON \(vm_id\) .* FROM public.delivery_vm_host_executions WHERE application_environment_id = \$1 AND target_id = \$2 ORDER BY vm_id ASC, updated_at DESC, id DESC`).
		WithArgs("binding", "target").WillReturnRows(vmHostRows().AddRow(values...))
	latest, err := repo.ListLatestVMHostExecutionsByTarget(t.Context(), "binding", "target")
	require.NoError(t, err)
	require.Equal(t, []domaindelivery.VMHostExecution{host}, latest)
	mock.ExpectQuery(`FROM public.delivery_vm_host_executions WHERE execution_task_id = \$1`).
		WithArgs("task").WillReturnRows(vmHostRows().AddRow(values...))
	byTask, err := repo.GetVMHostExecutionByTaskID(t.Context(), " task ")
	require.NoError(t, err)
	require.Equal(t, host, byTask)
	mock.ExpectQuery(`FROM public.delivery_vm_host_executions WHERE execution_task_id = \$1`).WithArgs("missing").WillReturnRows(vmHostRows())
	_, err = repo.GetVMHostExecutionByTaskID(t.Context(), "missing")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	_, err = repo.GetVMHostExecutionByTaskID(t.Context(), " ")
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	checkB3Mock(t, mock)
}

func vmDeploymentFixture() (domaindelivery.VMDeployment, []driver.Value) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	dep := domaindelivery.VMDeployment{
		ID: "dep", ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", TargetID: "target",
		ReleaseBundleID: "bundle", DeliveryPlanID: "plan", Action: "rollback", SourceDeploymentID: "source", ManifestDigest: "manifest",
		ArtifactPath: "artifact.zip", ArtifactSHA256: "artifact-digest", DeployDir: "/opt/soha/app", CommandRevision: 4, CommandRevisionDigest: "command-digest",
		SanitizedCommandDiff: []domaindelivery.VMCommandDiffItem{{Field: "reloadCommand", PreviousHash: "old", CurrentHash: "new", SanitizedPreview: "echo reload"}},
		Status:               "running", WaveSize: 2, StopOnWaveFailure: true, Summary: domaindelivery.VMDeploymentSummary{TotalHosts: 2},
		Metadata: map[string]any{"release": "v1"}, CreatedBy: "user", CreatedAt: now, UpdatedAt: now,
	}
	return dep, []driver.Value{
		"dep", "app", "binding", "service", "target", "bundle", "plan", "rollback", "source", "manifest", "artifact.zip", "artifact-digest",
		"/opt/soha/app", 4, "command-digest", `[{"field":"reloadCommand","previousHash":"old","currentHash":"new","sanitizedPreview":"echo reload"}]`,
		"running", 2, true, `{"totalHosts":2,"switchedCount":0,"unchangedCount":0,"unknownCount":0,"failedCount":0,"verifiedCount":0}`,
		"", `{"release":"v1"}`, "user", now, now, nil,
	}
}

func vmHostExecutionFixture() (domaindelivery.VMHostExecution, []driver.Value) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	host := domaindelivery.VMHostExecution{
		ID: "host", DeploymentID: "dep", ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", TargetID: "target",
		VMID: "vm-a", VMName: "host-a", HostAddress: "vm.example.test", WaveIndex: 1, GroupKey: "blue",
		FrozenTransportMode: "ssh_relay", AgentID: "agent", SSHBindingRevision: 3, LockKey: "vm-deploy:vm-a:/opt/soha/app",
		ExecutionTaskID: "task", SSHCommandID: "ssh", ExecutionStatus: "running", TargetEffectiveStatus: "unchanged", VerificationStatus: "pending",
		PreviousReleaseDigest: "previous", TargetReleaseDigest: "next", ObservedReleaseDigest: "previous", ReleaseDir: "/release",
		StartedAt: &now, LogsSummary: "switch log", Metadata: map[string]any{"node": "blue"}, CreatedAt: now, UpdatedAt: now,
	}
	return host, []driver.Value{
		"host", "dep", "app", "binding", "service", "target", "vm-a", "host-a", "vm.example.test", 1, "blue", "ssh_relay", "agent", 3,
		"vm-deploy:vm-a:/opt/soha/app", "task", "ssh", "running", "unchanged", "pending", "previous", "next", "previous", "/release",
		nil, now, nil, "", "switch log", `{"node":"blue"}`, now, now,
	}
}

func vmHostRows() *sqlmock.Rows {
	return sqlmock.NewRows(b3ColumnNames(vmHostExecutionColumns))
}
