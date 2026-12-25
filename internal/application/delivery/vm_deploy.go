package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	dd "github.com/opensoha/soha/internal/domain/delivery"
	di "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const vmPackageExecutor = "vm_package"

type vmDeploymentIntent struct {
	Action, Reason, ExpectedArtifactDigest string
	RequestedID                            string
	Source                                 *dd.VMDeployment
}

type vmDeploymentRepository interface {
	CreateVMDeployment(context.Context, dd.VMDeployment) (dd.VMDeployment, error)
	GetVMDeployment(context.Context, string) (dd.VMDeployment, error)
	UpdateVMDeployment(context.Context, dd.VMDeployment) (dd.VMDeployment, error)
	ListVMDeployments(context.Context, dd.VMDeploymentFilter) ([]dd.VMDeployment, error)
	CreateVMHostExecutions(context.Context, []dd.VMHostExecution) ([]dd.VMHostExecution, error)
	ListVMHostExecutions(context.Context, string) ([]dd.VMHostExecution, error)
	UpdateVMHostExecution(context.Context, dd.VMHostExecution) (dd.VMHostExecution, error)
	ListLatestVMHostExecutionsByTarget(context.Context, string, string) ([]dd.VMHostExecution, error)
	HasActiveVMHostLock(context.Context, string) (bool, error)
	GetVMHostExecutionByTaskID(context.Context, string) (dd.VMHostExecution, error)
}

type vmDeploymentSnapshot struct {
	File              dd.BundlePackageFile
	ReleaseDirName    string
	KeepReleases      int
	UnpackCommand     string
	PreSwitchCommands []string
	ReloadCommand     string
	HealthCheck       *sohaapi.VMHealthCheckSpec
	AccessTokenID     string
}

func (s *Service) vmDeploymentRepo() (vmDeploymentRepository, error) {
	repo, ok := s.repository.(vmDeploymentRepository)
	if !ok {
		return nil, fmt.Errorf("%w: VM deployment persistence is unavailable", apperrors.ErrServiceUnavailable)
	}
	return repo, nil
}

func (s *Service) authorizeVM(ctx context.Context, principal di.Principal, permissions ...string) error {
	for _, permission := range permissions {
		if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) vmBinding(ctx context.Context, principal di.Principal, applicationID, bindingID string) (domaincatalog.ApplicationEnvironment, error) {
	if strings.TrimSpace(applicationID) == "" || strings.TrimSpace(bindingID) == "" {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: applicationId and applicationEnvironmentId are required", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeRuntimeScope(ctx, principal, applicationID, bindingID); err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err == nil && (binding.ApplicationID != applicationID || binding.ID != bindingID) {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrAccessDenied)
	}
	return binding, err
}

func selectVMTarget(binding domaincatalog.ApplicationEnvironment, targetID, serviceID string) (domaincatalog.ReleaseTarget, error) {
	var selected domaincatalog.ReleaseTarget
	for _, target := range binding.Targets {
		if !target.Enabled || target.ExecutorKind != vmPackageExecutor || target.VM == nil {
			continue
		}
		if targetID != "" && target.ID != targetID || serviceID != "" && target.ResolvedServiceID() != serviceID {
			continue
		}
		if selected.VM != nil {
			return domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: select a unique VM package target", apperrors.ErrInvalidArgument)
		}
		selected = target
	}
	if selected.VM == nil {
		return selected, fmt.Errorf("%w: no matching enabled VM package target", apperrors.ErrNotFound)
	}
	cfg := *selected.VM
	cfg.VMIDs = slices.Clone(cfg.VMIDs)
	if cfg.HealthCheck != nil {
		check := *cfg.HealthCheck
		cfg.HealthCheck = &check
	}
	selected.VM = &cfg
	return selected, dd.ValidateVMDeliveryConfiguration(selected.VM)
}

func effectiveCommandRevision(cfg *sohaapi.VMDeliveryConfiguration) int {
	return max(1, cfg.CommandRevision)
}

func (s *Service) GetServiceVMRuntime(ctx context.Context, principal di.Principal, applicationID, applicationEnvironmentID, serviceID string) (dd.VMRuntime, error) {
	if err := s.authorizeVM(ctx, principal, appaccess.PermDeliveryApplicationEnvView, appaccess.PermVirtualizationVMsView); err != nil {
		return dd.VMRuntime{}, err
	}
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return dd.VMRuntime{}, err
	}
	binding, err := s.vmBinding(ctx, principal, strings.TrimSpace(applicationID), strings.TrimSpace(applicationEnvironmentID))
	if err != nil {
		return dd.VMRuntime{}, err
	}
	target, err := selectVMTarget(binding, "", strings.TrimSpace(serviceID))
	if err != nil {
		return dd.VMRuntime{}, err
	}
	return s.vmRuntime(ctx, principal, repo, binding, target)
}

func (s *Service) vmRuntime(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget) (dd.VMRuntime, error) {
	cfg := target.VM
	runtime := dd.VMRuntime{
		ApplicationID: binding.ApplicationID, ApplicationEnvironmentID: binding.ID, ServiceID: target.ResolvedServiceID(), TargetID: target.ID,
		DeployDir: cfg.DeployDir, TransportMode: string(cfg.TransportMode), CommandRevision: effectiveCommandRevision(cfg),
		CommandRevisionDigest: dd.VMCommandRevisionDigest(cfg), SanitizedCommandPreview: dd.BuildVMCommandDiff(nil, cfg),
		CanDeploy:       s.authorizeVM(ctx, principal, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect) == nil,
		CanEditCommands: s.authorizeVM(ctx, principal, appaccess.PermVirtualizationVMAccessUpdate) == nil,
	}
	latest, err := latestVMHosts(ctx, repo, binding.ID, target.ID)
	if err != nil {
		return runtime, err
	}
	runners, err := s.vmRunnerIdentities(ctx)
	if err != nil {
		return runtime, err
	}
	for i, id := range cfg.VMIDs {
		host, err := s.vmRuntimeHost(ctx, principal, repo, cfg, runners, latest[id], id, i)
		if err != nil {
			return runtime, err
		}
		runtime.Hosts = append(runtime.Hosts, host)
	}
	runtime.RecentDeployments, err = recentVMDeployments(ctx, repo, runtime)
	if len(runtime.RecentDeployments) != 0 {
		runtime.LatestDeployment = &runtime.RecentDeployments[0]
	}
	return runtime, err
}

func recentVMDeployments(ctx context.Context, repo vmDeploymentRepository, runtime dd.VMRuntime) ([]dd.VMDeployment, error) {
	items, err := repo.ListVMDeployments(ctx, dd.VMDeploymentFilter{
		ApplicationID: runtime.ApplicationID, ApplicationEnvironmentID: runtime.ApplicationEnvironmentID, ServiceID: runtime.ServiceID, Limit: 10,
	})
	if err != nil {
		return nil, err
	}
	recent := make([]dd.VMDeployment, 0, len(items))
	for _, dep := range items {
		if dep.TargetID == runtime.TargetID {
			recent = append(recent, projectVMDeployment(dep))
		}
	}
	return recent, nil
}

func (s *Service) vmRuntimeHost(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, cfg *sohaapi.VMDeliveryConfiguration, runners []dd.RunnerIdentity, previous dd.VMHostExecution, id string, index int) (dd.VMRuntimeHost, error) {
	host, _ := s.resolveVMHost(ctx, principal, cfg, runners, id, index, cfg.WaveSize)
	item := dd.VMRuntimeHost{
		VMID: id, VMName: firstNonEmpty(host.VMName, id), HostAddress: host.HostAddress, Status: metadataString(host.Metadata, "status"),
		ResolvedTransportMode: host.FrozenTransportMode, AgentID: host.AgentID, SSHBindingRevision: host.SSHBindingRevision,
		WaveIndex: host.WaveIndex, GroupKey: host.GroupKey, ObservedReleaseDigest: previous.ObservedReleaseDigest,
		TargetEffectiveStatus: previous.TargetEffectiveStatus, VerificationStatus: previous.VerificationStatus,
		LastDeployedAt: previous.FinishedAt, LastProbeAt: previous.LastProbeAt,
	}
	active, err := repo.HasActiveVMHostLock(ctx, host.LockKey)
	if active {
		item.ActiveLockKey = host.LockKey
	}
	return item, err
}

func (s *Service) ListVMDeployments(ctx context.Context, principal di.Principal, filter dd.VMDeploymentFilter) ([]dd.VMDeployment, error) {
	if err := s.authorizeVM(ctx, principal, appaccess.PermDeliveryReleasesView); err != nil {
		return nil, err
	}
	filter.ApplicationID = strings.TrimSpace(filter.ApplicationID)
	if filter.ApplicationID != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, filter.ApplicationID, filter.ApplicationEnvironmentID); err != nil {
			return nil, err
		}
	}
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return nil, err
	}
	items, err := repo.ListVMDeployments(ctx, filter)
	if err != nil {
		return nil, err
	}
	visible := make([]dd.VMDeployment, 0, len(items))
	for _, dep := range items {
		allowed, err := s.traceScopeVisible(ctx, principal, filter.ApplicationID, dep.ApplicationID, dep.ApplicationEnvironmentID)
		if err != nil {
			return nil, err
		}
		if allowed {
			visible = append(visible, projectVMDeployment(dep))
		}
	}
	return visible, nil
}

func (s *Service) GetVMDeployment(ctx context.Context, principal di.Principal, deploymentID string) (dd.VMDeployment, error) {
	_, dep, err := s.scopedVMDeployment(ctx, principal, deploymentID, appaccess.PermDeliveryReleasesView)
	if err != nil {
		return dep, err
	}
	return projectVMDeployment(dep), nil
}

func (s *Service) scopedVMDeployment(ctx context.Context, principal di.Principal, id string, permissions ...string) (vmDeploymentRepository, dd.VMDeployment, error) {
	if err := s.authorizeVM(ctx, principal, permissions...); err != nil {
		return nil, dd.VMDeployment{}, err
	}
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return nil, dd.VMDeployment{}, err
	}
	dep, err := repo.GetVMDeployment(ctx, strings.TrimSpace(id))
	if err == nil {
		err = s.authorizeRuntimeScope(ctx, principal, dep.ApplicationID, dep.ApplicationEnvironmentID)
	}
	if err != nil {
		return nil, dd.VMDeployment{}, err
	}
	return repo, dep, nil
}

func projectVMDeployment(dep dd.VMDeployment) dd.VMDeployment {
	dep.Hosts = slices.Clone(dep.Hosts)
	for i := range dep.Hosts {
		dep.Hosts[i].AllowedActions = vmHostActions(dep.Hosts[i])
	}
	dep.Summary, dep.Status, dep.AllowedRecoveryActions = dd.SummarizeVMDeployment(dep.Hosts)
	if len(dep.Hosts) == 0 && dep.ErrorMessage != "" {
		dep.Status = dd.VMDeployStatusFailed
	}
	return dep
}

func vmHostActions(host dd.VMHostExecution) []string {
	var actions []string
	if vmHostActive(host) {
		return []string{"cancel"}
	}
	if host.TargetEffectiveStatus == dd.VMEffectiveUnknown || host.VerificationStatus == dd.VMVerifyUnknown {
		actions = append(actions, "reprobe")
	}
	if vmNeedsRetry(host) && host.TargetEffectiveStatus != dd.VMEffectiveUnknown {
		actions = append(actions, "retry")
	}
	if host.TargetEffectiveStatus == dd.VMEffectiveSwitched {
		actions = append(actions, "rollback")
	}
	return actions
}

func vmHostActive(host dd.VMHostExecution) bool {
	switch host.ExecutionStatus {
	case dd.VMExecQueued, dd.VMExecRunning, dd.VMExecCancelRequested:
		return true
	}
	return false
}

func vmNeedsRetry(host dd.VMHostExecution) bool {
	return host.TargetEffectiveStatus != dd.VMEffectiveSwitched || host.VerificationStatus != dd.VMVerifyPassed
}

func (s *Service) CreateVMDeployment(ctx context.Context, principal di.Principal, input dd.VMDeployInput) (dd.VMDeployment, error) {
	return s.createVMDeployment(ctx, principal, input, vmDeploymentIntent{Action: dd.VMActionDeploy})
}

func (s *Service) createVMDeployment(ctx context.Context, principal di.Principal, input dd.VMDeployInput, intent vmDeploymentIntent) (dd.VMDeployment, error) {
	if err := s.authorizeVM(ctx, principal, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect); err != nil {
		return dd.VMDeployment{}, err
	}
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return dd.VMDeployment{}, err
	}
	dep, cfg, err := s.prepareVMDeployment(ctx, principal, input, intent)
	if err != nil {
		return dd.VMDeployment{}, err
	}
	hosts, err := s.freezeVMHosts(ctx, principal, repo, dep, cfg, input.VMIDs, intent.Source)
	if err != nil {
		return dd.VMDeployment{}, err
	}
	dep.Summary = dd.VMDeploymentSummary{TotalHosts: len(hosts), UnchangedCount: len(hosts)}
	if err := persistVMReservations(ctx, repo, dep, hosts, intent.Source); err != nil {
		return dd.VMDeployment{}, err
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.recordArtifactAction(auditCtx, principal, "delivery.vm."+dep.Action, "VMDeployment", dep.ID)
	return s.progressVMDeployment(ctx, repo, dep.ID, &principal, true)
}

type vmExecutionCreationTransaction interface {
	WithExecutionCreation(context.Context, func(context.Context) error) error
}

func persistVMReservations(ctx context.Context, repo vmDeploymentRepository, dep dd.VMDeployment, hosts []dd.VMHostExecution, source *dd.VMDeployment) error {
	if transaction, ok := repo.(vmExecutionCreationTransaction); ok {
		return transaction.WithExecutionCreation(ctx, func(txCtx context.Context) error {
			if _, err := repo.CreateVMDeployment(txCtx, dep); err != nil {
				return err
			}
			if _, err := repo.CreateVMHostExecutions(txCtx, hosts); err != nil {
				return err
			}
			if source == nil {
				return nil
			}
			latest, err := latestVMHosts(txCtx, repo, dep.ApplicationEnvironmentID, dep.TargetID)
			if err != nil {
				return err
			}
			return validateVMRecoveryHosts(dep, source, hosts, latest)
		})
	}
	dep, err := repo.CreateVMDeployment(ctx, dep)
	if err != nil {
		return err
	}
	if _, err := repo.CreateVMHostExecutions(ctx, hosts); err != nil {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		now := time.Now().UTC()
		dep.Status, dep.Summary = dd.VMDeployStatusFailed, dd.VMDeploymentSummary{}
		dep.ErrorMessage, dep.FinishedAt = "VM host reservations could not be persisted", &now
		_, saveErr := repo.UpdateVMDeployment(saveCtx, dep)
		return errors.Join(err, saveErr)
	}
	return nil
}

func (s *Service) prepareVMDeployment(ctx context.Context, principal di.Principal, input dd.VMDeployInput, intent vmDeploymentIntent) (dd.VMDeployment, *sohaapi.VMDeliveryConfiguration, error) {
	var dep dd.VMDeployment
	binding, err := s.vmBinding(ctx, principal, strings.TrimSpace(input.ApplicationID), strings.TrimSpace(input.ApplicationEnvironmentID))
	if err != nil {
		return dep, nil, err
	}
	target, err := selectVMTarget(binding, strings.TrimSpace(input.TargetID), strings.TrimSpace(input.ServiceID))
	if err != nil {
		return dep, nil, err
	}
	cfg := target.VM
	env, err := s.catalog.GetEnvironment(ctx, principal, binding.EnvironmentID)
	if err != nil {
		return dep, nil, err
	}
	floor := domaincatalog.EffectiveFloorPolicy(env, binding)
	floor, err = s.vmRecoveryFloor(ctx, floor, intent.Source)
	if err != nil {
		return dep, nil, err
	}
	if err := validateVMCommandRevision(cfg, floor, input.ExpectedCommandRevision, intent); err != nil {
		return dep, nil, err
	}
	bundle, err := s.scopedReleaseBundle(ctx, principal, input.ReleaseBundleID)
	if err != nil {
		return dep, nil, err
	}
	dep, err = buildVMDeployment(principal, binding, target, bundle, input, intent)
	if err != nil {
		return dep, nil, err
	}
	dep.DeliveryPlanID, err = s.evaluateVMGovernance(ctx, principal, dep, bundle, cfg, floor)
	return dep, cfg, err
}

func (s *Service) vmRecoveryFloor(ctx context.Context, floor sohaapi.DeliveryFloorPolicy, source *dd.VMDeployment) (sohaapi.DeliveryFloorPolicy, error) {
	if source == nil || source.DeliveryPlanID == "" {
		return floor, nil
	}
	plan, err := s.repository.GetDeliveryPlan(ctx, source.DeliveryPlanID)
	if err != nil {
		return floor, err
	}
	if plan.ApplicationID != source.ApplicationID || plan.ApplicationEnvironmentID != source.ApplicationEnvironmentID || plan.ReleaseBundleID != source.ReleaseBundleID {
		return floor, apperrors.ErrConflict
	}
	frozen, err := recordedDeliveryPlanFloor(plan)
	floor.RequireApproval = floor.RequireApproval || plan.RequiresApproval || approvalStatus(plan) == "approved" || frozen.RequireApproval
	floor.RequirePreflight = floor.RequirePreflight || frozen.RequirePreflight
	return floor, err
}

func validateVMCommandRevision(cfg *sohaapi.VMDeliveryConfiguration, floor sohaapi.DeliveryFloorPolicy, expected int, intent vmDeploymentIntent) error {
	revision := effectiveCommandRevision(cfg)
	if intent.Source != nil {
		if cfg.DeployDir != intent.Source.DeployDir {
			return fmt.Errorf("%w: VM deployDir changed since the source deployment", apperrors.ErrConflict)
		}
		if expected == 0 {
			expected = intent.Source.CommandRevision
			if expected != revision || intent.Source.CommandRevisionDigest != dd.VMCommandRevisionDigest(cfg) {
				return fmt.Errorf("%w: VM recovery command revision no longer matches the source deployment", apperrors.ErrConflict)
			}
		}
	}
	if expected == 0 && (floor.RequireApproval || dd.VMHasControlledCommands(cfg)) {
		return fmt.Errorf("%w: expectedCommandRevision is required for this VM deployment", apperrors.ErrConflict)
	}
	if expected != 0 && expected != revision {
		return fmt.Errorf("%w: VM remote command revision changed; review diff before deploying", apperrors.ErrConflict)
	}
	return nil
}

func buildVMDeployment(principal di.Principal, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, bundle dd.ReleaseBundle, input dd.VMDeployInput, intent vmDeploymentIntent) (dd.VMDeployment, error) {
	cfg := target.VM
	file, manifestDigest, err := selectVMArtifact(bundle, binding.ApplicationID, firstNonEmpty(input.ArtifactFilePath, cfg.ArtifactFilePath))
	if err != nil {
		return dd.VMDeployment{}, err
	}
	if intent.ExpectedArtifactDigest != "" && file.SHA256 != intent.ExpectedArtifactDigest {
		return dd.VMDeployment{}, fmt.Errorf("%w: VM recovery bundle no longer matches the historical artifact digest", apperrors.ErrConflict)
	}
	if input.WaveSize < 0 || input.WaveSize > 100 {
		return dd.VMDeployment{}, fmt.Errorf("%w: invalid VM waveSize", apperrors.ErrInvalidArgument)
	}
	stop := cfg.StopOnWaveFailure
	if input.StopOnWaveFailure != nil {
		stop = *input.StopOnWaveFailure
	}
	now := time.Now().UTC()
	snapshot := vmDeploymentSnapshot{
		File: file, ReleaseDirName: vmReleaseDirName(bundle.ID, file.SHA256), KeepReleases: cfg.KeepReleases,
		UnpackCommand: cfg.UnpackCommand, PreSwitchCommands: slices.Clone(cfg.PreSwitchCommands), ReloadCommand: cfg.ReloadCommand,
		HealthCheck: cfg.HealthCheck, AccessTokenID: principal.AccessTokenID,
	}
	sourceID := ""
	if intent.Source != nil {
		sourceID = intent.Source.ID
	}
	return dd.VMDeployment{
		ID: firstNonEmpty(strings.TrimSpace(intent.RequestedID), uuid.NewString()), ApplicationID: binding.ApplicationID, ApplicationEnvironmentID: binding.ID, ServiceID: target.ResolvedServiceID(), TargetID: target.ID,
		ReleaseBundleID: bundle.ID, Action: intent.Action, SourceDeploymentID: sourceID, ManifestDigest: manifestDigest,
		ArtifactPath: file.Path, ArtifactSHA256: file.SHA256, DeployDir: cfg.DeployDir, CommandRevision: effectiveCommandRevision(cfg),
		CommandRevisionDigest: dd.VMCommandRevisionDigest(cfg), SanitizedCommandDiff: dd.BuildVMCommandDiff(nil, cfg),
		Status: dd.VMDeployStatusQueued, WaveSize: input.WaveSize, StopOnWaveFailure: stop,
		Metadata:  map[string]any{"vmSnapshot": snapshot, "reason": dd.SanitizeVMCommand(intent.Reason)},
		CreatedBy: principal.UserID, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func selectVMArtifact(bundle dd.ReleaseBundle, applicationID, artifactPath string) (dd.BundlePackageFile, string, error) {
	var file dd.BundlePackageFile
	if bundle.ApplicationID != applicationID || bundle.Status != "ready" {
		return file, "", fmt.Errorf("%w: release bundle must be ready and belong to this application", apperrors.ErrInvalidArgument)
	}
	var paths []string
	if artifactPath != "" {
		paths = []string{artifactPath}
	}
	files, err := dd.SelectBundleFilesForChannel(bundle, nil, paths)
	if err != nil {
		return file, "", err
	}
	if len(files) != 1 {
		return file, "", fmt.Errorf("%w: select exactly one VM package artifact", apperrors.ErrInvalidArgument)
	}
	file = files[0]
	matches := 0
	for _, candidate := range bundle.PackageFiles {
		if strings.TrimSpace(candidate.Path) == file.Path {
			matches++
		}
	}
	if matches != 1 {
		return file, "", fmt.Errorf("%w: duplicate VM artifact path in release bundle", apperrors.ErrInvalidArgument)
	}
	if !relativeArtifactObjectKey(file.Path) || path.Clean(file.Path) != file.Path || len(file.Path) > 255 {
		return file, "", fmt.Errorf("%w: invalid VM artifact path", apperrors.ErrInvalidArgument)
	}
	computed := dd.ComputeManifestDigest(bundle.PackageFiles)
	manifest, err := dd.NormalizeSHA256Digest(firstNonEmpty(bundle.ManifestDigest, computed))
	if err != nil || manifest != computed {
		return file, "", fmt.Errorf("%w: package files disagree with the release bundle manifest", apperrors.ErrInvalidArgument)
	}
	return file, manifest, nil
}

func vmReleaseDirName(bundleID, digest string) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, bundleID)
	name = name[:min(len(name), 120)]
	return name + "-" + strings.TrimPrefix(digest, "sha256:")[:12]
}

func (s *Service) evaluateVMGovernance(ctx context.Context, principal di.Principal, dep dd.VMDeployment, bundle dd.ReleaseBundle, cfg *sohaapi.VMDeliveryConfiguration, floor sohaapi.DeliveryFloorPolicy) (string, error) {
	if floor.RequireSignedBundle && bundle.SignatureStatus != dd.SignatureStatusVerified {
		return "", fmt.Errorf("%w: a verified bundle signature is required", apperrors.ErrConflict)
	}
	floor, err := s.resolveFloorTestPlans(ctx, dep.ApplicationID, floor)
	if err != nil {
		return "", fmt.Errorf("%w: required VM test plans could not be resolved: %w", apperrors.ErrConflict, err)
	}
	plan, err := s.vmGovernancePlan(ctx, dep, cfg, floor)
	if err != nil {
		return "", err
	}
	if s.governance == nil {
		if floor.RequireSignedBundle || floor.RequirePreflight || len(floor.RequiredTestPlanIDs) != 0 {
			return "", fmt.Errorf("%w: governance is unavailable to verify VM delivery evidence", apperrors.ErrConflict)
		}
		return plan.ID, nil
	}
	req := deliverygovernance.Request{
		PlanID: firstNonEmpty(plan.ID, dep.ID), Action: vmPackageExecutor, ApplicationID: dep.ApplicationID,
		ApplicationEnvironmentID: dep.ApplicationEnvironmentID, ReleaseBundleID: dep.ReleaseBundleID,
		RequiresApproval: floor.RequireApproval, ApprovalStatus: approvalStatus(plan), ApproverID: deliveryPlanApproverID(plan),
		RequireSignedBundle: floor.RequireSignedBundle, RequiredTestPlanIDs: floor.RequiredTestPlanIDs,
		AllowedTestSourceEnvIDs: floor.AllowedTestSourceEnvIDs, ExpectedArtifactDigest: firstNonEmpty(bundle.EffectiveManifestDigest(), bundle.ArtifactDigest),
		RequiresValidation: floor.RequirePreflight || len(floor.RequiredTestPlanIDs) > 0, AIStatus: "available",
	}
	if floor.RequirePreflight {
		req.ValidatedPreflightTaskIDs, err = s.deliveryPreflightEvidence(ctx, principal, plan)
		if err != nil {
			return "", fmt.Errorf("%w: required VM preflight could not be verified: %w", apperrors.ErrConflict, err)
		}
		if len(req.ValidatedPreflightTaskIDs) == 0 {
			return "", fmt.Errorf("%w: a validated preflight result is required", apperrors.ErrConflict)
		}
	}
	decision, err := s.governance.Evaluate(ctx, principal, req)
	if err != nil {
		return "", err
	}
	if !decision.Allowed {
		return "", fmt.Errorf("%w: VM deployment governance blocked: %s", apperrors.ErrConflict, strings.Join(decision.Reasons, "; "))
	}
	return plan.ID, nil
}

func (s *Service) vmGovernancePlan(ctx context.Context, dep dd.VMDeployment, cfg *sohaapi.VMDeliveryConfiguration, floor sohaapi.DeliveryFloorPolicy) (dd.DeliveryPlan, error) {
	var empty dd.DeliveryPlan
	if !floor.RequireApproval && !floor.RequirePreflight {
		return empty, nil
	}
	gateErr := fmt.Errorf("%w: VM deployment requires a delivery plan with matching approval and preflight evidence", apperrors.ErrConflict)
	reader, ok := s.repository.(channelDeliveryPlanReader)
	if !ok {
		return empty, gateErr
	}
	plans, err := reader.ListDeliveryPlansByBundle(ctx, dep.ReleaseBundleID)
	if err != nil {
		return empty, err
	}
	target, err := packageTargetSnapshot(domaincatalog.ReleaseTarget{ID: dep.TargetID, Enabled: true, ExecutorKind: vmPackageExecutor, VM: cfg})
	if err != nil {
		return empty, err
	}
	for _, plan := range plans {
		if !vmPlanScopeMatches(plan, dep) {
			continue
		}
		if floor.RequireApproval && approvalStatus(plan) != "approved" {
			continue
		}
		snapshots, err := frozenPackagePreflights(plan)
		snapshot := snapshots[dep.TargetID]
		if err != nil || !vmPlanTargetMatches(snapshot, target, dep) {
			continue
		}
		if floor.RequirePreflight && !vmPlanPreflightMatches(plan, snapshot, dep) {
			continue
		}
		return plan, nil
	}
	return empty, gateErr
}

func vmPlanScopeMatches(plan dd.DeliveryPlan, dep dd.VMDeployment) bool {
	action := dd.ApplicationDeliveryActionDeploy
	if dep.Action == dd.VMActionRollback {
		action = dd.ApplicationDeliveryActionRollback
	}
	return plan.Action == action && plan.ApplicationID == dep.ApplicationID && plan.ApplicationEnvironmentID == dep.ApplicationEnvironmentID &&
		plan.ReleaseBundleID == dep.ReleaseBundleID && slices.Contains(planPreflightTargetIDs(plan), dep.TargetID)
}

func vmPlanTargetMatches(snapshot, target packagePreflightSnapshot, dep dd.VMDeployment) bool {
	return snapshot.ExecutorKind == vmPackageExecutor && snapshot.ConfigDigest == target.ConfigDigest &&
		snapshot.DeployDir == dep.DeployDir && snapshot.CommandRevisionDigest == dep.CommandRevisionDigest &&
		slices.Equal(snapshot.VMIDs, target.VMIDs)
}

func vmPlanPreflightMatches(plan dd.DeliveryPlan, snapshot packagePreflightSnapshot, dep dd.VMDeployment) bool {
	return snapshot.PreflightTaskID != "" && snapshot.ManifestDigest == dep.ManifestDigest &&
		snapshot.ArtifactPath == dep.ArtifactPath && snapshot.ArtifactDigest == dep.ArtifactSHA256 && preflightCoversPlanTargets(plan)
}

func latestVMHosts(ctx context.Context, repo vmDeploymentRepository, bindingID, targetID string) (map[string]dd.VMHostExecution, error) {
	hosts, err := repo.ListLatestVMHostExecutionsByTarget(ctx, bindingID, targetID)
	items := make(map[string]dd.VMHostExecution, len(hosts))
	for _, host := range hosts {
		items[host.VMID] = host
	}
	return items, err
}

func (s *Service) vmRunnerIdentities(ctx context.Context) ([]dd.RunnerIdentity, error) {
	if s.vmRunners == nil {
		return nil, nil
	}
	return s.vmRunners.ListRunnerIdentities(ctx)
}

func (s *Service) freezeVMHosts(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, dep dd.VMDeployment, cfg *sohaapi.VMDeliveryConfiguration, requestedIDs []string, source *dd.VMDeployment) ([]dd.VMHostExecution, error) {
	ids, err := selectVMIDs(cfg.VMIDs, requestedIDs)
	if err != nil {
		return nil, err
	}
	latest, err := latestVMHosts(ctx, repo, dep.ApplicationEnvironmentID, dep.TargetID)
	if err != nil {
		return nil, err
	}
	runners, err := s.vmRunnerIdentities(ctx)
	if err != nil {
		return nil, err
	}
	hosts := make([]dd.VMHostExecution, 0, len(ids))
	for i, id := range ids {
		host, err := s.resolveVMHost(ctx, principal, cfg, runners, id, i, dep.WaveSize)
		if err != nil {
			return nil, err
		}
		active, err := repo.HasActiveVMHostLock(ctx, host.LockKey)
		if err != nil {
			return nil, err
		}
		if active {
			return nil, fmt.Errorf("%w: VM deployment lock already held for %s", apperrors.ErrConflict, id)
		}
		host.ID, host.DeploymentID = uuid.NewString(), dep.ID
		host.ApplicationID, host.ApplicationEnvironmentID = dep.ApplicationID, dep.ApplicationEnvironmentID
		host.ServiceID, host.TargetID = dep.ServiceID, dep.TargetID
		host.CreatedAt, host.UpdatedAt = dep.CreatedAt, dep.CreatedAt
		host.ExecutionStatus, host.TargetEffectiveStatus, host.VerificationStatus = dd.VMExecQueued, dd.VMEffectiveUnchanged, dd.VMVerifyPending
		host.PreviousReleaseDigest, host.TargetReleaseDigest = vmKnownDigest(latest[id]), dep.ArtifactSHA256
		hosts = append(hosts, host)
	}
	return hosts, validateVMRecoveryHosts(dep, source, hosts, latest)
}

func validateVMRecoveryHosts(dep dd.VMDeployment, source *dd.VMDeployment, hosts []dd.VMHostExecution, latest map[string]dd.VMHostExecution) error {
	if source == nil {
		return nil
	}
	byVM := make(map[string]dd.VMHostExecution, len(source.Hosts))
	for _, host := range source.Hosts {
		byVM[host.VMID] = host
	}
	for _, host := range hosts {
		current, previous := latest[host.VMID], byVM[host.VMID]
		if current.ID != "" && current.DeploymentID != dep.ID && current.ID != previous.ID && current.ObservedReleaseDigest != previous.ObservedReleaseDigest {
			return fmt.Errorf("%w: VM %s has a newer observed release than the source deployment", apperrors.ErrConflict, host.VMID)
		}
	}
	return nil
}

func selectVMIDs(available, requested []string) ([]string, error) {
	if len(requested) == 0 {
		return available, nil
	}
	ids := make([]string, 0, len(requested))
	for _, id := range requested {
		id = strings.TrimSpace(id)
		if !slices.Contains(available, id) || slices.Contains(ids, id) {
			return nil, fmt.Errorf("%w: VM %q is outside the target selection or duplicated", apperrors.ErrInvalidArgument, id)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *Service) resolveVMHost(ctx context.Context, principal di.Principal, cfg *sohaapi.VMDeliveryConfiguration, runners []dd.RunnerIdentity, id string, index, waveSize int) (dd.VMHostExecution, error) {
	override := vmTransportOverride(cfg.HostOverrides, id)
	host := dd.VMHostExecution{
		VMID: id, LockKey: dd.VMHostLockKey(id, cfg.DeployDir), GroupKey: override.GroupKey,
		FrozenTransportMode: dd.VMTransportUnavailable,
	}
	if waveSize > 0 {
		if override.VMID != "" {
			host.WaveIndex = override.WaveIndex
		} else {
			host.WaveIndex = index / waveSize
		}
	}
	var descriptor VMHostDescriptor
	var inspectErr error
	if s.vmGateway != nil {
		descriptor, inspectErr = s.vmGateway.InspectVMHost(ctx, principal, id, override.SSHBindingRevision)
	}
	host.VMName, host.HostAddress = descriptor.VMName, descriptor.HostAddress
	host.Metadata = map[string]any{"status": firstNonEmpty(descriptor.Status, dd.VMTransportUnavailable)}
	if inspectErr != nil {
		host.Metadata["status"] = dd.VMTransportUnavailable
		return host, inspectErr
	}
	mode := firstNonEmpty(string(override.TransportMode), string(cfg.TransportMode))
	if agentID := vmAgentForHost(runners, id, override.AgentID); mode != dd.VMTransportSSHRelay && agentID != "" {
		host.AgentID, host.FrozenTransportMode = agentID, dd.VMTransportAgent
		return host, nil
	}
	if mode != dd.VMTransportAgent && vmSSHReady(descriptor, override.SSHBindingRevision) {
		host.SSHBindingRevision, host.FrozenTransportMode = descriptor.SSHBindingRevision, dd.VMTransportSSHRelay
		return host, nil
	}
	return host, fmt.Errorf("%w: VM %s has no ready %s transport", apperrors.ErrClusterUnready, id, mode)
}

func vmSSHReady(host VMHostDescriptor, expected int) bool {
	return host.SSHReady && host.SSHBindingRevision > 0 && (expected == 0 || host.SSHBindingRevision == expected)
}

func vmTransportOverride(overrides []sohaapi.VMHostTransportOverride, vmID string) sohaapi.VMHostTransportOverride {
	for _, override := range overrides {
		if strings.TrimSpace(override.VMID) == vmID {
			return override
		}
	}
	return sohaapi.VMHostTransportOverride{}
}

func vmAgentForHost(runners []dd.RunnerIdentity, vmID, overrideID string) string {
	overrideID = strings.TrimSpace(overrideID)
	required := vmAgentRequiredLabels(vmID, false)
	selected := ""
	for _, runner := range runners {
		id := strings.TrimSpace(runner.AgentID)
		if !runner.Enabled || !runner.AllowSecretLease || id == "" || (overrideID != "" && id != overrideID) {
			continue
		}
		if !dd.RunnerLabelsMatch(required, runner.TrustedLabels) {
			continue
		}
		if selected == "" || id < selected {
			selected = id
		}
	}
	return selected
}

func vmAgentRequiredLabels(vmID string, probe bool) map[string]string {
	labels := map[string]string{"vm_id": vmID}
	if !probe {
		labels["transport"] = dd.VMTransportAgent
	}
	return labels
}

func vmKnownDigest(host dd.VMHostExecution) string {
	if digest, err := dd.NormalizeSHA256Digest(host.ObservedReleaseDigest); err == nil {
		return digest
	}
	if host.TargetEffectiveStatus == dd.VMEffectiveSwitched {
		return host.TargetReleaseDigest
	}
	return host.PreviousReleaseDigest
}

func decodeVMSnapshot(dep dd.VMDeployment) (vmDeploymentSnapshot, error) {
	var snapshot vmDeploymentSnapshot
	raw, err := json.Marshal(dep.Metadata["vmSnapshot"])
	if err == nil {
		err = json.Unmarshal(raw, &snapshot)
	}
	if err != nil || snapshot.ReleaseDirName == "" || snapshot.File.SHA256 != dep.ArtifactSHA256 {
		return snapshot, fmt.Errorf("%w: frozen VM deployment configuration is unavailable", apperrors.ErrConflict)
	}
	return snapshot, nil
}

func (s *Service) progressVMDeployment(ctx context.Context, repo vmDeploymentRepository, id string, principal *di.Principal, dispatch bool) (dd.VMDeployment, error) {
	for range 5 {
		dep, err := s.progressVMDeploymentOnce(ctx, repo, id, principal, dispatch)
		if !errors.Is(err, apperrors.ErrConflict) {
			return dep, err
		}
	}
	return dd.VMDeployment{}, fmt.Errorf("%w: VM deployment changed concurrently", apperrors.ErrConflict)
}

func (s *Service) progressVMDeploymentOnce(ctx context.Context, repo vmDeploymentRepository, id string, principal *di.Principal, dispatch bool) (dd.VMDeployment, error) {
	dep, err := repo.GetVMDeployment(ctx, id)
	if err != nil {
		return dep, err
	}
	dep.Hosts, err = repo.ListVMHostExecutions(ctx, id)
	if err != nil {
		return dep, err
	}
	if dispatch {
		if err := s.advanceVMWaves(ctx, repo, &dep, principal); err != nil {
			return dep, err
		}
	}
	return persistVMProjection(ctx, repo, dep)
}

func persistVMProjection(ctx context.Context, repo vmDeploymentRepository, dep dd.VMDeployment) (dd.VMDeployment, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	dep = projectVMDeployment(dep)
	if slices.ContainsFunc(dep.Hosts, vmHostActive) {
		dep.FinishedAt = nil
	} else if dep.FinishedAt == nil {
		now := time.Now().UTC()
		dep.FinishedAt = &now
	}
	saved, err := repo.UpdateVMDeployment(ctx, dep)
	saved.Hosts, saved.AllowedRecoveryActions = dep.Hosts, dep.AllowedRecoveryActions
	return saved, err
}

func (s *Service) advanceVMWaves(ctx context.Context, repo vmDeploymentRepository, dep *dd.VMDeployment, principal *di.Principal) error {
	slices.SortStableFunc(dep.Hosts, func(a, b dd.VMHostExecution) int { return a.WaveIndex - b.WaveIndex })
	var failed bool
	for start := 0; start < len(dep.Hosts); {
		end := start + 1
		for end < len(dep.Hosts) && dep.Hosts[end].WaveIndex == dep.Hosts[start].WaveIndex {
			end++
		}
		wave := dep.Hosts[start:end]
		if failed && dep.StopOnWaveFailure {
			return stopVMWaves(ctx, repo, dep.Hosts[start:])
		}
		if slices.ContainsFunc(wave, func(host dd.VMHostExecution) bool { return host.ExecutionStatus == dd.VMExecCancelRequested }) {
			return nil
		}
		if err := s.dispatchVMWave(ctx, repo, *dep, wave, principal); err != nil {
			return err
		}
		if slices.ContainsFunc(wave, vmHostActive) {
			return nil
		}
		failed = failed || slices.ContainsFunc(wave, vmHostWaveFailure)
		start = end
	}
	return nil
}

func vmHostWaveFailure(host dd.VMHostExecution) bool {
	return host.ExecutionStatus == dd.VMExecFailed || host.ExecutionStatus == dd.VMExecUnknown || host.VerificationStatus == dd.VMVerifyFailed
}

func stopVMWaves(ctx context.Context, repo vmDeploymentRepository, hosts []dd.VMHostExecution) error {
	for i, host := range hosts {
		if !vmHostUnstarted(host) {
			continue
		}
		markVMCanceled(&host, "stopped due to earlier wave failure")
		updated, err := repo.UpdateVMHostExecution(ctx, host)
		if err != nil {
			return err
		}
		hosts[i] = updated
	}
	return nil
}

func vmHostUnstarted(host dd.VMHostExecution) bool {
	return host.ExecutionStatus == dd.VMExecQueued && host.ExecutionTaskID == "" && host.SSHCommandID == ""
}

func (s *Service) dispatchVMWave(ctx context.Context, repo vmDeploymentRepository, dep dd.VMDeployment, wave []dd.VMHostExecution, principal *di.Principal) error {
	if !slices.ContainsFunc(wave, vmHostUnstarted) {
		return nil
	}
	snapshot, err := decodeVMSnapshot(dep)
	if err != nil {
		return err
	}
	for i, host := range wave {
		if !vmHostUnstarted(host) {
			continue
		}
		host, err = s.dispatchVMHost(ctx, repo, dep, host, snapshot, principal)
		if err != nil {
			return err
		}
		wave[i] = host
	}
	return nil
}

func (s *Service) dispatchVMHost(ctx context.Context, repo vmDeploymentRepository, dep dd.VMDeployment, host dd.VMHostExecution, snapshot vmDeploymentSnapshot, principal *di.Principal) (dd.VMHostExecution, error) {
	actor, err := s.vmDispatchPrincipal(ctx, dep, snapshot, principal)
	if err != nil {
		markVMFailed(&host, "VM execution authorization is unavailable")
		return repo.UpdateVMHostExecution(ctx, host)
	}
	switch host.FrozenTransportMode {
	case dd.VMTransportAgent:
		if s.vmGateway != nil {
			if _, err := s.vmGateway.InspectVMHost(ctx, actor, host.VMID, 0); err != nil {
				markVMFailed(&host, "VM inventory authorization or readiness is unavailable")
				return repo.UpdateVMHostExecution(ctx, host)
			}
		}
		location, err := vmAgentArtifactURL(snapshot.File)
		if err != nil {
			markVMFailed(&host, "authorized VM package download is unavailable")
			return repo.UpdateVMHostExecution(ctx, host)
		}
		return s.queueVMPackageTask(ctx, repo, dep, host, snapshot, location, false)
	case dd.VMTransportSSHRelay:
		return s.dispatchVMSSHHost(ctx, actor, repo, dep, host, snapshot, false)
	default:
		markVMFailed(&host, "VM transport was not frozen")
	}
	return repo.UpdateVMHostExecution(ctx, host)
}

func (s *Service) vmDispatchPrincipal(ctx context.Context, dep dd.VMDeployment, snapshot vmDeploymentSnapshot, principal *di.Principal) (di.Principal, error) {
	if principal != nil {
		return *principal, nil
	}
	if s.executionPrincipals == nil {
		return di.Principal{}, apperrors.ErrUnauthorized
	}
	actor, err := s.executionPrincipals.CurrentExecutionPrincipal(ctx, dep.CreatedBy, snapshot.AccessTokenID)
	if err != nil || actor.UserID == "" || actor.UserID != dep.CreatedBy {
		return di.Principal{}, apperrors.ErrUnauthorized
	}
	if err := s.authorizeVM(ctx, actor, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect); err != nil {
		return di.Principal{}, err
	}
	return actor, s.authorizeRuntimeScope(ctx, actor, dep.ApplicationID, dep.ApplicationEnvironmentID)
}

func (s *Service) queueVMPackageTask(ctx context.Context, repo vmDeploymentRepository, dep dd.VMDeployment, host dd.VMHostExecution, snapshot vmDeploymentSnapshot, location string, probe bool) (dd.VMHostExecution, error) {
	task := vmPackageTask(dep, host, snapshot, location, probe)
	host.ExecutionTaskID, host.SSHCommandID = task.ID, ""
	host.ExecutionStatus = dd.VMExecQueued
	host.StartedAt, host.FinishedAt = nil, nil
	if probe {
		now := time.Now().UTC()
		host.LastProbeAt = &now
	}
	if transaction, ok := repo.(vmExecutionCreationTransaction); ok {
		return s.queueVMTaskTransaction(ctx, repo, transaction, host, task, probe)
	}
	updated, err := repo.UpdateVMHostExecution(ctx, host)
	if err != nil {
		return updated, err
	}
	if _, err = s.repository.CreateExecutionTask(ctx, task); err == nil {
		return updated, nil
	}
	return s.recoverVMPackageEnqueue(ctx, repo, updated, probe)
}

func (s *Service) queueVMTaskTransaction(ctx context.Context, repo vmDeploymentRepository, transaction vmExecutionCreationTransaction, host dd.VMHostExecution, task dd.ExecutionTask, probe bool) (dd.VMHostExecution, error) {
	var updated dd.VMHostExecution
	var reserveErr error
	err := transaction.WithExecutionCreation(ctx, func(txCtx context.Context) error {
		updated, reserveErr = repo.UpdateVMHostExecution(txCtx, host)
		if reserveErr != nil {
			return reserveErr
		}
		_, err := s.repository.CreateExecutionTask(txCtx, task)
		return err
	})
	if err == nil || reserveErr != nil {
		return updated, err
	}
	return s.recoverVMPackageEnqueue(ctx, repo, host, probe)
}

func vmPackageTask(dep dd.VMDeployment, host dd.VMHostExecution, snapshot vmDeploymentSnapshot, location string, probe bool) dd.ExecutionTask {
	now := time.Now().UTC()
	taskID, kind := "vm-package:"+host.ID, dd.VMTaskKindDeploy
	if probe {
		taskID, kind = "vm-probe:"+uuid.NewString(), dd.VMTaskKindProbe
	}
	payload := map[string]any{
		"deploymentId": dep.ID, "hostExecutionId": host.ID, "vmId": host.VMID, "agentId": host.AgentID,
		"executionAgentId": host.AgentID,
		"releaseBundleId":  dep.ReleaseBundleID, "deliveryPlanId": dep.DeliveryPlanID,
		"deployDir": dep.DeployDir, "artifactSha256": host.TargetReleaseDigest,
		"healthCheck": snapshot.HealthCheck, "previousReleaseDigest": host.PreviousReleaseDigest, "requireTrustedRunner": true,
	}
	if !probe {
		payload["artifactId"], payload["artifactPath"] = snapshot.File.ArtifactID, snapshot.File.Path
		payload["artifactUrl"] = location
		freezeVMArtifactStorage(payload, snapshot.File)
		payload["releaseDirName"], payload["keepReleases"] = snapshot.ReleaseDirName, snapshot.KeepReleases
		payload["unpackCommand"], payload["preSwitchCommands"], payload["reloadCommand"] = snapshot.UnpackCommand, snapshot.PreSwitchCommands, snapshot.ReloadCommand
	}
	return dd.ExecutionTask{
		ID: taskID, ApplicationID: dep.ApplicationID, ApplicationEnvironmentID: dep.ApplicationEnvironmentID,
		TaskKind: kind, ProviderKind: dd.VMProviderAgent, TargetKind: "vm", Status: "queued", QueueKey: host.LockKey, LockKey: host.LockKey,
		RequiredRunnerLabels: vmAgentRequiredLabels(host.VMID, probe), CallbackToken: uuid.NewString(), TimeoutSeconds: 300, Payload: payload,
		Result: map[string]any{}, CreatedAt: now, UpdatedAt: now,
	}
}

func (s *Service) recoverVMPackageEnqueue(ctx context.Context, repo vmDeploymentRepository, host dd.VMHostExecution, probe bool) (dd.VMHostExecution, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := s.repository.GetExecutionTask(ctx, host.ExecutionTaskID)
	switch {
	case err == nil:
		return repo.GetVMHostExecutionByTaskID(ctx, host.ExecutionTaskID)
	case !probe && errors.Is(err, apperrors.ErrNotFound):
		markVMFailed(&host, "could not queue VM package task")
	default:
		markVMUnknown(&host, "could not confirm VM task submission")
	}
	return repo.UpdateVMHostExecution(ctx, host)
}

func (s *Service) SettleVMExecutionTaskCallback(ctx context.Context, task dd.ExecutionTask) error {
	if task.TaskKind != dd.VMTaskKindDeploy && task.TaskKind != dd.VMTaskKindProbe {
		return nil
	}
	return s.settleVMTask(ctx, task)
}

func (s *Service) RecordExecutionTaskResult(ctx context.Context, task dd.ExecutionTask) error {
	if task.TaskKind == "vm_ssh_command" {
		return s.settleVMTask(ctx, task)
	}
	return s.SettleVMExecutionTaskCallback(ctx, task)
}

func (s *Service) settleVMTask(ctx context.Context, task dd.ExecutionTask) error {
	repo, err := s.vmDeploymentRepo()
	if err != nil {
		return err
	}
	for range 5 {
		host, err := repo.GetVMHostExecutionByTaskID(ctx, task.ID)
		if errors.Is(err, apperrors.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		probe := task.TaskKind == dd.VMTaskKindProbe || metadataString(host.Metadata, "sshOperation") == "probe"
		if !vmHostActive(host) {
			return nil
		}
		host, err = applyVMTaskReceipt(ctx, repo, host, task, probe)
		if errors.Is(err, apperrors.ErrConflict) {
			continue
		}
		if err != nil {
			return err
		}
		_, err = s.progressVMDeployment(ctx, repo, host.DeploymentID, nil, !probe)
		return err
	}
	return fmt.Errorf("%w: VM host callback changed concurrently", apperrors.ErrConflict)
}

func applyVMTaskReceipt(ctx context.Context, repo vmDeploymentRepository, host dd.VMHostExecution, task dd.ExecutionTask, probe bool) (dd.VMHostExecution, error) {
	if task.TaskKind == "vm_ssh_command" && host.SSHCommandID != task.ID {
		return host, nil
	}
	switch task.Status {
	case "running":
		if host.ExecutionStatus != dd.VMExecQueued {
			return host, nil
		}
		now := time.Now().UTC()
		host.StartedAt, host.ExecutionStatus = &now, dd.VMExecRunning
	case "completed", "failed", "canceled", "callback_timeout":
		if task.TaskKind == "vm_ssh_command" {
			applyVMSSHReceipt(&host, vmSSHExecutionReceipt(task), probe)
		} else {
			applyVMAgentReceipt(&host, task, probe)
		}
	default:
		return host, nil
	}
	return repo.UpdateVMHostExecution(ctx, host)
}

func applyVMAgentReceipt(host *dd.VMHostExecution, task dd.ExecutionTask, probe bool) {
	if task.ClaimedByAgentID != "" && host.AgentID != task.ClaimedByAgentID {
		markVMUnknown(host, "VM task was claimed by a different runner")
		return
	}
	if task.Status == "callback_timeout" {
		markVMUnknown(host, "VM agent outcome timed out")
		return
	}
	if task.Status == "canceled" && task.AttemptCount == 0 {
		if probe {
			finishVMHost(host, dd.VMExecCanceled, host.TargetEffectiveStatus, host.VerificationStatus, "")
			return
		}
		markVMCanceled(host, "")
		return
	}
	effective := metadataString(task.Result, "targetEffectiveStatus")
	verified := vmVerification(metadataString(task.Result, "verificationStatus"))
	rawObserved := metadataString(task.Result, "observedReleaseDigest")
	observed, _ := dd.NormalizeSHA256Digest(rawObserved)
	message := dd.SanitizeVMCommand(metadataString(task.Result, "errorMessage"))
	host.LogsSummary = dd.SanitizeVMCommand(metadataString(task.Result, "logsSummary"))
	if previous, err := dd.NormalizeSHA256Digest(metadataString(task.Result, "previousReleaseDigest")); err == nil {
		host.PreviousReleaseDigest = previous
	}
	host.ReleaseDir = metadataString(task.Result, "releaseDir")
	if probe {
		applyVMProbe(host, observed, verified, message)
		return
	}
	switch {
	case effective == dd.VMEffectiveSwitched && (observed == host.TargetReleaseDigest || rawObserved == "" && task.Status == "completed"):
		observed = firstNonEmpty(observed, host.TargetReleaseDigest)
		host.ObservedReleaseDigest = observed
		status := dd.VMExecCompleted
		if task.Status != "completed" || verified == dd.VMVerifyFailed {
			status = dd.VMExecFailed
		}
		finishVMHost(host, status, effective, verified, message)
	case effective == dd.VMEffectiveUnchanged && (observed == "" || observed != host.TargetReleaseDigest):
		if task.Status == "canceled" {
			markVMCanceled(host, message)
			return
		}
		finishVMHost(host, dd.VMExecFailed, effective, verified, message)
	default:
		markVMUnknown(host, firstNonEmpty(message, "VM task did not confirm the deployment outcome"))
	}
}

func vmVerification(value string) string {
	if value == dd.VMVerifyPassed || value == dd.VMVerifyFailed {
		return value
	}
	return dd.VMVerifyUnknown
}

func applyVMProbe(host *dd.VMHostExecution, observed, verified, message string) {
	if observed == "" {
		markVMUnknown(host, firstNonEmpty(message, "current VM release could not be observed"))
		return
	}
	host.ObservedReleaseDigest = observed
	if observed == host.TargetReleaseDigest {
		status := dd.VMExecCompleted
		if verified == dd.VMVerifyFailed {
			status = dd.VMExecFailed
		}
		finishVMHost(host, status, dd.VMEffectiveSwitched, verified, message)
		return
	}
	finishVMHost(host, dd.VMExecFailed, dd.VMEffectiveUnchanged, verified, firstNonEmpty(message, "VM is running a different release"))
}

func finishVMHost(host *dd.VMHostExecution, execution, effective, verification, message string) {
	now := time.Now().UTC()
	host.ExecutionStatus, host.TargetEffectiveStatus, host.VerificationStatus = execution, effective, verification
	host.ErrorMessage, host.FinishedAt = message, &now
}

func markVMUnknown(host *dd.VMHostExecution, message string) {
	host.ObservedReleaseDigest = ""
	finishVMHost(host, dd.VMExecUnknown, dd.VMEffectiveUnknown, dd.VMVerifyUnknown, message)
}

func markVMFailed(host *dd.VMHostExecution, message string) {
	finishVMHost(host, dd.VMExecFailed, dd.VMEffectiveUnchanged, dd.VMVerifyFailed, message)
}

func markVMCanceled(host *dd.VMHostExecution, message string) {
	finishVMHost(host, dd.VMExecCanceled, dd.VMEffectiveUnchanged, dd.VMVerifyPending, message)
}

func selectedVMHosts(hosts []dd.VMHostExecution, requested []string) ([]dd.VMHostExecution, error) {
	if len(requested) == 0 {
		return hosts, nil
	}
	ids := make([]string, 0, len(hosts))
	for _, host := range hosts {
		ids = append(ids, host.VMID)
	}
	ids, err := selectVMIDs(ids, requested)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(hosts), func(host dd.VMHostExecution) bool { return !slices.Contains(ids, host.VMID) }), nil
}

func (s *Service) ReprobeVMDeployment(ctx context.Context, principal di.Principal, deploymentID string, input dd.VMReprobeInput) (dd.VMDeployment, error) {
	repo, dep, err := s.scopedVMDeployment(ctx, principal, deploymentID, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect)
	if err != nil {
		return dep, err
	}
	hosts, err := selectedVMHosts(dep.Hosts, input.VMIDs)
	if err != nil {
		return dep, err
	}
	hosts = slices.DeleteFunc(slices.Clone(hosts), func(host dd.VMHostExecution) bool {
		return vmHostActive(host) || (len(input.VMIDs) == 0 && host.TargetEffectiveStatus != dd.VMEffectiveUnknown && host.VerificationStatus != dd.VMVerifyUnknown)
	})
	if len(hosts) == 0 {
		return dep, fmt.Errorf("%w: no VM hosts need reprobe", apperrors.ErrInvalidArgument)
	}
	snapshot, err := decodeVMSnapshot(dep)
	if err != nil {
		return dep, err
	}
	for _, host := range hosts {
		if err := s.reprobeVMHost(ctx, principal, repo, dep, snapshot, host); err != nil {
			_, saveErr := s.progressVMDeployment(ctx, repo, dep.ID, nil, false)
			return dep, errors.Join(err, saveErr)
		}
	}
	s.recordArtifactAction(ctx, principal, "delivery.vm.reprobe", "VMDeployment", dep.ID)
	return s.progressVMDeployment(ctx, repo, dep.ID, nil, false)
}

func (s *Service) reprobeVMHost(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, dep dd.VMDeployment, snapshot vmDeploymentSnapshot, host dd.VMHostExecution) error {
	switch host.FrozenTransportMode {
	case dd.VMTransportAgent:
		_, err := s.queueVMPackageTask(ctx, repo, dep, host, snapshot, "", true)
		return err
	case dd.VMTransportSSHRelay:
		_, err := s.dispatchVMSSHHost(ctx, principal, repo, dep, host, snapshot, true)
		return err
	}
	return fmt.Errorf("%w: no frozen VM transport for probe", apperrors.ErrConflict)
}

func (s *Service) RetryFailedVMDeployment(ctx context.Context, principal di.Principal, deploymentID string, input dd.VMRetryFailedInput) (dd.VMDeployment, error) {
	_, source, err := s.scopedVMDeployment(ctx, principal, deploymentID, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect)
	if err != nil {
		return source, err
	}
	if slices.ContainsFunc(source.Hosts, vmHostActive) {
		return source, fmt.Errorf("%w: VM deployment is still executing", apperrors.ErrConflict)
	}
	hosts, err := selectedVMHosts(source.Hosts, input.VMIDs)
	if err != nil {
		return source, err
	}
	ids := make([]string, 0, len(hosts))
	for _, host := range hosts {
		if host.TargetEffectiveStatus == dd.VMEffectiveUnknown {
			return source, fmt.Errorf("%w: reprobe VM %s before retrying", apperrors.ErrConflict, host.VMID)
		}
		if vmNeedsRetry(host) {
			ids = append(ids, host.VMID)
		}
	}
	if len(ids) == 0 {
		return source, fmt.Errorf("%w: no VM hosts need retry", apperrors.ErrInvalidArgument)
	}
	deploy := vmRecoveryInput(source, source.ReleaseBundleID, ids)
	deploy.ArtifactFilePath, deploy.ExpectedCommandRevision = source.ArtifactPath, input.ExpectedCommandRevision
	return s.createVMDeployment(ctx, principal, deploy, vmDeploymentIntent{
		Action: dd.VMActionRetryFailed, Source: &source, ExpectedArtifactDigest: source.ArtifactSHA256,
	})
}

func (s *Service) CreateVMRollbackDeployment(ctx context.Context, principal di.Principal, deploymentID string, input dd.VMRollbackInput) (dd.VMDeployment, error) {
	repo, source, err := s.scopedVMDeployment(ctx, principal, deploymentID, appaccess.PermDeliveryReleasesTrigger, appaccess.PermVirtualizationVMsConnect)
	if err != nil {
		return source, err
	}
	hosts, err := selectedVMHosts(source.Hosts, input.VMIDs)
	if err != nil {
		return source, err
	}
	hosts = slices.DeleteFunc(slices.Clone(hosts), func(host dd.VMHostExecution) bool { return host.TargetEffectiveStatus != dd.VMEffectiveSwitched })
	if len(hosts) == 0 {
		return source, fmt.Errorf("%w: no switched VM hosts to roll back", apperrors.ErrInvalidArgument)
	}
	ids := make([]string, 0, len(hosts))
	for _, host := range hosts {
		ids = append(ids, host.VMID)
	}
	bundleID, artifactPath := strings.TrimSpace(input.ReleaseBundleID), ""
	intent := vmDeploymentIntent{Action: dd.VMActionRollback, Source: &source, Reason: input.Reason}
	if bundleID == "" {
		bundleID, artifactPath, err = previousVMBundle(ctx, repo, source, hosts)
		if err != nil {
			return source, err
		}
		intent.ExpectedArtifactDigest, _ = dd.NormalizeSHA256Digest(hosts[0].PreviousReleaseDigest)
	}
	deploy := vmRecoveryInput(source, bundleID, ids)
	deploy.ArtifactFilePath = artifactPath
	return s.createVMDeployment(ctx, principal, deploy, intent)
}

func vmRecoveryInput(source dd.VMDeployment, bundleID string, ids []string) dd.VMDeployInput {
	return dd.VMDeployInput{
		ApplicationID: source.ApplicationID, ApplicationEnvironmentID: source.ApplicationEnvironmentID, ServiceID: source.ServiceID, TargetID: source.TargetID,
		ReleaseBundleID: bundleID, VMIDs: ids, WaveSize: source.WaveSize, StopOnWaveFailure: &source.StopOnWaveFailure,
	}
}

func previousVMBundle(ctx context.Context, repo vmDeploymentRepository, source dd.VMDeployment, hosts []dd.VMHostExecution) (string, string, error) {
	digest, _ := dd.NormalizeSHA256Digest(hosts[0].PreviousReleaseDigest)
	for _, host := range hosts {
		previous, _ := dd.NormalizeSHA256Digest(host.PreviousReleaseDigest)
		if digest == "" || previous != digest {
			return "", "", fmt.Errorf("%w: select a rollback bundle for hosts without a common previous release", apperrors.ErrConflict)
		}
	}
	filter := dd.VMDeploymentFilter{
		ApplicationID: source.ApplicationID, ApplicationEnvironmentID: source.ApplicationEnvironmentID, ServiceID: source.ServiceID, Limit: 50,
	}
	for {
		items, err := repo.ListVMDeployments(ctx, filter)
		if err != nil {
			return "", "", err
		}
		for _, item := range items {
			if item.ID != source.ID && !item.CreatedAt.After(source.CreatedAt) && item.TargetID == source.TargetID && item.ArtifactSHA256 == digest {
				return item.ReleaseBundleID, item.ArtifactPath, nil
			}
		}
		if len(items) < filter.Limit {
			return "", "", fmt.Errorf("%w: no prior VM deployment matches the previous release digest", apperrors.ErrConflict)
		}
		filter.Offset += len(items)
	}
}

func (s *Service) CancelVMDeployment(ctx context.Context, principal di.Principal, deploymentID string, input dd.VMCancelInput) (dd.VMDeployment, error) {
	repo, dep, err := s.scopedVMDeployment(ctx, principal, deploymentID, appaccess.PermDeliveryReleasesTrigger)
	if err != nil {
		return dep, err
	}
	hosts, err := selectedVMHosts(dep.Hosts, input.VMIDs)
	if err != nil {
		return dep, err
	}
	pending, cancelErr := requestVMHostCancellation(ctx, repo, hosts)
	for _, host := range pending {
		cancelErr = errors.Join(cancelErr, s.cancelVMHost(ctx, principal, repo, host, input.Reason))
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	s.recordArtifactAction(saveCtx, principal, "delivery.vm.cancel", "VMDeployment", dep.ID)
	result, saveErr := s.progressVMDeployment(saveCtx, repo, dep.ID, nil, cancelErr == nil && len(input.VMIDs) != 0)
	return result, errors.Join(cancelErr, saveErr)
}

func requestVMHostCancellation(ctx context.Context, repo vmDeploymentRepository, hosts []dd.VMHostExecution) ([]dd.VMHostExecution, error) {
	var pending []dd.VMHostExecution
	for _, host := range hosts {
		updated, err := requestVMHostStop(ctx, repo, host)
		if err != nil {
			return pending, err
		}
		if updated.ExecutionStatus == dd.VMExecCancelRequested {
			pending = append(pending, updated)
		}
	}
	return pending, nil
}

func requestVMHostStop(ctx context.Context, repo vmDeploymentRepository, host dd.VMHostExecution) (dd.VMHostExecution, error) {
	for range 5 {
		if !vmHostActive(host) || host.ExecutionStatus == dd.VMExecCancelRequested {
			return host, nil
		}
		next := host
		if vmHostUnstarted(host) {
			markVMCanceled(&next, "")
		} else {
			next.ExecutionStatus = dd.VMExecCancelRequested
		}
		updated, err := repo.UpdateVMHostExecution(ctx, next)
		if !errors.Is(err, apperrors.ErrConflict) {
			return updated, err
		}
		hosts, err := repo.ListVMHostExecutions(ctx, host.DeploymentID)
		if err != nil {
			return host, err
		}
		index := slices.IndexFunc(hosts, func(current dd.VMHostExecution) bool { return current.ID == host.ID })
		if index < 0 {
			return host, apperrors.ErrNotFound
		}
		host = hosts[index]
	}
	return host, fmt.Errorf("%w: VM cancellation changed concurrently", apperrors.ErrConflict)
}

func (s *Service) cancelVMHost(ctx context.Context, principal di.Principal, repo vmDeploymentRepository, host dd.VMHostExecution, reason string) error {
	stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if host.FrozenTransportMode == dd.VMTransportSSHRelay {
		return s.cancelVMSSHHost(stopCtx, principal, repo, host)
	}
	if s.execution == nil || host.ExecutionTaskID == "" {
		return apperrors.ErrServiceUnavailable
	}
	task, err := s.execution.CancelExecutionTask(stopCtx, host.ExecutionTaskID, dd.ExecutionTaskActionInput{Reason: reason})
	if err != nil || task.Status == dd.VMExecCancelRequested {
		return err
	}
	applyVMAgentReceipt(&host, task, task.TaskKind == dd.VMTaskKindProbe)
	saveCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()
	_, err = repo.UpdateVMHostExecution(saveCtx, host)
	if errors.Is(err, apperrors.ErrConflict) && host.ExecutionTaskID != "" {
		latest, lookupErr := repo.GetVMHostExecutionByTaskID(saveCtx, host.ExecutionTaskID)
		if lookupErr == nil && !vmHostActive(latest) {
			return nil
		}
	}
	return err
}

func vmArtifactDownloadPath(artifactID string) string {
	if strings.TrimSpace(artifactID) == "" {
		return ""
	}
	return "/api/v1/delivery/artifacts/" + url.PathEscape(artifactID) + "/download"
}
