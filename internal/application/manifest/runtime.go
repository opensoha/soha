package manifest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	resourceruntime "github.com/opensoha/soha/contracts/resource/runtime"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const manifestWorkerInterval = time.Second

type DeploymentActionResult struct {
	Deployment domainmanifest.Deployment
	Task       domaindelivery.ExecutionTask
}

func (s *DeclarativeService) Start(ctx context.Context) {
	if s == nil || s.tasks == nil {
		return
	}
	go s.workerLoop(ctx)
}

func (s *DeclarativeService) Render(ctx context.Context, principal domainidentity.Principal, packageID string, input domainmanifest.RenderInput) (domainmanifest.RenderResult, error) {
	if s.renderer == nil {
		return domainmanifest.RenderResult{}, fmt.Errorf("%w: manifest renderer is unavailable", apperrors.ErrInvalidArgument)
	}
	item, err := s.base.Get(ctx, principal, strings.TrimSpace(packageID))
	if err != nil {
		return domainmanifest.RenderResult{}, err
	}
	binding, err := s.repository.GetBinding(ctx, strings.TrimSpace(input.BindingID))
	if err != nil {
		return domainmanifest.RenderResult{}, err
	}
	if binding.PackageID != item.ID {
		return domainmanifest.RenderResult{}, fmt.Errorf("%w: binding does not belong to manifest package", apperrors.ErrInvalidArgument)
	}
	files, revision, err := s.filesForRevision(ctx, item, input.Revision)
	if err != nil {
		return domainmanifest.RenderResult{}, err
	}
	return s.renderer.Render(ctx, item, binding, files, revision)
}

func (s *DeclarativeService) Preflight(ctx context.Context, principal domainidentity.Principal, packageID string, input domainmanifest.PreflightInput) (domaindelivery.ExecutionTask, error) {
	if err := s.base.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "preflight")); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if input.ForceConflicts {
		if err := s.base.authorize(ctx, principal, appaccess.PermDeliveryManifestFieldsForce); err != nil {
			return domaindelivery.ExecutionTask{}, err
		}
	}
	rendered, err := s.Render(ctx, principal, packageID, domainmanifest.RenderInput{BindingID: input.BindingID, Revision: input.Revision})
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	binding, err := s.repository.GetBinding(ctx, input.BindingID)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	item, err := s.base.get(ctx, packageID)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if err := s.validateStatefulSetPreflight(ctx, principal, binding, rendered.Documents); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	generation := int64(rendered.Revision)
	if generation < 1 {
		generation = 1
	}
	payload := s.taskPayload(domainmanifest.TaskActionPreflight, item, binding, domainmanifest.Deployment{}, rendered, generation, input.ForceConflicts, principal.UserID)
	payload.IdempotencyKey = fmt.Sprintf("manifest:%s:%s:%d:%s:%t", item.ID, binding.ID, generation, rendered.RenderedDigest, input.ForceConflicts)
	return s.queueOperation(ctx, item, binding, domainmanifest.Deployment{}, payload, principal)
}

func (s *DeclarativeService) SetDesiredRevision(ctx context.Context, principal domainidentity.Principal, bindingID string, input domainmanifest.DesiredRevisionInput) (DeploymentActionResult, error) {
	if err := s.base.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "trigger")); err != nil {
		return DeploymentActionResult{}, err
	}
	binding, err := s.repository.GetBinding(ctx, strings.TrimSpace(bindingID))
	if err != nil {
		return DeploymentActionResult{}, err
	}
	if err := s.requireLegacyDeployment(ctx, principal, binding.ID); err != nil {
		return DeploymentActionResult{}, err
	}
	item, _, err := s.bindingPackage(ctx, principal, binding.PackageID, domainaccess.ActionTrigger)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	files, revision, err := s.filesForRevision(ctx, item, input.DesiredRevision)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	rendered, err := s.renderer.Render(ctx, item, binding, files, revision)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	policy := strings.TrimSpace(input.ReconcilePolicy)
	if policy != domainmanifest.ReconcilePolicyManual && policy != domainmanifest.ReconcilePolicyContinuous {
		return DeploymentActionResult{}, fmt.Errorf("%w: unsupported reconcilePolicy", apperrors.ErrInvalidArgument)
	}
	now := time.Now().UTC()
	deployment := domainmanifest.Deployment{
		ID: uuid.NewString(), PackageID: item.ID, BindingID: binding.ID,
		Spec:      domainmanifest.DeploymentSpec{DesiredRevision: revision, DesiredDigest: rendered.RenderedDigest, ReconcilePolicy: policy, DriftPolicy: binding.DriftPolicy, DeletionPolicy: binding.DeletionPolicy},
		Status:    domainmanifest.DeploymentStatus{Phase: domainmanifest.DeploymentPhasePending, Conditions: []domainmanifest.Condition{}, Inventory: []domainmanifest.ResourceInventory{}},
		CreatedAt: now, UpdatedAt: now,
	}
	deployment, err = s.repository.SetDesiredRevision(ctx, deployment, input.ExpectedGeneration)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	payload := s.taskPayload(domainmanifest.TaskActionApply, item, binding, deployment, rendered, deployment.Generation, false, principal.UserID)
	payload.IdempotencyKey = operationKey(deployment, domainmanifest.TaskActionApply)
	task, err := s.queueOperation(ctx, item, binding, deployment, payload, principal)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	s.base.record(ctx, principal, "delivery.manifest.desired-revision.update", item, fmt.Sprintf("selected manifest revision v%d for %s", revision, binding.EnvironmentKey))
	return DeploymentActionResult{Deployment: deployment, Task: task}, nil
}

func (s *DeclarativeService) Reconcile(ctx context.Context, principal domainidentity.Principal, deploymentID, action string, input domainmanifest.ActionInput) (DeploymentActionResult, error) {
	permission := appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "trigger")
	switch action {
	case domainmanifest.TaskActionRepair:
		permission = appaccess.PermDeliveryManifestDriftRepair
	case domainmanifest.TaskActionAdopt:
		permission = appaccess.PermDeliveryManifestDriftAdopt
	}
	if err := s.base.authorize(ctx, principal, permission); err != nil {
		return DeploymentActionResult{}, err
	}
	if input.ForceConflicts {
		if err := s.base.authorize(ctx, principal, appaccess.PermDeliveryManifestFieldsForce); err != nil {
			return DeploymentActionResult{}, err
		}
	}
	deployment, item, binding, rendered, err := s.actionContext(ctx, principal, deploymentID, input.ExpectedGeneration)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	if deployment.Spec.DeliverySnapshot != nil && action != domainmanifest.TaskActionObserve {
		return DeploymentActionResult{}, fmt.Errorf("%w: this deployment is governed by application delivery plans", apperrors.ErrConflict)
	}
	if action == domainmanifest.TaskActionApply || action == domainmanifest.TaskActionRepair {
		if err := s.requireLegacyMigration(ctx, principal, item.ID); err != nil {
			return DeploymentActionResult{}, err
		}
	}
	payload := s.taskPayload(action, item, binding, deployment, rendered, deployment.Generation, input.ForceConflicts, principal.UserID)
	payload.IdempotencyKey = operationKey(deployment, action)
	task, err := s.queueOperation(ctx, item, binding, deployment, payload, principal)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	s.base.record(ctx, principal, "delivery.manifest."+action, item, "queued manifest "+action)
	return DeploymentActionResult{Deployment: deployment, Task: task}, nil
}

func (s *DeclarativeService) DeleteDeployment(ctx context.Context, principal domainidentity.Principal, deploymentID string, input domainmanifest.ActionInput) (DeploymentActionResult, error) {
	if err := s.base.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "trigger")); err != nil {
		return DeploymentActionResult{}, err
	}
	deployment, item, binding, rendered, err := s.actionContext(ctx, principal, deploymentID, input.ExpectedGeneration)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	if deployment.Spec.DeliverySnapshot != nil && deployment.Spec.DeliverySnapshot.RootResource != nil {
		return DeploymentActionResult{}, fmt.Errorf("%w: imported root CRs cannot be deleted through manifest deployment deletion", apperrors.ErrConflict)
	}
	if err := s.requireLegacyMigration(ctx, principal, item.ID); err != nil {
		return DeploymentActionResult{}, err
	}
	if s.floorPolicies != nil {
		floor, err := s.floorPolicies.EffectiveFloorPolicyForBinding(ctx, binding.ApplicationEnvironmentID)
		if err != nil {
			return DeploymentActionResult{}, err
		}
		if floor.RequireApproval {
			return DeploymentActionResult{}, fmt.Errorf("%w: manifest deployment deletion requires approval by environment floor policy", apperrors.ErrConflict)
		}
	}
	payload := s.taskPayload(domainmanifest.TaskActionDelete, item, binding, deployment, rendered, deployment.Generation, false, principal.UserID)
	payload.IdempotencyKey = operationKey(deployment, domainmanifest.TaskActionDelete)
	task, err := s.queueOperation(ctx, item, binding, deployment, payload, principal)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	s.base.record(ctx, principal, "delivery.manifest.delete", item, "queued manifest resource deletion")
	return DeploymentActionResult{Deployment: deployment, Task: task}, nil
}

func (s *DeclarativeService) Rollback(ctx context.Context, principal domainidentity.Principal, deploymentID string, input domainmanifest.RollbackInput) (DeploymentActionResult, error) {
	if err := s.base.authorize(ctx, principal, appaccess.ManagedActionPermission(appaccess.PermDeliveryManifestDeploymentsManage, "trigger")); err != nil {
		return DeploymentActionResult{}, err
	}
	current, err := s.repository.GetDeployment(ctx, strings.TrimSpace(deploymentID))
	if err != nil {
		return DeploymentActionResult{}, err
	}
	if current.Generation != input.ExpectedGeneration {
		return DeploymentActionResult{}, fmt.Errorf("%w: manifest deployment generation changed", apperrors.ErrConflict)
	}
	if current.Spec.DeliverySnapshot != nil {
		return DeploymentActionResult{}, fmt.Errorf("%w: select the previous revision in an application delivery plan", apperrors.ErrConflict)
	}
	target := input.TargetRevision
	if target == 0 && input.UseLastKnownGood {
		target = current.Status.LastKnownGoodRevision
	}
	if target < 1 {
		return DeploymentActionResult{}, fmt.Errorf("%w: rollback target revision is unavailable", apperrors.ErrInvalidArgument)
	}
	binding, err := s.repository.GetBinding(ctx, current.BindingID)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	item, _, err := s.bindingPackage(ctx, principal, current.PackageID, domainaccess.ActionTrigger)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	if err = s.requireLegacyMigration(ctx, principal, item.ID); err != nil {
		return DeploymentActionResult{}, err
	}
	files, revision, err := s.filesForRevision(ctx, item, target)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	rendered, err := s.renderer.Render(ctx, item, binding, files, revision)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	current.Spec.DesiredRevision = revision
	current.Spec.DesiredDigest = rendered.RenderedDigest
	current.UpdatedAt = time.Now().UTC()
	current, err = s.repository.SetDesiredRevision(ctx, current, input.ExpectedGeneration)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	payload := s.taskPayload(domainmanifest.TaskActionRollback, item, binding, current, rendered, current.Generation, false, principal.UserID)
	payload.IdempotencyKey = operationKey(current, domainmanifest.TaskActionRollback)
	task, err := s.queueOperation(ctx, item, binding, current, payload, principal)
	if err != nil {
		return DeploymentActionResult{}, err
	}
	s.base.record(ctx, principal, "delivery.manifest.rollback", item, fmt.Sprintf("queued rollback to manifest revision v%d", revision))
	return DeploymentActionResult{Deployment: current, Task: task}, nil
}

func (s *DeclarativeService) actionContext(ctx context.Context, principal domainidentity.Principal, deploymentID string, expectedGeneration int64) (domainmanifest.Deployment, domainmanifest.Package, domainmanifest.EnvironmentBinding, domainmanifest.RenderResult, error) {
	deployment, err := s.repository.GetDeployment(ctx, strings.TrimSpace(deploymentID))
	if err != nil {
		return domainmanifest.Deployment{}, domainmanifest.Package{}, domainmanifest.EnvironmentBinding{}, domainmanifest.RenderResult{}, err
	}
	if expectedGeneration < 1 || deployment.Generation != expectedGeneration {
		return domainmanifest.Deployment{}, domainmanifest.Package{}, domainmanifest.EnvironmentBinding{}, domainmanifest.RenderResult{}, fmt.Errorf("%w: manifest deployment generation changed", apperrors.ErrConflict)
	}
	item, _, err := s.bindingPackage(ctx, principal, deployment.PackageID, domainaccess.ActionTrigger)
	if err != nil {
		return domainmanifest.Deployment{}, domainmanifest.Package{}, domainmanifest.EnvironmentBinding{}, domainmanifest.RenderResult{}, err
	}
	binding, err := s.repository.GetBinding(ctx, deployment.BindingID)
	if err != nil {
		return domainmanifest.Deployment{}, domainmanifest.Package{}, domainmanifest.EnvironmentBinding{}, domainmanifest.RenderResult{}, err
	}
	rendered, err := s.renderDeployment(ctx, item, binding, deployment)
	return deployment, item, binding, rendered, err
}

func (s *DeclarativeService) filesForRevision(ctx context.Context, item domainmanifest.Package, revision int) ([]domainmanifest.File, int, error) {
	if revision == 0 {
		return item.Files, 0, nil
	}
	revisions, err := s.base.repository.ListRevisions(ctx, item.ID)
	if err != nil {
		return nil, 0, err
	}
	for _, candidate := range revisions {
		if candidate.Version == revision {
			return candidate.Files, candidate.Version, nil
		}
	}
	return nil, 0, fmt.Errorf("%w: manifest revision v%d does not exist", apperrors.ErrNotFound, revision)
}

func (s *DeclarativeService) taskPayload(action string, item domainmanifest.Package, binding domainmanifest.EnvironmentBinding, deployment domainmanifest.Deployment, rendered domainmanifest.RenderResult, generation int64, force bool, actor string) domainmanifest.TaskPayload {
	fieldManager := "opensoha-delivery/v1"
	var gitOpsDocuments []domainmanifest.RenderedDocument
	if deployment.Spec.DeliverySnapshot != nil {
		fieldManager = "opensoha-manifest/" + binding.ID
		gitOpsDocuments = deployment.Spec.DeliverySnapshot.GitOpsDocuments
	}
	var rootResource *sohaapi.ManifestRootResource
	if deployment.Spec.DeliverySnapshot != nil {
		rootResource = deployment.Spec.DeliverySnapshot.RootResource
	}
	return domainmanifest.TaskPayload{
		InitializationPlanID: initializationPlan(deployment.Spec.DeliverySnapshot),
		RootResource:         rootResource,
		GitOpsDocuments:      gitOpsDocuments,
		Action:               action, PackageID: item.ID, BindingID: binding.ID, DeploymentID: deployment.ID,
		Generation: generation, Revision: rendered.Revision, RenderedDigest: rendered.RenderedDigest,
		ClusterID: binding.ClusterID, Namespace: binding.Namespace, FieldManager: fieldManager,
		DeletionPolicy: firstNonEmptyString(deployment.Spec.DeletionPolicy, binding.DeletionPolicy, domainmanifest.DeletionPolicyOrphan),
		ForceConflicts: force, Documents: rendered.Documents, Inventory: deployment.Status.Inventory, RequestedBy: actor,
	}
}

func (s *DeclarativeService) queueOperation(ctx context.Context, item domainmanifest.Package, binding domainmanifest.EnvironmentBinding, deployment domainmanifest.Deployment, payload domainmanifest.TaskPayload, principals ...domainidentity.Principal) (domaindelivery.ExecutionTask, error) {
	if s.tasks == nil {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: manifest task runtime is unavailable", apperrors.ErrInvalidArgument)
	}
	if err := s.prepareOperationContext(ctx, deployment, &payload); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if s.importedRoots != nil {
		if err := s.importedRoots.ValidateImportedManifestTargets(ctx, payload); err != nil {
			return domaindelivery.ExecutionTask{}, err
		}
	}
	provider, err := s.operationProvider(ctx, binding, payload)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	now := time.Now().UTC()
	taskID := "task:" + uuid.NewString()
	task := domaindelivery.ExecutionTask{
		ID: taskID, ApplicationID: item.ApplicationID, ApplicationEnvironmentID: binding.ApplicationEnvironmentID,
		TaskKind: taskKind(payload.Action), ProviderKind: provider, TargetKind: "manifest_deployment",
		Status: "queued", QueueKey: firstNonEmptyString(deployment.ID, binding.ID), LockKey: payload.IdempotencyKey,
		MaxRetries: 1, TimeoutSeconds: 300, CallbackToken: uuid.NewString(), Payload: structMap(payload), Result: map[string]any{},
		CreatedAt: now, UpdatedAt: now,
	}
	if len(principals) > 0 {
		task.SecretPrincipal = principals[0]
	}
	if domaindelivery.IsInitializationWrite(task) {
		task.MaxRetries = 0
	}
	if payload.Action == domainmanifest.TaskActionApply && hasRolloutDocuments(payload.Documents) {
		task.TimeoutSeconds = 24 * 60 * 60
	}
	if node, ok := domainworkflow.NodeExecutionFrom(ctx); ok {
		task.ID, task.Payload, task.MaxRetries = node.ResourceID("task"), node.Metadata(task.Payload), 0
	}
	run := domainmanifest.OperationRun{ID: uuid.NewString(), PackageID: item.ID, BindingID: binding.ID, DeploymentID: deployment.ID, Generation: payload.Generation, Action: payload.Action, IdempotencyKey: payload.IdempotencyKey, ExecutionTaskID: task.ID, CreatedAt: now}
	run.DeliveryContext = payload.DeliveryContext
	if domainmanifest.StagePreparedOperation(ctx, func(txctx context.Context) error {
		// This projection performs database policy reads only. Recheck the frozen
		// scope under the same transaction before exposing an otherwise stale preflight.
		if run.DeliveryContext != nil {
			if err := s.validateCurrentDeliveryContext(txctx, task.SecretPrincipal, task.ApplicationID, task.ApplicationEnvironmentID, *run.DeliveryContext); err != nil {
				return err
			}
		}
		existingID, _, err := s.repository.CreateOperationTask(txctx, run, task)
		if err != nil {
			return err
		}
		if existingID != task.ID {
			return fmt.Errorf("%w: prepared operation belongs to another task", apperrors.ErrConflict)
		}
		return nil
	}) {
		return task, nil
	}
	existingID, created, err := s.repository.CreateOperationTask(ctx, run, task)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if created {
		return task, nil
	}
	return s.tasks.GetExecutionTaskInternal(ctx, existingID)
}

func (s *DeclarativeService) operationProvider(ctx context.Context, binding domainmanifest.EnvironmentBinding, payload domainmanifest.TaskPayload) (string, error) {
	provider, err := s.rootTaskProvider(ctx, binding.ClusterID, payload.RootResource != nil)
	if err == nil && payload.InitializationPlanID != "" {
		provider, err = s.initializationProvider(ctx, binding.ClusterID)
	}
	if err != nil || payload.DeliveryContext == nil {
		return provider, err
	}
	if provider != domainmanifest.TaskProviderDirect && provider != domainmanifest.TaskProviderDirectInitialization {
		connection, err := s.base.loadCluster(ctx, binding.ClusterID)
		if err != nil {
			return "", err
		}
		if connection == nil || !slices.Contains(connection.Summary.Capabilities, domaindelivery.ManifestAdmissionCapability) {
			return "", fmt.Errorf("%w: upgrade the Agent for current Manifest Plan admission", apperrors.ErrUnsupportedOperation)
		}
	}
	return domaindelivery.ManifestAdmissionProviderPrefix + provider, nil
}

func (s *DeclarativeService) taskProvider(ctx context.Context, clusterID string) (string, error) {
	connection, err := s.base.loadCluster(ctx, clusterID)
	if err != nil {
		return "", err
	}
	if connection != nil && connection.Summary.ConnectionMode == domaincluster.ConnectionModeAgent {
		if !slices.Contains(connection.Summary.Capabilities, resourceruntime.ManifestAgentCapability) {
			return "", fmt.Errorf("%w: upgrade the Agent to support controller-aware manifest execution", apperrors.ErrUnsupportedOperation)
		}
		// Runner-based advertisements use RootCRAgentCapability for the standalone claim set, including manifest_agent_v3.
		if !slices.Contains(connection.Summary.Capabilities, resourceruntime.RootCRAgentCapability) {
			return "", fmt.Errorf("%w: the Agent manifest task runner is unavailable", apperrors.ErrUnsupportedOperation)
		}
		return resourceruntime.ManifestAgentProviderPrefix + strings.TrimSpace(clusterID), nil
	}
	return domainmanifest.TaskProviderDirect, nil
}

func (s *DeclarativeService) workerLoop(ctx context.Context) {
	ticker := time.NewTicker(manifestWorkerInterval)
	defer ticker.Stop()
	nextPoll := time.Now().UTC()
	nextObserve := time.Now().UTC()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !time.Now().UTC().Before(nextPoll) {
				s.pollGitSources(ctx)
				nextPoll = time.Now().UTC().Add(30 * time.Second)
			}
			if !time.Now().UTC().Before(nextObserve) {
				s.observeContinuousDeployments(ctx)
				nextObserve = time.Now().UTC().Add(10 * time.Second)
			}
			task, err := s.tasks.ClaimExecutionTask(ctx, []string{domainmanifest.TaskProviderDirect, domainmanifest.TaskProviderDirectInitialization, domainmanifest.TaskProviderGit, domaindelivery.ManifestAdmissionProviderPrefix + domainmanifest.TaskProviderDirect, domaindelivery.ManifestAdmissionProviderPrefix + domainmanifest.TaskProviderDirectInitialization}, "soha-manifest-controller", "local")
			if err != nil {
				continue
			}
			s.executeLocalTask(ctx, task)
		}
	}
}

func (s *DeclarativeService) executeLocalTask(ctx context.Context, task domaindelivery.ExecutionTask) {
	timeout := task.TimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	if domaindelivery.RequiresManifestAdmission(task) && !task.ManifestAdmissionValidated {
		_, _ = s.tasks.RecordCallback(context.WithoutCancel(ctx), domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "failed", Payload: map[string]any{"error": "Manifest Plan admission was not confirmed"}})
		return
	}
	payload, err := decodeTaskPayload(task.Payload)
	if err != nil {
		_, _ = s.tasks.RecordCallback(context.WithoutCancel(ctx), domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "failed", Payload: map[string]any{"error": "invalid manifest task payload"}})
		return
	}
	current, callbackErr := s.tasks.RecordCallback(ctx, domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "running", Payload: map[string]any{"action": payload.Action, "generation": payload.Generation}})
	if callbackErr != nil || localManifestTaskStopped(current, task) {
		return
	}
	runtime := s.direct
	if task.ProviderKind == domainmanifest.TaskProviderGit {
		runtime = s.git
	}
	if runtime == nil {
		err = fmt.Errorf("manifest runtime provider is unavailable")
	}
	var result domainmanifest.TaskResult
	if err == nil {
		result, err = s.runLocalManifestTask(ctx, task, payload, runtime)
	}
	status := "completed"
	resultPayload := structMap(result)
	if err != nil {
		status = "failed"
		resultPayload["error"] = "manifest task execution failed"
	}
	if errors.Is(err, resourceruntime.ErrArgoStopUnconfirmed) {
		resultPayload["error"] = resourceruntime.ErrArgoStopUnconfirmed.Error()
	} else if errors.Is(err, resourceruntime.ErrRolloutStopUnconfirmed) {
		resultPayload["error"] = resourceruntime.ErrRolloutStopUnconfirmed.Error()
	} else if errors.Is(err, context.Canceled) {
		status = "canceled"
		resultPayload["error"] = "manifest execution canceled; some resources may already have been applied"
	} else if errors.Is(err, context.DeadlineExceeded) {
		status = "callback_timeout"
		resultPayload["error"] = "manifest execution timed out"
	}
	_, _ = s.tasks.RecordCallback(context.WithoutCancel(ctx), domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: status, Payload: resultPayload})
}

func (s *DeclarativeService) RecordExecutionTaskResult(ctx context.Context, task domaindelivery.ExecutionTask) error {
	if !strings.HasPrefix(task.TaskKind, "manifest_") {
		return nil
	}
	payload, err := decodeTaskPayload(task.Payload)
	if task.TaskKind == domainmanifest.TaskKindSync {
		return s.recordSyncTaskResult(ctx, task, payload, err)
	}
	if err != nil || payload.DeploymentID == "" {
		return nil
	}
	return s.recordDeploymentTaskResult(ctx, task, payload)
}

func (s *DeclarativeService) recordSyncTaskResult(ctx context.Context, task domaindelivery.ExecutionTask, payload domainmanifest.TaskPayload, decodeErr error) error {
	if decodeErr != nil {
		return nil
	}
	if err := s.repository.UpdateSyncTask(ctx, task, payload, decodeTaskResult(task.Result)); err != nil {
		return err
	}
	if task.Status == "completed" {
		return s.autoDeploySyncedRevision(ctx, payload, task.ID)
	}
	return nil
}

func (s *DeclarativeService) recordDeploymentTaskResult(ctx context.Context, task domaindelivery.ExecutionTask, payload domainmanifest.TaskPayload) error {
	deployment, err := s.repository.GetDeployment(ctx, payload.DeploymentID)
	if err != nil {
		return err
	}
	if ignoreDeploymentTaskResult(deployment, payload) {
		return nil
	}
	status := deployment.Status
	status.LastExecutionTaskID = task.ID
	now := time.Now().UTC()
	status.LastReconciledAt = &now
	if task.Status == "dispatching" || task.Status == "running" {
		status.Phase = domainmanifest.DeploymentPhaseReconciling
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Progressing", Status: "true", Reason: "TaskRunning", Message: "manifest task is running", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
		return s.updateStatusIgnoringStale(ctx, deployment.ID, payload.Generation, status)
	}
	result := decodeTaskResult(task.Result)
	if err := validateInitializationResult(task, payload, status, result); err != nil {
		return err
	}
	if task.Status != "completed" {
		status.Phase = domainmanifest.DeploymentPhaseDegraded
		status.LastErrorCode = "manifest_task_failed"
		status.LastErrorMessage = publicTaskError(task.Result)
		reason := "TaskFailed"
		if payload.Action == domainmanifest.TaskActionRepair && payload.RequestedBy == "system:manifest-controller" {
			reason = "AutoRepairFailed"
		}
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: conditionType(payload.Action), Status: "false", Reason: reason, Message: status.LastErrorMessage, ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
		return s.updateStatusIgnoringStale(ctx, deployment.ID, payload.Generation, status)
	}
	status.ObservedGeneration = payload.Generation
	status.LastErrorCode = ""
	status.LastErrorMessage = ""
	status.Inventory = result.Inventory
	status.Drift = result.Drift
	status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: conditionType(payload.Action), Status: "true", Reason: "TaskCompleted", Message: "manifest task completed", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: append([]string{task.ID}, result.EvidenceRefs...)})
	switch payload.Action {
	case domainmanifest.TaskActionApply, domainmanifest.TaskActionRepair, domainmanifest.TaskActionRollback:
		status.AppliedRevision = payload.Revision
		status.AppliedDigest = payload.RenderedDigest
		status.AppliedTemplate = appliedTemplateReference(deployment, payload, result)

		if inventoryHealthy(result.Inventory, payload.Documents, payload.GitOpsDocuments) {
			status.LastKnownGoodRevision = payload.Revision
			status.Phase = domainmanifest.DeploymentPhaseConverged
			status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Healthy", Status: "true", Reason: "ApplyObserved", Message: "managed resources were applied and observed", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
		} else {
			status.Phase = domainmanifest.DeploymentPhaseReconciling
			status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Healthy", Status: "false", Reason: "AwaitingHealth", Message: "managed resources were applied and are awaiting a healthy observation", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
		}
	case domainmanifest.TaskActionObserve:
		return s.recordDeploymentObservation(ctx, deployment, payload, result, status, task.ID, now)
	case domainmanifest.TaskActionAdopt:
		if len(result.AdoptedFiles) > 0 {
			if err := s.repository.ApplyAdoptedFiles(ctx, deployment.ID, payload.Generation, result.AdoptedFiles, payload.RequestedBy); err != nil {
				return err
			}
			status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Adopted", Status: "true", Reason: "LiveStateAdopted", Message: "live resource state captured into a draft revision", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
		}
		status.Phase = domainmanifest.DeploymentPhaseDrifted
	case domainmanifest.TaskActionDelete:
		status.Inventory = []domainmanifest.ResourceInventory{}
		status.Drift = nil
		status.Phase = domainmanifest.DeploymentPhaseDeleting
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Deleted", Status: "true", Reason: "ResourcesDeleted", Message: "managed resources deletion completed", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{task.ID}})
	}
	return s.updateStatusIgnoringStale(ctx, deployment.ID, payload.Generation, status)
}

func (s *DeclarativeService) recordDeploymentObservation(ctx context.Context, deployment domainmanifest.Deployment, payload domainmanifest.TaskPayload, result domainmanifest.TaskResult, status domainmanifest.DeploymentStatus, taskID string, now time.Time) error {
	if result.Drift != nil && result.Drift.Drifted {
		status = applyObservedDriftState(status, deployment.Spec.DriftPolicy, payload.Generation, taskID, now)
		if s.maybeQueueAutoRepair(ctx, deployment, payload, &status, taskID, now) {
			return nil
		}
	} else if !inventoryHealthy(result.Inventory, payload.Documents, payload.GitOpsDocuments) {
		status.Phase = domainmanifest.DeploymentPhaseReconciling
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Healthy", Status: "false", Reason: "AwaitingHealth", Message: "managed resources match the desired fields but are not healthy yet", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{taskID}})
	} else {
		status.LastKnownGoodRevision = payload.Revision
		status.Phase = domainmanifest.DeploymentPhaseConverged
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Healthy", Status: "true", Reason: "ObservedHealthy", Message: "managed resources are healthy", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{taskID}})
		if payload.InitializationPlanID != "" && status.AppliedDigest == payload.RenderedDigest && deployment.Spec.DeliverySnapshot != nil && deployment.Spec.DeliverySnapshot.TemplateInputs != nil {
			ref := deployment.Spec.DeliverySnapshot.TemplateInputs
			status.AppliedTemplate = &sohaapi.TemplateVersionReference{TemplateID: ref.TemplateID, TemplateVersion: ref.TemplateVersion, TemplateDigest: ref.TemplateDigest}
		}
		status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Drifted", Status: "false", Reason: "DesiredStateMatched", Message: "managed resource fields match the desired revision", ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{taskID}})
	}
	return s.updateStatusIgnoringStale(ctx, deployment.ID, payload.Generation, status)
}

func inventoryHealthy(items []domainmanifest.ResourceInventory, groups ...[]domainmanifest.RenderedDocument) bool {
	expected := map[string]string{}
	for _, documents := range groups {
		for _, document := range documents {
			expected[document.APIVersion+"/"+document.Kind+"/"+document.Namespace+"/"+document.Name] = document.ContentDigest
		}
	}
	if len(groups) > 0 && len(expected) != len(items) {
		return false
	}
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		if len(groups) > 0 {
			key := item.APIVersion + "/" + item.Kind + "/" + item.Namespace + "/" + item.Name
			digest, exists := expected[key]
			if !exists || digest == "" || item.DesiredObjectDigest != digest || item.UID == "" {
				return false
			}
			delete(expected, key)
		}
		if item.Health != "healthy" {
			return false
		}
	}
	return true
}

func applyObservedDriftState(status domainmanifest.DeploymentStatus, driftPolicy string, generation int64, taskID string, observedAt time.Time) domainmanifest.DeploymentStatus {
	status.Phase = domainmanifest.DeploymentPhaseDrifted
	reason := "ManagedFieldsChanged"
	message := "managed resource fields differ from the desired revision"
	if driftPolicy == domainmanifest.DriftPolicyRepair {
		status.Phase = domainmanifest.DeploymentPhaseWaitingApproval
		reason = "RepairApprovalRequired"
		message = "managed resource fields differ from the desired revision; an authorized repair must be confirmed"
	}
	status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{Type: "Drifted", Status: "true", Reason: reason, Message: message, ObservedGeneration: generation, LastTransitionAt: observedAt, EvidenceRefs: []string{taskID}})
	return status
}

func (s *DeclarativeService) observeContinuousDeployments(ctx context.Context) {
	items, err := s.repository.ListContinuousDeployments(ctx, 20)
	if err != nil {
		return
	}
	for _, deployment := range items {
		// A newly selected Plan is pending execution, not drifted from a rollout
		// that has already been applied. Preserve the source health receipt until
		// apply finishes; failed writes must retain their failure status.
		if deployment.Spec.DeliverySnapshot != nil && (deployment.Status.AppliedDigest != deployment.Spec.DesiredDigest || failedPlanWrite(deployment)) {
			continue
		}
		_ = s.queueAutomaticAction(ctx, deployment, domainmanifest.TaskActionObserve, time.Now().UTC())
	}
}

// Stale generations and reads queued before a failed publication cannot update
// its status. Each task's own execution receipt remains available independently.
func ignoreDeploymentTaskResult(deployment domainmanifest.Deployment, payload domainmanifest.TaskPayload) bool {
	return deployment.Generation != payload.Generation || payload.Action == domainmanifest.TaskActionObserve && failedPlanWrite(deployment)
}

func failedPlanWrite(deployment domainmanifest.Deployment) bool {
	if deployment.Spec.DeliverySnapshot == nil {
		return false
	}
	for _, condition := range deployment.Status.Conditions {
		if condition.Type == "Synced" && condition.Status == "false" && condition.Reason == "TaskFailed" && condition.ObservedGeneration == deployment.Generation {
			return true
		}
	}
	return false
}

func (s *DeclarativeService) maybeQueueAutoRepair(ctx context.Context, deployment domainmanifest.Deployment, payload domainmanifest.TaskPayload, status *domainmanifest.DeploymentStatus, taskID string, now time.Time) bool {
	if deployment.Spec.DriftPolicy != domainmanifest.DriftPolicyRepair || deployment.Spec.ReconcilePolicy != domainmanifest.ReconcilePolicyContinuous {
		return false
	}
	if payload.RootResource != nil || payload.InitializationPlanID != "" || len(payload.GitOpsDocuments) > 0 || s.floorPolicies == nil {
		return false
	}
	for _, cond := range status.Conditions {
		if cond.Type == "Synced" && cond.Status == "false" && cond.Reason == "AutoRepairFailed" && cond.ObservedGeneration == payload.Generation {
			return false
		}
	}
	binding, err := s.repository.GetBinding(ctx, deployment.BindingID)
	if err != nil {
		return false
	}
	floor, err := s.floorPolicies.EffectiveFloorPolicyForBinding(ctx, binding.ApplicationEnvironmentID)
	if err != nil || floor.RequireApproval || floor.RequirePreflight || len(floor.RequiredTestPlanIDs) > 0 {
		return false
	}
	if err := s.queueAutomaticAction(ctx, deployment, domainmanifest.TaskActionRepair, now); err != nil {
		return false
	}
	prev := *status
	status.Phase = domainmanifest.DeploymentPhaseReconciling
	status.Conditions = upsertCondition(status.Conditions, domainmanifest.Condition{
		Type: "Drifted", Status: "true", Reason: "AutoRepairQueued",
		Message:            "managed resource fields drifted; policy-gated auto-repair task queued",
		ObservedGeneration: payload.Generation, LastTransitionAt: now, EvidenceRefs: []string{taskID},
	})
	if err := s.updateStatusIgnoringStale(ctx, deployment.ID, payload.Generation, *status); err != nil {
		*status = prev
		return false
	}
	return true
}

func (s *DeclarativeService) queueAutomaticAction(ctx context.Context, deployment domainmanifest.Deployment, action string, observedAt time.Time) error {
	item, err := s.base.get(ctx, deployment.PackageID)
	if err != nil {
		return err
	}
	binding, err := s.repository.GetBinding(ctx, deployment.BindingID)
	if err != nil {
		return err
	}
	rendered, err := s.renderDeployment(ctx, item, binding, deployment)
	if err != nil {
		return err
	}
	payload := s.taskPayload(action, item, binding, deployment, rendered, deployment.Generation, false, "system:manifest-controller")
	// Reconcile active rollouts promptly; throttle auto-repair to 60s buckets.
	bucketSize := int64(10)
	if action == domainmanifest.TaskActionRepair {
		bucketSize = 60
	}
	bucket := observedAt.UTC().Unix() / bucketSize
	payload.IdempotencyKey = fmt.Sprintf("manifest:%s:%d:%s:%d", deployment.ID, deployment.Generation, action, bucket)
	var principals []domainidentity.Principal
	if deployment.Spec.DeliverySnapshot != nil || payload.RootResource != nil || payload.InitializationPlanID != "" {
		principal, principalErr := s.rootObservationPrincipal(ctx, deployment)
		if principalErr != nil {
			return principalErr
		}
		principals = append(principals, principal)
	}
	_, err = s.queueOperation(ctx, item, binding, deployment, payload, principals...)
	return err
}

func (s *DeclarativeService) updateStatusIgnoringStale(ctx context.Context, deploymentID string, generation int64, status domainmanifest.DeploymentStatus) error {
	err := s.repository.UpdateDeploymentStatus(ctx, deploymentID, generation, status)
	if errors.Is(err, apperrors.ErrConflict) {
		return nil
	}
	return err
}

func operationKey(deployment domainmanifest.Deployment, action string) string {
	return fmt.Sprintf("manifest:%s:%d:%s", deployment.ID, deployment.Generation, action)
}

func taskKind(action string) string {
	switch action {
	case domainmanifest.TaskActionPreflight:
		return domainmanifest.TaskKindPreflight
	case domainmanifest.TaskActionObserve:
		return domainmanifest.TaskKindObserve
	case domainmanifest.TaskActionRepair:
		return domainmanifest.TaskKindRepair
	case domainmanifest.TaskActionAdopt:
		return domainmanifest.TaskKindAdopt
	case domainmanifest.TaskActionRollback:
		return domainmanifest.TaskKindRollback
	case domainmanifest.TaskActionSync:
		return domainmanifest.TaskKindSync
	case domainmanifest.TaskActionDelete:
		return domainmanifest.TaskKindDelete
	default:
		return domainmanifest.TaskKindApply
	}
}

func decodeTaskPayload(value map[string]any) (domainmanifest.TaskPayload, error) {
	var result domainmanifest.TaskPayload
	encoded, err := json.Marshal(value)
	if err == nil {
		err = json.Unmarshal(encoded, &result)
	}
	return result, err
}

func decodeTaskResult(value map[string]any) domainmanifest.TaskResult {
	var result domainmanifest.TaskResult
	encoded, _ := json.Marshal(value)
	_ = json.Unmarshal(encoded, &result)
	return result
}

func structMap(value any) map[string]any {
	encoded, _ := json.Marshal(value)
	result := map[string]any{}
	_ = json.Unmarshal(encoded, &result)
	return result
}

func conditionType(action string) string {
	switch action {
	case domainmanifest.TaskActionPreflight:
		return "PreflightPassed"
	case domainmanifest.TaskActionObserve, domainmanifest.TaskActionAdopt:
		return "Drifted"
	case domainmanifest.TaskActionDelete:
		return "Deleted"
	default:
		return "Synced"
	}
}

func upsertCondition(items []domainmanifest.Condition, next domainmanifest.Condition) []domainmanifest.Condition {
	for index := range items {
		if items[index].Type == next.Type {
			if items[index].Status == next.Status && items[index].Reason == next.Reason {
				next.LastTransitionAt = items[index].LastTransitionAt
			}
			items[index] = next
			return items
		}
	}
	return append(items, next)
}

func publicTaskError(result map[string]any) string {
	return "manifest task failed"
}

func firstNonEmptyString(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
