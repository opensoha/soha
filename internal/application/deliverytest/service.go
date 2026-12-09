package deliverytest

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domainaudit "github.com/opensoha/soha/internal/domain/audit"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainoperation "github.com/opensoha/soha/internal/domain/operation"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/operationentry"
	"github.com/opensoha/soha/internal/platform/requestctx"
)

type AuditRecorder interface {
	Record(context.Context, domainaudit.Entry) error
}

type OperationRecorder interface {
	Record(context.Context, domainoperation.Entry) error
}

type Service struct {
	repo           Repository
	catalog        CatalogReader
	execution      ExecutionReader
	permissions    *appaccess.PermissionResolver
	proofObserver  TargetProofObserver
	governance     GovernanceReadOnlyEvaluator
	endpointSource EndpointSource
	objectStore    ObjectStorage
	runTransaction func(context.Context, string, func(context.Context) error) error
	planAuthorizer func(context.Context, domainidentity.Principal, string, string) error
	audit          AuditRecorder
	operations     OperationRecorder
}

func New(repo Repository, catalog CatalogReader, execution ExecutionReader, permissions *appaccess.PermissionResolver) *Service {
	return &Service{repo: repo, catalog: catalog, execution: execution, permissions: permissions}
}

func (s *Service) SetTargetProofObserver(observer TargetProofObserver) { s.proofObserver = observer }
func (s *Service) SetGovernanceEvaluator(evaluator GovernanceReadOnlyEvaluator) {
	s.governance = evaluator
}
func (s *Service) SetEndpointSource(source EndpointSource) { s.endpointSource = source }
func (s *Service) SetObjectStorage(store ObjectStorage)    { s.objectStore = store }
func (s *Service) SetRunTransaction(run func(context.Context, string, func(context.Context) error) error) {
	s.runTransaction = run
}

func (s *Service) SetPlanAuthorizer(authorize func(context.Context, domainidentity.Principal, string, string) error) {
	s.planAuthorizer = authorize
}

func (s *Service) authorizePlanRead(ctx context.Context, principal domainidentity.Principal, appID string) error {
	if s.planAuthorizer == nil {
		return nil
	}
	var lastErr error
	for _, permission := range []string{
		appaccess.PermDeliveryApplicationsView,
		appaccess.PermDeliveryWorkflowsView,
		appaccess.PermDeliveryExecutionTasksView,
		appaccess.PermDeliveryReleaseBundlesView,
	} {
		err := s.planAuthorizer(ctx, principal, appID, permission)
		if err == nil {
			return nil
		}
		lastErr = err
		if !errors.Is(err, apperrors.ErrAccessDenied) {
			return err
		}
	}
	return lastErr
}

func (s *Service) authorizePlanWrite(ctx context.Context, principal domainidentity.Principal, appID string) error {
	if s.planAuthorizer == nil {
		return nil
	}
	return s.planAuthorizer(ctx, principal, appID, appaccess.PermDeliveryWorkflowsTrigger)
}

func (s *Service) SetRecorders(audit AuditRecorder, operations OperationRecorder) {
	s.audit, s.operations = audit, operations
	if evidence, ok := s.execution.(deliverygovernance.EvidenceReader); ok && s.governance == nil {
		governance, err := deliverygovernance.New(evidence, audit)
		if err == nil {
			governance.SetTestRunReader(s.repo)
			s.SetGovernanceEvaluator(governance)
		}
	}
}

func (s *Service) recordMutation(ctx context.Context, principal domainidentity.Principal, kind, id, action, result, summary string) {
	meta := requestctx.FromContext(ctx)
	if s.audit != nil {
		_ = s.audit.Record(ctx, domainaudit.Entry{
			ActorID: principal.UserID, ActorName: principal.UserName, Roles: principal.Roles, Teams: principal.Teams,
			ResourceKind: kind, ResourceName: id, Action: action, Result: result, Summary: summary,
			RequestPath: meta.Path, RequestMethod: meta.Method, RequestID: meta.RequestID, SourceIP: meta.SourceIP,
		})
	}
	if s.operations != nil {
		_ = s.operations.Record(ctx, operationentry.New(ctx, principal, action,
			map[string]any{"module": "delivery", "resourceKind": kind, "resourceId": id}, result, summary, nil))
	}
}

func (s *Service) withRunTransaction(ctx context.Context, id string, apply func(context.Context) error) error {
	if s.runTransaction == nil {
		return apply(ctx)
	}
	return s.runTransaction(ctx, id, apply)
}

func (s *Service) authorizeRead(ctx context.Context, principal domainidentity.Principal) error {
	return appaccess.AuthorizeAnyRuntimePermission(ctx, s.permissions, principal,
		appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView,
		appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryApplicationsView)
}

func (s *Service) authorizeWrite(ctx context.Context, principal domainidentity.Principal) error {
	return appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryWorkflowsTrigger)
}

func (s *Service) ListTestPlans(ctx context.Context, principal domainidentity.Principal, filter domaintest.TestPlanFilter) ([]domaintest.TestPlan, error) {
	if err := s.authorizeRead(ctx, principal); err != nil {
		return nil, err
	}
	filter.ApplicationID = strings.TrimSpace(filter.ApplicationID)
	if filter.ApplicationID != "" {
		if err := s.authorizePlanRead(ctx, principal, filter.ApplicationID); err != nil {
			return nil, err
		}
		return s.repo.ListTestPlans(ctx, filter)
	}
	plans, err := s.repo.ListTestPlans(ctx, filter)
	if err != nil || s.planAuthorizer == nil {
		return plans, err
	}
	visible := make([]domaintest.TestPlan, 0, len(plans))
	checked := make(map[string]error)
	for _, plan := range plans {
		scopeErr, ok := checked[plan.ApplicationID]
		if !ok {
			scopeErr = s.authorizePlanRead(ctx, principal, plan.ApplicationID)
			checked[plan.ApplicationID] = scopeErr
		}
		if scopeErr == nil {
			visible = append(visible, plan)
		} else if !hiddenTestScope(scopeErr) {
			return nil, scopeErr
		}
	}
	return visible, nil
}

func (s *Service) GetTestPlan(ctx context.Context, principal domainidentity.Principal, id string) (domaintest.TestPlan, error) {
	if err := s.authorizeRead(ctx, principal); err != nil {
		return domaintest.TestPlan{}, err
	}
	plan, err := s.repo.GetTestPlan(ctx, id)
	if err != nil {
		return domaintest.TestPlan{}, err
	}
	if err := s.authorizePlanRead(ctx, principal, plan.ApplicationID); err != nil {
		return domaintest.TestPlan{}, err
	}
	return plan, nil
}

func (s *Service) CreateTestPlan(ctx context.Context, principal domainidentity.Principal, input domaintest.TestPlanInput) (domaintest.TestPlan, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return domaintest.TestPlan{}, err
	}
	now := time.Now().UTC()
	plan := domaintest.TestPlan{ID: uuid.NewString(), Version: 1, Enabled: true, CreatedBy: principal.UserID, CreatedAt: now}
	plan, err := applyPlanInput(plan, input, principal.UserID, now)
	if err != nil {
		return domaintest.TestPlan{}, err
	}
	if err := s.authorizePlanWrite(ctx, principal, plan.ApplicationID); err != nil {
		return domaintest.TestPlan{}, err
	}
	plan, err = s.repo.CreateTestPlan(ctx, plan)
	if err == nil {
		s.recordMutation(ctx, principal, "DeliveryTestPlan", plan.ID, "delivery.test-plan.create", "success", "test plan created")
	}
	return plan, err
}

func (s *Service) UpdateTestPlan(ctx context.Context, principal domainidentity.Principal, id string, input domaintest.TestPlanInput) (domaintest.TestPlan, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return domaintest.TestPlan{}, err
	}
	current, err := s.repo.GetTestPlan(ctx, id)
	if err != nil {
		return domaintest.TestPlan{}, err
	}
	if err := s.authorizePlanWrite(ctx, principal, current.ApplicationID); err != nil {
		return domaintest.TestPlan{}, err
	}
	if input.ExpectedVersion != 0 && input.ExpectedVersion != current.Version {
		return domaintest.TestPlan{}, fmt.Errorf("%w: test plan version changed", apperrors.ErrConflict)
	}
	plan, err := applyPlanInput(current, input, principal.UserID, time.Now().UTC())
	if err != nil {
		return domaintest.TestPlan{}, err
	}
	if current.ApplicationID != plan.ApplicationID {
		return domaintest.TestPlan{}, fmt.Errorf("%w: a test plan cannot change applications", apperrors.ErrInvalidArgument)
	}
	plan, err = s.repo.UpdateTestPlan(ctx, plan, current.Version)
	if err == nil {
		s.recordMutation(ctx, principal, "DeliveryTestPlan", plan.ID, "delivery.test-plan.update", "success", "test plan updated")
	}
	return plan, err
}

func applyPlanInput(plan domaintest.TestPlan, input domaintest.TestPlanInput, actor string, now time.Time) (domaintest.TestPlan, error) {
	input, err := domaintest.ValidateTestPlanInput(input)
	if err != nil {
		return domaintest.TestPlan{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	plan.ApplicationID, plan.ServiceID = input.ApplicationID, input.ServiceID
	plan.Key, plan.Name, plan.Description = input.Key, input.Name, input.Description
	plan.TestKind, plan.ExecutionMode, plan.RunnerLabels = input.TestKind, input.ExecutionMode, input.RunnerLabels
	plan.RepositoryID, plan.DefaultRefType, plan.DefaultRefValue = input.RepositoryID, input.DefaultRefType, input.DefaultRefValue
	plan.WorkingDir, plan.Commands, plan.TimeoutSeconds = input.WorkingDir, input.Commands, input.TimeoutSeconds
	plan.EnvVars, plan.SecretRefs, plan.EndpointSelector = input.EnvVars, input.SecretRefs, input.EndpointSelector
	plan.ReportFormat, plan.ReportPaths, plan.PassThreshold = input.ReportFormat, input.ReportPaths, input.PassThreshold
	plan.ChecklistSchema, plan.UpdatedBy, plan.UpdatedAt = input.ChecklistSchema, actor, now
	if input.Enabled != nil {
		plan.Enabled = *input.Enabled
	}
	return plan, nil
}

func (s *Service) DeleteTestPlan(ctx context.Context, principal domainidentity.Principal, id string) error {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return err
	}
	plan, err := s.repo.GetTestPlan(ctx, id)
	if err != nil {
		return err
	}
	if err := s.authorizePlanWrite(ctx, principal, plan.ApplicationID); err != nil {
		return err
	}
	if err := s.repo.DeleteTestPlan(ctx, id); err != nil {
		return err
	}
	s.recordMutation(ctx, principal, "DeliveryTestPlan", id, "delivery.test-plan.delete", "success", "test plan deleted")
	return nil
}

func (s *Service) PreviewEndpoints(ctx context.Context, principal domainidentity.Principal, testPlanID, envID, selectorOverride string) (domaintest.EndpointPreview, error) {
	plan, err := s.GetTestPlan(ctx, principal, testPlanID)
	if err != nil {
		return domaintest.EndpointPreview{}, err
	}
	binding, err := s.environmentBinding(ctx, principal, envID, plan.ApplicationID)
	if err != nil {
		return domaintest.EndpointPreview{}, err
	}
	return s.previewEndpoints(ctx, principal, plan, binding, selectorOverride)
}

func (s *Service) environmentBinding(ctx context.Context, principal domainidentity.Principal, envID, appID string) (domaincatalog.ApplicationEnvironment, error) {
	envID = strings.TrimSpace(envID)
	if envID == "" {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: applicationEnvironmentId is required", apperrors.ErrInvalidArgument)
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, envID)
	if err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	if appID != "" && binding.ApplicationID != appID {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: environment binding belongs to another application", apperrors.ErrInvalidArgument)
	}
	return binding, nil
}

func (s *Service) previewEndpoints(ctx context.Context, principal domainidentity.Principal, plan domaintest.TestPlan, binding domaincatalog.ApplicationEnvironment, selector string) (domaintest.EndpointPreview, error) {
	var endpoints []domaintest.ResolvedEndpoint
	var warnings []string
	if s.endpointSource != nil {
		var err error
		endpoints, warnings, err = s.endpointSource.ResolveServiceEndpoints(ctx, principal, binding, plan.ServiceID)
		if err != nil {
			return domaintest.EndpointPreview{}, err
		}
	}
	if selector = strings.TrimSpace(selector); selector == "" {
		selector = plan.EndpointSelector
	}
	serviceKey := plan.ServiceID
	if len(endpoints) > 0 && endpoints[0].ServiceKey != "" {
		serviceKey = endpoints[0].ServiceKey
	}
	return BuildEndpointPreview(binding.ID, binding.EnvironmentKey, plan.ServiceID, serviceKey, selector, endpoints, warnings), nil
}

func (s *Service) TriggerTestRun(ctx context.Context, principal domainidentity.Principal, testPlanID string, input domaintest.TriggerTestRunInput) (domaintest.TestRun, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return domaintest.TestRun{}, err
	}
	plan, err := s.repo.GetTestPlan(ctx, testPlanID)
	if err != nil {
		return domaintest.TestRun{}, err
	}
	if err := s.authorizePlanWrite(ctx, principal, plan.ApplicationID); err != nil {
		return domaintest.TestRun{}, err
	}
	binding, err := s.environmentBinding(ctx, principal, input.ApplicationEnvironmentID, plan.ApplicationID)
	if err != nil {
		return domaintest.TestRun{}, err
	}
	run, err := s.triggerTestRun(ctx, principal, uuid.NewString(), plan, binding, input)
	if err == nil {
		s.recordMutation(ctx, principal, "DeliveryTestRun", run.ID, "delivery.test-run.trigger", "success", "test run triggered")
	}
	return run, err
}

func (s *Service) triggerTestRun(ctx context.Context, principal domainidentity.Principal, id string, plan domaintest.TestPlan, binding domaincatalog.ApplicationEnvironment, input domaintest.TriggerTestRunInput) (domaintest.TestRun, error) {
	if !plan.Enabled {
		return domaintest.TestRun{}, fmt.Errorf("%w: test plan is disabled", apperrors.ErrConflict)
	}
	bundle, err := s.selectedBundle(ctx, principal, strings.TrimSpace(input.ReleaseBundleID), binding)
	if err != nil {
		return domaintest.TestRun{}, err
	}
	preview, err := s.previewEndpoints(ctx, principal, plan, binding, input.EndpointSelector)
	if err != nil {
		return domaintest.TestRun{}, err
	}
	if preview.RequiresSelection {
		return domaintest.TestRun{}, fmt.Errorf("%w: specify endpointSelector: %s", apperrors.ErrInvalidArgument, strings.Join(preview.Warnings, " "))
	}
	preRun, observationWarning := s.observeSnapshots(ctx, principal, binding, plan.ServiceID)
	if err := ctx.Err(); err != nil {
		return domaintest.TestRun{}, err
	}

	now := time.Now().UTC()
	run := domaintest.TestRun{
		ID: id, TestPlanID: plan.ID, TestPlanVersion: plan.Version, ApplicationID: plan.ApplicationID,
		ApplicationEnvironmentID: binding.ID, ServiceID: plan.ServiceID, ReleaseBundleID: strings.TrimSpace(input.ReleaseBundleID),
		BundleArtifactDigest: bundle.ArtifactDigest, WorkflowRunID: input.WorkflowRunID, WorkflowNodeID: input.WorkflowNodeID,
		TriggerSource: domaintest.NormalizeTriggerSource(input.TriggerSource), Status: domaintest.RunStatusQueued,
		VerdictScope: domaintest.VerdictScopeDiagnosticOnly, ReportFormat: plan.ReportFormat,
		ObservedTargetProof:      domaintest.ObservedTargetProof{SelectedBundleDigest: bundle.ArtifactDigest, PreRun: preRun, Summary: observationWarning},
		InjectedEndpointsSummary: preview.InjectedEnv, CreatedBy: principal.UserID, CreatedAt: now, UpdatedAt: now,
	}
	if plan.ExecutionMode == domaintest.ExecutionModeManual {
		run.Status, run.StartedAt = domaintest.RunStatusRunning, &now
	}
	return s.persistNewRun(ctx, principal, run, plan, binding)
}

func (s *Service) selectedBundle(ctx context.Context, principal domainidentity.Principal, id string, binding domaincatalog.ApplicationEnvironment) (domaindelivery.ReleaseBundle, error) {
	if id == "" || s.execution == nil {
		return domaindelivery.ReleaseBundle{}, nil
	}
	bundle, err := s.execution.GetReleaseBundle(ctx, id)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	if bundle.ApplicationID != binding.ApplicationID {
		return domaindelivery.ReleaseBundle{}, fmt.Errorf("%w: release bundle belongs to another application", apperrors.ErrInvalidArgument)
	}
	if err := s.checkBundleScope(ctx, principal, bundle, binding.ID); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	return bundle, nil
}

func (s *Service) checkBundleScope(ctx context.Context, principal domainidentity.Principal, bundle domaindelivery.ReleaseBundle, targetEnvID string) error {
	if bundle.ApplicationEnvironmentID == "" || bundle.ApplicationEnvironmentID == targetEnvID {
		return nil
	}
	_, err := s.environmentBinding(ctx, principal, bundle.ApplicationEnvironmentID, bundle.ApplicationID)
	return err
}

func (s *Service) observeSnapshots(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, serviceID string) ([]domaintest.TargetProofSnapshot, string) {
	if s.proofObserver == nil {
		return nil, ""
	}
	snapshots, err := s.proofObserver.ObserveTargetSnapshots(ctx, principal, binding, serviceID)
	if err != nil {
		return nil, "target observation unavailable: " + observationFailureReason(err)
	}
	return snapshots, ""
}

func observationFailureReason(err error) string {
	switch {
	case errors.Is(err, apperrors.ErrAccessDenied), errors.Is(err, apperrors.ErrUnauthorized):
		return "access denied"
	case errors.Is(err, apperrors.ErrConflict):
		return "target or reference changed"
	case errors.Is(err, context.DeadlineExceeded):
		return "observation timed out"
	default:
		return "runtime evidence missing"
	}
}

func (s *Service) persistNewRun(ctx context.Context, principal domainidentity.Principal, run domaintest.TestRun, plan domaintest.TestPlan, binding domaincatalog.ApplicationEnvironment) (domaintest.TestRun, error) {
	var stored domaintest.TestRun
	err := s.withRunTransaction(ctx, run.ID, func(ctx context.Context) error {
		var err error
		if run.WorkflowRunID != "" {
			stored, err = s.repo.GetTestRun(ctx, run.ID)
			if !errors.Is(err, apperrors.ErrNotFound) {
				return err
			}
		}
		if s.execution != nil && run.Status == domaintest.RunStatusQueued {
			request := testExecutionTask(run, plan, binding)
			request.SecretPrincipal = domainidentity.Principal{UserID: principal.UserID, AccessTokenID: principal.AccessTokenID}
			if principal.AccessTokenID != "" {
				request.Payload["testRunTokenScoped"] = true
			}
			task, err := s.execution.CreateExecutionTask(ctx, request)
			if err != nil {
				return err
			}
			if task.Payload["testRunId"] != run.ID {
				return fmt.Errorf("%w: execution task is already bound to a different test plan in this workflow node", apperrors.ErrConflict)
			}
			run.ExecutionTaskID, run.ExecutionAttempt = task.ID, task.AttemptCount
		}
		stored, err = s.repo.CreateTestRun(ctx, run)
		return err
	})
	if err != nil {
		return domaintest.TestRun{}, err
	}
	return stored, nil
}

func testExecutionTask(run domaintest.TestRun, plan domaintest.TestPlan, binding domaincatalog.ApplicationEnvironment) domaindelivery.ExecutionTask {
	return domaindelivery.ExecutionTask{
		ID: uuid.NewString(), ReleaseBundleID: run.ReleaseBundleID, ApplicationID: run.ApplicationID,
		ApplicationEnvironmentID: run.ApplicationEnvironmentID, TaskKind: "test_plan",
		ProviderKind: plan.ExecutionMode, TargetKind: "test_plan", Status: domaintest.RunStatusQueued,
		RuntimeClusterID: binding.ClusterID, TimeoutSeconds: plan.TimeoutSeconds, CallbackToken: uuid.NewString(),
		RequiredRunnerLabels: plan.RunnerLabels, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt,
		Payload: map[string]any{
			"testPlanId": plan.ID, "testRunId": run.ID, "commands": plan.Commands, "workingDir": plan.WorkingDir,
			"reportFormat": plan.ReportFormat, "reportPaths": plan.ReportPaths, "envVars": plan.EnvVars,
			"injectedEndpoints": run.InjectedEndpointsSummary, "clusterId": binding.ClusterID, "namespace": binding.Namespace,
			"workspace": map[string]any{"workingDir": plan.WorkingDir, "artifactPaths": plan.ReportPaths, "artifactFiles": plan.ReportPaths},
		},
	}
}

func (s *Service) ListTestRuns(ctx context.Context, principal domainidentity.Principal, filter domaintest.TestRunFilter) ([]domaintest.TestRun, error) {
	if err := s.authorizeRead(ctx, principal); err != nil {
		return nil, err
	}
	filter.ApplicationEnvironmentID = strings.TrimSpace(filter.ApplicationEnvironmentID)
	if filter.ApplicationEnvironmentID != "" {
		binding, err := s.environmentBinding(ctx, principal, filter.ApplicationEnvironmentID, strings.TrimSpace(filter.ApplicationID))
		if err != nil {
			return nil, err
		}
		filter.ApplicationID = binding.ApplicationID
		return s.repo.ListTestRuns(ctx, filter)
	}
	runs, err := s.repo.ListTestRuns(ctx, filter)
	if err != nil {
		return nil, err
	}
	visible := make([]domaintest.TestRun, 0, len(runs))
	checked := make(map[[2]string]error)
	for _, run := range runs {
		key := [2]string{run.ApplicationEnvironmentID, run.ApplicationID}
		scopeErr, ok := checked[key]
		if !ok {
			_, scopeErr = s.environmentBinding(ctx, principal, key[0], key[1])
			checked[key] = scopeErr
		}
		if scopeErr == nil {
			visible = append(visible, run)
		} else if !hiddenTestScope(scopeErr) {
			return nil, scopeErr
		}
	}
	return visible, nil
}

func hiddenTestScope(err error) bool {
	return errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrNotFound)
}

func (s *Service) GetTestRun(ctx context.Context, principal domainidentity.Principal, id string) (domaintest.TestRun, error) {
	if err := s.authorizeRead(ctx, principal); err != nil {
		return domaintest.TestRun{}, err
	}
	run, _, err := s.visibleRun(ctx, principal, id)
	return run, err
}

func (s *Service) visibleRun(ctx context.Context, principal domainidentity.Principal, id string) (domaintest.TestRun, domaincatalog.ApplicationEnvironment, error) {
	run, err := s.repo.GetTestRun(ctx, id)
	if err != nil {
		return domaintest.TestRun{}, domaincatalog.ApplicationEnvironment{}, err
	}
	binding, err := s.environmentBinding(ctx, principal, run.ApplicationEnvironmentID, run.ApplicationID)
	if err != nil {
		return domaintest.TestRun{}, domaincatalog.ApplicationEnvironment{}, err
	}
	return run, binding, nil
}

func (s *Service) resultRun(ctx context.Context, principal domainidentity.Principal, id string, manual bool) (domaintest.TestRun, domaintest.TestPlan, domaincatalog.ApplicationEnvironment, error) {
	run, binding, err := s.visibleRun(ctx, principal, id)
	if err != nil {
		return run, domaintest.TestPlan{}, binding, err
	}
	if err := s.authorizePlanWrite(ctx, principal, run.ApplicationID); err != nil {
		return run, domaintest.TestPlan{}, binding, err
	}
	if run.Status != domaintest.RunStatusQueued && run.Status != domaintest.RunStatusRunning {
		return run, domaintest.TestPlan{}, binding, fmt.Errorf("%w: test run already finished", apperrors.ErrConflict)
	}
	plan, err := s.repo.GetTestPlan(ctx, run.TestPlanID)
	if err != nil {
		return run, plan, binding, err
	}
	if plan.Version != run.TestPlanVersion || plan.ApplicationID != run.ApplicationID {
		return run, plan, binding, fmt.Errorf("%w: test plan changed since the run started", apperrors.ErrConflict)
	}
	if (plan.ExecutionMode == domaintest.ExecutionModeManual) != manual {
		return run, plan, binding, fmt.Errorf("%w: result does not match the test plan execution mode", apperrors.ErrConflict)
	}
	return run, plan, binding, nil
}

func (s *Service) SubmitManualResult(ctx context.Context, principal domainidentity.Principal, id string, submission domaintest.ManualChecklistSubmission) (domaintest.TestRun, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return domaintest.TestRun{}, err
	}
	var completed domaintest.TestRun
	err := s.withRunTransaction(ctx, strings.TrimSpace(id), func(ctx context.Context) error {
		run, plan, binding, err := s.resultRun(ctx, principal, id, true)
		if err != nil {
			return err
		}
		run.PassedCases, run.FailedCases, err = checklistCounts(plan.ChecklistSchema, submission.ChecklistResults)
		if err != nil {
			return err
		}
		run.TotalCases = run.PassedCases + run.FailedCases
		run.ChecklistResults = submission.ChecklistResults
		run.SubmittedBy = principal.UserID
		if err := s.finishObservedRun(ctx, principal, binding, &run, plan.PassThreshold, submission.Passed); err != nil {
			return err
		}
		run.ObservedTargetProof.Summary = joinProofNotes(run.ObservedTargetProof.Summary, boundedSampleText(submission.Summary))
		completed, err = s.repo.UpdateTestRun(ctx, run)
		return err
	})
	if err == nil {
		s.recordMutation(ctx, principal, "DeliveryTestRun", completed.ID, "delivery.test-run.manual-result", "success", "manual result submitted")
	}
	return completed, err
}

func checklistCounts(schema []domaintest.ChecklistItem, results []domaintest.ChecklistResult) (passed, failed int, err error) {
	items := make(map[string]bool, len(schema))
	for _, item := range schema {
		items[item.Key] = item.Required
	}
	seen := make(map[string]bool, len(results))
	for _, result := range results {
		if _, ok := items[result.Key]; !ok || seen[result.Key] {
			return 0, 0, fmt.Errorf("%w: unknown or duplicate checklist item %q", apperrors.ErrInvalidArgument, result.Key)
		}
		seen[result.Key] = true
		if result.Passed {
			passed++
		} else {
			failed++
		}
	}
	for key, required := range items {
		if required && !seen[key] {
			return 0, 0, fmt.Errorf("%w: required checklist item %q is missing", apperrors.ErrInvalidArgument, key)
		}
	}
	return passed, failed, nil
}

func (s *Service) finishObservedRun(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, run *domaintest.TestRun, threshold domaintest.PassThreshold, passed bool) error {
	post, warning := s.observeSnapshots(ctx, principal, binding, run.ServiceID)
	if err := ctx.Err(); err != nil {
		return err
	}
	finished := time.Now().UTC()
	changed, err := s.targetChangedDuringRun(ctx, binding, *run, post, finished)
	if err != nil {
		post = nil
		warning = joinProofNotes(warning, "test window change history unavailable")
	}
	previous := run.ObservedTargetProof.Summary
	run.Status, run.VerdictScope, run.InvalidationReason, run.ObservedTargetProof = EvaluateObservedTargetProofWithOptions(
		run.BundleArtifactDigest, run.ObservedTargetProof.PreRun, post, passed, threshold, run.TotalCases, run.PassedCases, run.FailedCases, changed)
	run.ObservedTargetProof.Summary = joinProofNotes(previous, warning)
	run.FinishedAt, run.UpdatedAt = &finished, finished
	return ctx.Err()
}

func joinProofNotes(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" || a == b {
		return a
	}
	return a + "; " + b
}

func (s *Service) targetChangedDuringRun(ctx context.Context, binding domaincatalog.ApplicationEnvironment, run domaintest.TestRun, post []domaintest.TargetProofSnapshot, end time.Time) (bool, error) {
	if len(run.ObservedTargetProof.PreRun) == 0 || len(post) == 0 {
		return false, nil
	}
	start := run.CreatedAt
	envIDs := []string{binding.ID}
	for _, snapshot := range run.ObservedTargetProof.PreRun {
		if sampled, err := time.Parse(time.RFC3339Nano, snapshot.ObservedAt); err == nil && sampled.Before(start) {
			start = sampled
		}
		envIDs = append(envIDs, snapshot.SourceEnvironmentID)
	}
	if inTestWindow(binding.UpdatedAt, start, end) {
		return true, nil
	}
	slices.Sort(envIDs)
	for _, envID := range slices.Compact(envIDs) {
		if envID == "" {
			continue
		}
		if changed, err := s.hasTargetChanges(ctx, run.ApplicationID, envID, start, end); changed || err != nil {
			return changed, err
		}
	}
	return false, nil
}

func (s *Service) hasTargetChanges(ctx context.Context, appID, envID string, start, end time.Time) (bool, error) {
	if reader, ok := s.audit.(targetReferenceChangeReader); ok {
		changes, err := reader.List(ctx, domainaudit.Filter{ResourceKind: "ServiceReference", Result: "success",
			ActionPrefixes: []string{"delivery.service_reference."}, MetadataKey: "applicationEnvironmentId", MetadataValue: envID,
			From: &start, To: &end, Limit: 1})
		if err != nil || len(changes) > 0 {
			return len(changes) > 0, err
		}
	}
	reader, ok := s.execution.(targetChangeReader)
	if !ok {
		return false, nil
	}
	const pageSize = 100
	filter := domaindelivery.ExecutionTaskFilter{ApplicationID: appID, ApplicationEnvironmentID: envID, Limit: pageSize,
		TaskKinds: []string{"release", "deploy", "manifest_apply", "helm_apply", "helm_rollback", "docker_project_deploy"}}
	for filter.Offset < 1000 {
		tasks, err := reader.ListExecutionTasks(ctx, filter)
		if err != nil {
			return false, err
		}
		for _, task := range tasks {
			if deploymentInWindow(task, start, end) {
				return true, nil
			}
		}
		if len(tasks) < pageSize {
			return false, nil
		}
		filter.Offset += pageSize
	}
	return false, fmt.Errorf("test window release history exceeded the observation limit")
}

func deploymentInWindow(task domaindelivery.ExecutionTask, start, end time.Time) bool {
	if inTestWindow(task.CreatedAt, start, end) {
		return true
	}
	if task.FinishedAt != nil && inTestWindow(*task.FinishedAt, start, end) {
		return true
	}
	return task.StartedAt != nil && !task.StartedAt.After(end) &&
		(task.FinishedAt == nil || !task.FinishedAt.Before(start))
}

func inTestWindow(event, start, end time.Time) bool {
	return !event.IsZero() && !event.Before(start) && !event.After(end)
}

func (s *Service) IngestReport(ctx context.Context, principal domainidentity.Principal, id string, input domaintest.ReportIngestionInput) (domaintest.TestRun, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return domaintest.TestRun{}, err
	}
	var completed domaintest.TestRun
	var parseErr error
	err := s.withRunTransaction(ctx, strings.TrimSpace(id), func(ctx context.Context) error {
		run, plan, binding, err := s.resultRun(ctx, principal, id, false)
		if err != nil {
			return err
		}
		content, err := s.reportInput(ctx, &run, input)
		if err != nil {
			return err
		}
		format := strings.ToLower(strings.TrimSpace(input.Format))
		if format == "" || run.ReportFormat != "" && format != run.ReportFormat {
			return fmt.Errorf("%w: report format must match the test run", apperrors.ErrInvalidArgument)
		}
		parseErr, err = s.settleReport(ctx, principal, binding, plan, &run, format, content, input.Content != "")
		if err != nil {
			return err
		}
		completed, err = s.repo.UpdateTestRun(ctx, run)
		return err
	})
	if err != nil {
		return domaintest.TestRun{}, err
	}
	if parseErr != nil {
		s.recordMutation(ctx, principal, "DeliveryTestRun", completed.ID, "delivery.test-run.report", "failed", "report rejected during parsing")
	} else {
		s.recordMutation(ctx, principal, "DeliveryTestRun", completed.ID, "delivery.test-run.report", "success", "report ingested")
	}
	return completed, parseErr
}

func (s *Service) reportInput(ctx context.Context, run *domaintest.TestRun, input domaintest.ReportIngestionInput) ([]byte, error) {
	if input.Content != "" {
		return []byte(input.Content), nil
	}
	if s.execution == nil || run.ExecutionTaskID == "" {
		return nil, apperrors.ErrAccessDenied
	}
	task, err := s.execution.GetExecutionTask(ctx, run.ExecutionTaskID)
	if err != nil {
		return nil, err
	}
	if !matchesRunTask(*run, task) || !testTaskSucceeded(task.Status) {
		return nil, fmt.Errorf("%w: report requires its successfully completed test execution", apperrors.ErrConflict)
	}
	run.ExecutionAttempt = task.AttemptCount
	run.StartedAt = task.StartedAt
	return s.executionReportContent(ctx, *run, task, input)
}

func (s *Service) executionReportContent(ctx context.Context, run domaintest.TestRun, task domaindelivery.ExecutionTask, input domaintest.ReportIngestionInput) ([]byte, error) {
	artifactID := strings.TrimSpace(input.ArtifactID)
	var ticket domaintest.ArtifactUploadTicket
	if ticketID := strings.TrimSpace(input.UploadTicketID); ticketID != "" {
		var err error
		ticket, err = s.repo.GetUploadTicket(ctx, ticketID)
		if err != nil {
			return nil, err
		}
		if err := validateReportTicket(ticket, task); err != nil {
			return nil, err
		}
		if artifactID != "" && artifactID != ticket.ArtifactID {
			return nil, apperrors.ErrAccessDenied
		}
		artifactID = ticket.ArtifactID
	}
	artifact, err := s.findReportArtifact(ctx, run, artifactID)
	if err != nil {
		return nil, err
	}
	if ticket.ID == "" {
		ticket, err = s.artifactUploadSource(ctx, artifact)
		if err != nil {
			return nil, err
		}
	}
	if err := validateReportTicket(ticket, task); err != nil {
		return nil, err
	}
	return s.artifactContent(ctx, artifact, ticket)
}

func validateReportTicket(ticket domaintest.ArtifactUploadTicket, task domaindelivery.ExecutionTask) error {
	if ticket.ID == "" || ticket.ExecutionTaskID != task.ID || ticket.ReleaseBundleID != task.ReleaseBundleID || ticket.ArtifactKind != "test_report" {
		return apperrors.ErrAccessDenied
	}
	if ticket.Status != domaintest.UploadTicketStatusCompleted || ticket.ArtifactID == "" || ticket.SHA256 == "" {
		return fmt.Errorf("%w: report upload has not completed", apperrors.ErrConflict)
	}
	if ticket.ExecutionAttempt != 0 && ticket.ExecutionAttempt != task.AttemptCount || ticket.ExecutionAttempt == 0 && task.AttemptCount > 1 {
		return fmt.Errorf("%w: report upload belongs to a different execution attempt", apperrors.ErrConflict)
	}
	return nil
}

func (s *Service) artifactUploadSource(ctx context.Context, artifact domaindelivery.ExecutionArtifact) (domaintest.ArtifactUploadTicket, error) {
	ticketID, _ := artifact.Metadata["uploadTicketId"].(string)
	if ticketID == "" {
		return domaintest.ArtifactUploadTicket{}, nil
	}
	ticket, err := s.repo.GetUploadTicket(ctx, ticketID)
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, err
	}
	if ticket.Status != domaintest.UploadTicketStatusCompleted || ticket.ArtifactID != artifact.ID || ticket.ExecutionTaskID != artifact.ExecutionTaskID {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrAccessDenied
	}
	return ticket, nil
}

func (s *Service) settleReport(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, plan domaintest.TestPlan, run *domaintest.TestRun, format string, content []byte, manualImport bool) (parseErr, err error) {
	parsed, parseErr := ParseReport(format, content)
	if parseErr != nil {
		finishUnverifiedRun(run, domaintest.RunStatusFailed, domaintest.InvalidationReportParseFailed)
		return parseErr, nil
	}
	run.TotalCases, run.PassedCases, run.FailedCases = parsed.TotalCases, parsed.PassedCases, parsed.FailedCases
	run.SkippedCases, run.DurationMs, run.FailureSamples = parsed.SkippedCases, parsed.DurationMs, parsed.FailureSamples
	run.ReportFormat = parsed.Format
	if err := s.finishObservedRun(ctx, principal, binding, run, plan.PassThreshold, true); err != nil {
		return nil, err
	}
	if manualImport {
		run.VerdictScope, run.InvalidationReason = domaintest.VerdictScopeDiagnosticOnly, domaintest.InvalidationManualImportOnly
		run.ObservedTargetProof.ProofComplete = false
	}
	if s.execution != nil {
		artifact, err := s.execution.UpsertExecutionArtifact(ctx, testReportArtifact(*run, parsed, content))
		if err != nil {
			return nil, err
		}
		run.ReportArtifactID = artifact.ID
	}
	return nil, nil
}

func finishUnverifiedRun(run *domaintest.TestRun, status, reason string) {
	run.Status, run.VerdictScope, run.InvalidationReason = status, domaintest.VerdictScopeDiagnosticOnly, reason
	run.ObservedTargetProof.ProofComplete = false
	now := time.Now().UTC()
	run.FinishedAt, run.UpdatedAt = &now, now
}

func (s *Service) RecordExecutionTaskResult(ctx context.Context, task domaindelivery.ExecutionTask) error {
	return s.SettleExecutionTaskCallback(ctx, task)
}

func (s *Service) SettleExecutionTaskCallback(ctx context.Context, task domaindelivery.ExecutionTask) error {
	status := terminalTestTaskStatus(task.Status)
	if task.TaskKind != "test_plan" || status == "" {
		return nil
	}
	linked, err := s.repo.GetTestRunByExecutionTaskID(ctx, task.ID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.withRunTransaction(ctx, linked.ID, func(ctx context.Context) error {
		run, err := s.repo.GetTestRun(ctx, linked.ID)
		if err != nil {
			return err
		}
		if run.Status != domaintest.RunStatusQueued && run.Status != domaintest.RunStatusRunning {
			return nil
		}
		if s.execution == nil {
			return apperrors.ErrServiceUnavailable
		}
		current, err := s.execution.GetExecutionTask(ctx, task.ID)
		if err != nil {
			return err
		}
		if current.AttemptCount != task.AttemptCount || current.Status != task.Status || current.AttemptCount < run.ExecutionAttempt {
			return nil
		}
		if !matchesRunTask(run, current) {
			return apperrors.ErrAccessDenied
		}
		run.ExecutionAttempt, run.StartedAt = current.AttemptCount, current.StartedAt
		if testTaskSucceeded(current.Status) {
			if err := s.settleSuccessfulTestTask(ctx, current, &run); err != nil {
				return err
			}
		} else {
			finishUnverifiedRun(&run, status, "test_execution_"+current.Status)
		}
		_, err = s.repo.UpdateTestRun(ctx, run)
		return err
	})
}

func matchesRunTask(run domaintest.TestRun, task domaindelivery.ExecutionTask) bool {
	return task.ID == run.ExecutionTaskID && task.TaskKind == "test_plan" && task.AttemptCount >= run.ExecutionAttempt && task.ApplicationID == run.ApplicationID &&
		task.ApplicationEnvironmentID == run.ApplicationEnvironmentID && task.ReleaseBundleID == run.ReleaseBundleID &&
		task.Payload["testRunId"] == run.ID
}

func terminalTestTaskStatus(status string) string {
	switch status {
	case "completed", "succeeded", "success":
		return domaintest.RunStatusPassed
	case "failed":
		return domaintest.RunStatusFailed
	case "canceled", "cancelled":
		return domaintest.RunStatusCanceled
	case "callback_timeout", "timeout", "error", "provider_disabled":
		return domaintest.RunStatusError
	default:
		return ""
	}
}

func testTaskSucceeded(status string) bool {
	return terminalTestTaskStatus(status) == domaintest.RunStatusPassed
}

func (s *Service) settleSuccessfulTestTask(ctx context.Context, task domaindelivery.ExecutionTask, run *domaintest.TestRun) error {
	plan, err := s.repo.GetTestPlan(ctx, run.TestPlanID)
	if errors.Is(err, apperrors.ErrNotFound) || err == nil && (plan.ApplicationID != run.ApplicationID || plan.Version != run.TestPlanVersion || plan.ExecutionMode == domaintest.ExecutionModeManual) {
		finishUnverifiedRun(run, domaintest.RunStatusError, "test_plan_changed")
		return nil
	}
	if err != nil {
		return err
	}
	content, err := s.callbackReportContent(ctx, task, *run)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, apperrors.ErrAccessDenied) || errors.Is(err, apperrors.ErrConflict) || errors.Is(err, apperrors.ErrInvalidArgument) {
			finishUnverifiedRun(run, domaintest.RunStatusError, "test_report_unverified")
			return nil
		}
		return err
	}
	principal, err := s.callbackPrincipal(ctx, task, run.CreatedBy)
	if err != nil {
		return settleTestScopeError(run, err)
	}
	binding, err := s.environmentBinding(ctx, principal, run.ApplicationEnvironmentID, run.ApplicationID)
	if err != nil {
		return settleTestScopeError(run, err)
	}
	_, err = s.settleReport(ctx, principal, binding, plan, run, run.ReportFormat, content, false)
	return err
}

func settleTestScopeError(run *domaintest.TestRun, err error) error {
	if hiddenTestScope(err) || errors.Is(err, apperrors.ErrUnauthorized) {
		finishUnverifiedRun(run, domaintest.RunStatusError, "test_target_access_unavailable")
		return nil
	}
	return err
}

func (s *Service) callbackPrincipal(ctx context.Context, task domaindelivery.ExecutionTask, actor string) (domainidentity.Principal, error) {
	if actor == "" || task.SecretPrincipal.UserID != "" && task.SecretPrincipal.UserID != actor ||
		task.Payload["testRunTokenScoped"] == true && task.SecretPrincipal.AccessTokenID == "" {
		return domainidentity.Principal{}, apperrors.ErrAccessDenied
	}
	if reader, ok := s.proofObserver.(testRunPrincipalReader); ok {
		return reader.ResolveTestRunPrincipal(ctx, actor, task.SecretPrincipal.AccessTokenID)
	}
	return domainidentity.Principal{UserID: actor}, nil
}

func (s *Service) callbackReportContent(ctx context.Context, task domaindelivery.ExecutionTask, run domaintest.TestRun) ([]byte, error) {
	if run.ReportFormat == domaintest.ReportFormatNone {
		return nil, nil
	}
	ticketID, _ := task.Result["uploadTicketId"].(string)
	artifactID, _ := task.Result["reportArtifactId"].(string)
	if ticketID == "" && artifactID == "" {
		id, err := s.completedReportArtifactID(ctx, task, run)
		if err != nil {
			return nil, err
		}
		artifactID = id
	}
	return s.executionReportContent(ctx, run, task, domaintest.ReportIngestionInput{UploadTicketID: ticketID, ArtifactID: artifactID})
}

func (s *Service) completedReportArtifactID(ctx context.Context, task domaindelivery.ExecutionTask, run domaintest.TestRun) (string, error) {
	artifacts, err := s.execution.ListExecutionArtifacts(ctx, task.ID)
	if err != nil {
		return "", err
	}
	id := ""
	for _, artifact := range artifacts {
		if !matchesRunReport(run, artifact) {
			continue
		}
		ticket, err := s.artifactUploadSource(ctx, artifact)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) && !errors.Is(err, apperrors.ErrAccessDenied) {
			return "", err
		}
		if err != nil || validateReportTicket(ticket, task) != nil {
			continue
		}
		if id != "" && id != artifact.ID {
			return "", fmt.Errorf("%w: multiple verified test reports require an explicit artifact ID", apperrors.ErrConflict)
		}
		id = artifact.ID
	}
	if id == "" {
		return "", apperrors.ErrNotFound
	}
	return id, nil
}

func testReportArtifact(run domaintest.TestRun, parsed ParsedReport, content []byte) domaindelivery.ExecutionArtifact {
	metadata := map[string]any{"contentType": parsed.ContentType, "testRunId": run.ID, "testPlanId": run.TestPlanID}
	if parsed.PreviewHTML != "" {
		metadata["previewHtml"] = strings.ToValidUTF8(strings.ReplaceAll(parsed.PreviewHTML, "\x00", ""), "")
	}
	if len(content) > 0 && len(content) <= MaxTestReportBytes && parsed.Format != domaintest.ReportFormatHTMLFile {
		metadata["content"] = base64.StdEncoding.EncodeToString(content)
		metadata["contentEncoding"] = "base64"
	}
	return domaindelivery.ExecutionArtifact{
		ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("test-report/"+run.ID)).String(), ExecutionTaskID: run.ExecutionTaskID,
		ReleaseBundleID: run.ReleaseBundleID, ApplicationID: run.ApplicationID, ApplicationEnvironmentID: run.ApplicationEnvironmentID,
		WorkflowRunID: run.WorkflowRunID, WorkflowNodeID: run.WorkflowNodeID,
		Kind: "test_report", Name: "test report", Status: "completed", SizeBytes: int64(len(content)),
		Digest: fmt.Sprintf("sha256:%x", sha256.Sum256(content)), Metadata: metadata,
		CreatedAt: run.UpdatedAt, UpdatedAt: run.UpdatedAt,
	}
}

func (s *Service) findReportArtifact(ctx context.Context, run domaintest.TestRun, id string) (domaindelivery.ExecutionArtifact, error) {
	if s.execution == nil {
		return domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	artifacts, err := s.execution.ListExecutionArtifacts(ctx, run.ExecutionTaskID)
	if err != nil {
		return domaindelivery.ExecutionArtifact{}, err
	}
	for _, artifact := range artifacts {
		if artifact.ID == id && matchesRunReport(run, artifact) {
			return artifact, nil
		}
	}
	return domaindelivery.ExecutionArtifact{}, fmt.Errorf("%w: report artifact not found", apperrors.ErrNotFound)
}

func matchesRunReport(run domaintest.TestRun, artifact domaindelivery.ExecutionArtifact) bool {
	return artifact.ExecutionTaskID == run.ExecutionTaskID && artifact.ApplicationID == run.ApplicationID &&
		artifact.ApplicationEnvironmentID == run.ApplicationEnvironmentID && artifact.ReleaseBundleID == run.ReleaseBundleID &&
		artifact.Kind == "test_report" && artifact.Status == "completed"
}

func (s *Service) artifactContent(ctx context.Context, artifact domaindelivery.ExecutionArtifact, ticket domaintest.ArtifactUploadTicket) ([]byte, error) {
	reader, err := s.openArtifactContent(ctx, artifact, ticket.StorageKey)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	content, err := readReportBytes(reader)
	if err == nil && ticket.ID != "" && (int64(len(content)) != ticket.SizeBytes || fmt.Sprintf("%x", sha256.Sum256(content)) != ticket.SHA256) {
		return nil, fmt.Errorf("%w: uploaded report checksum or size does not match", apperrors.ErrConflict)
	}
	return content, err
}

func (s *Service) openArtifactContent(ctx context.Context, artifact domaindelivery.ExecutionArtifact, trustedStorageKey string) (io.ReadCloser, error) {
	if text, ok := artifact.Metadata["content"].(string); ok {
		var reader io.Reader = strings.NewReader(text)
		if artifact.Metadata["contentEncoding"] == "base64" {
			reader = base64.NewDecoder(base64.StdEncoding, reader)
		}
		return io.NopCloser(reader), nil
	}
	if trustedStorageKey == "" || s.objectStore == nil {
		return nil, fmt.Errorf("%w: report artifact content unavailable", apperrors.ErrNotFound)
	}
	return s.objectStore.Open(ctx, "", trustedStorageKey)
}

func readReportBytes(reader io.Reader) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(reader, MaxTestReportBytes+1))
	if err == nil && len(content) > MaxTestReportBytes {
		err = fmt.Errorf("%w: test report exceeds %d bytes", apperrors.ErrInvalidArgument, MaxTestReportBytes)
	}
	return content, err
}

func (s *Service) PreviewReport(ctx context.Context, principal domainidentity.Principal, runID string) ([]byte, string, string, error) {
	run, err := s.GetTestRun(ctx, principal, runID)
	if err != nil {
		return nil, "", "", err
	}
	contentType, csp := SafePreviewHeaders(run.ReportFormat)
	if run.ReportArtifactID != "" && (strings.HasPrefix(contentType, "text/html") || run.ReportFormat == domaintest.ReportFormatSohaJSON) {
		body, err := s.storedReportPreview(ctx, run)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return nil, "", "", err
		}
		if len(body) > 0 {
			return body, contentType, csp, nil
		}
	}
	body, err := json.Marshal(map[string]any{
		"status": run.Status, "totalCases": run.TotalCases, "passedCases": run.PassedCases,
		"failedCases": run.FailedCases, "skippedCases": run.SkippedCases, "durationMs": run.DurationMs,
		"failureSamples": run.FailureSamples,
	})
	contentType, csp = SafePreviewHeaders("")
	return body, contentType, csp, err
}

func (s *Service) storedReportPreview(ctx context.Context, run domaintest.TestRun) ([]byte, error) {
	artifact, err := s.findReportArtifact(ctx, run, run.ReportArtifactID)
	if err != nil {
		return nil, err
	}
	if html, ok := artifact.Metadata["previewHtml"].(string); ok && run.ReportFormat != domaintest.ReportFormatSohaJSON {
		return readReportBytes(strings.NewReader(html))
	}
	ticket, err := s.artifactUploadSource(ctx, artifact)
	if err != nil {
		return nil, err
	}
	content, err := s.artifactContent(ctx, artifact, ticket)
	if err != nil {
		return nil, err
	}
	parsed, err := ParseReport(run.ReportFormat, content)
	if run.ReportFormat == domaintest.ReportFormatSohaJSON && err == nil {
		return content, nil
	}
	return []byte(parsed.PreviewHTML), err
}

func (s *Service) ListGovernanceMatrix(ctx context.Context, principal domainidentity.Principal, appID, envID, bundleID string, limit int) ([]domaintest.GovernanceMatrixEntry, error) {
	if err := s.authorizeRead(ctx, principal); err != nil {
		return nil, err
	}
	appID, envID, bundleID = strings.TrimSpace(appID), strings.TrimSpace(envID), strings.TrimSpace(bundleID)
	bindings, err := s.matrixBindings(ctx, principal, appID, envID)
	if err != nil {
		return nil, err
	}
	if s.execution == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 50)
	bundles := make(map[string][]domaindelivery.ReleaseBundle)
	entries := make([]domaintest.GovernanceMatrixEntry, 0)
	for _, binding := range bindings {
		candidates, loaded := bundles[binding.ApplicationID]
		if !loaded {
			candidates, err = s.matrixBundles(ctx, principal, binding, bundleID, limit)
			if err != nil {
				return nil, err
			}
			bundles[binding.ApplicationID] = candidates
		}
		if len(candidates) == 0 {
			continue
		}
		floor, missingKeys, err := s.effectiveTestFloor(ctx, principal, binding)
		if err != nil {
			return nil, err
		}
		for _, bundle := range candidates {
			entry, err := s.matrixEntry(ctx, binding, bundle, floor, missingKeys)
			if err != nil {
				return nil, err
			}
			entries = append(entries, entry)
			if len(entries) == limit {
				return entries, nil
			}
		}
	}
	return entries, nil
}

func (s *Service) matrixBindings(ctx context.Context, principal domainidentity.Principal, appID, envID string) ([]domaincatalog.ApplicationEnvironment, error) {
	if envID == "" {
		return s.catalog.ListApplicationEnvironments(ctx, principal, appID)
	}
	binding, err := s.environmentBinding(ctx, principal, envID, appID)
	if err != nil {
		return nil, err
	}
	return []domaincatalog.ApplicationEnvironment{binding}, nil
}

func (s *Service) matrixBundles(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, id string, limit int) ([]domaindelivery.ReleaseBundle, error) {
	if id != "" {
		bundle, err := s.execution.GetReleaseBundle(ctx, id)
		if err != nil {
			return nil, err
		}
		if bundle.ApplicationID != binding.ApplicationID {
			return nil, nil
		}
		if err := s.checkBundleScope(ctx, principal, bundle, binding.ID); err != nil {
			return nil, err
		}
		return []domaindelivery.ReleaseBundle{bundle}, nil
	}
	bundles, err := s.execution.ListReleaseBundles(ctx, domaindelivery.ReleaseBundleFilter{ApplicationID: binding.ApplicationID, Limit: limit})
	if err != nil {
		return nil, err
	}
	visible := make([]domaindelivery.ReleaseBundle, 0, min(limit, len(bundles)))
	for _, bundle := range bundles[:min(limit, len(bundles))] {
		if bundle.ApplicationID != binding.ApplicationID {
			continue
		}
		if err := s.checkBundleScope(ctx, principal, bundle, binding.ID); err != nil {
			if hiddenTestScope(err) {
				continue
			}
			return nil, err
		}
		visible = append(visible, bundle)
	}
	return visible, nil
}

func (s *Service) effectiveTestFloor(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment) (sohaapi.DeliveryFloorPolicy, []string, error) {
	var environment domaincatalog.Environment
	if binding.EnvironmentID != "" {
		var err error
		environment, err = s.catalog.GetEnvironment(ctx, principal, binding.EnvironmentID)
		if err != nil {
			return sohaapi.DeliveryFloorPolicy{}, nil, err
		}
	}
	floor := domaincatalog.EffectiveFloorPolicy(environment, binding)
	if len(floor.RequiredTestPlanKeys) == 0 || s.governance == nil {
		return floor, floor.RequiredTestPlanKeys, nil
	}
	ids, missing, err := s.governance.ResolveTestPlanIDsByKeys(ctx, binding.ApplicationID, floor.RequiredTestPlanKeys)
	floor.RequiredTestPlanIDs = append(floor.RequiredTestPlanIDs, ids...)
	slices.Sort(floor.RequiredTestPlanIDs)
	floor.RequiredTestPlanIDs = slices.Compact(floor.RequiredTestPlanIDs)
	return floor, missing, err
}

func (s *Service) matrixEntry(ctx context.Context, binding domaincatalog.ApplicationEnvironment, bundle domaindelivery.ReleaseBundle, floor sohaapi.DeliveryFloorPolicy, missingKeys []string) (domaintest.GovernanceMatrixEntry, error) {
	envIDs := append([]string{binding.ID}, floor.AllowedTestSourceEnvIDs...)
	slices.Sort(envIDs)
	entry := domaintest.GovernanceMatrixEntry{
		ApplicationID: binding.ApplicationID, ApplicationEnvironmentID: binding.ID, EnvironmentKey: binding.EnvironmentKey,
		ReleaseBundleID: bundle.ID, BundleVersion: bundle.Version, ArtifactDigest: bundle.ArtifactDigest, Decision: "allowed",
		RequiresApproval: floor.RequireApproval, RequirePreflight: floor.RequirePreflight, RequireSignedBundle: floor.RequireSignedBundle,
		SourceEnvironmentIDs: slices.Compact(envIDs), RequiredPlans: make([]domaintest.GovernanceTestPlanStatus, 0, len(floor.RequiredTestPlanIDs)),
	}
	err := s.evaluateMatrixEntry(ctx, &entry, floor, missingKeys)
	if err != nil {
		return entry, err
	}
	err = s.fillMatrixRuns(ctx, &entry, bundle, floor.RequiredTestPlanIDs)
	return entry, err
}

func (s *Service) evaluateMatrixEntry(ctx context.Context, entry *domaintest.GovernanceMatrixEntry, floor sohaapi.DeliveryFloorPolicy, missingKeys []string) error {
	governed := floor.RequirePreflight || floor.RequireApproval || len(floor.RequiredTestPlanIDs) > 0
	if s.governance != nil {
		decision, err := s.governance.EvaluateReadOnly(ctx, deliverygovernance.Request{
			PlanID: "matrix/" + entry.ApplicationEnvironmentID, Action: "deploy", ApplicationID: entry.ApplicationID,
			ApplicationEnvironmentID: entry.ApplicationEnvironmentID, ReleaseBundleID: entry.ReleaseBundleID,
			RequiresValidation: governed, RequiredTestPlanIDs: floor.RequiredTestPlanIDs, AllowedTestSourceEnvIDs: floor.AllowedTestSourceEnvIDs,
			RequiresApproval: floor.RequireApproval, RequireSignedBundle: floor.RequireSignedBundle,
			ExpectedArtifactDigest: entry.ArtifactDigest,
		})
		if err != nil {
			return err
		}
		entry.Decision, entry.Reasons = decision.Status, slices.Clone(decision.Reasons)
		entry.SignatureStatus = decision.SignatureStatus
	} else {
		entry.SignatureStatus = deliverygovernance.SignatureStatusUnavailable
		if governed || floor.RequireSignedBundle {
			entry.Decision, entry.Reasons = "blocked", []string{"delivery governance evaluator unavailable"}
		}
	}
	if floor.RequirePreflight {
		entry.Decision = "blocked"
		entry.Reasons = append(entry.Reasons, "final preflight evidence for the delivery plan is required")
	}
	for _, key := range missingKeys {
		entry.Decision = "blocked"
		entry.Reasons = append(entry.Reasons, fmt.Sprintf("required testPlanKey %q has no enabled plan for the application", key))
	}
	return nil
}

func (s *Service) fillMatrixRuns(ctx context.Context, entry *domaintest.GovernanceMatrixEntry, bundle domaindelivery.ReleaseBundle, required []string) error {
	filter := domaintest.TestRunFilter{ApplicationID: entry.ApplicationID, ApplicationEnvironmentID: entry.ApplicationEnvironmentID, ReleaseBundleID: bundle.ID, Limit: 10}
	var err error
	entry.RecentRuns, err = s.repo.ListTestRuns(ctx, filter)
	if err != nil || len(required) == 0 {
		return err
	}
	sourceBundleID, err := s.matrixSourceBundle(ctx, bundle, len(entry.SourceEnvironmentIDs) > 1)
	if err != nil {
		return err
	}
	for _, id := range required {
		status, err := s.matrixPlanStatus(ctx, *entry, sourceBundleID, id)
		if err != nil {
			return err
		}
		entry.RequiredPlans = append(entry.RequiredPlans, status)
	}
	return nil
}

func (s *Service) matrixSourceBundle(ctx context.Context, bundle domaindelivery.ReleaseBundle, allowSource bool) (string, error) {
	id, _ := bundle.Metadata["sourceReleaseBundleId"].(string)
	if !allowSource || id == "" || id == bundle.ID || bundle.ArtifactDigest == "" {
		return "", nil
	}
	source, err := s.execution.GetReleaseBundle(ctx, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if source.ID == id && source.ApplicationID == bundle.ApplicationID && source.ArtifactDigest == bundle.ArtifactDigest {
		return id, nil
	}
	return "", nil
}

func (s *Service) matrixPlanStatus(ctx context.Context, entry domaintest.GovernanceMatrixEntry, sourceBundleID, id string) (domaintest.GovernanceTestPlanStatus, error) {
	status := domaintest.GovernanceTestPlanStatus{TestPlanID: id, Status: "missing"}
	plan, err := s.repo.GetTestPlan(ctx, id)
	if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
		return status, err
	}
	if plan.ApplicationID == entry.ApplicationID {
		status.TestPlanName = plan.Name
	}
	var latest domaintest.TestRun
	for _, envID := range entry.SourceEnvironmentIDs {
		filter := domaintest.TestRunFilter{ApplicationID: entry.ApplicationID, ApplicationEnvironmentID: envID,
			TestPlanID: id, ReleaseBundleID: entry.ReleaseBundleID, Limit: 1}
		if err := s.latestMatrixRun(ctx, &latest, filter); err != nil {
			return status, err
		}
		if envID != entry.ApplicationEnvironmentID && sourceBundleID != "" {
			filter.ReleaseBundleID = sourceBundleID
			if err := s.latestMatrixRun(ctx, &latest, filter); err != nil {
				return status, err
			}
		}
	}
	if latest.ID != "" {
		status.Status, status.VerdictScope, status.LatestRunID = latest.Status, latest.VerdictScope, latest.ID
		status.InvalidationReason, status.ObservedDigest = latest.InvalidationReason, latest.ObservedTargetProof.ObservedDigest
	}
	return status, nil
}

func (s *Service) latestMatrixRun(ctx context.Context, latest *domaintest.TestRun, filter domaintest.TestRunFilter) error {
	runs, err := s.repo.ListTestRuns(ctx, filter)
	if err != nil {
		return err
	}
	for _, run := range runs {
		if run.ApplicationID == filter.ApplicationID && run.ApplicationEnvironmentID == filter.ApplicationEnvironmentID &&
			run.TestPlanID == filter.TestPlanID && run.ReleaseBundleID == filter.ReleaseBundleID &&
			(latest.ID == "" || run.CreatedAt.After(latest.CreatedAt) || run.CreatedAt.Equal(latest.CreatedAt) && run.ID < latest.ID) {
			*latest = run
		}
	}
	return nil
}

func (s *Service) IssueUploadTicketForTask(ctx context.Context, taskID, callbackToken, artifactKind, relativePath, contentType string, maxBytes int64) (domaintest.ArtifactUploadTicket, error) {
	if callbackToken == "" {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	if s.execution == nil {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrServiceUnavailable
	}
	task, err := s.execution.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if errors.Is(err, apperrors.ErrNotFound) {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	if err != nil {
		return domaintest.ArtifactUploadTicket{}, err
	}
	if subtle.ConstantTimeCompare([]byte(callbackToken), []byte(task.CallbackToken)) != 1 {
		return domaintest.ArtifactUploadTicket{}, apperrors.ErrUnauthorized
	}
	return IssueUploadTicket(ctx, attemptBoundUploadTickets{Repository: s.repo, attempt: task.AttemptCount}, task, artifactKind, relativePath, contentType, maxBytes, time.Now().UTC())
}

type attemptBoundUploadTickets struct {
	Repository
	attempt int
}

func (r attemptBoundUploadTickets) CreateUploadTicket(ctx context.Context, ticket domaintest.ArtifactUploadTicket) (domaintest.ArtifactUploadTicket, error) {
	ticket.ExecutionAttempt = r.attempt
	return r.Repository.CreateUploadTicket(ctx, ticket)
}

func (s *Service) CompleteUploadTicket(ctx context.Context, ticketID, uploadToken string, body io.Reader) (domaintest.ArtifactUploadTicket, domaindelivery.ExecutionArtifact, error) {
	if uploadToken == "" {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrUnauthorized
	}
	if s.execution == nil {
		return domaintest.ArtifactUploadTicket{}, domaindelivery.ExecutionArtifact{}, apperrors.ErrServiceUnavailable
	}
	ticket, artifact, err := CompleteUploadByTicket(ctx, s.repo, s.execution, s.objectStore, ticketID, uploadToken, body, time.Now().UTC())
	if errors.Is(err, apperrors.ErrNotFound) {
		err = apperrors.ErrUnauthorized
	}
	return ticket, artifact, err
}

func (s *Service) ExecuteBatchTestStage(ctx context.Context, principal domainidentity.Principal, run domainworkflow.Run, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if err := s.authorizeWrite(ctx, principal); err != nil {
		return node, err
	}
	target := snapshot.Target
	if err := s.authorizePlanWrite(ctx, principal, target.ApplicationID); err != nil {
		return node, err
	}
	binding, err := s.environmentBinding(ctx, principal, target.ApplicationEnvironmentID, target.ApplicationID)
	if err != nil {
		return node, err
	}
	plans, err := s.batchTestPlans(ctx, principal, binding, target.ServiceID)
	if err != nil {
		return node, err
	}
	if len(plans) == 0 {
		node.Status, node.Summary = "completed", "no test plans configured"
		return node, nil
	}
	return s.executeBatchTestPlans(ctx, principal, run, node, binding, plans, batchTestBundle(run, snapshot, node))
}

func (s *Service) executeBatchTestPlans(ctx context.Context, principal domainidentity.Principal, run domainworkflow.Run, node domainworkflow.NodeRun, binding domaincatalog.ApplicationEnvironment, plans []domaintest.TestPlan, bundleID string) (domainworkflow.NodeRun, error) {
	capability, ok := domainworkflow.NodeExecutionFrom(ctx)
	if !ok {
		capability = domainworkflow.NodeExecution{RunID: run.ID, NodeID: node.NodeID, Attempt: 1}
	}
	waiting := domainworkflow.NodeRun{}
	node.ReleaseBundleID = bundleID
	for _, plan := range plans {
		testRun, err := s.ensureBatchTestRun(ctx, principal, capability, node, run, binding, plan)
		if errors.Is(err, apperrors.ErrConflict) {
			node.Status, node.Summary = "failed", err.Error()
			return node, nil
		}
		if err != nil {
			return node, err
		}
		projected, err := s.projectBatchTestRun(ctx, node, testRun, run, binding)
		if err != nil || projected.Status == "failed" {
			return projected, err
		}
		if projected.Status == "waiting_execution" && waiting.ExecutionTaskID == "" {
			waiting = projected
		}
		node.Status, node.Summary = projected.Status, projected.Summary
	}
	if waiting.ExecutionTaskID != "" {
		return waiting, nil
	}
	node.Status, node.Summary = "completed", "all test plans passed with promotion-eligible target proof"
	return node, nil
}

func (s *Service) ensureBatchTestRun(ctx context.Context, principal domainidentity.Principal, capability domainworkflow.NodeExecution, node domainworkflow.NodeRun, run domainworkflow.Run, binding domaincatalog.ApplicationEnvironment, plan domaintest.TestPlan) (domaintest.TestRun, error) {
	id := capability.ResourceID("test-run/" + plan.ID)
	testRun, err := s.repo.GetTestRun(ctx, id)
	if !errors.Is(err, apperrors.ErrNotFound) {
		return testRun, err
	}
	if node.ExecutionTaskID != "" {
		existing, err := s.batchTestRun(ctx, node.ExecutionTaskID)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return existing, err
		}
		if err == nil && existing.TestPlanID == plan.ID {
			return existing, nil
		}
	}
	return s.triggerTestRun(ctx, principal, id, plan, binding, domaintest.TriggerTestRunInput{
		ApplicationEnvironmentID: binding.ID, ReleaseBundleID: node.ReleaseBundleID,
		TriggerSource: domaintest.TriggerSourceWorkflow, WorkflowRunID: run.ID, WorkflowNodeID: node.NodeID,
	})
}

func (s *Service) batchTestPlans(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, serviceID string) ([]domaintest.TestPlan, error) {
	floor, missingKeys, err := s.effectiveTestFloor(ctx, principal, binding)
	if err != nil {
		return nil, err
	}
	if len(missingKeys) > 0 {
		return nil, fmt.Errorf("%w: missing required test plan keys: %s", apperrors.ErrConflict, strings.Join(missingKeys, ", "))
	}
	if len(floor.RequiredTestPlanIDs) == 0 {
		enabled := true
		return s.repo.ListTestPlans(ctx, domaintest.TestPlanFilter{ApplicationID: binding.ApplicationID, ServiceID: serviceID, Enabled: &enabled, Limit: 1})
	}
	plans := make([]domaintest.TestPlan, 0, len(floor.RequiredTestPlanIDs))
	for _, id := range floor.RequiredTestPlanIDs {
		plan, err := s.repo.GetTestPlan(ctx, id)
		if err != nil {
			return nil, err
		}
		if plan.ApplicationID != binding.ApplicationID || !plan.Enabled {
			return nil, fmt.Errorf("%w: required test plan %q is disabled or outside the application", apperrors.ErrConflict, id)
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func (s *Service) batchTestRun(ctx context.Context, id string) (domaintest.TestRun, error) {
	run, err := s.repo.GetTestRunByExecutionTaskID(ctx, id)
	if errors.Is(err, apperrors.ErrNotFound) {
		return s.repo.GetTestRun(ctx, id)
	}
	return run, err
}

func batchTestBundle(run domainworkflow.Run, snapshot domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) string {
	if node.ReleaseBundleID != "" {
		return node.ReleaseBundleID
	}
	for _, upstream := range run.NodeRuns {
		if snapshot.BuildNodeID != "" && upstream.NodeID == snapshot.BuildNodeID {
			return upstream.ReleaseBundleID
		}
	}
	return snapshot.Target.ReleaseBundleID
}

func (s *Service) projectBatchTestRun(ctx context.Context, node domainworkflow.NodeRun, testRun domaintest.TestRun, run domainworkflow.Run, binding domaincatalog.ApplicationEnvironment) (domainworkflow.NodeRun, error) {
	if !matchesBatchTestRunScope(node, testRun, run, binding) {
		return node, apperrors.ErrAccessDenied
	}
	node.ExecutionTaskID = testRun.ExecutionTaskID
	if node.ExecutionTaskID == "" {
		node.ExecutionTaskID = testRun.ID
	}
	node.ReleaseBundleID = testRun.ReleaseBundleID
	if testRun.Status == domaintest.RunStatusQueued || testRun.Status == domaintest.RunStatusRunning {
		settled, changed, err := s.trySettleQueuedBatchTestRun(ctx, testRun)
		if err != nil {
			return node, err
		}
		if changed {
			return s.projectBatchTestRun(ctx, node, settled, run, binding)
		}
		node.Status, node.Summary = "waiting_execution", "waiting for test result"
		return node, nil
	}
	node.Status, node.Summary = batchTestRunTerminalOutcome(testRun)
	return node, nil
}

func matchesBatchTestRunScope(node domainworkflow.NodeRun, testRun domaintest.TestRun, run domainworkflow.Run, binding domaincatalog.ApplicationEnvironment) bool {
	return testRun.ApplicationID == binding.ApplicationID &&
		testRun.ApplicationEnvironmentID == binding.ID &&
		testRun.WorkflowRunID == run.ID &&
		testRun.WorkflowNodeID == node.NodeID
}

func (s *Service) trySettleQueuedBatchTestRun(ctx context.Context, testRun domaintest.TestRun) (domaintest.TestRun, bool, error) {
	if testRun.ExecutionTaskID == "" || s.execution == nil {
		return testRun, false, nil
	}
	task, err := s.execution.GetExecutionTask(ctx, testRun.ExecutionTaskID)
	if err != nil {
		return testRun, false, err
	}
	if terminalTestTaskStatus(task.Status) == "" {
		return testRun, false, nil
	}
	if err := s.SettleExecutionTaskCallback(ctx, task); err != nil {
		return testRun, false, err
	}
	settled, err := s.repo.GetTestRun(ctx, testRun.ID)
	if err != nil {
		return testRun, false, err
	}
	changed := settled.Status != testRun.Status && settled.Status != domaintest.RunStatusQueued && settled.Status != domaintest.RunStatusRunning
	return settled, changed, nil
}

func batchTestRunTerminalOutcome(testRun domaintest.TestRun) (string, string) {
	if testRun.Status == domaintest.RunStatusPassed {
		if testRun.VerdictScope == domaintest.VerdictScopePromotionEligible {
			return "completed", "test passed with promotion-eligible target proof"
		}
		return "failed", appendInvalidationReason("test passed with diagnostic-only evidence", testRun.InvalidationReason)
	}
	return "failed", appendInvalidationReason("test run "+testRun.Status, testRun.InvalidationReason)
}

func appendInvalidationReason(summary, reason string) string {
	if reason == "" {
		return summary
	}
	return summary + " (" + reason + ")"
}
