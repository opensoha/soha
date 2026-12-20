package execution

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type Repository interface {
	ListReleaseBundles(context.Context, domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error)
	GetReleaseBundle(context.Context, string) (domaindelivery.ReleaseBundle, error)
	GetReleaseBundleForUpdate(context.Context, string) (domaindelivery.ReleaseBundle, error)
	CreateReleaseBundle(context.Context, domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error)
	UpdateReleaseBundle(context.Context, domaindelivery.ReleaseBundle) (domaindelivery.ReleaseBundle, error)

	ListExecutionTasks(context.Context, domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error)
	GetExecutionTask(context.Context, string) (domaindelivery.ExecutionTask, error)
	WithExecutionCreation(context.Context, func(context.Context) error) error
	WithExecutionTaskForUpdate(context.Context, string, func(context.Context, domaindelivery.ExecutionTask) error) error
	WithExecutionCallback(context.Context, string, func(context.Context, domaindelivery.ExecutionTask) error) error
	ClaimExecutionTaskWithLabels(context.Context, []string, string, string, map[string]string) (domaindelivery.ExecutionTask, error)
	CreateExecutionTask(context.Context, domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error)
	UpdateExecutionTask(context.Context, domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error)
	ListExecutionLogs(context.Context, string, int) ([]domaindelivery.ExecutionLog, error)
	CreateExecutionLog(context.Context, domaindelivery.ExecutionLog) error
	CreateExecutionCallback(context.Context, domaindelivery.ExecutionCallback) error
	ListExecutionArtifacts(context.Context, string) ([]domaindelivery.ExecutionArtifact, error)
	ListExecutionArtifactsByBundle(context.Context, string) ([]domaindelivery.ExecutionArtifact, error)
	FindExecutionCallbackArtifact(context.Context, domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error)
	UpsertExecutionArtifact(context.Context, domaindelivery.ExecutionArtifact) (domaindelivery.ExecutionArtifact, error)
}

type Service struct {
	repo                 Repository
	builds               BuildRecordRepository
	releases             ReleaseRecordRepository
	clusters             ClusterRuntime
	httpClient           *http.Client
	jobConfigMu          sync.RWMutex
	jobConfig            JobRuntimeOptions
	runnerToken          string
	permissions          *appaccess.PermissionResolver
	secretLeases         SecretLeaseService
	runnerIdentities     RunnerIdentityReader
	payloadHydrator      ExecutionTaskHydrator
	claimPayloadEnricher func(context.Context, *domaindelivery.ExecutionTask) error
	workflowSink         WorkflowExecutionTaskSink
	resultSinksMu        sync.RWMutex
	resultSinks          []ExecutionTaskSink
	outpostMonitorOnce   sync.Once
	proxyMonitorOnce     sync.Once
	radiusMonitorOnce    sync.Once
	pipelines            ExternalPipelineResolver
	pipelineImages       BuildImageVerifier
	uploadTickets        ArtifactUploadTicketRepository
	uploadStore          ArtifactObjectStorage
	testRunCallback      func(context.Context, domaindelivery.ExecutionTask) error
	vmDeployCallback     func(context.Context, domaindelivery.ExecutionTask) error
}

type ExecutionTaskRetryValidator interface {
	ValidateExecutionTaskRetry(context.Context, domaindelivery.ExecutionTask) error
}

type ExecutionTaskHydrator interface {
	HydrateExecutionTask(context.Context, domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error)
}

func (s *Service) SetExecutionTaskHydrator(hydrator ExecutionTaskHydrator) {
	s.payloadHydrator = hydrator
}

func (s *Service) SetClaimPayloadEnricher(enrich func(context.Context, *domaindelivery.ExecutionTask) error) {
	s.claimPayloadEnricher = enrich
}

type SecretLeaseService interface {
	IssueLease(context.Context, domainidentity.Principal, []domainsecret.Reference, domainsecret.Target, string, string, string) (*domainsecret.LeaseGrant, error)
	RevokeSubjectLeases(context.Context, string, string) error
}

type JobRuntimeOptions struct {
	ClusterID, Namespace, Image, GitImage string
	TTLSeconds                            int
}

type BuildRecordRepository interface {
	GetByExecutionTaskID(context.Context, string) (domainbuild.Record, error)
	Update(context.Context, domainbuild.Record) (domainbuild.Record, error)
}

type ReleaseRecordRepository interface {
	GetByExecutionTaskID(context.Context, string) (domainrelease.Record, error)
	Update(context.Context, domainrelease.Record) (domainrelease.Record, error)
}

type WorkflowExecutionTaskSink interface {
	RecordExecutionTaskResult(context.Context, domaindelivery.ExecutionTask) error
}

type ExecutionTaskSink interface {
	RecordExecutionTaskResult(context.Context, domaindelivery.ExecutionTask) error
}

const (
	executionMonitorInterval = 15 * time.Second
	runtimeCancelHTTPTimeout = 10 * time.Second
)

func New(repo Repository, builds BuildRecordRepository, releases ReleaseRecordRepository, clusters ClusterRuntime, jobClusterID, jobNamespace, jobImage, jobGitImage string, jobTTLSeconds int, runnerToken string, permissions *appaccess.PermissionResolver) *Service {
	if strings.TrimSpace(jobNamespace) == "" {
		jobNamespace = "soha-system"
	}
	if strings.TrimSpace(jobImage) == "" {
		jobImage = "alpine:3.20"
	}
	if strings.TrimSpace(jobGitImage) == "" {
		jobGitImage = "alpine/git:2.47.2"
	}
	if jobTTLSeconds <= 0 {
		jobTTLSeconds = 3600
	}
	service := &Service{
		repo:        repo,
		builds:      builds,
		releases:    releases,
		clusters:    clusters,
		httpClient:  &http.Client{Timeout: runtimeCancelHTTPTimeout},
		runnerToken: strings.TrimSpace(runnerToken),
		permissions: permissions,
	}
	service.uploadTickets, _ = repo.(ArtifactUploadTicketRepository)
	service.SetJobRuntimeOptions(JobRuntimeOptions{ClusterID: jobClusterID, Namespace: jobNamespace, Image: jobImage, GitImage: jobGitImage, TTLSeconds: jobTTLSeconds})
	return service
}

func (s *Service) runtimeHTTPClient() *http.Client {
	if s != nil && s.httpClient != nil {
		return s.httpClient
	}
	return &http.Client{Timeout: runtimeCancelHTTPTimeout}
}

func (s *Service) SetJobRuntimeOptions(options JobRuntimeOptions) {
	if strings.TrimSpace(options.Namespace) == "" {
		options.Namespace = "soha-system"
	}
	if strings.TrimSpace(options.Image) == "" {
		options.Image = "alpine:3.20"
	}
	if strings.TrimSpace(options.GitImage) == "" {
		options.GitImage = "alpine/git:2.47.2"
	}
	if options.TTLSeconds <= 0 {
		options.TTLSeconds = 3600
	}
	options.ClusterID = strings.TrimSpace(options.ClusterID)
	options.Namespace = strings.TrimSpace(options.Namespace)
	options.Image = strings.TrimSpace(options.Image)
	options.GitImage = strings.TrimSpace(options.GitImage)
	s.jobConfigMu.Lock()
	s.jobConfig = options
	s.jobConfigMu.Unlock()
}

func (s *Service) SetSecretLeaseService(service SecretLeaseService) {
	s.secretLeases = service
}

func (s *Service) SetTestRunCallbackHandler(handler func(context.Context, domaindelivery.ExecutionTask) error) {
	s.testRunCallback = handler
}

func (s *Service) SetVMDeployCallbackHandler(handler func(context.Context, domaindelivery.ExecutionTask) error) {
	s.vmDeployCallback = handler
}

func (s *Service) jobRuntimeOptions() JobRuntimeOptions {
	s.jobConfigMu.RLock()
	defer s.jobConfigMu.RUnlock()
	return s.jobConfig
}

func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	go s.monitorLoop(ctx)
}

func (s *Service) SetWorkflowExecutionTaskSink(sink WorkflowExecutionTaskSink) {
	if s == nil {
		return
	}
	s.workflowSink = sink
}

func (s *Service) AddExecutionTaskSink(sink ExecutionTaskSink) {
	if s == nil || sink == nil {
		return
	}
	s.resultSinksMu.Lock()
	defer s.resultSinksMu.Unlock()
	s.resultSinks = append(s.resultSinks, sink)
}

func (s *Service) GetExecutionTaskInternal(ctx context.Context, taskID string) (domaindelivery.ExecutionTask, error) {
	task, err := s.repo.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	task.OperationState = domaindelivery.BuildOperationState(task, time.Now().UTC())
	return task, err
}

type BuildPlan struct {
	ApplicationID            string
	ApplicationEnvironmentID string
	Version                  string
	SourceType               string
	ProviderKind             string
	TargetKind               string
	ArtifactKind             string
	ArtifactRef              string
	RequiredRunnerLabels     map[string]string
	Metadata                 map[string]any
	AssociateProjection      ProjectionAssociation
}

type ReleasePlan struct {
	ApplicationID            string
	ApplicationEnvironmentID string
	ReleaseBundleID          string
	Version                  string
	SourceType               string
	ProviderKind             string
	TargetKind               string
	ArtifactRef              string
	Metadata                 map[string]any
	AssociateProjection      ProjectionAssociation
}

// ProjectionAssociation persists the owning record before a runner can see the task.
type ProjectionAssociation func(context.Context, domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask) error

func (s *Service) ClaimExecutionTask(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string) (domaindelivery.ExecutionTask, error) {
	return s.ClaimExecutionTaskWithLabels(ctx, providerKinds, agentID, runtimeEndpoint, nil)
}

const ArtifactSigningSecretPurpose = "artifact_signing"

type runnerClaimAuthenticationKey struct{}

func WithRunnerClaimAuthentication(ctx context.Context, serviceAccountID string) context.Context {
	return context.WithValue(ctx, runnerClaimAuthenticationKey{}, serviceAccountID)
}

func (s *Service) ClaimExecutionTaskWithLabels(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string, runnerLabels map[string]string) (domaindelivery.ExecutionTask, error) {
	agentID, runtimeEndpoint = strings.TrimSpace(agentID), strings.TrimSpace(runtimeEndpoint)
	if agentID == "" {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: agentID is required", apperrors.ErrInvalidArgument)
	}
	task, err := s.claimAuthorizedRunnerTask(ctx, providerKinds, agentID, runtimeEndpoint, runnerLabels)
	if err != nil {
		return task, err
	}
	if len(task.SecretRefs) > 0 {
		if s.secretLeases == nil {
			return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: secret lease service is not configured", apperrors.ErrInvalidArgument)
		}
		task.SecretLease, err = s.secretLeases.IssueLease(ctx, task.SecretPrincipal, task.SecretRefs, executionSecretBindingTarget(task), "execution_task", task.ID, agentID)
	}
	if err == nil {
		var hydrated domaindelivery.ExecutionTask
		hydrated, err = s.hydrateExecutionClaim(ctx, task)
		if err != nil {
			s.failExecutionClaim(ctx, task, "execution authorization or frozen preparation is no longer available")
			return domaindelivery.ExecutionTask{}, err
		}
		task = hydrated
		if s.claimPayloadEnricher != nil {
			// Download credentials belong only to the claim response.
			task.Payload = mergeMaps(nil, task.Payload)
			if err := s.claimPayloadEnricher(ctx, &task); err != nil {
				s.failExecutionClaim(ctx, task, "execution claim payload is unavailable")
				return domaindelivery.ExecutionTask{}, err
			}
		}
	}
	task.OperationState = domaindelivery.BuildOperationState(task, time.Now().UTC())
	return task, err
}

func (s *Service) claimAuthorizedRunnerTask(ctx context.Context, providerKinds []string, agentID, runtimeEndpoint string, runnerLabels map[string]string) (domaindelivery.ExecutionTask, error) {
	serviceAccountID, external := ctx.Value(runnerClaimAuthenticationKey{}).(string)
	trustedAuth := serviceAccountID != "" && serviceAccountID == agentID
	var identity domaindelivery.RunnerIdentity
	var registered bool
	if trustedAuth {
		var err error
		identity, registered, err = s.readRunnerIdentity(ctx, agentID)
		if err != nil {
			return domaindelivery.ExecutionTask{}, err
		}
	}
	trusted := trustedAuth && registered && identity.Enabled && identity.AllowSecretLease
	var trustedLabels map[string]string
	if trusted {
		trustedLabels = identity.TrustedLabels
	}
	var task domaindelivery.ExecutionTask
	// A denied claim must roll back the queue change and leave the task available to an authorized runner.
	err := s.repo.WithExecutionCreation(ctx, func(ctx context.Context) error {
		var err error
		task, err = s.claimExecutionForRunner(ctx, providerKinds, agentID, runtimeEndpoint, runnerLabels, trusted, trustedLabels)
		if err != nil {
			return err
		}
		if len(task.SecretRefs) > 0 && ((external && !trustedAuth) || (registered && !trusted)) {
			return apperrors.ErrAccessDenied
		}
		if taskRequiresTrustedRunner(task) && !authorizedTrustedRunnerTask(task, trusted, identity) {
			return apperrors.ErrAccessDenied
		}
		return nil
	})
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return task, nil
}

func authorizedTrustedRunnerTask(task domaindelivery.ExecutionTask, trusted bool, identity domaindelivery.RunnerIdentity) bool {
	if !trusted || !domaindelivery.RunnerLabelsMatch(task.RequiredRunnerLabels, identity.TrustedLabels) {
		return false
	}
	purpose := task.SecretTarget.Purpose
	return len(task.SecretRefs) == 0 || (purpose != "" && slices.Contains(identity.AllowedSecretPurposes, purpose))
}

func executionSecretBindingTarget(task domaindelivery.ExecutionTask) domainsecret.Target {
	target := task.SecretTarget
	// The runner's signing authorization is separate from the existing project secret binding.
	if task.TaskKind == "build" && target.Type == "project" && target.Purpose == ArtifactSigningSecretPurpose {
		target.Purpose = ""
	}
	return target
}

func (s *Service) failExecutionClaim(ctx context.Context, task domaindelivery.ExecutionTask, message string) {
	failure := map[string]any{"error": message, "helm": map[string]any{"stopped": true}}
	if task.TaskKind == "vm_ssh_command" {
		failure = map[string]any{"sshCommand": map[string]any{"sessionId": task.ID, "agentId": task.ClaimedByAgentID, "commandDigest": task.Payload["commandDigest"], "effect": "not_started", "stopped": true}}
	}
	if task.TaskKind == domaindelivery.VMTaskKindDeploy {
		failure = map[string]any{"targetEffectiveStatus": domaindelivery.VMEffectiveUnchanged, "verificationStatus": domaindelivery.VMVerifyFailed, "errorMessage": message}
	}
	failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = s.RecordCallback(failureCtx, domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "failed", Payload: failure})
}

func (s *Service) ListReleaseBundles(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ReleaseBundleFilter) ([]domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	return s.repo.ListReleaseBundles(ctx, filter)
}

func (s *Service) GetReleaseBundle(ctx context.Context, principal domainidentity.Principal, bundleID string) (domaindelivery.ReleaseBundle, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return domaindelivery.ReleaseBundle{}, err
	}
	return s.repo.GetReleaseBundle(ctx, strings.TrimSpace(bundleID))
}

func (s *Service) ListExecutionTasks(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ExecutionTaskFilter) ([]domaindelivery.ExecutionTask, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	items, err := s.repo.ListExecutionTasks(ctx, filter)
	filtered := make([]domaindelivery.ExecutionTask, 0, len(items))
	for _, item := range items {
		if item.TaskKind != "vm_ssh_command" {
			filtered = append(filtered, domaindelivery.PublicExecutionTask(item))
		}
	}
	items = filtered
	return domaindelivery.WithOperationStates(items, time.Now().UTC()), err
}

func (s *Service) GetExecutionTask(ctx context.Context, principal domainidentity.Principal, taskID string) (domaindelivery.ExecutionTask, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	task, err := s.repo.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err == nil && task.TaskKind == "vm_ssh_command" {
		return domaindelivery.ExecutionTask{}, apperrors.ErrUnsupportedOperation
	}
	// View permission does not grant the runner's callback capability.
	task = domaindelivery.PublicExecutionTask(task)
	return domaindelivery.WithOperationState(task, time.Now().UTC()), err
}

func (s *Service) ListExecutionLogs(ctx context.Context, principal domainidentity.Principal, taskID string, limit int) ([]domaindelivery.ExecutionLog, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	task, err := s.repo.GetExecutionTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.TaskKind == "vm_ssh_command" {
		return nil, apperrors.ErrUnsupportedOperation
	}
	return s.repo.ListExecutionLogs(ctx, strings.TrimSpace(taskID), limit)
}

func (s *Service) ListExecutionArtifacts(ctx context.Context, principal domainidentity.Principal, taskID string) ([]domaindelivery.ExecutionArtifact, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryExecutionTasksView); err != nil {
		return nil, err
	}
	return s.repo.ListExecutionArtifacts(ctx, strings.TrimSpace(taskID))
}

func (s *Service) ListReleaseBundleArtifacts(ctx context.Context, principal domainidentity.Principal, bundleID string) ([]domaindelivery.ExecutionArtifact, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	return s.repo.ListExecutionArtifactsByBundle(ctx, strings.TrimSpace(bundleID))
}

func (s *Service) CancelExecutionTask(ctx context.Context, taskID string, input domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error) {
	task, err := s.repo.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if domaindelivery.IsPrivateRuntimeTask(task) {
		return domaindelivery.ExecutionTask{}, apperrors.ErrAccessDenied
	}
	if isVMPackageTask(task) {
		return s.cancelVMPackageTask(ctx, task.ID, firstNonEmpty(input.Reason, "canceled from control plane"))
	}
	if domaindelivery.RequiresStopConfirmation(task) {
		return s.cancelDeliveryTask(ctx, task.ID, firstNonEmpty(input.Reason, "canceled from control plane"))
	}
	if !isCancelableTaskStatus(task.Status) {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: task %s cannot be canceled from status %s", apperrors.ErrInvalidArgument, task.ID, task.Status)
	}
	now := time.Now().UTC()
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "canceled from control plane"
	}
	payload := map[string]any{
		"executionTaskStatus": "canceled",
		"canceledAt":          now.Format(time.RFC3339),
		"cancelReason":        reason,
	}
	task.Status = "canceled"
	if task.TaskKind != "vm_ssh_command" {
		task.AttemptCount = maxInt(task.AttemptCount, 1)
	}
	task.Result = mergeMaps(task.Result, payload)
	task.LastHeartbeatAt = &now
	task.FinishedAt = &now
	task.UpdatedAt = now
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if s.secretLeases != nil {
		_ = s.secretLeases.RevokeSubjectLeases(ctx, "execution_task", updated.ID)
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: updated.ID,
		LogLevel:        "warn",
		Message:         fmt.Sprintf("execution task canceled: %s", reason),
		Metadata:        payload,
		CreatedAt:       now,
	})
	if updated.TaskKind == "vm_ssh_command" {
		return domaindelivery.WithOperationState(updated, time.Now().UTC()), s.notifyExecutionTaskSinks(ctx, updated)
	}
	_ = s.stopK8sJobExecution(ctx, updated, reason)
	_ = s.stopRemoteRuntimeTask(ctx, updated.ID, updated.Result, reason)
	if strings.TrimSpace(updated.ReleaseBundleID) != "" {
		_ = s.updateTaskReleaseBundle(ctx, updated, now)
	}
	_ = s.persistArtifacts(ctx, updated)
	switch updated.TaskKind {
	case "build":
		_ = s.syncBuildRecord(ctx, updated)
	case "release":
		_ = s.syncReleaseRecord(ctx, updated)
	}
	if err := s.notifyWorkflowExecutionTaskResult(ctx, updated); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if err := s.notifyExecutionTaskSinks(ctx, updated); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return domaindelivery.WithOperationState(updated, time.Now().UTC()), nil
}

func isVMPackageTask(task domaindelivery.ExecutionTask) bool {
	return task.TaskKind == domaindelivery.VMTaskKindDeploy || task.TaskKind == domaindelivery.VMTaskKindProbe
}

func (s *Service) cancelVMPackageTask(ctx context.Context, taskID, reason string) (domaindelivery.ExecutionTask, error) {
	var updated domaindelivery.ExecutionTask
	err := s.repo.WithExecutionTaskForUpdate(ctx, taskID, func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		updated = task
		now := time.Now().UTC()
		switch task.Status {
		case "queued":
			task.Status, task.FinishedAt = "canceled", &now
		case "dispatching", "running":
			task.Status = domaindelivery.VMExecCancelRequested
		default:
			return nil
		}
		task.UpdatedAt = now
		task.Result = mergeMaps(task.Result, map[string]any{
			"executionTaskStatus": task.Status, "cancelReason": reason, "cancelRequestedAt": now.Format(time.RFC3339),
		})
		var err error
		updated, err = s.updateExecutionTask(ctx, task)
		return err
	})
	if err == nil && isStrictTerminalTaskStatus(updated.Status) {
		err = s.notifyExecutionTaskSinks(ctx, updated)
	}
	return domaindelivery.WithOperationState(updated, time.Now().UTC()), err
}

func (s *Service) notifyExecutionTaskSinks(ctx context.Context, task domaindelivery.ExecutionTask) error {
	s.resultSinksMu.RLock()
	sinks := append([]ExecutionTaskSink(nil), s.resultSinks...)
	s.resultSinksMu.RUnlock()
	for _, sink := range sinks {
		if sink == nil {
			continue
		}
		if err := sink.RecordExecutionTaskResult(ctx, task); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) RetryExecutionTask(ctx context.Context, taskID string, input domaindelivery.ExecutionTaskActionInput) (domaindelivery.ExecutionTask, error) {
	task, err := s.repo.GetExecutionTask(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if domaindelivery.IsPrivateRuntimeTask(task) {
		return domaindelivery.ExecutionTask{}, apperrors.ErrAccessDenied
	}
	if domaindelivery.IsInitializationWrite(task) {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: 首次发布结果不明，请核对原始创建回执与资源状态，禁止重放初始化", apperrors.ErrConflict)
	}
	if task.TaskKind == "vm_ssh_command" {
		return task, apperrors.ErrUnsupportedOperation
	}
	if domaindelivery.RequiresStopConfirmation(task) {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: retry delivery targets in a new batch to preserve their execution history", apperrors.ErrInvalidArgument)
	}
	if !isRetryableTaskStatus(task.Status) {
		return domaindelivery.ExecutionTask{}, fmt.Errorf("%w: task %s cannot be retried from status %s", apperrors.ErrInvalidArgument, task.ID, task.Status)
	}
	if validator, ok := s.payloadHydrator.(ExecutionTaskRetryValidator); ok {
		if err := validator.ValidateExecutionTaskRetry(ctx, task); err != nil {
			return domaindelivery.ExecutionTask{}, err
		}
	} else if domaindelivery.RequiresManifestAdmission(task) || strings.HasPrefix(task.TaskKind, "helm_") {
		return domaindelivery.ExecutionTask{}, apperrors.ErrUnsupportedOperation
	}
	now := time.Now().UTC()
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		reason = "retry requested from control plane"
	}
	updated, err := s.requeueExecutionTask(ctx, task, reason, now)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if isStrictTerminalTaskStatus(updated.Status) && s.secretLeases != nil {
		_ = s.secretLeases.RevokeSubjectLeases(ctx, "execution_task", updated.ID)
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: updated.ID,
		LogLevel:        "info",
		Message:         fmt.Sprintf("execution task re-queued: %s", reason),
		Metadata: map[string]any{
			"previousStatus": task.Status,
			"retryReason":    reason,
		},
		CreatedAt: now,
	})
	dispatched, dispatchErr := s.dispatchExecutionTask(ctx, updated)
	if dispatchErr == nil {
		updated = dispatched
	}
	_ = s.syncCurrentExecutionRecord(ctx, updated)
	return domaindelivery.WithOperationState(updated, time.Now().UTC()), nil
}

func (s *Service) requeueExecutionTask(ctx context.Context, task domaindelivery.ExecutionTask, reason string, now time.Time) (domaindelivery.ExecutionTask, error) {
	var updated domaindelivery.ExecutionTask
	err := s.repo.WithExecutionTaskForUpdate(ctx, task.ID, func(ctx context.Context, current domaindelivery.ExecutionTask) error {
		if current.CallbackToken != task.CallbackToken || current.AttemptCount != task.AttemptCount || current.Status != task.Status {
			return fmt.Errorf("%w: execution attempt changed before retry", apperrors.ErrConflict)
		}
		current.Result = map[string]any{
			"previousStatus":      current.Status,
			"previousResult":      current.Result,
			"retryRequestedAt":    now.Format(time.RFC3339),
			"retryReason":         reason,
			"executionTaskStatus": "queued",
		}
		current.Status = "queued"
		current.MaxRetries = maxInt(current.MaxRetries, current.AttemptCount+1)
		current.CallbackToken = uuid.NewString()
		current.StartedAt, current.LastHeartbeatAt, current.FinishedAt = nil, nil, nil
		current.UpdatedAt = now
		var err error
		updated, err = s.updateExecutionTask(ctx, current)
		if err != nil {
			return err
		}
		if err := s.resetRetryBundle(ctx, updated, reason, now); err != nil {
			return err
		}
		switch updated.TaskKind {
		case "build":
			return s.syncBuildRecord(ctx, updated)
		case "release":
			return s.syncReleaseRecord(ctx, updated)
		default:
			return nil
		}
	})
	return updated, err
}

func (s *Service) resetRetryBundle(ctx context.Context, task domaindelivery.ExecutionTask, reason string, now time.Time) error {
	if task.TaskKind == "test_plan" || strings.TrimSpace(task.ReleaseBundleID) == "" {
		return nil
	}
	bundle, err := s.repo.GetReleaseBundleForUpdate(ctx, task.ReleaseBundleID)
	if err != nil {
		return err
	}
	prepareBundleForRetry(&bundle, task, reason, now)
	_, err = s.repo.UpdateReleaseBundle(ctx, bundle)
	return err
}

func buildExecutionTimeout(plan BuildPlan) int {
	if strings.HasPrefix(plan.ProviderKind, "buildpacks_runner.") {
		seconds, err := strconv.Atoi(valueAsString(plan.Metadata["buildTimeoutSeconds"]))
		if err == nil && seconds > 0 && seconds <= 3600 {
			return seconds
		}
	}
	return 300
}

func (s *Service) StartBuildExecution(ctx context.Context, plan BuildPlan) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	return s.startExecution(ctx, plan.AssociateProjection, func(ctx context.Context, token string) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
		return s.createBuildExecution(ctx, plan, token)
	})
}

func (s *Service) createBuildExecution(ctx context.Context, plan BuildPlan, token string) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	outputKind := firstNonEmpty(plan.ArtifactKind, valueAsString(plan.Metadata["outputKind"]), domaindelivery.ArtifactKindOCIImage)
	payload := ensureMap(plan.Metadata)
	if outputKind != domaindelivery.ArtifactKindOCIImage || valueAsString(payload["outputKind"]) != "" {
		payload = mergeMaps(payload, map[string]any{"outputKind": outputKind})
	}
	labels := plan.RequiredRunnerLabels
	if len(labels) == 0 {
		labels = buildRunnerLabels(plan.Metadata["requiredRunnerLabels"])
	}

	bundle, err := s.repo.CreateReleaseBundle(ctx, domaindelivery.ReleaseBundle{
		ID:                       "bundle:" + uuid.NewString(),
		ApplicationID:            strings.TrimSpace(plan.ApplicationID),
		ApplicationEnvironmentID: strings.TrimSpace(plan.ApplicationEnvironmentID),
		Version:                  resolveVersion(plan.Version),
		SourceType:               firstNonEmpty(plan.SourceType, "build"),
		Status:                   "building",
		ArtifactKind:             outputKind,
		SignatureStatus:          domaindelivery.SignatureStatusUnsigned,
		ArtifactRef:              strings.TrimSpace(plan.ArtifactRef),
		Metadata:                 ensureMap(plan.Metadata),
		CreatedAt:                time.Now().UTC(),
		UpdatedAt:                time.Now().UTC(),
	})
	if err != nil {
		return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, err
	}
	task, err := s.repo.CreateExecutionTask(ctx, domaindelivery.ExecutionTask{
		ID:                       "task:" + uuid.NewString(),
		ReleaseBundleID:          bundle.ID,
		ApplicationID:            bundle.ApplicationID,
		ApplicationEnvironmentID: bundle.ApplicationEnvironmentID,
		TaskKind:                 "build",
		ProviderKind:             firstNonEmpty(plan.ProviderKind, "k8s_job_runner"),
		TargetKind:               firstNonEmpty(plan.TargetKind, "k8s_workload"),
		Status:                   "queued",
		QueueKey:                 bundle.ApplicationID,
		LockKey:                  bundle.ApplicationID + ":build",
		MaxRetries:               1,
		AttemptCount:             0,
		TimeoutSeconds:           buildExecutionTimeout(plan),
		CallbackToken:            token,
		Payload:                  payload,
		RequiredRunnerLabels:     labels,
		Result:                   map[string]any{},
		CreatedAt:                time.Now().UTC(),
		UpdatedAt:                time.Now().UTC(),
	})
	return bundle, task, err
}

func (s *Service) CompleteBuildExecution(ctx context.Context, bundleID, taskID, artifactRef, artifactDigest string, result map[string]any) error {
	task, err := s.repo.GetExecutionTask(ctx, taskID)
	if err != nil {
		return err
	}
	if task.TaskKind != "build" || task.ReleaseBundleID != bundleID {
		return fmt.Errorf("%w: build task does not belong to the selected bundle", apperrors.ErrInvalidArgument)
	}
	result = mergeMaps(mergeMaps(map[string]any{}, result), map[string]any{"image": artifactRef, "imageDigest": artifactDigest})
	_, err = s.RecordCallback(ctx, domaindelivery.ExecutionCallbackInput{CallbackToken: task.CallbackToken, Status: "completed", Payload: result})
	return err
}

func (s *Service) StartReleaseExecution(ctx context.Context, plan ReleasePlan) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	return s.startExecution(ctx, plan.AssociateProjection, func(ctx context.Context, token string) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
		return s.createReleaseExecution(ctx, plan, token)
	})
}

func (s *Service) createReleaseExecution(ctx context.Context, plan ReleasePlan, token string) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	if strings.TrimSpace(plan.ReleaseBundleID) == "" {
		return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, fmt.Errorf("%w: releaseBundleId referencing a completed build is required", apperrors.ErrInvalidArgument)
	}
	bundle, err := s.repo.GetReleaseBundle(ctx, plan.ReleaseBundleID)
	if err != nil {
		return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, err
	}
	if err := validatePublishableBundle(bundle); err != nil {
		return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, err
	}
	task, err := s.repo.CreateExecutionTask(ctx, domaindelivery.ExecutionTask{
		ID:                       "task:" + uuid.NewString(),
		ReleaseBundleID:          bundle.ID,
		ApplicationID:            bundle.ApplicationID,
		ApplicationEnvironmentID: bundle.ApplicationEnvironmentID,
		TaskKind:                 "release",
		ProviderKind:             firstNonEmpty(plan.ProviderKind, "k8s_job_runner"),
		TargetKind:               firstNonEmpty(plan.TargetKind, "k8s_workload"),
		Status:                   "queued",
		QueueKey:                 bundle.ApplicationID,
		LockKey:                  bundle.ApplicationID + ":release",
		MaxRetries:               1,
		AttemptCount:             0,
		TimeoutSeconds:           300,
		CallbackToken:            token,
		Payload:                  ensureMap(plan.Metadata),
		Result:                   map[string]any{},
		CreatedAt:                time.Now().UTC(),
		UpdatedAt:                time.Now().UTC(),
	})
	return bundle, task, err
}

func (s *Service) startExecution(ctx context.Context, associate ProjectionAssociation, create func(context.Context, string) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error)) (domaindelivery.ReleaseBundle, domaindelivery.ExecutionTask, error) {
	var bundle domaindelivery.ReleaseBundle
	var task domaindelivery.ExecutionTask
	token := uuid.NewString()
	prepare := func(ctx context.Context) error {
		var err error
		bundle, task, err = create(ctx, token)
		if err != nil || associate == nil || task.CallbackToken != token {
			return err
		}
		return associate(ctx, bundle, task)
	}
	var err error
	if associate == nil {
		err = prepare(ctx)
	} else {
		err = s.repo.WithExecutionCreation(ctx, prepare)
	}
	if err != nil {
		return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, err
	}
	if associate != nil && task.CallbackToken != token {
		// A workflow can return an existing task. Take its row lock only after
		// the creation transaction has released the run lock, then recheck the fence.
		err = s.repo.WithExecutionTaskForUpdate(ctx, task.ID, func(ctx context.Context, current domaindelivery.ExecutionTask) error {
			var err error
			bundle, _, err = create(ctx, token)
			if err != nil {
				return err
			}
			task = current
			return associate(ctx, bundle, current)
		})
		if err != nil {
			return domaindelivery.ReleaseBundle{}, domaindelivery.ExecutionTask{}, err
		}
	}
	if dispatched, err := s.dispatchExecutionTask(ctx, task); err == nil {
		task = dispatched
		if associate != nil && task.Status != "queued" {
			_ = s.syncCurrentExecutionRecord(ctx, task)
		}
	}
	return bundle, domaindelivery.WithOperationState(task, time.Now().UTC()), nil
}

func (s *Service) syncCurrentExecutionRecord(ctx context.Context, task domaindelivery.ExecutionTask) error {
	if task.TaskKind != "build" && task.TaskKind != "release" {
		return nil
	}
	// A runner can finish while dispatch still holds an earlier snapshot.
	return s.repo.WithExecutionCallback(ctx, task.CallbackToken, func(ctx context.Context, current domaindelivery.ExecutionTask) error {
		if current.TaskKind == "build" {
			return s.syncBuildRecordResult(ctx, current, true)
		}
		return s.syncReleaseRecordResult(ctx, current, true)
	})
}

var immutableDigestPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+._-]*:[a-fA-F0-9]{32,}$`)

func validatePublishableBundle(bundle domaindelivery.ReleaseBundle) error {
	status := strings.ToLower(strings.TrimSpace(bundle.Status))
	if status != "ready" {
		return fmt.Errorf("%w: release bundle %s is not built successfully (status %q)", apperrors.ErrInvalidArgument, bundle.ID, bundle.Status)
	}
	if err := validateImmutableArtifact(bundle.ArtifactRef, bundle.ArtifactDigest); err != nil {
		return fmt.Errorf("%w: release bundle %s is not publishable: %v", apperrors.ErrInvalidArgument, bundle.ID, err)
	}
	return nil
}

func validateImmutableArtifact(ref, digest string) error {
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("artifactRef is required")
	}
	if !immutableDigestPattern.MatchString(strings.TrimSpace(digest)) {
		return fmt.Errorf("immutable artifact digest is required")
	}
	return nil
}

func (s *Service) CompleteReleaseExecution(ctx context.Context, bundleID, taskID, status string, result map[string]any) error {
	task, err := s.repo.GetExecutionTask(ctx, taskID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	task.Status = firstNonEmpty(status, "completed")
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.StartedAt = &now
	task.FinishedAt = &now
	task.Result = mergeMaps(task.Result, result)
	task.UpdatedAt = now
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return err
	}
	bundle, err := s.repo.GetReleaseBundle(ctx, bundleID)
	if err != nil {
		return err
	}
	bundle.Status = task.Status
	bundle.Metadata = mergeMaps(bundle.Metadata, result)
	bundle.UpdatedAt = now
	_, err = s.repo.UpdateReleaseBundle(ctx, bundle)
	if err != nil {
		return err
	}
	return s.syncReleaseRecord(ctx, updated)
}

func (s *Service) RecordCallback(ctx context.Context, input domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error) {
	var updated domaindelivery.ExecutionTask
	var replay bool
	err := s.repo.WithExecutionCallback(ctx, strings.TrimSpace(input.CallbackToken), func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		var err error
		input, err = validateExecutionCallback(ctx, task, input)
		if err != nil {
			return err
		}
		replay = isStrictTerminalTaskStatus(task.Status)
		updated, err = s.recordExecutionCallback(ctx, task, input)
		return err
	})
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if replay {
		s.logLateExecutionCallback(ctx, updated, input.Status)
	} else {
		s.recordExecutionCallbackLogs(ctx, updated.ID, input.Payload)
	}
	if err := s.notifyWorkflowExecutionTaskResult(ctx, updated); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if err := s.notifyExecutionTaskSinks(ctx, updated); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return domaindelivery.WithOperationState(updated, time.Now().UTC()), nil
}

func (s *Service) recordExecutionCallback(ctx context.Context, task domaindelivery.ExecutionTask, input domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error) {
	if err := s.repo.CreateExecutionCallback(ctx, domaindelivery.ExecutionCallback{
		ID:              uuid.NewString(),
		ExecutionTaskID: task.ID,
		ProviderKind:    task.ProviderKind,
		Status:          strings.TrimSpace(input.Status),
		Payload:         ensureMap(input.Payload),
		CreatedAt:       time.Now().UTC(),
	}); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if isStrictTerminalTaskStatus(task.Status) {
		return task, s.persistCallbackResult(ctx, task, true)
	}
	updated, err := s.applyExecutionCallback(ctx, task, input)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return updated, s.persistCallbackResult(ctx, updated, false)
}

func validateExecutionCallback(ctx context.Context, task domaindelivery.ExecutionTask, input domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionCallbackInput, error) {
	if err := domaindelivery.AuthorizePrivateRuntimeTask(ctx, task); err != nil {
		return domaindelivery.ExecutionCallbackInput{}, err
	}
	if domainbuild.IsExternalPipelineProvider(task.ProviderKind) {
		return domaindelivery.ExecutionCallbackInput{}, fmt.Errorf("%w: external CI tasks are reconciled through their source connection", apperrors.ErrAccessDenied)
	}
	input, err := normalizeHelmCallback(task, input)
	if err != nil {
		return domaindelivery.ExecutionCallbackInput{}, err
	}
	return normalizeSSHCallback(task, input)
}

func (s *Service) applyExecutionCallback(ctx context.Context, task domaindelivery.ExecutionTask, input domaindelivery.ExecutionCallbackInput) (domaindelivery.ExecutionTask, error) {
	if isVMPackageTask(task) && task.Status == domaindelivery.VMExecCancelRequested && !isStrictTerminalTaskStatus(input.Status) {
		return task, nil
	}
	now := time.Now().UTC()
	if strings.TrimSpace(task.Status) == "queued" || strings.TrimSpace(task.Status) == "dispatching" {
		task.StartedAt = &now
	}
	task.Status = firstNonEmpty(input.Status, task.Status)
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.Result = mergeMaps(task.Result, ensureMap(input.Payload))
	task.LastHeartbeatAt = &now
	if isStrictTerminalTaskStatus(task.Status) {
		task.FinishedAt = &now
	}
	task.UpdatedAt = now
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	// The repository derives artifacts from the persisted result.
	return s.repo.GetExecutionTask(ctx, updated.ID)
}

func (s *Service) persistCallbackResult(ctx context.Context, task domaindelivery.ExecutionTask, replay bool) error {
	if isStrictTerminalTaskStatus(task.Status) && task.ReleaseBundleID != "" && task.TaskKind != "test_plan" && !strings.HasPrefix(task.TaskKind, "helm_") && !strings.HasPrefix(task.TaskKind, "vm_package_") {
		if err := s.syncCallbackBundle(ctx, task, replay); err != nil {
			return fmt.Errorf("backfill callback release bundle: %w", err)
		}
	}
	if task.TaskKind != "test_plan" {
		if err := s.persistCallbackArtifacts(ctx, task, replay); err != nil {
			return fmt.Errorf("backfill callback artifacts: %w", err)
		}
	}
	switch task.TaskKind {
	case "build":
		if err := s.syncBuildRecordResult(ctx, task, replay); err != nil {
			return fmt.Errorf("backfill callback build record: %w", err)
		}
	case "release":
		if err := s.syncReleaseRecordResult(ctx, task, replay); err != nil {
			return fmt.Errorf("backfill callback release record: %w", err)
		}
	case "test_plan":
		if s.testRunCallback != nil && isStrictTerminalTaskStatus(task.Status) {
			return s.testRunCallback(ctx, task)
		}
	case domaindelivery.VMTaskKindDeploy, domaindelivery.VMTaskKindProbe:
		if s.vmDeployCallback != nil && isStrictTerminalTaskStatus(task.Status) {
			return s.vmDeployCallback(ctx, task)
		}
	}
	return nil
}

func (s *Service) syncCallbackBundle(ctx context.Context, task domaindelivery.ExecutionTask, replay bool) error {
	bundle, err := s.repo.GetReleaseBundleForUpdate(ctx, task.ReleaseBundleID)
	if err != nil {
		return err
	}
	// A terminal replay can repair an older projection while preserving writes
	// from a later release or retry that also used this bundle.
	if replay && !bundle.UpdatedAt.Before(task.UpdatedAt) {
		return nil
	}
	if replay {
		latest, err := s.repo.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{
			ReleaseBundleID: bundle.ID, TaskKinds: []string{"build", "release"}, Limit: 1,
		})
		if err != nil {
			return err
		}
		if len(latest) != 0 && latest[0].CreatedAt.After(task.CreatedAt) {
			return nil
		}
	}
	if !applyTaskResultToBundle(&bundle, task, task.UpdatedAt) {
		return nil
	}
	_, err = s.repo.UpdateReleaseBundle(ctx, bundle)
	return err
}

func (s *Service) persistCallbackArtifacts(ctx context.Context, task domaindelivery.ExecutionTask, replay bool) error {
	for _, item := range task.Artifacts {
		artifact := executionArtifactForTask(task, item)
		artifact.WorkflowRunID = valueAsString(task.Payload["workflowRunId"])
		artifact.WorkflowNodeID = valueAsString(task.Payload["workflowNodeId"])
		existing, err := s.repo.FindExecutionCallbackArtifact(ctx, artifact)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return err
		}
		if err == nil {
			if replay && (existing.Status == artifact.Status || !existing.UpdatedAt.Before(task.UpdatedAt)) {
				continue
			}
			artifact.ID = existing.ID
			artifact.WorkflowRunID = firstNonEmpty(existing.WorkflowRunID, artifact.WorkflowRunID)
			artifact.WorkflowNodeID = firstNonEmpty(existing.WorkflowNodeID, artifact.WorkflowNodeID)
		}
		// Older artifact rows have random IDs. Reuse their IDs when found.
		// New id-less results get a stable task-scoped ID for repeated callbacks.
		if artifact.ID == "" {
			key := fmt.Sprintf("%q:%q:%q:%q:%q:%q", task.ID, artifact.Kind, artifact.Name, artifact.Ref, artifact.Digest, artifact.Path)
			artifact.ID = uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
		}
		if _, err := s.repo.UpsertExecutionArtifact(ctx, artifact); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) logLateExecutionCallback(ctx context.Context, task domaindelivery.ExecutionTask, callbackStatus string) {
	now := time.Now().UTC()
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: task.ID,
		LogLevel:        "warn",
		Message:         fmt.Sprintf("ignored late callback for terminal task status %s", task.Status),
		Metadata: map[string]any{
			"callbackStatus": strings.TrimSpace(callbackStatus),
		},
		CreatedAt: now,
	})
}

func (s *Service) recordExecutionCallbackLogs(ctx context.Context, taskID string, payload map[string]any) {
	logs, ok := payload["logs"].([]any)
	if !ok {
		return
	}
	for _, item := range logs {
		message := valueAsString(item)
		if message == "" {
			continue
		}
		_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
			ID: uuid.NewString(), ExecutionTaskID: taskID, LogLevel: "info", Message: message,
			Metadata: map[string]any{}, CreatedAt: time.Now().UTC(),
		})
	}
}

func (s *Service) monitorLoop(ctx context.Context) {
	ticker := time.NewTicker(executionMonitorInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweepCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			_ = s.recoverStaleTasks(sweepCtx, time.Now().UTC())
			cancel()
		}
	}
}

func (s *Service) recoverStaleTasks(ctx context.Context, now time.Time) error {
	for _, status := range []string{"queued", "dispatching", "running", "canceling", domaindelivery.VMExecCancelRequested} {
		tasks, err := s.repo.ListExecutionTasks(ctx, domaindelivery.ExecutionTaskFilter{
			Status: status,
			Limit:  200,
		})
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if domaindelivery.IsPrivateRuntimeTask(task) {
				continue
			}
			if domainbuild.IsExternalPipelineProvider(task.ProviderKind) {
				_, _ = s.reconcileExternalPipeline(ctx, task, now)
				continue
			}
			if status == "canceling" {
				_, _ = s.cancelDeliveryTask(ctx, task.ID, valueAsString(task.Result["cancelReason"]))
				continue
			}
			if isVMPackageTask(task) {
				if taskHeartbeatExpired(task, now) {
					_ = s.expireVMPackageTask(ctx, task.ID, now)
				}
				continue
			}
			if status == "queued" {
				if task.TaskKind == "vm_ssh_command" && !now.Before(task.CreatedAt.Add(30*time.Minute)) {
					_ = s.expireSSHCommand(ctx, task, now, false)
					continue
				}
				if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch && task.ProviderKind == "k8s_job_runner" {
					_, _ = s.dispatchExecutionTask(ctx, task)
				}
				continue
			}
			if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch && task.ProviderKind == "k8s_job_runner" {
				_, _ = s.reconcileK8sJobExecution(ctx, task, now)
				continue
			}
			if handled, reconcileErr := s.reconcileK8sJobExecution(ctx, task, now); reconcileErr == nil && handled {
				continue
			}
			if !taskHeartbeatExpired(task, now) {
				continue
			}
			if err := s.markTaskTimedOut(ctx, task, now); err != nil {
				continue
			}
		}
	}
	return nil
}

func taskHeartbeatExpired(task domaindelivery.ExecutionTask, now time.Time) bool {
	switch strings.TrimSpace(task.Status) {
	case "dispatching", "running", domaindelivery.VMExecCancelRequested:
	default:
		return false
	}
	timeoutSeconds := task.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 300
	}
	reference := task.CreatedAt
	if task.LastHeartbeatAt != nil && !task.LastHeartbeatAt.IsZero() {
		reference = task.LastHeartbeatAt.UTC()
	} else if task.StartedAt != nil && !task.StartedAt.IsZero() {
		reference = task.StartedAt.UTC()
	}
	return now.After(reference.Add(time.Duration(timeoutSeconds) * time.Second))
}

func (s *Service) expireVMPackageTask(ctx context.Context, id string, now time.Time) error {
	var expired domaindelivery.ExecutionTask
	err := s.repo.WithExecutionTaskForUpdate(ctx, id, func(ctx context.Context, task domaindelivery.ExecutionTask) error {
		if !taskHeartbeatExpired(task, now) {
			return nil
		}
		task.Status, task.FinishedAt, task.UpdatedAt = "callback_timeout", &now, now
		task.Result = mergeMaps(task.Result, map[string]any{"executionTaskStatus": task.Status, "error": executionTimeoutMessage(task)})
		var err error
		expired, err = s.updateExecutionTask(ctx, task)
		return err
	})
	if err != nil || expired.ID == "" {
		return err
	}
	return s.notifyExecutionTaskSinks(ctx, expired)
}

func isCancelableTaskStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "queued", "dispatching", "running":
		return true
	default:
		return false
	}
}

func isRetryableTaskStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "failed", "callback_timeout", "canceled":
		return true
	default:
		return false
	}
}

func isStrictTerminalTaskStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "completed", "failed", "canceled", "callback_timeout":
		return true
	default:
		return false
	}
}

func (s *Service) notifyWorkflowExecutionTaskResult(ctx context.Context, task domaindelivery.ExecutionTask) error {
	if s == nil || s.workflowSink == nil || !isStrictTerminalTaskStatus(task.Status) {
		return nil
	}
	return s.workflowSink.RecordExecutionTaskResult(ctx, task)
}

func (s *Service) markTaskTimedOut(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time) error {
	if task.TaskKind == "vm_ssh_command" {
		return s.expireSSHCommand(ctx, task, now, true)
	}
	if domaindelivery.RequiresStopConfirmation(task) {
		_, err := s.cancelDeliveryTask(ctx, task.ID, "executor heartbeat timed out; waiting for confirmed stop")
		return err
	}
	timeoutPayload := map[string]any{
		"error":               fmt.Sprintf("execution task timed out after %d seconds without heartbeat", effectiveTimeoutSeconds(task)),
		"timeoutSeconds":      effectiveTimeoutSeconds(task),
		"timedOutAt":          now.Format(time.RFC3339),
		"executionTaskStatus": "callback_timeout",
	}
	if task.LastHeartbeatAt != nil {
		timeoutPayload["lastHeartbeatAt"] = task.LastHeartbeatAt.UTC().Format(time.RFC3339)
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: task.ID,
		LogLevel:        "warn",
		Message:         fmt.Sprintf("execution task timed out after %d seconds without heartbeat", effectiveTimeoutSeconds(task)),
		Metadata:        timeoutPayload,
		CreatedAt:       now,
	})
	if !domaindelivery.IsPrivateRuntimeTask(task) {
		_ = s.stopK8sJobExecution(ctx, task, "callback_timeout")
		_ = s.stopRemoteRuntimeTask(ctx, task.ID, task.Result, "callback_timeout")
	}
	task.Status = "callback_timeout"
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.Result = mergeMaps(task.Result, timeoutPayload)
	task.FinishedAt = &now
	task.UpdatedAt = now
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return err
	}
	if strings.TrimSpace(updated.ReleaseBundleID) != "" {
		_ = s.updateTaskReleaseBundle(ctx, updated, now)
	}
	_ = s.persistArtifacts(ctx, updated)
	switch updated.TaskKind {
	case "build":
		_ = s.syncBuildRecord(ctx, updated)
	case "release":
		_ = s.syncReleaseRecord(ctx, updated)
	}
	if err := s.notifyWorkflowExecutionTaskResult(ctx, updated); err != nil {
		return err
	}
	return s.notifyExecutionTaskSinks(ctx, updated)
}

func (s *Service) stopRemoteRuntimeTask(ctx context.Context, taskID string, result map[string]any, reason string) error {
	if strings.TrimSpace(s.runnerToken) == "" {
		return nil
	}
	endpoint := valueAsString(result["runtimeEndpoint"])
	if endpoint == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(endpoint, "/")+"/api/v1/runtime/execution-tasks/"+strings.TrimSpace(taskID)+"/cancel", strings.NewReader(fmt.Sprintf(`{"reason":%q}`, reason)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.runnerToken)
	resp, err := s.runtimeHTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("runtime cancel failed with status %d", resp.StatusCode)
	}
	return nil
}

func (s *Service) persistArtifacts(ctx context.Context, task domaindelivery.ExecutionTask) error {
	if task.TaskKind == "test_plan" || len(task.Artifacts) == 0 {
		return nil
	}
	for _, item := range task.Artifacts {
		if _, err := s.repo.UpsertExecutionArtifact(ctx, executionArtifactForTask(task, item)); err != nil {
			return err
		}
	}
	return nil
}

func executionArtifactForTask(task domaindelivery.ExecutionTask, artifact domaindelivery.ExecutionArtifact) domaindelivery.ExecutionArtifact {
	artifact.ExecutionTaskID = task.ID
	artifact.ReleaseBundleID = task.ReleaseBundleID
	artifact.ApplicationID = task.ApplicationID
	artifact.ApplicationEnvironmentID = task.ApplicationEnvironmentID
	if task.TaskKind == "build" || strings.TrimSpace(artifact.Status) == "" {
		artifact.Status = task.Status
	}
	return artifact
}

func resolveVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Now().UTC().Format("20060102-150405")
	}
	return value
}

func ensureMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}

func mergeMaps(base, overlay map[string]any) map[string]any {
	next := ensureMap(base)
	for key, value := range ensureMap(overlay) {
		next[key] = value
	}
	return next
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func maxInt(values ...int) int {
	result := 0
	for _, value := range values {
		if value > result {
			result = value
		}
	}
	return result
}

func (s *Service) dispatchExecutionTask(ctx context.Context, task domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	now := time.Now().UTC()
	if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch {
		current, err := s.repo.GetExecutionTask(ctx, task.ID)
		if err != nil {
			return task, err
		}
		task = current
		if task.Status != "queued" && task.Status != "dispatching" {
			return task, nil
		}
	}
	providerKind := strings.TrimSpace(task.ProviderKind)
	if strings.HasPrefix(providerKind, "buildpacks_runner.") {
		providerKind = "buildpacks_runner"
	}
	if domainbuild.IsExternalPipelineProvider(providerKind) {
		return s.dispatchExternalPipeline(ctx, task)
	}
	switch providerKind {
	case "ci_agent_runner", "external_pipeline_adapter", "buildpacks_runner":
		_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
			ID:              uuid.NewString(),
			ExecutionTaskID: task.ID,
			LogLevel:        "info",
			Message:         fmt.Sprintf("task queued for %s and is waiting for runner claim", task.ProviderKind),
			Metadata:        map[string]any{"providerKind": task.ProviderKind},
			CreatedAt:       now,
		})
		return task, nil
	case "k8s_job_runner":
		if reason := s.k8sJobRunnerDisabledReason(task); reason != "" {
			return s.markTaskProviderDisabled(ctx, task, now, reason)
		}
		if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch {
			return s.dispatchDeliveryJob(ctx, task, now)
		}
		if handled, updated, err := s.dispatchK8sJobExecution(ctx, task, now); handled {
			return updated, err
		}
		return s.markTaskProviderDisabled(ctx, task, now, "k8s_job_runner provider is disabled: no executable Kubernetes Job could be created")
	default:
		providerKind := strings.TrimSpace(task.ProviderKind)
		if providerKind == "" {
			return s.markTaskProviderDisabled(ctx, task, now, "execution provider is disabled: providerKind is required")
		}
		return s.markTaskProviderDisabled(ctx, task, now, fmt.Sprintf("execution provider %q is not configured", providerKind))
	}
}

func (s *Service) k8sJobRunnerDisabledReason(task domaindelivery.ExecutionTask) string {
	if s.clusters == nil {
		return "k8s_job_runner provider is disabled: Kubernetes cluster manager is not configured"
	}
	if len(valueAsStringSlice(task.Payload["commands"])) == 0 {
		return "k8s_job_runner provider is disabled: execution commands are required"
	}
	if s.resolveExecutionJobClusterID(task) == "" {
		return "k8s_job_runner provider is disabled: execution job cluster is not configured"
	}
	return ""
}

func (s *Service) markTaskProviderDisabled(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time, message string) (domaindelivery.ExecutionTask, error) {
	task.Status = "failed"
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.LastHeartbeatAt = &now
	task.FinishedAt = &now
	task.UpdatedAt = now
	task.Result = mergeMaps(task.Result, map[string]any{
		"executionTaskStatus": "failed",
		"failureReason":       "provider_disabled",
		"providerDisabled":    true,
		"providerKind":        strings.TrimSpace(task.ProviderKind),
		"error":               message,
	})
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	if strings.TrimSpace(updated.ReleaseBundleID) != "" {
		_ = s.updateTaskReleaseBundle(ctx, updated, now)
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: updated.ID,
		LogLevel:        "error",
		Message:         message,
		Metadata: map[string]any{
			"providerKind":  updated.ProviderKind,
			"failureReason": "provider_disabled",
		},
		CreatedAt: now,
	})
	switch updated.TaskKind {
	case "build":
		_ = s.syncBuildRecord(ctx, updated)
	case "release":
		_ = s.syncReleaseRecord(ctx, updated)
	}
	if err := s.notifyWorkflowExecutionTaskResult(ctx, updated); err != nil {
		return domaindelivery.ExecutionTask{}, err
	}
	return updated, nil
}

func (s *Service) dispatchK8sJobExecution(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time) (bool, domaindelivery.ExecutionTask, error) {
	if s.clusters == nil {
		return false, domaindelivery.ExecutionTask{}, nil
	}
	commands := valueAsStringSlice(task.Payload["commands"])
	if len(commands) == 0 {
		return false, domaindelivery.ExecutionTask{}, nil
	}
	clusterID := s.resolveExecutionJobClusterID(task)
	if clusterID == "" {
		return false, domaindelivery.ExecutionTask{}, nil
	}
	jobConfig := s.jobRuntimeOptions()
	namespace := firstNonEmpty(valueAsString(task.Payload["jobNamespace"]), jobConfig.Namespace)
	created, err := s.clusters.CreateExecutionJob(ctx, clusterID, ExecutionJobRequest{
		TaskID:          task.ID,
		TaskKind:        task.TaskKind,
		Namespace:       namespace,
		Commands:        commands,
		Runtime:         valueAsMap(task.Payload["runtime"]),
		Workspace:       valueAsMap(task.Payload["workspace"]),
		DefaultImage:    jobConfig.Image,
		DefaultGitImage: jobConfig.GitImage,
		TTLSeconds:      jobConfig.TTLSeconds,
		TimeoutSeconds:  effectiveTimeoutSeconds(task),
	})
	if err != nil {
		return false, domaindelivery.ExecutionTask{}, err
	}
	task.Status = "running"
	task.StartedAt = &now
	task.LastHeartbeatAt = &now
	task.UpdatedAt = now
	task.Result = mergeMaps(task.Result, map[string]any{
		"k8sJobClusterId": clusterID,
		"k8sJobNamespace": created.Namespace,
		"k8sJobName":      created.Name,
		"k8sJobStatus":    "running",
	})
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return true, domaindelivery.ExecutionTask{}, err
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: updated.ID,
		LogLevel:        "info",
		Message:         fmt.Sprintf("k8s_job_runner created Job %s/%s on cluster %s", created.Namespace, created.Name, clusterID),
		Metadata: map[string]any{
			"clusterId": clusterID,
			"namespace": created.Namespace,
			"jobName":   created.Name,
		},
		CreatedAt: now,
	})
	return true, updated, nil
}

func (s *Service) reconcileK8sJobExecution(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time) (bool, error) {
	if strings.TrimSpace(task.ProviderKind) != "k8s_job_runner" || s.clusters == nil {
		return false, nil
	}
	clusterID, namespace, jobName := executionJobRef(task)
	if clusterID == "" || namespace == "" || jobName == "" {
		return false, nil
	}
	ref := ExecutionJobRef{ClusterID: clusterID, Namespace: namespace, Name: jobName}
	if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch {
		ref.TaskID = task.ID
	}
	inspection, err := s.clusters.InspectExecutionJob(ctx, ref)
	if err != nil {
		if errors.Is(err, apperrors.ErrNotFound) {
			if task.Payload["workflowScope"] == domainworkflow.ScopeDeliveryBatch && task.Status == "dispatching" {
				_, err := s.dispatchExecutionTask(ctx, task)
				return true, err
			}
			return true, s.markTaskFailed(ctx, task, now, fmt.Sprintf("execution Job %s/%s was not found", namespace, jobName))
		}
		return true, err
	}
	if inspection.State == ExecutionJobSucceeded {
		task.Status = "completed"
		task.LastHeartbeatAt = &now
		task.FinishedAt = &now
		task.UpdatedAt = now
		task.Result = mergeMaps(task.Result, map[string]any{
			"k8sJobStatus":   "completed",
			"jobCompletedAt": now.Format(time.RFC3339),
			"imageDigest":    inspection.ImageDigest,
		})
		updated, updateErr := s.updateExecutionTask(ctx, task)
		if updateErr != nil {
			return true, updateErr
		}
		if strings.TrimSpace(updated.ReleaseBundleID) != "" {
			_ = s.updateTaskReleaseBundle(ctx, updated, now)
		}
		_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
			ID:              uuid.NewString(),
			ExecutionTaskID: updated.ID,
			LogLevel:        "info",
			Message:         fmt.Sprintf("k8s_job_runner Job %s/%s completed", namespace, jobName),
			Metadata:        map[string]any{"clusterId": clusterID, "namespace": namespace, "jobName": jobName},
			CreatedAt:       now,
		})
		s.persistExecutionJobLogs(ctx, updated.ID, "info", inspection.Logs, now)
		_ = s.syncBuildRecord(ctx, updated)
		if err := s.notifyWorkflowExecutionTaskResult(ctx, updated); err != nil {
			return true, err
		}
		return true, nil
	}
	if inspection.State == ExecutionJobFailed {
		s.persistExecutionJobLogs(ctx, task.ID, "error", inspection.Logs, now)
		if inspection.FailureReason == "DeadlineExceeded" {
			return true, s.markTaskFailed(ctx, task, now, executionTimeoutMessage(task))
		}
		return true, s.markTaskFailed(ctx, task, now, fmt.Sprintf("k8s_job_runner Job %s/%s failed", namespace, jobName))
	}
	if deliveryTaskExecutionExpired(task, now) {
		_, err := s.cancelDeliveryTask(ctx, task.ID, executionTimeoutReason)
		return true, err
	}
	if task.Status == "dispatching" {
		task.Status = "running"
	}
	task.LastHeartbeatAt = &now
	task.UpdatedAt = now
	task.Result = mergeMaps(task.Result, map[string]any{
		"k8sJobStatus": "running",
	})
	_, _ = s.updateExecutionTask(ctx, task)
	return true, nil
}

func (s *Service) resolveExecutionJobClusterID(task domaindelivery.ExecutionTask) string {
	if value := s.jobRuntimeOptions().ClusterID; value != "" {
		return value
	}
	if value := valueAsString(task.Payload["jobClusterId"]); value != "" {
		return value
	}
	if value := valueAsString(task.Payload["clusterId"]); value != "" {
		return value
	}
	if s.clusters != nil {
		ids := s.clusters.ClusterIDs()
		if len(ids) > 0 {
			return strings.TrimSpace(ids[0])
		}
	}
	return ""
}

func executionJobRef(task domaindelivery.ExecutionTask) (string, string, string) {
	return valueAsString(task.Result["k8sJobClusterId"]),
		valueAsString(task.Result["k8sJobNamespace"]),
		valueAsString(task.Result["k8sJobName"])
}

func (s *Service) markTaskFailed(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time, message string) error {
	task.Status = "failed"
	task.AttemptCount = maxInt(task.AttemptCount, 1)
	task.LastHeartbeatAt = &now
	task.FinishedAt = &now
	task.UpdatedAt = now
	task.Result = mergeMaps(task.Result, map[string]any{
		"executionTaskStatus": "failed",
		"error":               message,
	})
	updated, err := s.updateExecutionTask(ctx, task)
	if err != nil {
		return err
	}
	if strings.TrimSpace(updated.ReleaseBundleID) != "" {
		_ = s.updateTaskReleaseBundle(ctx, updated, now)
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: updated.ID,
		LogLevel:        "error",
		Message:         message,
		Metadata:        map[string]any{},
		CreatedAt:       now,
	})
	switch updated.TaskKind {
	case "build":
		_ = s.syncBuildRecord(ctx, updated)
	case "release":
		_ = s.syncReleaseRecord(ctx, updated)
	}
	return s.notifyWorkflowExecutionTaskResult(ctx, updated)
}

func (s *Service) stopK8sJobExecution(ctx context.Context, task domaindelivery.ExecutionTask, reason string) error {
	if strings.TrimSpace(task.ProviderKind) != "k8s_job_runner" || s.clusters == nil {
		return nil
	}
	clusterID, namespace, jobName := executionJobRef(task)
	if clusterID == "" || namespace == "" || jobName == "" {
		return nil
	}
	if err := s.clusters.DeleteExecutionJob(ctx, ExecutionJobRef{ClusterID: clusterID, Namespace: namespace, Name: jobName}); err != nil {
		return err
	}
	_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
		ID:              uuid.NewString(),
		ExecutionTaskID: task.ID,
		LogLevel:        "warn",
		Message:         fmt.Sprintf("k8s_job_runner Job %s/%s deleted due to %s", namespace, jobName, reason),
		Metadata: map[string]any{
			"clusterId": clusterID,
			"namespace": namespace,
			"jobName":   jobName,
			"reason":    reason,
		},
		CreatedAt: time.Now().UTC(),
	})
	return nil
}

func (s *Service) persistExecutionJobLogs(ctx context.Context, taskID, level string, logs []ExecutionJobLog, now time.Time) {
	for _, item := range logs {
		_ = s.repo.CreateExecutionLog(ctx, domaindelivery.ExecutionLog{
			ID:              uuid.NewString(),
			ExecutionTaskID: taskID,
			LogLevel:        firstNonEmpty(strings.TrimSpace(level), "info"),
			Message:         item.Message,
			Metadata: map[string]any{
				"podName":       item.PodName,
				"containerName": item.ContainerName,
			},
			CreatedAt: now,
		})
	}
}

func valueAsStringSlice(raw any) []string {
	switch value := raw.(type) {
	case []string:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if trimmed := valueAsString(item); trimmed != "" {
				items = append(items, trimmed)
			}
		}
		return items
	default:
		return nil
	}
}

func valueAsMap(raw any) map[string]any {
	value, ok := raw.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return value
}

func (s *Service) syncBuildRecord(ctx context.Context, task domaindelivery.ExecutionTask) error {
	return s.syncBuildRecordResult(ctx, task, false)
}

func (s *Service) syncBuildRecordResult(ctx context.Context, task domaindelivery.ExecutionTask, replay bool) error {
	if s.builds == nil {
		return nil
	}
	record, err := s.builds.GetByExecutionTaskID(ctx, task.ID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if replay && record.Metadata["executionTaskStatus"] == task.Status {
		return nil
	}
	record.Status = mapTaskStatusToBuildStatus(task.Status)
	record.Metadata = mergeMaps(record.Metadata, task.Result)
	if task.TaskKind == "build" {
		record.Metadata = mergeMaps(record.Metadata, buildResultWithProvenance(task))
	}
	record.Metadata["executionTaskStatus"] = task.Status
	if strings.TrimSpace(task.ReleaseBundleID) != "" {
		record.Metadata["releaseBundleId"] = task.ReleaseBundleID
	}
	if task.LastHeartbeatAt != nil {
		record.Metadata["lastHeartbeatAt"] = task.LastHeartbeatAt.UTC().Format(time.RFC3339)
	}
	record.StartedAt, record.FinishedAt = task.StartedAt, task.FinishedAt
	_, err = s.builds.Update(ctx, record)
	return err
}

func (s *Service) syncReleaseRecord(ctx context.Context, task domaindelivery.ExecutionTask) error {
	return s.syncReleaseRecordResult(ctx, task, false)
}

func (s *Service) syncReleaseRecordResult(ctx context.Context, task domaindelivery.ExecutionTask, replay bool) error {
	if s.releases == nil {
		return nil
	}
	record, err := s.releases.GetByExecutionTaskID(ctx, task.ID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if replay && record.Metadata["executionTaskStatus"] == task.Status {
		return nil
	}
	record.Status = mapTaskStatusToReleaseStatus(task.Status)
	record.Metadata = mergeMaps(record.Metadata, task.Result)
	record.Metadata["executionTaskStatus"] = task.Status
	if strings.TrimSpace(task.ReleaseBundleID) != "" {
		record.Metadata["releaseBundleId"] = task.ReleaseBundleID
	}
	if task.LastHeartbeatAt != nil {
		record.Metadata["lastHeartbeatAt"] = task.LastHeartbeatAt.UTC().Format(time.RFC3339)
	}
	if task.Status == "completed" {
		if task.FinishedAt != nil {
			record.DeployedAt = task.FinishedAt
		} else {
			now := time.Now().UTC()
			record.DeployedAt = &now
		}
	}
	_, err = s.releases.Update(ctx, record)
	return err
}

func mapTaskStatusToBuildStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "running", "dispatching":
		return "running"
	case "completed":
		return "completed"
	case "failed", "callback_timeout", "canceled":
		return "failed"
	default:
		return "queued"
	}
}

func mapTaskStatusToReleaseStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "running", "dispatching":
		return "running"
	case "completed":
		return "deployed"
	case "failed", "callback_timeout", "canceled":
		return "failed"
	default:
		return "queued"
	}
}

func (s *Service) updateTaskReleaseBundle(ctx context.Context, task domaindelivery.ExecutionTask, now time.Time) error {
	if task.TaskKind == "test_plan" {
		return nil
	}
	bundle, err := s.repo.GetReleaseBundle(ctx, task.ReleaseBundleID)
	if err != nil {
		return err
	}
	if !applyTaskResultToBundle(&bundle, task, now) {
		return nil
	}
	_, err = s.repo.UpdateReleaseBundle(ctx, bundle)
	return err
}

func applyTaskResultToBundle(bundle *domaindelivery.ReleaseBundle, task domaindelivery.ExecutionTask, now time.Time) bool {
	// Helm consumes an immutable build bundle; operation outcomes belong to its task.
	if bundle == nil || task.TaskKind == "test_plan" || strings.HasPrefix(task.TaskKind, "helm_") {
		return false
	}
	bundle.Metadata = mergeMaps(bundle.Metadata, task.Result)
	if task.TaskKind == "build" {
		bundle.Metadata = mergeMaps(bundle.Metadata, buildResultWithProvenance(task))
		outputKind := firstNonEmpty(valueAsString(task.Payload["outputKind"]), bundle.EffectiveArtifactKind())
		switch outputKind {
		case domaindelivery.ArtifactKindFileArtifact, domaindelivery.ArtifactKindAppPackage:
			applyPackageBuildResult(bundle, task, outputKind)
			bundle.UpdatedAt = now
			return true
		}
	}
	switch strings.TrimSpace(task.TaskKind) {
	case "build":
		switch strings.TrimSpace(task.Status) {
		case "completed":
			bundle.Status = "ready"
		case "failed", "callback_timeout", "canceled":
			bundle.Status = "failed"
		default:
			bundle.Status = "building"
		}
		if artifactRef := resolveArtifactRef(task.Result, task.Payload); artifactRef != "" {
			bundle.ArtifactRef = artifactRef
		}
		if artifactDigest := resolveArtifactDigest(task.Result, task.Payload); artifactDigest != "" {
			bundle.ArtifactDigest = artifactDigest
		}
	default:
		switch strings.TrimSpace(task.Status) {
		case "failed", "callback_timeout", "canceled":
			bundle.Status = "failed"
		default:
			bundle.Status = firstNonEmpty(task.Status, bundle.Status)
		}
	}
	bundle.UpdatedAt = now
	return true
}

func prepareBundleForRetry(bundle *domaindelivery.ReleaseBundle, task domaindelivery.ExecutionTask, reason string, now time.Time) {
	if bundle == nil {
		return
	}
	bundle.Metadata = mergeMaps(bundle.Metadata, map[string]any{
		"retryRequestedAt": now.Format(time.RFC3339),
		"retryReason":      reason,
		"retryTaskId":      task.ID,
	})
	switch strings.TrimSpace(task.TaskKind) {
	case "build":
		bundle.Status = "building"
	case "release":
		bundle.Status = "releasing"
	default:
		bundle.Status = "queued"
	}
	bundle.UpdatedAt = now
}

func effectiveTimeoutSeconds(task domaindelivery.ExecutionTask) int {
	if task.TimeoutSeconds > 0 {
		return task.TimeoutSeconds
	}
	return 300
}

func resolveArtifactRef(result, payload map[string]any) string {
	if ref := valueAsString(result["image"]); ref != "" {
		return ref
	}
	if artifact, ok := result["artifact"].(map[string]any); ok {
		if ref := valueAsString(artifact["ref"]); ref != "" {
			return ref
		}
	}
	if artifacts := valueAsMapSlice(result["artifacts"]); len(artifacts) > 0 {
		for _, artifact := range artifacts {
			if ref := valueAsString(artifact["ref"]); ref != "" {
				return ref
			}
		}
	}
	if ref := valueAsString(payload["image"]); ref != "" {
		return ref
	}
	return ""
}

func resolveArtifactDigest(result, payload map[string]any) string {
	if digest := valueAsString(result["imageDigest"]); digest != "" && digest != "pending" {
		return digest
	}
	if artifact, ok := result["artifact"].(map[string]any); ok {
		if digest := valueAsString(artifact["digest"]); digest != "" && digest != "pending" {
			return digest
		}
	}
	if artifacts := valueAsMapSlice(result["artifacts"]); len(artifacts) > 0 {
		for _, artifact := range artifacts {
			if digest := valueAsString(artifact["digest"]); digest != "" && digest != "pending" {
				return digest
			}
		}
	}
	if digest := valueAsString(payload["imageDigest"]); digest != "" && digest != "pending" {
		return digest
	}
	return ""
}

func valueAsString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func valueAsMapSlice(raw any) []map[string]any {
	switch value := raw.(type) {
	case []map[string]any:
		return value
	case []any:
		items := make([]map[string]any, 0, len(value))
		for _, item := range value {
			mapped, ok := item.(map[string]any)
			if ok {
				items = append(items, mapped)
			}
		}
		return items
	default:
		return nil
	}
}
