package delivery

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	dd "github.com/opensoha/soha/internal/domain/delivery"
	di "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	repodelivery "github.com/opensoha/soha/internal/repository/delivery"
	"github.com/stretchr/testify/require"
)

var _ vmDeploymentRepository = (*repodelivery.Repository)(nil)

var (
	vmFixtureDigest  = "sha256:" + strings.Repeat("a", 64)
	vmPreviousDigest = "sha256:" + strings.Repeat("b", 64)
)

type vmDeploymentFakeRepo struct {
	stubRepository
	mu    sync.Mutex
	deps  map[string]dd.VMDeployment
	hosts map[string]dd.VMHostExecution
	tasks map[string]dd.ExecutionTask
	plans []dd.DeliveryPlan
	order []string
}

func (r *vmDeploymentFakeRepo) ListDeliveryPlansByBundle(_ context.Context, id string) ([]dd.DeliveryPlan, error) {
	var plans []dd.DeliveryPlan
	for _, plan := range r.plans {
		if plan.ReleaseBundleID == id {
			plans = append(plans, plan)
		}
	}
	return plans, nil
}

func (r *vmDeploymentFakeRepo) GetReleaseBundle(_ context.Context, id string) (dd.ReleaseBundle, error) {
	digest := vmFixtureDigest
	switch id {
	case "bundle":
	case "previous":
		digest = vmPreviousDigest
	default:
		return dd.ReleaseBundle{}, apperrors.ErrNotFound
	}
	return dd.ReleaseBundle{
		ID: id, ApplicationID: "app", ApplicationEnvironmentID: "binding", Status: "ready",
		PackageFiles: []dd.BundlePackageFile{{
			ArtifactID: "artifact-" + id, Path: "package.zip", SHA256: digest, StorageKey: "packages/" + id,
			Metadata: map[string]any{"storageIntegrationId": "store", "downloadUrl": "https://artifacts.example.com/package.zip?ticket=opaque"},
		}},
	}, nil
}

func (r *vmDeploymentFakeRepo) CreateExecutionTask(_ context.Context, task dd.ExecutionTask) (dd.ExecutionTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.tasks[task.ID]; exists {
		return dd.ExecutionTask{}, apperrors.ErrConflict
	}
	r.tasks[task.ID] = task
	r.order = append(r.order, task.ID)
	return task, nil
}

func (r *vmDeploymentFakeRepo) GetExecutionTask(_ context.Context, id string) (dd.ExecutionTask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if task, exists := r.tasks[id]; exists {
		return task, nil
	}
	return dd.ExecutionTask{}, apperrors.ErrNotFound
}

func (r *vmDeploymentFakeRepo) CreateVMDeployment(_ context.Context, dep dd.VMDeployment) (dd.VMDeployment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.deps[dep.ID] = dep
	return dep, nil
}

func (r *vmDeploymentFakeRepo) GetVMDeployment(_ context.Context, id string) (dd.VMDeployment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dep, ok := r.deps[id]
	if !ok {
		return dep, apperrors.ErrNotFound
	}
	dep.Hosts = r.vmHosts(id)
	return dep, nil
}

func (r *vmDeploymentFakeRepo) UpdateVMDeployment(_ context.Context, dep dd.VMDeployment) (dd.VMDeployment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.deps[dep.ID].UpdatedAt != dep.UpdatedAt {
		return dd.VMDeployment{}, apperrors.ErrConflict
	}
	dep.UpdatedAt = dep.UpdatedAt.Add(time.Microsecond)
	r.deps[dep.ID] = dep
	return dep, nil
}

func (r *vmDeploymentFakeRepo) ListVMDeployments(_ context.Context, filter dd.VMDeploymentFilter) ([]dd.VMDeployment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var items []dd.VMDeployment
	for _, dep := range r.deps {
		if filter.ApplicationID != "" && dep.ApplicationID != filter.ApplicationID || filter.ApplicationEnvironmentID != "" && dep.ApplicationEnvironmentID != filter.ApplicationEnvironmentID {
			continue
		}
		dep.Hosts = r.vmHosts(dep.ID)
		items = append(items, dep)
	}
	slices.SortFunc(items, func(a, b dd.VMDeployment) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return items, nil
}

func (r *vmDeploymentFakeRepo) CreateVMHostExecutions(_ context.Context, hosts []dd.VMHostExecution) ([]dd.VMHostExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, host := range hosts {
		if r.hasLock(host.LockKey, "") {
			return nil, apperrors.ErrConflict
		}
	}
	for _, host := range hosts {
		r.hosts[host.ID] = host
	}
	return hosts, nil
}

func (r *vmDeploymentFakeRepo) ListVMHostExecutions(_ context.Context, id string) ([]dd.VMHostExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.vmHosts(id), nil
}

func (r *vmDeploymentFakeRepo) vmHosts(id string) []dd.VMHostExecution {
	hosts := []dd.VMHostExecution{}
	for _, host := range r.hosts {
		if host.DeploymentID == id {
			host.Metadata = maps.Clone(host.Metadata)
			hosts = append(hosts, host)
		}
	}
	slices.SortFunc(hosts, func(a, b dd.VMHostExecution) int { return strings.Compare(a.VMID, b.VMID) })
	return hosts
}

func (r *vmDeploymentFakeRepo) UpdateVMHostExecution(_ context.Context, host dd.VMHostExecution) (dd.VMHostExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hosts[host.ID].UpdatedAt != host.UpdatedAt || vmHostActive(host) && r.hasLock(host.LockKey, host.ID) {
		return dd.VMHostExecution{}, apperrors.ErrConflict
	}
	host.UpdatedAt = host.UpdatedAt.Add(time.Microsecond)
	r.hosts[host.ID] = host
	return host, nil
}

func (r *vmDeploymentFakeRepo) ListLatestVMHostExecutionsByTarget(_ context.Context, binding, target string) ([]dd.VMHostExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	latest := map[string]dd.VMHostExecution{}
	for _, host := range r.hosts {
		if host.ApplicationEnvironmentID == binding && host.TargetID == target && host.UpdatedAt.After(latest[host.VMID].UpdatedAt) {
			latest[host.VMID] = host
		}
	}
	return slices.Collect(maps.Values(latest)), nil
}

func (r *vmDeploymentFakeRepo) HasActiveVMHostLock(_ context.Context, key string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hasLock(key, ""), nil
}

func (r *vmDeploymentFakeRepo) hasLock(key, except string) bool {
	for _, host := range r.hosts {
		if host.ID != except && host.LockKey == key && vmHostActive(host) {
			return true
		}
	}
	return false
}

func (r *vmDeploymentFakeRepo) GetVMHostExecutionByTaskID(_ context.Context, taskID string) (dd.VMHostExecution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, host := range r.hosts {
		if host.ExecutionTaskID == taskID {
			return host, nil
		}
	}
	return dd.VMHostExecution{}, apperrors.ErrNotFound
}

type vmRunnerList []dd.RunnerIdentity

func (identities vmRunnerList) ListRunnerIdentities(context.Context) ([]dd.RunnerIdentity, error) {
	return identities, nil
}

type vmGatewayFake struct {
	calls      []string
	inspectErr error
	run        func(string, sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error)
	cancel     func(string) (sohaapi.VirtualMachineSSHCommand, error)
}

func (g *vmGatewayFake) InspectVMHost(_ context.Context, _ di.Principal, id string, _ int) (VMHostDescriptor, error) {
	return VMHostDescriptor{VMID: id, VMName: "host-" + id, HostAddress: id + ".example.com", Status: "running", SSHReady: true, SSHBindingRevision: 7}, g.inspectErr
}

func (g *vmGatewayFake) RunVMSSHCommand(_ context.Context, actor di.Principal, id string, input sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
	g.calls = append(g.calls, id)
	receipt, err := g.run(id, input)
	if err == nil {
		receipt.ID = vmSSHCommandID(actor.UserID, id, input.IdempotencyKey)
	}
	return receipt, err
}

func (g *vmGatewayFake) GetVMSSHCommand(context.Context, di.Principal, string) (sohaapi.VirtualMachineSSHCommand, error) {
	return sohaapi.VirtualMachineSSHCommand{}, apperrors.ErrNotFound
}

func (g *vmGatewayFake) CancelVMSSHCommand(_ context.Context, _ di.Principal, id string) (sohaapi.VirtualMachineSSHCommand, error) {
	receipt, err := g.cancel(id)
	if err == nil {
		receipt.ID = id
	}
	return receipt, err
}

func (g *vmGatewayFake) IssueVMArtifactDownloadURL(context.Context, di.Principal, dd.BundlePackageFile) (string, error) {
	return "https://artifacts.example.com/controlled.zip?ticket=opaque", nil
}

type vmCancelExecutionFake struct {
	ExecutionController
	stop func(string) (dd.ExecutionTask, error)
}

func (e vmCancelExecutionFake) CancelExecutionTask(_ context.Context, id string, _ dd.ExecutionTaskActionInput) (dd.ExecutionTask, error) {
	return e.stop(id)
}

func vmDeployFixture(cfg sohaapi.VMDeliveryConfiguration, floor *sohaapi.DeliveryFloorPolicy) (*Service, *vmDeploymentFakeRepo, dd.VMDeployInput) {
	repo := &vmDeploymentFakeRepo{deps: map[string]dd.VMDeployment{}, hosts: map[string]dd.VMHostExecution{}, tasks: map[string]dd.ExecutionTask{}}
	cfg.DeployDir, cfg.CommandRevision = "/opt/soha/example", 3
	catalog := stubCatalogReader{
		bindings: []domaincatalog.ApplicationEnvironment{{ID: "binding", ApplicationID: "app", EnvironmentID: "env",
			Targets: []domaincatalog.ReleaseTarget{{ID: "target", ServiceID: "service", Enabled: true, ExecutorKind: "vm_package", VM: &cfg}}}},
		envs:              []domaincatalog.Environment{{ID: "env", FloorPolicy: floor}},
		getErrByBindingID: map[string]error{"hidden": apperrors.ErrAccessDenied},
	}
	service := New(nil, catalog, nil, nil, nil, repo, nil, nil, deliveryActionPermissions(
		appaccess.PermDeliveryApplicationEnvView, appaccess.PermVirtualizationVMsView, appaccess.PermDeliveryReleasesView,
		appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect,
	))
	service.SetExecutionPrincipalReader(fixtureExecutionPrincipalReader{})
	return service, repo, dd.VMDeployInput{ApplicationID: "app", ApplicationEnvironmentID: "binding", ServiceID: "service", ReleaseBundleID: "bundle", ExpectedCommandRevision: 3, WaveSize: cfg.WaveSize}
}

func vmSeedPrevious(repo *vmDeploymentFakeRepo, input dd.VMDeployInput, vms ...string) {
	now := time.Now().Add(-time.Hour)
	repo.deps["old"] = dd.VMDeployment{ID: "old", ApplicationID: input.ApplicationID, ApplicationEnvironmentID: input.ApplicationEnvironmentID,
		ServiceID: input.ServiceID, TargetID: "target", ReleaseBundleID: "previous", ArtifactPath: "package.zip", ArtifactSHA256: vmPreviousDigest, CreatedAt: now}
	for _, vm := range vms {
		repo.hosts["old-"+vm] = dd.VMHostExecution{ID: "old-" + vm, VMID: vm, DeploymentID: "old", ApplicationEnvironmentID: "binding",
			TargetID: "target", TargetEffectiveStatus: dd.VMEffectiveSwitched, ExecutionStatus: dd.VMExecCompleted,
			TargetReleaseDigest: vmPreviousDigest, UpdatedAt: now}
	}
}

func TestVMDeploymentMixedWavesAndRecovery(t *testing.T) {
	ctx, principal := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
		VMIDs: []string{"vm1", "vm2", "vm3", "vm4", "vm5", "vm6"}, TransportMode: "auto", WaveSize: 2, StopOnWaveFailure: true,
		ReloadCommand: "echo token=private-value",
	}, nil)
	vmSeedPrevious(repo, input, "vm1", "vm2", "vm3", "vm4", "vm5", "vm6")
	s.SetVMRunnerIdentityReader(vmRunnerList{{AgentID: "worker2", Enabled: true, AllowSecretLease: true, TrustedLabels: map[string]string{"vm_id": "vm2", "transport": "vm_agent"}}})
	gateway := newVMMixedWavesGateway(t)
	s.SetVMHostExecutionGateway(gateway)
	created, err := s.CreateVMDeployment(ctx, principal, input)
	require.NoError(t, err)
	require.Equal(t, []string{"vm1"}, gateway.calls)
	require.Len(t, repo.order, 1)
	agent := repo.tasks[repo.order[0]]
	assertVMMixedWaveInitialDispatch(t, s, ctx, principal, created, agent)
	assertVMMixedWavePartialSuccessAndRecovery(t, s, ctx, principal, gateway, created, agent)
}

func newVMMixedWavesGateway(t *testing.T) *vmGatewayFake {
	t.Helper()
	gateway := &vmGatewayFake{}
	gateway.run = func(id string, command sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
		require.Equal(t, 7, command.BindingRevision)
		if strings.HasPrefix(command.IdempotencyKey, "vm-probe:") {
			require.NotContains(t, command.Command, "ln -sfn")
			require.Contains(t, command.Command, "readlink -f")
			return vmTerminalSSH("succeeded", "SOHA_VM_OBSERVED_DIGEST="+vmPreviousDigest+"\nSOHA_VM_VERIFIED=passed"), nil
		}
		require.Less(t, strings.Index(command.Command, "sha256sum"), strings.Index(command.Command, "ln -sfn"))
		if id == "vm3" {
			return sohaapi.VirtualMachineSSHCommand{}, context.DeadlineExceeded
		}
		if id == "vm4" {
			return vmTerminalSSH("failed", "SOHA_VM_SWITCHED="+vmFixtureDigest+"\nSOHA_VM_VERIFIED=failed"), nil
		}
		digest := vmFixtureDigest
		if strings.Contains(command.Command, vmPreviousDigest) {
			digest = vmPreviousDigest
		}
		return vmTerminalSSH("succeeded", "SOHA_VM_SWITCHED="+digest+"\nSOHA_VM_VERIFIED=passed"), nil
	}
	return gateway
}

func assertVMMixedWaveInitialDispatch(t *testing.T, s *Service, ctx context.Context, principal di.Principal, created dd.VMDeployment, agent dd.ExecutionTask) {
	t.Helper()
	require.Equal(t, dd.VMTaskKindDeploy, agent.TaskKind)
	require.Equal(t, map[string]string{"vm_id": "vm2", "transport": "vm_agent"}, agent.RequiredRunnerLabels)
	require.Equal(t, "worker2", agent.Payload["agentId"])
	require.Equal(t, "worker2", agent.Payload["executionAgentId"])
	require.Equal(t, dd.VMHostLockKey("vm2", created.DeployDir), agent.LockKey)
	require.Equal(t, "bundle-aaaaaaaaaaaa", agent.Payload["releaseDirName"])
	require.Equal(t, vmArtifactDownloadPath("artifact-bundle"), agent.Payload["artifactUrl"])
	require.Equal(t, "store", agent.Payload["artifactStorageIntegrationId"])
	require.Equal(t, "packages/bundle", agent.Payload["artifactStorageKey"])
	require.NotContains(t, fmt.Sprint(created.SanitizedCommandDiff), "private-value")

	runtime, err := s.GetServiceVMRuntime(ctx, principal, "app", "binding", "service")
	require.NoError(t, err)
	require.Equal(t, created.ID, runtime.LatestDeployment.ID)
	require.True(t, runtime.CanDeploy)
	require.False(t, runtime.CanEditCommands)
	require.Equal(t, dd.VMTransportAgent, runtime.Hosts[1].ResolvedTransportMode)
	require.Equal(t, agent.LockKey, runtime.Hosts[1].ActiveLockKey)
}

func assertVMMixedWavePartialSuccessAndRecovery(t *testing.T, s *Service, ctx context.Context, principal di.Principal, gateway *vmGatewayFake, created dd.VMDeployment, agent dd.ExecutionTask) {
	t.Helper()
	agent.Status, agent.Result = "completed", map[string]any{
		"targetEffectiveStatus": "switched", "verificationStatus": "passed", "observedReleaseDigest": vmFixtureDigest,
	}
	require.NoError(t, s.SettleVMExecutionTaskCallback(ctx, agent))
	require.NoError(t, s.SettleVMExecutionTaskCallback(ctx, agent))
	result, err := s.GetVMDeployment(ctx, principal, created.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"vm1", "vm3", "vm4"}, gateway.calls)
	require.Equal(t, dd.VMDeploymentSummary{TotalHosts: 6, SwitchedCount: 3, UnchangedCount: 2, UnknownCount: 1, FailedCount: 1, VerifiedCount: 2}, result.Summary)
	require.Equal(t, dd.VMDeployStatusPartialSuccess, result.Status)
	require.Equal(t, []string{"reprobe"}, result.Hosts[2].AllowedActions)
	for _, host := range result.Hosts[4:] {
		require.Equal(t, dd.VMExecCanceled, host.ExecutionStatus)
		require.Equal(t, "stopped due to earlier wave failure", host.ErrorMessage)
	}
	_, err = s.RetryFailedVMDeployment(ctx, principal, created.ID, dd.VMRetryFailedInput{})
	require.ErrorIs(t, err, apperrors.ErrConflict)

	probed, err := s.ReprobeVMDeployment(ctx, principal, created.ID, dd.VMReprobeInput{})
	require.NoError(t, err)
	require.Equal(t, dd.VMEffectiveUnchanged, probed.Hosts[2].TargetEffectiveStatus)
	require.Equal(t, vmPreviousDigest, probed.Hosts[2].ObservedReleaseDigest)
	require.NotNil(t, probed.Hosts[2].LastProbeAt)
	rollback, err := s.CreateVMRollbackDeployment(ctx, principal, created.ID, dd.VMRollbackInput{})
	require.NoError(t, err)
	require.Equal(t, dd.VMActionRollback, rollback.Action)
	require.Equal(t, created.ID, rollback.SourceDeploymentID)
	require.Equal(t, "previous", rollback.ReleaseBundleID)
	require.Equal(t, []string{"vm1", "vm2", "vm4"}, vmIDs(rollback.Hosts))

	retry, err := s.RetryFailedVMDeployment(ctx, principal, created.ID, dd.VMRetryFailedInput{VMIDs: []string{"vm1", "vm2", "vm3", "vm5", "vm6"}})
	require.NoError(t, err)
	require.Equal(t, dd.VMActionRetryFailed, retry.Action)
	require.Equal(t, created.ID, retry.SourceDeploymentID)
	require.Equal(t, []string{"vm3", "vm5", "vm6"}, vmIDs(retry.Hosts))
}

func vmIDs(hosts []dd.VMHostExecution) []string {
	var ids []string
	for _, host := range hosts {
		ids = append(ids, host.VMID)
	}
	slices.Sort(ids)
	return ids
}

func vmTerminalSSH(outcome, output string) sohaapi.VirtualMachineSSHCommand {
	code := 0
	if outcome == "failed" {
		code = 1
	}
	return sohaapi.VirtualMachineSSHCommand{Outcome: sohaapi.VirtualMachineSSHCommandOutcome(outcome), Terminal: true, Stdout: output, ExitCode: &code}
}

func TestVMDeploymentRejectsBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		floor    *sohaapi.DeliveryFloorPolicy
		revision int
		want     error
	}{
		{"stale revision", nil, 2, apperrors.ErrConflict},
		{"unsigned bundle", &sohaapi.DeliveryFloorPolicy{RequireSignedBundle: true}, 3, apperrors.ErrConflict},
		{"approval required", &sohaapi.DeliveryFloorPolicy{RequireApproval: true}, 3, apperrors.ErrConflict},
		{"preflight required", &sohaapi.DeliveryFloorPolicy{RequirePreflight: true}, 3, apperrors.ErrConflict},
		{"test plan ID required", &sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"unit"}}, 3, apperrors.ErrConflict},
		{"test plan key required", &sohaapi.DeliveryFloorPolicy{RequiredTestPlanKeys: []string{"smoke"}}, 3, apperrors.ErrConflict},
		{"no ready transport", nil, 3, apperrors.ErrClusterUnready},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{VMIDs: []string{"only"}, TransportMode: "auto"}, tc.floor)
			input.ExpectedCommandRevision = tc.revision
			_, err := s.CreateVMDeployment(t.Context(), deliveryActionPrincipal(), input)
			require.ErrorIs(t, err, tc.want)
			require.Empty(t, repo.deps)
			require.Empty(t, repo.hosts)
			require.Empty(t, repo.tasks)
		})
	}
}

func TestVMDeploymentExclusiveReservationAndCancel(t *testing.T) {
	ctx, principal := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{VMIDs: []string{"vm1", "vm2"}, TransportMode: "vm_agent", WaveSize: 1, StopOnWaveFailure: true}, nil)
	s.SetVMRunnerIdentityReader(vmRunnerList{
		{AgentID: "runner-1", Enabled: true, AllowSecretLease: true, TrustedLabels: vmAgentRequiredLabels("vm1", false)},
		{AgentID: "runner-2", Enabled: true, AllowSecretLease: true, TrustedLabels: vmAgentRequiredLabels("vm2", false)},
	})
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := s.CreateVMDeployment(ctx, principal, input)
			results <- err
		}()
	}
	a, b := <-results, <-results
	if a == nil {
		a, b = b, a
	}
	require.NoError(t, b)
	require.ErrorIs(t, a, apperrors.ErrConflict)
	items, err := s.ListVMDeployments(ctx, principal, dd.VMDeploymentFilter{})
	require.NoError(t, err)
	require.Len(t, repo.order, 1)
	selected := items[slices.IndexFunc(items, func(dep dd.VMDeployment) bool { return len(dep.Hosts) == 2 })]
	s.execution = vmCancelExecutionFake{stop: func(id string) (dd.ExecutionTask, error) {
		require.Equal(t, repo.order[0], id)
		host, err := repo.GetVMHostExecutionByTaskID(ctx, id)
		require.NoError(t, err)
		require.Equal(t, dd.VMExecCancelRequested, host.ExecutionStatus)
		return dd.ExecutionTask{ID: id, TaskKind: dd.VMTaskKindDeploy, Status: dd.VMExecCancelRequested, AttemptCount: 1}, nil
	}}
	settled, err := s.CancelVMDeployment(ctx, principal, selected.ID, dd.VMCancelInput{Reason: "operator canceled"})
	require.NoError(t, err)
	require.Equal(t, dd.VMDeployStatusCancelRequested, settled.Status)
	require.Equal(t, dd.VMExecCancelRequested, settled.Hosts[0].ExecutionStatus)
	locked, err := repo.HasActiveVMHostLock(ctx, settled.Hosts[0].LockKey)
	require.NoError(t, err)
	require.True(t, locked)
	require.Equal(t, dd.VMExecCanceled, settled.Hosts[1].ExecutionStatus)
	require.Equal(t, dd.VMEffectiveUnchanged, settled.Hosts[1].TargetEffectiveStatus)

	timedOut := repo.tasks[repo.order[0]]
	timedOut.Status, timedOut.AttemptCount = "callback_timeout", 1
	require.NoError(t, s.RecordExecutionTaskResult(ctx, timedOut))
	locked, err = repo.HasActiveVMHostLock(ctx, settled.Hosts[0].LockKey)
	require.NoError(t, err)
	require.False(t, locked)

	probed, err := s.ReprobeVMDeployment(ctx, principal, selected.ID, dd.VMReprobeInput{})
	require.NoError(t, err)
	probe, err := repo.GetExecutionTask(ctx, probed.Hosts[0].ExecutionTaskID)
	require.NoError(t, err)
	require.Equal(t, dd.VMTaskKindProbe, probe.TaskKind)
	require.Equal(t, map[string]string{"vm_id": "vm1"}, probe.RequiredRunnerLabels)
	require.Equal(t, "runner-1", probe.Payload["agentId"])
	require.Equal(t, "runner-1", probe.Payload["executionAgentId"])
	task := repo.tasks[repo.order[0]]
	task.Status = "completed"
	task.Result = map[string]any{"targetEffectiveStatus": "switched", "observedReleaseDigest": vmFixtureDigest, "verificationStatus": "passed"}
	require.NoError(t, s.SettleVMExecutionTaskCallback(ctx, task))
	unchanged, err := s.GetVMDeployment(ctx, principal, selected.ID)
	require.NoError(t, err)
	require.Equal(t, probe.ID, unchanged.Hosts[0].ExecutionTaskID)
	probe.Status, probe.Result = "completed", map[string]any{"observedReleaseDigest": vmFixtureDigest, "verificationStatus": "passed"}
	require.NoError(t, s.SettleVMExecutionTaskCallback(ctx, probe))
	observed, err := s.GetVMDeployment(ctx, principal, selected.ID)
	require.NoError(t, err)
	require.Equal(t, dd.VMEffectiveSwitched, observed.Hosts[0].TargetEffectiveStatus)
}

func TestVMDeploymentSSHReceiptAndScope(t *testing.T) {
	ctx, principal := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{VMIDs: []string{"vm1"}, TransportMode: "ssh_relay"}, nil)
	gateway := &vmGatewayFake{run: func(string, sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
		return sohaapi.VirtualMachineSSHCommand{Status: "queued"}, nil
	}}
	s.SetVMHostExecutionGateway(gateway)
	dep, err := s.CreateVMDeployment(ctx, principal, input)
	require.NoError(t, err)
	require.Equal(t, dd.VMDeployStatusRunning, dep.Status)
	require.NoError(t, s.RecordExecutionTaskResult(ctx, dd.ExecutionTask{
		ID: dep.Hosts[0].SSHCommandID, TaskKind: "vm_ssh_command", Status: "completed", Result: map[string]any{
			"sshCommand": sohaapi.AgentSSHCommandResult{
				Effect: "exited", ExitCode: new(int), Stdout: "SOHA_VM_SWITCHED=" + vmFixtureDigest + "\nSOHA_VM_VERIFIED=passed",
			},
		},
	}))
	dep, err = s.GetVMDeployment(ctx, principal, dep.ID)
	require.NoError(t, err)
	require.Equal(t, dd.VMDeployStatusCompleted, dep.Status)
	_, err = repo.CreateVMDeployment(ctx, dd.VMDeployment{ID: "hidden-dep", ApplicationID: "app", ApplicationEnvironmentID: "hidden"})
	require.NoError(t, err)
	visible, err := s.ListVMDeployments(ctx, principal, dd.VMDeploymentFilter{})
	require.NoError(t, err)
	require.Len(t, visible, 1)
	_, err = s.GetVMDeployment(ctx, principal, "hidden-dep")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
	_, err = s.GetServiceVMRuntime(ctx, principal, "different-app", "binding", "service")
	require.ErrorIs(t, err, apperrors.ErrAccessDenied)
}

func TestVMSSHSubmissionKeepsLockThroughCancellationRace(t *testing.T) {
	ctx, actor := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{VMIDs: []string{"vm1"}, TransportMode: "ssh_relay"}, nil)
	var hostID, commandID string
	stopAttempts := 0
	gateway := &vmGatewayFake{
		run: func(vmID string, input sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
			commandID = vmSSHCommandID(actor.UserID, vmID, input.IdempotencyKey)
			host, err := repo.GetVMHostExecutionByTaskID(ctx, commandID)
			require.NoError(t, err)
			hostID = host.ID
			require.Equal(t, input.IdempotencyKey, host.Metadata["sshIdempotencyKey"])
			pending, err := s.CancelVMDeployment(ctx, actor, host.DeploymentID, dd.VMCancelInput{})
			require.NoError(t, err)
			require.Equal(t, dd.VMExecCancelRequested, pending.Hosts[0].ExecutionStatus)
			active, err := repo.HasActiveVMHostLock(ctx, host.LockKey)
			require.NoError(t, err)
			require.True(t, active)
			return sohaapi.VirtualMachineSSHCommand{Status: "queued"}, nil
		},
		cancel: func(id string) (sohaapi.VirtualMachineSSHCommand, error) {
			require.Equal(t, commandID, id)
			stopAttempts++
			if stopAttempts == 1 {
				return sohaapi.VirtualMachineSSHCommand{}, apperrors.ErrNotFound
			}
			return sohaapi.VirtualMachineSSHCommand{Status: "canceled", Outcome: "canceled", Terminal: true}, nil
		},
	}
	s.SetVMHostExecutionGateway(gateway)
	dep, err := s.CreateVMDeployment(ctx, actor, input)
	require.NoError(t, err)
	require.Equal(t, 2, stopAttempts)
	require.Equal(t, hostID, dep.Hosts[0].ID)
	require.Equal(t, dd.VMExecCanceled, dep.Hosts[0].ExecutionStatus)
	active, err := repo.HasActiveVMHostLock(ctx, dep.Hosts[0].LockKey)
	require.NoError(t, err)
	require.False(t, active)
}

func TestVMAgentTimeoutSettlesHostAndStopsWave(t *testing.T) {
	ctx, actor := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
		VMIDs: []string{"vm1", "vm2"}, TransportMode: "vm_agent", WaveSize: 1, StopOnWaveFailure: true,
	}, nil)
	s.SetVMRunnerIdentityReader(vmTestRunners("vm1", "vm2"))
	dep, err := s.CreateVMDeployment(ctx, actor, input)
	require.NoError(t, err)
	task, err := repo.GetExecutionTask(ctx, dep.Hosts[0].ExecutionTaskID)
	require.NoError(t, err)
	task.Status = "callback_timeout"
	require.NoError(t, s.RecordExecutionTaskResult(ctx, task))
	settled, err := s.GetVMDeployment(ctx, actor, dep.ID)
	require.NoError(t, err)
	require.Equal(t, dd.VMExecUnknown, settled.Hosts[0].ExecutionStatus)
	require.Equal(t, dd.VMExecCanceled, settled.Hosts[1].ExecutionStatus)
	active, err := repo.HasActiveVMHostLock(ctx, settled.Hosts[0].LockKey)
	require.NoError(t, err)
	require.False(t, active)
	require.NoError(t, s.RecordExecutionTaskResult(ctx, task))
	replayed, err := s.GetVMDeployment(ctx, actor, dep.ID)
	require.NoError(t, err)
	require.Equal(t, settled.UpdatedAt, replayed.UpdatedAt)

	probed, err := s.ReprobeVMDeployment(ctx, actor, dep.ID, dd.VMReprobeInput{VMIDs: []string{"vm1"}})
	require.NoError(t, err)
	probe, err := repo.GetExecutionTask(ctx, probed.Hosts[0].ExecutionTaskID)
	require.NoError(t, err)
	probe.Status = "callback_timeout"
	require.NoError(t, s.RecordExecutionTaskResult(ctx, probe))
	active, err = repo.HasActiveVMHostLock(ctx, settled.Hosts[0].LockKey)
	require.NoError(t, err)
	require.False(t, active)
}

func vmTestRunners(ids ...string) vmRunnerList {
	runners := make(vmRunnerList, 0, len(ids))
	for _, id := range ids {
		runners = append(runners, dd.RunnerIdentity{AgentID: "agent-" + id, Enabled: true, AllowSecretLease: true, TrustedLabels: vmAgentRequiredLabels(id, false)})
	}
	return runners
}

type vmPrincipalReaderFunc func(context.Context, string, string) (di.Principal, error)

func (f vmPrincipalReaderFunc) CurrentExecutionPrincipal(ctx context.Context, userID, tokenID string) (di.Principal, error) {
	return f(ctx, userID, tokenID)
}

func TestVMAgentRequiresInventoryAndRechecksWaveAuthorization(t *testing.T) {
	ctx, actor := t.Context(), deliveryActionPrincipal()
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
		VMIDs: []string{"vm1", "vm2"}, TransportMode: "vm_agent", WaveSize: 1,
	}, nil)
	s.SetVMRunnerIdentityReader(vmTestRunners("vm1", "vm2"))
	gateway := &vmGatewayFake{inspectErr: apperrors.ErrNotFound}
	s.SetVMHostExecutionGateway(gateway)
	_, err := s.CreateVMDeployment(ctx, actor, input)
	require.ErrorIs(t, err, apperrors.ErrNotFound)
	require.Empty(t, repo.hosts)
	runtime, err := s.GetServiceVMRuntime(ctx, actor, "app", "binding", "service")
	require.NoError(t, err)
	require.Equal(t, dd.VMTransportUnavailable, runtime.Hosts[0].Status)

	gateway.inspectErr = nil
	dep, err := s.CreateVMDeployment(ctx, actor, input)
	require.NoError(t, err)
	s.SetExecutionPrincipalReader(vmPrincipalReaderFunc(func(context.Context, string, string) (di.Principal, error) {
		return di.Principal{}, apperrors.ErrUnauthorized
	}))
	first, err := repo.GetExecutionTask(ctx, dep.Hosts[0].ExecutionTaskID)
	require.NoError(t, err)
	first.Status = "completed"
	first.Result = map[string]any{"targetEffectiveStatus": "switched", "verificationStatus": "passed", "observedReleaseDigest": vmFixtureDigest}
	require.NoError(t, s.RecordExecutionTaskResult(ctx, first))
	got, err := s.GetVMDeployment(ctx, actor, dep.ID)
	require.NoError(t, err)
	require.Equal(t, dd.VMExecFailed, got.Hosts[1].ExecutionStatus)
	require.Empty(t, got.Hosts[1].ExecutionTaskID)
	require.Len(t, repo.order, 1)
}

func TestVMArtifactURLIgnoresPackageMetadata(t *testing.T) {
	s := &Service{}
	actor := deliveryActionPrincipal()
	file := dd.BundlePackageFile{ArtifactID: "artifact", Metadata: map[string]any{"downloadUrl": "https://untrusted.example/asset"}}
	_, err := s.vmSSHArtifactURL(t.Context(), actor, file)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	s.SetVMHostExecutionGateway(&vmGatewayFake{})
	sshURL, err := s.vmSSHArtifactURL(t.Context(), actor, file)
	require.NoError(t, err)
	require.Equal(t, "https://artifacts.example.com/controlled.zip?ticket=opaque", sshURL)
	agentURL, err := vmAgentArtifactURL(file)
	require.NoError(t, err)
	require.Equal(t, vmArtifactDownloadPath(file.ArtifactID), agentURL)
}

func TestVMAgentSelectionMatchesClaimRequirements(t *testing.T) {
	runners := vmRunnerList{
		{AgentID: "a-no-lease", Enabled: true, TrustedLabels: vmAgentRequiredLabels("vm1", false)},
		{AgentID: "b-no-transport", Enabled: true, AllowSecretLease: true, TrustedLabels: map[string]string{"vm_id": "vm1"}},
		{AgentID: "c-wrong-vm", Enabled: true, AllowSecretLease: true, TrustedLabels: vmAgentRequiredLabels("vm2", false)},
		{AgentID: "d-ready", Enabled: true, AllowSecretLease: true, TrustedLabels: vmAgentRequiredLabels("vm1", false)},
	}
	require.Equal(t, "d-ready", vmAgentForHost(runners, "vm1", ""))
	require.Empty(t, vmAgentForHost(runners, "vm1", "c-wrong-vm"))
}

func TestVMDeploymentWaveParameters(t *testing.T) {
	for _, tc := range []struct {
		name        string
		size        int
		wantWaves   []int
		firstQueued int
	}{
		{"zero dispatches all in wave zero", 0, []int{0, 0, 0}, 3},
		{"explicit zero override stays in first wave", 1, []int{0, 0, 2}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
				VMIDs: []string{"vm1", "vm2", "vm3"}, TransportMode: "vm_agent", WaveSize: 1, StopOnWaveFailure: true,
				HostOverrides: []sohaapi.VMHostTransportOverride{{VMID: "vm2", WaveIndex: 0}, {VMID: "vm3", WaveIndex: 2}},
			}, nil)
			s.SetVMRunnerIdentityReader(vmTestRunners("vm1", "vm2", "vm3"))
			stop := false
			input.WaveSize, input.StopOnWaveFailure = tc.size, &stop
			dep, err := s.CreateVMDeployment(t.Context(), deliveryActionPrincipal(), input)
			require.NoError(t, err)
			require.Equal(t, tc.size, dep.WaveSize)
			require.False(t, dep.StopOnWaveFailure)
			require.Len(t, repo.order, tc.firstQueued)
			for i, host := range dep.Hosts {
				require.Equal(t, tc.wantWaves[i], host.WaveIndex)
			}
			for _, id := range slices.Clone(repo.order) {
				task := repo.tasks[id]
				task.Status = "failed"
				task.Result = map[string]any{"targetEffectiveStatus": "unchanged", "verificationStatus": "failed"}
				require.NoError(t, s.RecordExecutionTaskResult(t.Context(), task))
			}
			require.Len(t, repo.order, 3)
		})
	}
}

func TestVMTasksCannotUseGenericControl(t *testing.T) {
	ctx, actor := t.Context(), deliveryActionPrincipal()
	s, repo, _ := vmDeployFixture(sohaapi.VMDeliveryConfiguration{}, nil)
	s.permissions = deliveryActionPermissions(
		appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "cancel"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryExecutionTasksManage, "retry"),
	)
	s.execution = vmCancelExecutionFake{}
	for _, kind := range []string{"vm_ssh_command", dd.VMTaskKindDeploy, dd.VMTaskKindProbe} {
		_, err := repo.CreateExecutionTask(ctx, dd.ExecutionTask{ID: kind, TaskKind: kind, ApplicationID: "app", ApplicationEnvironmentID: "binding"})
		require.NoError(t, err)
		_, err = s.CancelExecutionTask(ctx, actor, kind, dd.ExecutionTaskActionInput{})
		require.ErrorIs(t, err, apperrors.ErrUnsupportedOperation)
		_, err = s.RetryExecutionTask(ctx, actor, kind, dd.ExecutionTaskActionInput{})
		require.ErrorIs(t, err, apperrors.ErrUnsupportedOperation)
	}
}

func TestVMApprovalRequiresFrozenTargetDirectoryCommandsAndHosts(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		change func(*dd.DeliveryPlan, *sohaapi.VMDeliveryConfiguration, *dd.VMDeployInput)
	}{
		{name: "matching approval"},
		{name: "missing command revision", change: func(_ *dd.DeliveryPlan, _ *sohaapi.VMDeliveryConfiguration, input *dd.VMDeployInput) {
			input.ExpectedCommandRevision = 0
		}},
		{name: "wrong target", change: func(plan *dd.DeliveryPlan, _ *sohaapi.VMDeliveryConfiguration, _ *dd.VMDeployInput) {
			plan.TargetID = "other"
		}},
		{name: "changed directory", change: func(_ *dd.DeliveryPlan, cfg *sohaapi.VMDeliveryConfiguration, _ *dd.VMDeployInput) {
			cfg.DeployDir = "/opt/soha/other"
		}},
		{name: "changed command at same revision", change: func(_ *dd.DeliveryPlan, cfg *sohaapi.VMDeliveryConfiguration, _ *dd.VMDeployInput) {
			cfg.ReloadCommand = "systemctl reload changed"
		}},
		{name: "changed host set", change: func(_ *dd.DeliveryPlan, cfg *sohaapi.VMDeliveryConfiguration, _ *dd.VMDeployInput) {
			cfg.VMIDs = append(cfg.VMIDs, "vm2")
		}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
				VMIDs: []string{"vm1"}, TransportMode: "vm_agent", ReloadCommand: "true",
			}, &sohaapi.DeliveryFloorPolicy{RequireApproval: true})
			catalogReader, ok := s.catalog.(stubCatalogReader)
			require.True(t, ok)
			target := catalogReader.bindings[0].Targets[0]
			plan := dd.DeliveryPlan{ID: "plan", ApplicationID: "app", ApplicationEnvironmentID: "binding", TargetID: target.ID,
				ReleaseBundleID: "bundle", Action: dd.ApplicationDeliveryActionDeploy, RequiresApproval: true,
				Impact: map[string]any{"approval": []any{map[string]any{"status": "approved", "actorId": "reviewer"}}},
			}
			snapshot, err := packageTargetSnapshot(target)
			require.NoError(t, err)
			plan.Impact["preflightSnapshots"] = []packagePreflightSnapshot{snapshot}
			if scenario.change != nil {
				scenario.change(&plan, target.VM, &input)
			}
			repo.plans = []dd.DeliveryPlan{plan}
			s.SetVMRunnerIdentityReader(vmTestRunners("vm1", "vm2"))
			dep, err := s.CreateVMDeployment(t.Context(), deliveryActionPrincipal(), input)
			if scenario.change != nil {
				require.ErrorIs(t, err, apperrors.ErrConflict)
				require.Empty(t, repo.hosts)
				return
			}
			require.NoError(t, err)
			require.Equal(t, plan.ID, dep.DeliveryPlanID)
		})
	}
}

func TestVMDeploymentWithCustomCommandsRequiresExpectedRevision(t *testing.T) {
	s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{
		VMIDs: []string{"vm1"}, TransportMode: "vm_agent", UnpackCommand: "true",
	}, nil)
	s.SetVMRunnerIdentityReader(vmTestRunners("vm1"))
	input.ExpectedCommandRevision = 0
	_, err := s.CreateVMDeployment(t.Context(), deliveryActionPrincipal(), input)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Empty(t, repo.hosts)
}

func TestVMRecoveryRejectsDirectoryCommandAndObservedReleaseDrift(t *testing.T) {
	for _, kind := range []string{"retry", "rollback"} {
		for _, drift := range []string{"directory", "commands", "newer release"} {
			t.Run(kind+"/"+drift, func(t *testing.T) {
				ctx, actor := t.Context(), deliveryActionPrincipal()
				s, repo, input := vmDeployFixture(sohaapi.VMDeliveryConfiguration{VMIDs: []string{"vm1"}, TransportMode: "vm_agent"}, nil)
				s.SetVMRunnerIdentityReader(vmTestRunners("vm1"))
				dep, err := s.CreateVMDeployment(ctx, actor, input)
				require.NoError(t, err)
				task, err := repo.GetExecutionTask(ctx, dep.Hosts[0].ExecutionTaskID)
				require.NoError(t, err)
				task.Status, task.Result = "failed", map[string]any{"targetEffectiveStatus": "unchanged"}
				if kind == "rollback" {
					task.Status, task.Result = "completed", map[string]any{
						"targetEffectiveStatus": "switched", "observedReleaseDigest": vmFixtureDigest, "verificationStatus": "passed",
					}
				}
				require.NoError(t, s.RecordExecutionTaskResult(ctx, task))
				catalogReader, ok := s.catalog.(stubCatalogReader)
				require.True(t, ok)
				cfg := catalogReader.bindings[0].Targets[0].VM
				switch drift {
				case "directory":
					cfg.DeployDir = "/opt/soha/changed"
				case "commands":
					cfg.ReloadCommand = "systemctl reload changed"
				case "newer release":
					repo.hosts["newer"] = dd.VMHostExecution{
						ID: "newer", VMID: "vm1", DeploymentID: "newer", ApplicationEnvironmentID: "binding", TargetID: "target",
						ExecutionStatus: dd.VMExecCompleted, TargetEffectiveStatus: dd.VMEffectiveSwitched, ObservedReleaseDigest: vmPreviousDigest,
						UpdatedAt: time.Now().Add(time.Second),
					}
				}
				if kind == "retry" {
					_, err = s.RetryFailedVMDeployment(ctx, actor, dep.ID, dd.VMRetryFailedInput{})
				} else {
					_, err = s.CreateVMRollbackDeployment(ctx, actor, dep.ID, dd.VMRollbackInput{ReleaseBundleID: "previous"})
				}
				require.ErrorIs(t, err, apperrors.ErrConflict)
				require.Len(t, repo.deps, 1)
				require.Len(t, repo.order, 1)
			})
		}
	}
}

func TestVMReceiptsFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name string
		task dd.ExecutionTask
		want string
	}{
		{"timed out despite partial switch details", dd.ExecutionTask{Status: "callback_timeout", Result: map[string]any{"targetEffectiveStatus": "switched"}}, dd.VMExecUnknown},
		{"canceled after start without proof", dd.ExecutionTask{Status: "canceled", AttemptCount: 1}, dd.VMExecUnknown},
		{"canceled before claim", dd.ExecutionTask{Status: "canceled"}, dd.VMExecCanceled},
		{"wrong observed digest", dd.ExecutionTask{Status: "completed", Result: map[string]any{"targetEffectiveStatus": "switched", "observedReleaseDigest": vmPreviousDigest}}, dd.VMExecUnknown},
		{"pre-switch failure", dd.ExecutionTask{Status: "failed", Result: map[string]any{"targetEffectiveStatus": "unchanged", "verificationStatus": "failed"}}, dd.VMExecFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := dd.VMHostExecution{TargetReleaseDigest: vmFixtureDigest}
			applyVMAgentReceipt(&host, tc.task, false)
			require.Equal(t, tc.want, host.ExecutionStatus)
		})
	}
	host := dd.VMHostExecution{TargetReleaseDigest: vmFixtureDigest}
	applyVMSSHReceipt(&host, vmTerminalSSH("succeeded", "SOHA_VM_SWITCHED="+vmFixtureDigest+"\nSOHA_VM_SWITCHED="+vmPreviousDigest), false)
	require.Equal(t, dd.VMEffectiveUnknown, host.TargetEffectiveStatus)
}

func TestVMProbeFailurePreservesObservedSwitch(t *testing.T) {
	host := dd.VMHostExecution{TargetReleaseDigest: vmFixtureDigest}
	applyVMProbe(&host, vmFixtureDigest, dd.VMVerifyFailed, "health check failed")
	require.Equal(t, dd.VMExecFailed, host.ExecutionStatus)
	require.Equal(t, dd.VMEffectiveSwitched, host.TargetEffectiveStatus)
	require.Equal(t, dd.VMVerifyFailed, host.VerificationStatus)
	require.Equal(t, vmFixtureDigest, host.ObservedReleaseDigest)
	require.NotNil(t, host.FinishedAt)
}

func TestVMSSHScriptsQuoteInputsAndParseAsShell(t *testing.T) {
	check := &sohaapi.VMHealthCheckSpec{Kind: "command", Command: "printf '%s' \"quoted\""}
	snapshot := vmDeploymentSnapshot{
		File: dd.BundlePackageFile{Path: "package.zip", SHA256: vmFixtureDigest}, ReleaseDirName: "bundle-aaaaaaaaaaaa",
		PreSwitchCommands: []string{"printf '%s' \"staged\""}, ReloadCommand: "systemctl reload 'unit'", HealthCheck: check,
	}
	dir := "/opt/soha/example"
	for _, script := range []string{buildVMSSHDeployScript(dir, "https://example.com/?signature=a'b&query=c", snapshot), buildVMSSHProbeScript(dir, check)} {
		require.LessOrEqual(t, len(script), vmSSHCommandLimit)
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-n")
		cmd.Stdin = strings.NewReader(script)
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, string(output))
	}
}
