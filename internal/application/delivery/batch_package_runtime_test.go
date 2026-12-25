package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainalert "github.com/opensoha/soha/internal/domain/alert"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type batchPackageRepo struct {
	batchRuntimeRepository
	vmDeployments map[string]domaindelivery.VMDeployment
	vmHosts       map[string][]domaindelivery.VMHostExecution
	publications  map[string]domaindelivery.ChannelPublication
	plans         map[string]domaindelivery.DeliveryPlan
}

func newBatchPackageRepo(bundle domaindelivery.ReleaseBundle) *batchPackageRepo {
	tasks := map[string]domaindelivery.ExecutionTask{
		"build-task-1": {
			ID: "build-task-1", ApplicationID: bundle.ApplicationID, ApplicationEnvironmentID: bundle.ApplicationEnvironmentID,
			ReleaseBundleID: bundle.ID, TaskKind: "build", Status: "completed",
			Payload: map[string]any{"serviceId": "svc-ch", "buildSourceId": "src-1"},
			Result:  map[string]any{"manifestDigest": bundle.ManifestDigest},
		},
	}
	return &batchPackageRepo{
		batchRuntimeRepository: batchRuntimeRepository{
			tasks:  tasks,
			bundle: bundle,
		},
		vmDeployments: map[string]domaindelivery.VMDeployment{},
		vmHosts:       map[string][]domaindelivery.VMHostExecution{},
		publications:  map[string]domaindelivery.ChannelPublication{},
		plans:         map[string]domaindelivery.DeliveryPlan{},
	}
}

func (r *batchPackageRepo) CreateExecutionTask(ctx context.Context, task domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	if task.TaskKind == packagePreflightTaskKind && task.ID != "" {
		r.tasks[task.ID] = task
		return task, nil
	}
	return r.batchRuntimeRepository.CreateExecutionTask(ctx, task)
}

func (r *batchPackageRepo) CreateDeliveryPlanWithServiceReferenceImpact(ctx context.Context, input domaindelivery.DeliveryPlanInput, user string, snapshot domaindelivery.ServiceReferencePlanImpact) (domaindelivery.DeliveryPlan, error) {
	plan, err := r.batchRuntimeRepository.CreateDeliveryPlanWithServiceReferenceImpact(ctx, input, user, snapshot)
	if err != nil {
		return plan, err
	}
	r.plans[plan.ID] = plan
	return plan, nil
}

func (r *batchPackageRepo) CreateDeliveryPlan(ctx context.Context, input domaindelivery.DeliveryPlanInput, user string) (domaindelivery.DeliveryPlan, error) {
	plan, err := r.batchRuntimeRepository.CreateDeliveryPlan(ctx, input, user)
	if err != nil {
		return plan, err
	}
	r.plans[plan.ID] = plan
	return plan, nil
}

func (r *batchPackageRepo) GetDeliveryPlan(_ context.Context, id string) (domaindelivery.DeliveryPlan, error) {
	if plan, ok := r.plans[id]; ok {
		return plan, nil
	}
	return domaindelivery.DeliveryPlan{}, apperrors.ErrNotFound
}

func (r *batchPackageRepo) UpdateDeliveryPlan(_ context.Context, plan domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlan, error) {
	r.plans[plan.ID] = plan
	r.plan = plan
	return plan, nil
}

func (r *batchPackageRepo) ListDeliveryPlansByBundle(_ context.Context, bundleID string) ([]domaindelivery.DeliveryPlan, error) {
	var out []domaindelivery.DeliveryPlan
	for _, plan := range r.plans {
		if plan.ReleaseBundleID == bundleID {
			out = append(out, plan)
		}
	}
	return out, nil
}

func (r *batchPackageRepo) CreateVMDeployment(_ context.Context, dep domaindelivery.VMDeployment) (domaindelivery.VMDeployment, error) {
	r.vmDeployments[dep.ID] = dep
	return dep, nil
}

func (r *batchPackageRepo) GetVMDeployment(_ context.Context, id string) (domaindelivery.VMDeployment, error) {
	dep, ok := r.vmDeployments[id]
	if !ok {
		return dep, apperrors.ErrNotFound
	}
	return dep, nil
}

func (r *batchPackageRepo) UpdateVMDeployment(_ context.Context, dep domaindelivery.VMDeployment) (domaindelivery.VMDeployment, error) {
	r.vmDeployments[dep.ID] = dep
	return dep, nil
}

func (r *batchPackageRepo) ListVMDeployments(_ context.Context, _ domaindelivery.VMDeploymentFilter) ([]domaindelivery.VMDeployment, error) {
	var out []domaindelivery.VMDeployment
	for _, dep := range r.vmDeployments {
		out = append(out, dep)
	}
	return out, nil
}

func (r *batchPackageRepo) CreateVMHostExecutions(_ context.Context, hosts []domaindelivery.VMHostExecution) ([]domaindelivery.VMHostExecution, error) {
	for _, h := range hosts {
		r.vmHosts[h.DeploymentID] = append(r.vmHosts[h.DeploymentID], h)
	}
	return hosts, nil
}

func (r *batchPackageRepo) ListVMHostExecutions(_ context.Context, depID string) ([]domaindelivery.VMHostExecution, error) {
	return r.vmHosts[depID], nil
}

func (r *batchPackageRepo) UpdateVMHostExecution(_ context.Context, host domaindelivery.VMHostExecution) (domaindelivery.VMHostExecution, error) {
	hosts := r.vmHosts[host.DeploymentID]
	for i := range hosts {
		if hosts[i].ID == host.ID {
			hosts[i] = host
			break
		}
	}
	return host, nil
}

func (r *batchPackageRepo) ListLatestVMHostExecutionsByTarget(_ context.Context, _, _ string) ([]domaindelivery.VMHostExecution, error) {
	return nil, nil
}

func (r *batchPackageRepo) HasActiveVMHostLock(_ context.Context, _ string) (bool, error) {
	return false, nil
}

func (r *batchPackageRepo) GetVMHostExecutionByTaskID(_ context.Context, _ string) (domaindelivery.VMHostExecution, error) {
	return domaindelivery.VMHostExecution{}, apperrors.ErrNotFound
}

func (r *batchPackageRepo) CreateChannelPublication(_ context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	r.publications[pub.ID] = pub
	return pub, nil
}

func (r *batchPackageRepo) GetChannelPublication(_ context.Context, id string) (domaindelivery.ChannelPublication, error) {
	pub, ok := r.publications[id]
	if !ok {
		return pub, apperrors.ErrNotFound
	}
	return pub, nil
}

func (r *batchPackageRepo) UpdateChannelPublication(_ context.Context, pub domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error) {
	r.publications[pub.ID] = pub
	return pub, nil
}

func (r *batchPackageRepo) ListChannelPublications(_ context.Context, _ domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	var out []domaindelivery.ChannelPublication
	for _, pub := range r.publications {
		out = append(out, pub)
	}
	return out, nil
}

type fakeDeliveryNotifier struct {
	calls  []domainalert.WorkflowNotificationRequest
	result domainalert.WorkflowNotificationResult
	err    error
}

func (f *fakeDeliveryNotifier) DeliverWorkflowNotification(_ context.Context, req domainalert.WorkflowNotificationRequest) (domainalert.WorkflowNotificationResult, error) {
	f.calls = append(f.calls, req)
	return f.result, f.err
}

type batchPackageVMGateway struct{}

func (batchPackageVMGateway) InspectVMHost(_ context.Context, _ domainidentity.Principal, vmID string, _ int) (VMHostDescriptor, error) {
	return VMHostDescriptor{VMID: vmID, VMName: vmID, HostAddress: "10.0.0.10", Status: "running", SSHReady: true, SSHBindingRevision: 1}, nil
}
func (batchPackageVMGateway) RunVMSSHCommand(context.Context, domainidentity.Principal, string, sohaapi.VirtualMachineSSHCommandInput) (sohaapi.VirtualMachineSSHCommand, error) {
	return sohaapi.VirtualMachineSSHCommand{ID: "cmd-1", Status: "queued"}, nil
}
func (batchPackageVMGateway) GetVMSSHCommand(context.Context, domainidentity.Principal, string) (sohaapi.VirtualMachineSSHCommand, error) {
	return sohaapi.VirtualMachineSSHCommand{ID: "cmd-1", Status: "completed"}, nil
}
func (batchPackageVMGateway) CancelVMSSHCommand(context.Context, domainidentity.Principal, string) (sohaapi.VirtualMachineSSHCommand, error) {
	return sohaapi.VirtualMachineSSHCommand{ID: "cmd-1", Status: "canceled"}, nil
}

func batchPackageBundle() domaindelivery.ReleaseBundle {
	sum := sha256.Sum256([]byte("pkg"))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	files := []domaindelivery.BundlePackageFile{{
		ArtifactID: "art-1", Path: "dist/app.tar.gz", StorageKey: "artifacts/app.tar.gz",
		SHA256: digest, SizeBytes: 3, Platform: "linux", Arch: "amd64",
	}}
	manifestDigest := domaindelivery.ComputeManifestDigest(files)
	return domaindelivery.ReleaseBundle{
		ID: "bundle-pkg", ApplicationID: "app", ApplicationEnvironmentID: "env", Status: "ready",
		Version: "1.0.0", ArtifactKind: domaindelivery.ArtifactKindFileArtifact,
		ArtifactDigest: manifestDigest, ManifestDigest: manifestDigest, PackageFiles: files,
	}
}

func TestFreezeAndExecuteMixedVMAndChannelBatchTargets(t *testing.T) {
	bundle := batchPackageBundle()
	repo := newBatchPackageRepo(bundle)
	vmTarget := domaincatalog.ReleaseTarget{
		ID: "t-vm", ServiceID: "svc-vm", Enabled: true, TargetKind: "vm_host", ExecutorKind: vmPackageExecutor,
		VM: &sohaapi.VMDeliveryConfiguration{
			DeployDir: "/opt/soha/app", TransportMode: sohaapi.VMDeliveryConfigurationTransportModeSSHRelay,
			VMIDs: []string{"vm-1"}, ArtifactFilePath: "dist/app.tar.gz",
		},
	}
	chTarget := domaincatalog.ReleaseTarget{
		ID: "t-ch", ServiceID: "svc-ch", Enabled: true, TargetKind: "artifact_channel", ExecutorKind: artifactPublishExecutor,
		ArtifactPublish: &sohaapi.ArtifactPublishConfiguration{
			ChannelKind: sohaapi.ArtifactPublishConfigurationChannelKindSohaSoftwareLibrary,
			ChannelKey:  "stable", SoftwareID: "desktop",
		},
	}
	apps := stubApplicationReader{
		app: domainapp.App{ID: "app", Name: "Demo", Key: "demo"},
		services: []domainapp.Service{
			{ID: "svc-vm", ApplicationID: "app", Name: "VM Service", Version: 1, BuildSourceID: "src-1"},
			{ID: "svc-ch", ApplicationID: "app", Name: "Channel Service", Version: 1, BuildSourceID: "src-1"},
		},
	}
	catalog := stubCatalogReader{
		envs:     []domaincatalog.Environment{{ID: "env-cat", Key: "staging", Enabled: true}},
		bindings: []domaincatalog.ApplicationEnvironment{{ID: "env", ApplicationID: "app", EnvironmentID: "env-cat", EnvironmentKey: "staging", Targets: []domaincatalog.ReleaseTarget{vmTarget, chTarget}}},
	}
	perms := deliveryActionPermissions(
		appaccess.PermDeliveryApplicationsView,
		appaccess.PermDeliveryApplicationEnvView,
		appaccess.PermDeliveryReleaseBundlesView,
		appaccess.PermDeliveryReleasesTrigger,
		appaccess.PermVirtualizationVMsConnect,
	)
	service := New(apps, catalog, stubBuildReader{}, stubWorkflowReader{}, stubReleaseReader{}, repo, nil, nil, perms)
	service.SetVMHostExecutionGateway(batchPackageVMGateway{})
	var deletedPackages []string
	service.SetChannelSoftwarePublisher(channelSoftwarePublishDeleteStub{
		publish: func(_ context.Context, _ domainidentity.Principal, _ ChannelSoftwareUploadRequest, _ io.Reader) (ChannelSoftwareUploadReceipt, error) {
			return ChannelSoftwareUploadReceipt{PackageID: "sw-1", DownloadPath: "/dl/sw-1", SHA256: bundle.PackageFiles[0].SHA256}, nil
		},
		del: func(_ context.Context, _ domainidentity.Principal, id string) error {
			deletedPackages = append(deletedPackages, id)
			return nil
		},
	})
	service.SetArtifactObjectStorage(channelObjectOpenFunc(func(context.Context, string, string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("pkg")), nil
	}))
	principal := deliveryActionPrincipal()

	// 1. Freeze both VM and Channel targets inside the same batch definition.
	vmSnap, err := service.FreezeDeliveryTarget(t.Context(), principal, domainworkflow.DeliveryTargetInput{
		ID: "vm1", ApplicationID: "app", ServiceID: "svc-vm", ApplicationEnvironmentID: "env", ReleaseTargetID: "t-vm",
		Action: "deploy", ReleaseBundleID: bundle.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, vmSnap.FrozenReleaseTarget)
	require.Equal(t, []string{"vm:t-vm:vm-1"}, vmSnap.ResourceKeys())

	chSnap, err := service.FreezeDeliveryTarget(t.Context(), principal, domainworkflow.DeliveryTargetInput{
		ID: "ch1", ApplicationID: "app", ServiceID: "svc-ch", ApplicationEnvironmentID: "env", ReleaseTargetID: "t-ch",
		Action: "deploy", ReleaseBundleID: bundle.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, chSnap.FrozenReleaseTarget)
	require.Equal(t, []string{"channel:t-ch:soha_software_library:stable"}, chSnap.ResourceKeys())

	// 2. Plan, publish, and rollback the channel target via DeliveryBatch stages.
	run := domainworkflow.Run{ID: "run-1", Scope: domainworkflow.ScopeDeliveryBatch}
	batch := domainworkflow.DeliveryBatch{ID: "batch-1", RootRunID: run.ID, Targets: []domainworkflow.DeliveryTargetSnapshot{vmSnap, chSnap}}

	planNode := domainworkflow.NodeRun{NodeID: "ch1:plan", TargetID: "ch1", Stage: "plan", Status: "running"}
	planCtx := domainworkflow.WithNodeExecution(t.Context(), run, planNode)
	planNode, err = service.ExecuteDeliveryStage(planCtx, principal, run, batch, planNode)
	require.NoError(t, err)
	require.Equal(t, "completed", planNode.Status, planNode.Summary)
	require.NotEmpty(t, planNode.DeliveryPlanID)
	run.NodeRuns = append(run.NodeRuns, planNode)

	publishNode := domainworkflow.NodeRun{NodeID: "ch1:publish", TargetID: "ch1", Stage: "publish", Status: "running"}
	publishCtx := domainworkflow.WithNodeExecution(t.Context(), run, publishNode)
	publishNode, err = service.ExecuteDeliveryStage(publishCtx, principal, run, batch, publishNode)
	require.NoError(t, err)
	require.Equal(t, "completed", publishNode.Status, publishNode.Summary)
	require.NotEmpty(t, publishNode.ChannelPublicationID)
	run.NodeRuns = append(run.NodeRuns, publishNode)

	rollbackNode := domainworkflow.NodeRun{NodeID: "ch1:rollback", TargetID: "ch1", Stage: "rollback", Status: "running"}
	rollbackCtx := domainworkflow.WithNodeExecution(t.Context(), run, rollbackNode)
	rollbackNode, err = service.ExecuteDeliveryStage(rollbackCtx, principal, run, batch, rollbackNode)
	require.NoError(t, err)
	require.Equal(t, "completed", rollbackNode.Status, rollbackNode.Summary)
	require.Equal(t, []string{"sw-1"}, deletedPackages)
	run.NodeRuns = append(run.NodeRuns, rollbackNode)

	// 3. Test assessment matches published channel target.
	assess, err := service.AssessDeliveryTarget(t.Context(), principal, run, chSnap, sohaapi.DeliveryBatchAssessmentInput{BatchID: batch.ID, TargetID: "ch1"})
	require.NoError(t, err)
	// After rollback withdrawal, publication is withdrawn so verdict is unsatisfied.
	require.Equal(t, sohaapi.DeliveryBatchAssessmentVerdict("unsatisfied"), assess.Verdict)

	assertBatchRollbackNotification(t, service, principal, run, batch)
	assertBatchVMLifecycle(t, service, repo, principal, run, batch)
}

func assertBatchRollbackNotification(t *testing.T, service *Service, principal domainidentity.Principal, run domainworkflow.Run, batch domainworkflow.DeliveryBatch) {
	t.Helper()
	notifier := &fakeDeliveryNotifier{result: domainalert.WorkflowNotificationResult{DeliveredCount: 1, Summary: "delivered"}}
	service.SetDeliveryNotifier(notifier)
	notifyNode := domainworkflow.NodeRun{NodeID: "ch1:notify", TargetID: "ch1", Stage: "notify", Status: "running"}
	notifyCtx := domainworkflow.WithNodeExecution(t.Context(), run, notifyNode)
	notifyNode, err := service.ExecuteDeliveryStage(notifyCtx, principal, run, batch, notifyNode)
	require.NoError(t, err)
	require.Equal(t, "completed", notifyNode.Status)
	require.Len(t, notifier.calls, 1)
	require.Equal(t, "rolled_back", notifier.calls[0].Labels["outcome"])

	onFailure := false
	batch.Definition.Notification = &sohaapi.DeliveryNotificationConfig{OnFailure: &onFailure}
	notifyNode, err = service.ExecuteDeliveryStage(notifyCtx, principal, run, batch, notifyNode)
	require.NoError(t, err)
	require.Equal(t, "skipped", notifyNode.Status)

	// Fail closed when notifier is nil.
	service.SetDeliveryNotifier(nil)
	batch.Definition.Notification = nil
	notifyNode, err = service.ExecuteDeliveryStage(notifyCtx, principal, run, batch, notifyNode)
	require.NoError(t, err)
	require.Equal(t, "failed", notifyNode.Status)

}

func assertBatchVMLifecycle(t *testing.T, service *Service, repo *batchPackageRepo, principal domainidentity.Principal, run domainworkflow.Run, batch domainworkflow.DeliveryBatch) {
	t.Helper()
	vmPlanNode := domainworkflow.NodeRun{NodeID: "vm1:plan", TargetID: "vm1", Stage: "plan", Status: "running"}
	vmPlanCtx := domainworkflow.WithNodeExecution(t.Context(), run, vmPlanNode)
	vmPlanNode, err := service.ExecuteDeliveryStage(vmPlanCtx, principal, run, batch, vmPlanNode)
	require.NoError(t, err)
	require.Equal(t, "completed", vmPlanNode.Status, vmPlanNode.Summary)
	run.NodeRuns = append(run.NodeRuns, vmPlanNode)

	now := time.Now().UTC()
	vmDeployNode := domainworkflow.NodeRun{NodeID: "vm1:deploy", TargetID: "vm1", Stage: "deploy", Status: "running"}
	vmDeployCtx := domainworkflow.WithNodeExecution(t.Context(), run, vmDeployNode)
	vmCap, _ := domainworkflow.NodeExecutionFrom(vmDeployCtx)
	vmDepID := vmCap.ResourceID("vm_deployment")
	repo.vmDeployments[vmDepID] = domaindelivery.VMDeployment{
		ID: vmDepID, ApplicationID: "app", ApplicationEnvironmentID: "env", TargetID: "t-vm", Status: domaindelivery.VMDeployStatusCompleted, FinishedAt: &now,
	}
	repo.vmHosts[vmDepID] = []domaindelivery.VMHostExecution{{
		ID: "h1", DeploymentID: vmDepID, VMID: "vm-1", ExecutionStatus: domaindelivery.VMExecCompleted,
		TargetEffectiveStatus: domaindelivery.VMEffectiveSwitched, VerificationStatus: domaindelivery.VMVerifyPassed,
	}}
	vmDeployNode, err = service.ExecuteDeliveryStage(vmDeployCtx, principal, run, batch, vmDeployNode)
	require.NoError(t, err)
	require.Equal(t, "completed", vmDeployNode.Status, vmDeployNode.Summary)
	run.NodeRuns = append(run.NodeRuns, vmDeployNode)

	vmHealthNode := domainworkflow.NodeRun{NodeID: "vm1:health", TargetID: "vm1", Stage: "health", Status: "running", StartedAt: now.Format(time.RFC3339)}
	vmHealthNode, err = service.ExecuteDeliveryStage(domainworkflow.WithNodeExecution(t.Context(), run, vmHealthNode), principal, run, batch, vmHealthNode)
	require.NoError(t, err)
	require.Equal(t, "completed", vmHealthNode.Status, vmHealthNode.Summary)
}
