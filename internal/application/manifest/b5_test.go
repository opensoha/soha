package manifest

import (
	"context"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	"github.com/stretchr/testify/require"
)

type b5FloorReader struct {
	floor sohaapi.DeliveryFloorPolicy
}

func (f b5FloorReader) EffectiveFloorPolicyForBinding(context.Context, string) (sohaapi.DeliveryFloorPolicy, error) {
	return f.floor, nil
}

type b5DeclarativeRepo struct {
	DeclarativeRepository
	binding      domainmanifest.EnvironmentBinding
	deployment   domainmanifest.Deployment
	statusWrites []domainmanifest.DeploymentStatus
	createdTasks []domaindelivery.ExecutionTask
}

func (r *b5DeclarativeRepo) GetBinding(context.Context, string) (domainmanifest.EnvironmentBinding, error) {
	return r.binding, nil
}
func (r *b5DeclarativeRepo) GetDeployment(context.Context, string) (domainmanifest.Deployment, error) {
	return r.deployment, nil
}
func (r *b5DeclarativeRepo) UpdateDeploymentStatus(_ context.Context, _ string, _ int64, status domainmanifest.DeploymentStatus) error {
	r.statusWrites = append(r.statusWrites, status)
	r.deployment.Status = status
	return nil
}
func (r *b5DeclarativeRepo) CreateOperationTask(_ context.Context, _ domainmanifest.OperationRun, task domaindelivery.ExecutionTask) (string, bool, error) {
	r.createdTasks = append(r.createdTasks, task)
	return task.ID, true, nil
}

type b5Renderer struct{}

func (b5Renderer) Render(_ context.Context, _ domainmanifest.Package, _ domainmanifest.EnvironmentBinding, _ []domainmanifest.File, rev int) (domainmanifest.RenderResult, error) {
	return domainmanifest.RenderResult{Revision: rev, RenderedDigest: "d1"}, nil
}

func TestB5DeclarativeCRDValidationAndAutoRepair(t *testing.T) {
	// From-scratch declarative CRD accepts clean CR without root resource metadata.
	target := domaincatalog.ReleaseTarget{
		ID: "crd-t", WorkloadKind: "CustomResource", WorkloadName: "my-db",
		ClusterID: "c1", Namespace: "payments", Metadata: map[string]any{"apiVersion": "data.example.com/v1", "kind": "Database"},
	}
	goodDoc := domainmanifest.RenderedDocument{
		Path: "db.yaml", APIVersion: "data.example.com/v1", Kind: "Database", Namespace: "payments", Name: "my-db",
		Content: `{"apiVersion":"data.example.com/v1","kind":"Database","metadata":{"name":"my-db","namespace":"payments"},"spec":{"size":1}}`,
	}
	require.NoError(t, validateDeclarativeCRDDocuments(target, []domainmanifest.RenderedDocument{goodDoc}))

	badDoc := goodDoc
	badDoc.Content = `{"apiVersion":"data.example.com/v1","kind":"Database","metadata":{"name":"my-db","namespace":"payments"},"spec":{"size":1},"status":{"phase":"Ready"}}`
	require.Error(t, validateDeclarativeCRDDocuments(target, []domainmanifest.RenderedDocument{badDoc}))

	// Policy-gated auto-repair: queues repair when floor does not require approval.
	svc, _, _, _ := newSnapshotTestService()
	repo := &b5DeclarativeRepo{
		DeclarativeRepository: svc.repository,
		binding: domainmanifest.EnvironmentBinding{
			ID: "binding-1", PackageID: "package", ApplicationEnvironmentID: "payments-dev",
			ClusterID: "dev-1", Namespace: "payments", DriftPolicy: domainmanifest.DriftPolicyRepair,
			DeletionPolicy: domainmanifest.DeletionPolicyDeleteManaged, Enabled: true,
		},
		deployment: domainmanifest.Deployment{
			ID: "dep-1", PackageID: "package", BindingID: "binding-1", Generation: 2,
			Spec: domainmanifest.DeploymentSpec{
				DesiredRevision: 1, ReconcilePolicy: domainmanifest.ReconcilePolicyContinuous,
				DriftPolicy: domainmanifest.DriftPolicyRepair, DeletionPolicy: domainmanifest.DeletionPolicyDeleteManaged,
			},
		},
	}
	svc.repository = repo
	svc.renderer = b5Renderer{}
	svc.floorPolicies = b5FloorReader{floor: sohaapi.DeliveryFloorPolicy{RequireApproval: false}}
	payload := domainmanifest.TaskPayload{Action: domainmanifest.TaskActionObserve, Generation: 2}
	status := applyObservedDriftState(domainmanifest.DeploymentStatus{}, domainmanifest.DriftPolicyRepair, 2, "obs-1", time.Now().UTC())
	queued := svc.maybeQueueAutoRepair(t.Context(), repo.deployment, payload, &status, "obs-1", time.Now().UTC())
	require.True(t, queued)
	require.Len(t, repo.createdTasks, 1)
	require.Equal(t, domainmanifest.TaskKindRepair, repo.createdTasks[0].TaskKind)
	require.Equal(t, domainmanifest.DeploymentPhaseReconciling, repo.deployment.Status.Phase)

	// Floor policy requiring approval blocks automatic repair.
	repo.createdTasks = nil
	svc.floorPolicies = b5FloorReader{floor: sohaapi.DeliveryFloorPolicy{RequireApproval: true}}
	status = applyObservedDriftState(domainmanifest.DeploymentStatus{}, domainmanifest.DriftPolicyRepair, 2, "obs-2", time.Now().UTC())
	queued = svc.maybeQueueAutoRepair(t.Context(), repo.deployment, payload, &status, "obs-2", time.Now().UTC())
	require.False(t, queued)
	require.Empty(t, repo.createdTasks)
	require.Equal(t, domainmanifest.DeploymentPhaseWaitingApproval, status.Phase)

	// Floor policy requiring preflight or required test plans also blocks automatic repair.
	svc.floorPolicies = b5FloorReader{floor: sohaapi.DeliveryFloorPolicy{RequirePreflight: true}}
	status = applyObservedDriftState(domainmanifest.DeploymentStatus{}, domainmanifest.DriftPolicyRepair, 2, "obs-2b", time.Now().UTC())
	require.False(t, svc.maybeQueueAutoRepair(t.Context(), repo.deployment, payload, &status, "obs-2b", time.Now().UTC()))
	require.Empty(t, repo.createdTasks)

	svc.floorPolicies = b5FloorReader{floor: sohaapi.DeliveryFloorPolicy{RequiredTestPlanIDs: []string{"tp-1"}}}
	status = applyObservedDriftState(domainmanifest.DeploymentStatus{}, domainmanifest.DriftPolicyRepair, 2, "obs-2c", time.Now().UTC())
	require.False(t, svc.maybeQueueAutoRepair(t.Context(), repo.deployment, payload, &status, "obs-2c", time.Now().UTC()))
	require.Empty(t, repo.createdTasks)

	// Prior AutoRepairFailed prevents infinite loop.
	svc.floorPolicies = b5FloorReader{floor: sohaapi.DeliveryFloorPolicy{RequireApproval: false}}
	status.Conditions = append(status.Conditions, domainmanifest.Condition{Type: "Synced", Status: "false", Reason: "AutoRepairFailed", ObservedGeneration: 2})
	queued = svc.maybeQueueAutoRepair(t.Context(), repo.deployment, payload, &status, "obs-3", time.Now().UTC())
	require.False(t, queued)
	require.Empty(t, repo.createdTasks)
}
