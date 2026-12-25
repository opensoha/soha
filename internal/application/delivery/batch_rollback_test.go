package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"github.com/stretchr/testify/require"
)

type batchRollbackRepo struct {
	batchRuntimeRepository
	plans   map[string]domaindelivery.DeliveryPlan
	bundles map[string]domaindelivery.ReleaseBundle
}

func (r *batchRollbackRepo) CreateDeliveryPlan(ctx context.Context, input domaindelivery.DeliveryPlanInput, user string) (domaindelivery.DeliveryPlan, error) {
	if r.plans == nil {
		r.plans = map[string]domaindelivery.DeliveryPlan{}
	}
	plan := domaindelivery.DeliveryPlan{
		ID:                       input.ID,
		Source:                   input.Source,
		ApplicationID:            input.ApplicationID,
		ApplicationEnvironmentID: input.ApplicationEnvironmentID,
		Action:                   input.Action,
		TargetIDs:                input.TargetIDs,
		ReleaseBundleID:          input.ReleaseBundleID,
		HelmSnapshots:            input.HelmSnapshots,
		HelmPreparedCiphertext:   input.HelmPreparedCiphertext,
		RequiresApproval:         input.RequiresApproval,
		Status:                   domaindelivery.DeliveryPlanStatusDraft,
		CreatedBy:                user,
	}
	r.plans[plan.ID] = plan
	r.plan = plan
	return plan, nil
}

func (r *batchRollbackRepo) CreateDeliveryPlanWithServiceReferenceImpact(ctx context.Context, input domaindelivery.DeliveryPlanInput, user string, snapshot domaindelivery.ServiceReferencePlanImpact) (domaindelivery.DeliveryPlan, error) {
	plan, err := r.CreateDeliveryPlan(ctx, input, user)
	if err != nil {
		return plan, err
	}
	r.saveReferenceSnapshot(plan, snapshot)
	return plan, nil
}

func (r *batchRollbackRepo) GetDeliveryPlan(_ context.Context, id string) (domaindelivery.DeliveryPlan, error) {
	if p, ok := r.plans[id]; ok {
		return p, nil
	}
	if r.plan.ID == id && id != "" {
		return r.plan, nil
	}
	return domaindelivery.DeliveryPlan{}, apperrors.ErrNotFound
}

func (r *batchRollbackRepo) UpdateDeliveryPlan(_ context.Context, plan domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlan, error) {
	if r.plans == nil {
		r.plans = map[string]domaindelivery.DeliveryPlan{}
	}
	r.plans[plan.ID] = plan
	r.plan = plan
	return plan, nil
}

func (r *batchRollbackRepo) ListReleaseBundles(_ context.Context, _ domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	items := make([]domaindelivery.ReleaseBundle, 0, len(r.bundles))
	for _, b := range r.bundles {
		items = append(items, b)
	}
	return items, nil
}

func (r *batchRollbackRepo) ListDeliveryPlansByBundle(_ context.Context, bundleID string) ([]domaindelivery.DeliveryPlan, error) {
	var items []domaindelivery.DeliveryPlan
	for _, p := range r.plans {
		if p.ReleaseBundleID == bundleID {
			items = append(items, p)
		}
	}
	return items, nil
}

type batchRollbackDockerStub struct {
	batchDockerFixture
	rollbackCalls  int
	projectCalls   int
	canceledOpID   string
	canceledPlanID string
	ops            map[string]domaindocker.Operation
}

func (d *batchRollbackDockerStub) QueueDeliveryProject(_ context.Context, _ domainidentity.Principal, _ sohaapi.DockerDeliverySnapshot, _ string, _ string) (domaindocker.Operation, error) {
	d.projectCalls++
	return domaindocker.Operation{}, errors.New("unexpected QueueDeliveryProject during rollback")
}

func (d *batchRollbackDockerStub) QueueDeliveryRollback(_ context.Context, _ domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, _ string, _, idempotencyKey string) (domaindocker.Operation, error) {
	d.rollbackCalls++
	op := domaindocker.Operation{ID: "op-rb-" + idempotencyKey, Status: "queued", CreatedAt: time.Now().UTC(), Payload: map[string]any{"deliveryPlanId": snapshot.DeliveryPlanID}}
	if d.ops == nil {
		d.ops = map[string]domaindocker.Operation{}
	}
	d.ops[op.ID] = op
	return op, nil
}

func (d *batchRollbackDockerStub) GetOperation(_ context.Context, _ domainidentity.Principal, id string) (domaindocker.Operation, error) {
	if op, ok := d.ops[id]; ok {
		return op, nil
	}
	return domaindocker.Operation{}, apperrors.ErrNotFound
}

func (d *batchRollbackDockerStub) CancelDeliveryProject(_ context.Context, operationID, planID, _ string) (domaindocker.Operation, error) {
	d.canceledOpID, d.canceledPlanID = operationID, planID
	return domaindocker.Operation{ID: operationID, Status: "canceled", Result: map[string]any{"cancellationAcknowledged": true}}, nil
}

type batchRollbackManifestStub struct {
	manifestDeliveryStub
	rollbackCalls int
	applyCalls    int
}

func (m *batchRollbackManifestStub) ApplyDeliverySnapshot(_ context.Context, _ domainidentity.Principal, _ domainmanifest.DeliverySnapshot) (domainmanifest.Deployment, domaindelivery.ExecutionTask, error) {
	m.applyCalls++
	return domainmanifest.Deployment{}, domaindelivery.ExecutionTask{}, errors.New("expected ApplyDeliveryRollback")
}

func (m *batchRollbackManifestStub) ApplyDeliveryRollback(_ context.Context, _ domainidentity.Principal, snapshot domainmanifest.DeliverySnapshot) (domainmanifest.Deployment, domaindelivery.ExecutionTask, error) {
	m.rollbackCalls++
	return domainmanifest.Deployment{ID: "dep-rb"}, domaindelivery.ExecutionTask{ID: "task-manifest-rb", Status: "queued", Payload: map[string]any{"deliveryPlanId": snapshot.DeliveryPlanID}}, nil
}

func TestBatchDockerRollbackUsesQueueDeliveryRollbackAndCancelsCleanly(t *testing.T) {
	now := time.Now().UTC()
	docker := &batchRollbackDockerStub{}
	repo := &batchRollbackRepo{
		batchRuntimeRepository: batchRuntimeRepository{tasks: map[string]domaindelivery.ExecutionTask{}},
		bundles:                map[string]domaindelivery.ReleaseBundle{"b1": {ID: "b1", ApplicationID: "app"}},
		plans: map[string]domaindelivery.DeliveryPlan{
			"p-prior": {
				ID: "p-prior", ApplicationID: "app", ApplicationEnvironmentID: "env", ReleaseBundleID: "b1",
				Status: domaindelivery.DeliveryPlanStatusConfirmed, ConfirmedAt: &now,
				DockerSnapshots: []sohaapi.DockerDeliverySnapshot{{
					DeliveryPlanID: "p-prior", TargetID: "t-docker", HostID: "host", ProjectID: "proj",
					ReleaseBundleID: "b1", ProjectDigest: "sha256:" + strings.Repeat("1", 64), RenderedDigest: "sha256:" + strings.Repeat("2", 64),
				}},
				DockerPrepared: map[string]string{"t-docker": "cipher-prior"},
			},
		},
	}
	svc := &Service{repository: repo, docker: docker}
	run := domainworkflow.Run{ID: "run-1", StopSummary: "abort"}
	node := domainworkflow.NodeRun{NodeID: "rb-1", TargetID: "t-1", Stage: "rollback"}
	snapshot := domainworkflow.DeliveryTargetSnapshot{
		Target:       domainworkflow.DeliveryTargetInput{ApplicationID: "app", ApplicationEnvironmentID: "env", ReleaseTargetID: "t-docker"},
		FrozenDocker: &domaindocker.PreparedDeliveryProject{HostID: "host", ProjectID: "proj"},
	}
	ctx := domainworkflow.WithNodeExecution(t.Context(), run, node)
	updated, err := svc.executeBatchDockerRollback(ctx, deliveryActionPrincipal(), snapshot, domainworkflow.NodeRun{DeliveryPlanID: "p-current"}, node)
	require.NoError(t, err)
	require.Equal(t, 1, docker.rollbackCalls)
	require.Equal(t, 0, docker.projectCalls)
	require.Equal(t, "p-prior", updated.DeliveryPlanID)
	require.NotEmpty(t, updated.DockerOperationID)

	// Cancel rollback uses persisted DockerOperationID + DeliveryPlanID.
	canceled, err := svc.cancelBatchDockerStage(t.Context(), run, updated)
	require.NoError(t, err)
	require.Equal(t, updated.DockerOperationID, docker.canceledOpID)
	require.Equal(t, "p-prior", docker.canceledPlanID)
	require.Equal(t, "canceled", canceled.Status)

	// Cancel before dispatch returns canceled cleanly without calling Docker.
	beforeDispatch, err := svc.cancelBatchDockerStage(t.Context(), run, node)
	require.NoError(t, err)
	require.Equal(t, "canceled", beforeDispatch.Status)
}

func TestBatchManifestRollbackPrefersApplyDeliveryRollback(t *testing.T) {
	manifest := &batchRollbackManifestStub{}
	repo := &batchRollbackRepo{
		batchRuntimeRepository: batchRuntimeRepository{tasks: map[string]domaindelivery.ExecutionTask{
			"prior-task": {ID: "prior-task", ApplicationID: "app", ApplicationEnvironmentID: "env", TaskKind: "manifest_apply", Status: "completed", Payload: map[string]any{"deliveryPlanId": "p-prior"}},
		}},
		plans: map[string]domaindelivery.DeliveryPlan{
			"p-prior": {
				ID: "p-prior", ApplicationID: "app", ApplicationEnvironmentID: "env",
				ManifestSnapshots: []domainmanifest.DeliverySnapshot{{DeliveryPlanID: "p-prior", TargetID: "t-manifest"}},
			},
		},
	}
	svc := &Service{repository: repo, manifestDelivery: manifest}
	run := domainworkflow.Run{ID: "run-1"}
	node := domainworkflow.NodeRun{NodeID: "rb-m", TargetID: "t-1", Stage: "rollback"}
	snapshot := domainworkflow.DeliveryTargetSnapshot{
		Target:         domainworkflow.DeliveryTargetInput{ApplicationID: "app", ApplicationEnvironmentID: "env", ReleaseTargetID: "t-manifest"},
		FrozenManifest: &domainmanifest.DeliveryConfiguration{},
	}
	ctx := domainworkflow.WithNodeExecution(t.Context(), run, node)
	updated, err := svc.executeBatchManifestRollback(ctx, deliveryActionPrincipal(), snapshot, domainworkflow.NodeRun{DeliveryPlanID: "p-current"}, node)
	require.NoError(t, err)
	require.Equal(t, 1, manifest.rollbackCalls)
	require.Equal(t, 0, manifest.applyCalls)
	require.Equal(t, "task-manifest-rb", updated.ExecutionTaskID)
}

func TestBatchHelmRollbackPersistsPlanAndPassesAdmission(t *testing.T) {
	key, err := keyring.NewKey("k1", strings.Repeat("k", 32), time.Now(), nil)
	require.NoError(t, err)
	ring, err := keyring.New(key, nil)
	require.NoError(t, err)
	histSnap := sohaapi.HelmDeliverySnapshot{
		DeliveryPlanID: "p-hist", ApplicationID: "app", ApplicationEnvironmentID: "env", ServiceID: "svc", ServiceVersion: 1,
		TargetID: "t-helm", ClusterID: "c1", Namespace: "ns", ReleaseName: "rel",
		ReleaseBundleID: "", ConfigurationDigest: "sha256:" + strings.Repeat("a", 64),
		Chart: "demo", ChartVersion: "1.0.0", ChartDigest: "sha256:" + strings.Repeat("b", 64),
		ValuesDigest: "sha256:" + strings.Repeat("c", 64), RenderedDigest: "sha256:" + strings.Repeat("d", 64),
		ExpectedRevision: 0, TimeoutSeconds: 60, Operation: sohaapi.HelmDeliverySnapshotOperationInstall,
	}
	prepared := helmPreparation{Payload: sohaapi.HelmExecutionTaskPayload{Action: sohaapi.Apply, Snapshot: histSnap, Prepared: &sohaapi.HelmPreparedRelease{ChartArchive: "YQ==", Values: sohaapi.TemplateParameterValues{}}}}
	encoded, err := json.Marshal(map[string]helmPreparation{"t-helm": prepared})
	require.NoError(t, err)
	cipher, err := secretcrypto.EncryptStringWithKeyring(ring, string(encoded))
	require.NoError(t, err)

	// Compute real target digest using a minimal catalog target.
	target := domaincatalog.ReleaseTarget{
		ID: "t-helm", ServiceID: "svc", Enabled: true, ClusterID: "c1", Namespace: "ns", ExecutorKind: "helm_sdk", TargetKind: "helm_release",
		Metadata: map[string]any{"serviceId": "svc"},
		Helm:     &sohaapi.HelmDeliveryConfiguration{ReleaseName: "rel", Source: sohaapi.DeploymentTemplateHelmSource{RepositoryURL: "https://charts.example", Chart: "demo", Version: "1.0.0"}},
	}
	catalog := stubCatalogReader{
		envs:     []domaincatalog.Environment{{ID: "env-cat", Enabled: true}},
		bindings: []domaincatalog.ApplicationEnvironment{{ID: "env", ApplicationID: "app", EnvironmentID: "env-cat", Targets: []domaincatalog.ReleaseTarget{target}}},
	}
	appReader := stubApplicationReader{
		app:      domainapp.App{ID: "app", Name: "app"},
		services: []domainapp.Service{{ID: "svc", ApplicationID: "app", Key: "svc", Name: "svc", Version: 1, Enabled: true}},
	}
	repo := &batchRollbackRepo{
		batchRuntimeRepository: batchRuntimeRepository{
			bundle: domaindelivery.ReleaseBundle{ID: "b1", ApplicationID: "app", Status: "ready"},
			tasks: map[string]domaindelivery.ExecutionTask{
				"hist-apply": {
					ID: "hist-apply", ApplicationID: "app", ApplicationEnvironmentID: "env",
					QueueKey: "helm:c1:ns:rel", TaskKind: "helm_apply", Status: "completed",
					Payload: map[string]any{"helm": sohaapi.HelmExecutionTaskPayload{Action: sohaapi.Apply, Snapshot: histSnap}},
					Result:  map[string]any{"helm": sohaapi.HelmExecutionTaskResult{Stopped: true, Ready: true, Status: "deployed", Revision: 1, RenderedDigest: histSnap.RenderedDigest}},
				},
			},
		},
		plans: map[string]domaindelivery.DeliveryPlan{
			"p-hist": {
				ID: "p-hist", ApplicationID: "app", ApplicationEnvironmentID: "env",
				HelmSnapshots: []sohaapi.HelmDeliverySnapshot{histSnap}, HelmPreparedCiphertext: cipher,
			},
		},
	}
	svc := &Service{
		applications: appReader,
		catalog:      catalog,
		repository:   repo,
		permissions:  deliveryActionPermissions(appaccess.PermDeliveryReleasesTrigger, appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryReleaseBundlesView),
	}
	svc.SetExecutionPrincipalReader(fixtureExecutionPrincipalReader{})
	svc.SetHelmDelivery(HelmDeliveryDependencies{Runtime: &helmRuntimeCheck{}, Keys: ring})
	// External callers cannot spoof delivery_batch_rollback.
	_, err = svc.CreateDeliveryPlan(t.Context(), deliveryActionPrincipal(), domaindelivery.DeliveryPlanInput{Source: "delivery_batch_rollback", ApplicationID: "app", ApplicationEnvironmentID: "env", Action: domaindelivery.ApplicationDeliveryActionDeploy})
	require.ErrorIs(t, err, apperrors.ErrConflict)

	// Recompute exact ConfigurationDigest so validateHelmSnapshot passes end-to-end.
	digest, err := svc.deliveryConfigurationDigest(t.Context(), deliveryActionPrincipal(), appReader.services[0], catalog.bindings[0], nil, &target)
	require.NoError(t, err)
	histSnap.ConfigurationDigest = digest
	prepared.Payload.Snapshot = histSnap
	encoded, _ = json.Marshal(map[string]helmPreparation{"t-helm": prepared})
	cipher, _ = secretcrypto.EncryptStringWithKeyring(ring, string(encoded))
	pHist := repo.plans["p-hist"]
	pHist.HelmSnapshots = []sohaapi.HelmDeliverySnapshot{histSnap}
	pHist.HelmPreparedCiphertext = cipher
	repo.plans["p-hist"] = pHist
	tApply := repo.tasks["hist-apply"]
	tApply.Payload = map[string]any{"helm": sohaapi.HelmExecutionTaskPayload{Action: sohaapi.Apply, Snapshot: histSnap}}
	repo.tasks["hist-apply"] = tApply

	frozenSnap := histSnap
	frozenSnap.DeliveryPlanID = "freeze:ephemeral"
	frozenSnap.ExpectedRevision = 1
	run := domainworkflow.Run{ID: "run-helm"}
	node := domainworkflow.NodeRun{NodeID: "rb-helm", TargetID: "t-1", Stage: "rollback"}
	ctx := domainworkflow.WithNodeExecution(t.Context(), run, node)
	updated, err := svc.executeBatchHelmRollback(ctx, deliveryActionPrincipal(), domainworkflow.DeliveryTargetSnapshot{FrozenHelm: &frozenSnap}, node)
	require.NoError(t, err)
	require.NotEmpty(t, updated.DeliveryPlanID, "unexpected skip summary: %s", updated.Summary)
	require.NotEqual(t, "freeze:ephemeral", updated.DeliveryPlanID)
	plan, err := repo.GetDeliveryPlan(t.Context(), updated.DeliveryPlanID)
	require.NoError(t, err)
	require.Equal(t, "delivery_batch_rollback", plan.Source)
	require.Equal(t, domaindelivery.DeliveryPlanStatusConfirmed, plan.Status)
	task, err := repo.GetExecutionTask(t.Context(), updated.ExecutionTaskID)
	require.NoError(t, err)
	payload, err := decodeHelmPayload(task.Payload)
	require.NoError(t, err)
	require.Equal(t, plan.ID, payload.Snapshot.DeliveryPlanID)
	require.Equal(t, sohaapi.HelmDeliverySnapshotOperationRollback, payload.Snapshot.Operation)
	_, validatedPlan, err := svc.validateHelmTaskAdmission(t.Context(), task, payload)
	require.NoError(t, err)
	require.Equal(t, plan.ID, validatedPlan.ID)
}
