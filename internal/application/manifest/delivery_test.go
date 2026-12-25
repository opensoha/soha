package manifest

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type snapshotRepository struct {
	DeclarativeRepository
	ManifestTaskRuntime
	base          *testRepository
	binding       domainmanifest.EnvironmentBinding
	deployment    domainmanifest.Deployment
	tasks         map[string]domaindelivery.ExecutionTask
	operations    map[string]domainmanifest.OperationRun
	target        domaincatalog.ReleaseTarget
	scopeRevision string
	contextError  error
	planError     error
	keys          map[string]string
	setCount      int
	queueError    error
	history       bool
}

func (r *snapshotRepository) HasTargetWriteHistory(context.Context, string, string, []string, string, string) (bool, error) {
	return r.history, nil
}

func (r *snapshotRepository) GetBinding(context.Context, string) (domainmanifest.EnvironmentBinding, error) {
	return r.binding, nil
}
func (r *snapshotRepository) ListBindings(context.Context, string) ([]domainmanifest.EnvironmentBinding, error) {
	return []domainmanifest.EnvironmentBinding{r.binding}, nil
}
func (r *snapshotRepository) GetSource(context.Context, string) (domainmanifest.Source, error) {
	return r.base.source, nil
}
func (r *snapshotRepository) GetRevisionSourceCommit(context.Context, string, int) (string, error) {
	return "commit-a", nil
}
func (r *snapshotRepository) GetDeploymentByBinding(context.Context, string) (domainmanifest.Deployment, error) {
	if r.deployment.ID == "" {
		return domainmanifest.Deployment{}, apperrors.ErrNotFound
	}
	return r.deployment, nil
}
func (r *snapshotRepository) SetDesiredRevision(_ context.Context, next domainmanifest.Deployment, expected int64) (domainmanifest.Deployment, error) {
	if r.deployment.Generation != expected {
		return domainmanifest.Deployment{}, apperrors.ErrConflict
	}
	r.setCount++
	next.Generation = expected + 1
	r.deployment = next
	return next, nil
}
func (r *snapshotRepository) CreateOperationTask(_ context.Context, run domainmanifest.OperationRun, task domaindelivery.ExecutionTask) (string, bool, error) {
	if r.queueError != nil {
		return "", false, r.queueError
	}
	if id, ok := r.keys[run.IdempotencyKey]; ok {
		return id, false, nil
	}
	r.keys[run.IdempotencyKey] = task.ID
	r.tasks[task.ID] = task
	r.operations[task.ID] = run
	return task.ID, true, nil
}

func (r *snapshotRepository) GetOperationTask(_ context.Context, id string) (domainmanifest.OperationRun, error) {
	operation, ok := r.operations[id]
	if !ok {
		return operation, apperrors.ErrNotFound
	}
	return operation, nil
}

func (r *snapshotRepository) GetDeployment(_ context.Context, id string) (domainmanifest.Deployment, error) {
	if id == "" || r.deployment.ID != id {
		return domainmanifest.Deployment{}, apperrors.ErrNotFound
	}
	return r.deployment, nil
}

func (r *snapshotRepository) CurrentManifestDeliveryContext(_ context.Context, _ domainidentity.Principal, _, _, id string) (domainmanifest.DeliveryContext, error) {
	if r.contextError != nil {
		return domainmanifest.DeliveryContext{}, r.contextError
	}
	if id != r.target.ID {
		return domainmanifest.DeliveryContext{}, apperrors.ErrConflict
	}
	revision, err := r.target.ConfigurationRevision()
	scope := r.scopeRevision
	if scope == "" {
		scope = strings.Repeat("a", 64)
	}
	return domainmanifest.DeliveryContext{Version: 1, TargetID: id, TargetRevision: revision, ScopeRevision: scope}, err
}

func (r *snapshotRepository) GetExecutingDeliveryPlan(_ context.Context, _ domainidentity.Principal, id string) (domaindelivery.DeliveryPlan, error) {
	if r.planError != nil {
		return domaindelivery.DeliveryPlan{}, r.planError
	}
	snapshot := r.deployment.Spec.DeliverySnapshot
	if snapshot == nil || snapshot.DeliveryPlanID != id {
		return domaindelivery.DeliveryPlan{}, apperrors.ErrConflict
	}
	return domaindelivery.DeliveryPlan{ID: id, ApplicationID: r.base.item.ApplicationID, ApplicationEnvironmentID: r.binding.ApplicationEnvironmentID, Action: domaindelivery.ApplicationDeliveryActionDeploy, Status: "confirmed", RequiresApproval: true, Impact: map[string]any{"approval": []any{map[string]any{"status": "approved"}}}, ManifestSnapshots: []domainmanifest.DeliverySnapshot{*snapshot}}, nil
}

func (r *snapshotRepository) GetConfirmedDeliveryPlan(ctx context.Context, p domainidentity.Principal, id string) (domaindelivery.DeliveryPlan, error) {
	return r.GetExecutingDeliveryPlan(ctx, p, id)
}

func (r *snapshotRepository) GetConfirmedDeliveryObservationPlan(ctx context.Context, p domainidentity.Principal, id string) (domaindelivery.DeliveryPlan, error) {
	return r.GetExecutingDeliveryPlan(ctx, p, id)
}

func (r *snapshotRepository) GetExecutionTask(ctx context.Context, _ domainidentity.Principal, id string) (domaindelivery.ExecutionTask, error) {
	return r.GetExecutionTaskInternal(ctx, id)
}
func (r *snapshotRepository) GetExecutionTaskInternal(_ context.Context, id string) (domaindelivery.ExecutionTask, error) {
	return r.tasks[id], nil
}

type snapshotRenderer struct{ calls int }

func (r *snapshotRenderer) Render(_ context.Context, item domainmanifest.Package, binding domainmanifest.EnvironmentBinding, files []domainmanifest.File, revision int) (domainmanifest.RenderResult, error) {
	r.calls++
	digest, err := domainmanifest.RenderInputDigest(item.Renderer, binding, files)
	return domainmanifest.RenderResult{PackageID: item.ID, BindingID: binding.ID, Revision: revision, InputDigest: digest, RendererVersion: "test/v1", RenderedDigest: "rendered",
		Documents: []domainmanifest.RenderedDocument{{APIVersion: "v1", Kind: "ConfigMap", Namespace: binding.Namespace, Name: "settings", Content: `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"settings","namespace":"payments"}}`, ContentDigest: "content"}}}, err
}

func newSnapshotTestService() (*DeclarativeService, *snapshotRepository, *snapshotRenderer, domaincatalog.ReleaseTarget) {
	base := &testRepository{item: domainmanifest.Package{ID: "package", ApplicationID: "payments", Renderer: domainmanifest.RendererRaw, CurrentRevision: 1, UpdatedAt: time.Now().UTC()}, revisions: []domainmanifest.Revision{{Version: 1, Digest: "revision", Files: []domainmanifest.File{{Path: "config.yaml", Content: "fixed"}}}}}
	repo := &snapshotRepository{base: base, binding: domainmanifest.EnvironmentBinding{ID: "manifest-binding", PackageID: "package", ApplicationEnvironmentID: "payments-dev", ClusterID: "dev-1", Namespace: "payments", Enabled: true, Version: 1}, tasks: map[string]domaindelivery.ExecutionTask{}, keys: map[string]string{}, operations: map[string]domainmanifest.OperationRun{}}
	repo.target = domaincatalog.ReleaseTarget{ID: "target", ApplicationEnvironmentID: repo.binding.ApplicationEnvironmentID, ExecutorKind: "manifest_ssa", ConfigRef: repo.binding.ID, ClusterID: repo.binding.ClusterID, Namespace: repo.binding.Namespace, Enabled: true}
	renderer := &snapshotRenderer{}
	service := NewDeclarative(newTestService(base, testAuthorizer{}), repo, DeclarativeRuntimeDependencies{Renderer: renderer, Tasks: repo, Delivery: repo})
	return service, repo, renderer, repo.target
}

func approveSnapshotPreflight(repo *snapshotRepository, snapshot domainmanifest.DeliverySnapshot) {
	task := repo.tasks[snapshot.PreflightTaskID]
	task.Status = "completed"
	task.Result = structMap(domainmanifest.TaskResult{Preflight: &domainmanifest.PreflightResult{InitializationPlanID: initializationPlan(&snapshot), Ready: true, RenderedDigest: snapshot.RenderedDigest}})
	repo.tasks[task.ID] = task
}

func TestDeliverySnapshotPreflightApplyRetryAndObservationUseSameDocuments(t *testing.T) {
	service, repo, renderer, target := newSnapshotTestService()
	ctx := context.Background()
	snapshot, err := service.CreateDeliverySnapshot(ctx, testPrincipal(), "payments", "payments-dev", target, 0, "plan", domainmanifest.DeliveryArtifacts{})
	requireSnapshotTestNoError(t, err)
	if snapshot.SourceCommit != "commit-a" || snapshot.Revision != 1 || repo.setCount != 0 || len(repo.tasks) != 1 {
		t.Fatalf("unexpected snapshot: %#v", snapshot)
	}
	if err := service.ValidateDeliverySnapshot(ctx, testPrincipal(), snapshot); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("pending preflight accepted: %v", err)
	}
	approveSnapshotPreflight(repo, snapshot)
	repo.queueError = errors.New("queue unavailable")
	if _, _, err := service.ApplyDeliverySnapshot(ctx, testPrincipal(), snapshot); err == nil {
		t.Fatal("queue failure ignored")
	}
	repo.queueError = nil
	deployment, task, err := service.ApplyDeliverySnapshot(ctx, testPrincipal(), snapshot)
	requireSnapshotTestNoError(t, err)
	payload, _ := decodeTaskPayload(task.Payload)
	preflight, _ := decodeTaskPayload(repo.tasks[snapshot.PreflightTaskID].Payload)
	if repo.setCount != 1 || renderer.calls != 1 || !reflect.DeepEqual(payload.Documents, preflight.Documents) || payload.RenderedDigest != preflight.RenderedDigest || payload.FieldManager != preflight.FieldManager {
		t.Fatalf("snapshot changed or selected twice: %#v", payload)
	}
	_, repeated, err := service.ApplyDeliverySnapshot(ctx, testPrincipal(), snapshot)
	requireSnapshotTestNoError(t, err)
	if repeated.ID != task.ID || len(repo.tasks) != 2 {
		t.Fatalf("retry duplicated task: %s %v", repeated.ID, err)
	}
	repo.binding.Overlay = map[string]string{"changed": "after approval"}
	rendered, err := service.renderDeployment(ctx, repo.base.item, repo.binding, deployment)
	if err != nil || renderer.calls != 1 || !reflect.DeepEqual(rendered.Documents, snapshot.Documents) {
		t.Fatalf("observation re-rendered: %v", err)
	}
	if err := service.promoteRevision(ctx, repo.base.item, 2, "sync"); err != nil || repo.setCount != 1 {
		t.Fatalf("Git promotion overwrote planned deployment: %v", err)
	}
	if _, err := service.SetDesiredRevision(ctx, testPrincipal(), repo.binding.ID, domainmanifest.DesiredRevisionInput{DesiredRevision: 1, ExpectedGeneration: 1}); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("legacy writer accepted: %v", err)
	}
}

func TestDeliverySnapshotRejectsChangedInputAndFailedPreflight(t *testing.T) {
	for name, change := range map[string]func(*snapshotRepository){
		"binding-version": func(r *snapshotRepository) { r.binding.Version++ },
		"namespace":       func(r *snapshotRepository) { r.binding.Namespace = "outside" },
		"package":         func(r *snapshotRepository) { r.base.item.UpdatedAt = r.base.item.UpdatedAt.Add(time.Second) },
		"files":           func(r *snapshotRepository) { r.base.revisions[0].Files[0].Content = "changed" },
		"generation":      func(r *snapshotRepository) { r.deployment = domainmanifest.Deployment{ID: "other", Generation: 3} },
		"preflight": func(r *snapshotRepository) {
			for id, task := range r.tasks {
				task.Status = "failed"
				r.tasks[id] = task
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			service, repo, _, target := newSnapshotTestService()
			snapshot, err := service.CreateDeliverySnapshot(context.Background(), testPrincipal(), "payments", "payments-dev", target, 1, "plan", domainmanifest.DeliveryArtifacts{})
			requireSnapshotTestNoError(t, err)
			approveSnapshotPreflight(repo, snapshot)
			change(repo)
			if _, _, err := service.ApplyDeliverySnapshot(context.Background(), testPrincipal(), snapshot); !errors.Is(err, apperrors.ErrConflict) || repo.setCount != 0 {
				t.Fatalf("changed plan applied: %v", err)
			}
		})
	}
}

func requireSnapshotTestNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplyDeliveryRollbackReanchorsGeneration(t *testing.T) {
	service, repo, _, target := newSnapshotTestService()
	snapshot, err := service.CreateDeliverySnapshot(context.Background(), testPrincipal(), "payments", "payments-dev", target, 1, "plan-old", domainmanifest.DeliveryArtifacts{})
	requireSnapshotTestNoError(t, err)
	approveSnapshotPreflight(repo, snapshot)

	// Simulate newer deploys advancing the live deployment generation past snapshot.ExpectedGeneration.
	repo.deployment = domainmanifest.Deployment{ID: "dep-1", PackageID: repo.base.item.ID, BindingID: repo.binding.ID, Generation: 5}
	if _, _, err := service.ApplyDeliverySnapshot(context.Background(), testPrincipal(), snapshot); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expected stale forward apply to conflict, got %v", err)
	}

	deployment, task, err := service.ApplyDeliveryRollback(context.Background(), testPrincipal(), snapshot)
	requireSnapshotTestNoError(t, err)
	if deployment.Generation != 6 || task.ID == "" {
		t.Fatalf("expected rollback to advance generation from 5 to 6, got gen=%d task=%q", deployment.Generation, task.ID)
	}
	// Idempotent retry must not bump generation a second time.
	deploymentRetry, taskRetry, err := service.ApplyDeliveryRollback(context.Background(), testPrincipal(), snapshot)
	requireSnapshotTestNoError(t, err)
	if deploymentRetry.Generation != 6 || taskRetry.ID != task.ID {
		t.Fatalf("expected idempotent retry gen=6 task=%s, got gen=%d task=%s", task.ID, deploymentRetry.Generation, taskRetry.ID)
	}
}
