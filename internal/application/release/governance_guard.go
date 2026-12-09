package release

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainrelease "github.com/opensoha/soha/internal/domain/release"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type FloorPolicyReader interface {
	GetEnvironment(context.Context, string) (domaincatalog.Environment, error)
	ListApplicationEnvironmentsByApplication(context.Context, string) ([]domaincatalog.ApplicationEnvironment, error)
}

type deploymentBindingDirectory interface {
	ListApplicationEnvironments(context.Context) ([]domaincatalog.ApplicationEnvironment, error)
}

func (s *Service) SetFloorPolicyReader(reader FloorPolicyReader) {
	s.floorPolicy = reader
}

func (s *Service) resolveTarget(ctx context.Context, input domainrelease.TriggerInput, appID string) (domaincatalog.ApplicationEnvironment, domaincatalog.ReleaseTarget, error) {
	bindingID := strings.TrimSpace(input.ApplicationEnvironmentID)
	if bindingID == "" {
		binding, target, err := s.findDeploymentBinding(ctx, input, appID)
		if target.WorkloadKind == "" {
			target.WorkloadKind = "Deployment"
		}
		target.TargetKind, target.ExecutorKind, target.WorkloadName = "k8s_workload", "k8s_job_runner", input.DeploymentName
		return binding, target, err
	}
	if s.bindings == nil {
		return domaincatalog.ApplicationEnvironment{}, domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: application environment binding reader is not configured", apperrors.ErrInvalidArgument)
	}
	binding, err := s.bindings.GetApplicationEnvironment(ctx, bindingID)
	if err != nil {
		return binding, domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: application environment binding not found", apperrors.ErrInvalidArgument)
	}
	if binding.ApplicationID != appID {
		return binding, domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrInvalidArgument)
	}
	target, err := explicitReleaseTarget(ctx, binding, input)
	if err != nil || !shouldApplyReleaseDirectly(target) {
		return binding, target, err
	}
	// A second binding to the same Deployment cannot provide a weaker floor.
	matched, _, err := s.findDeploymentBinding(ctx, input, appID)
	if err == nil && matched.ID != "" && matched.ID != binding.ID {
		return binding, target, fmt.Errorf("%w: Deployment belongs to a different application environment", apperrors.ErrAccessDenied)
	}
	return binding, target, err
}

func explicitReleaseTarget(ctx context.Context, binding domaincatalog.ApplicationEnvironment, input domainrelease.TriggerInput) (domaincatalog.ReleaseTarget, error) {
	auth, _ := domainrelease.InternalAuthorizationFrom(ctx)
	var found domaincatalog.ReleaseTarget
	matches := 0
	for _, target := range binding.Targets {
		if !target.Enabled || !matchesReleaseCoordinates(target, input) {
			continue
		}
		if auth.TargetID != "" && target.ID == auth.TargetID {
			return target, nil
		}
		found = target
		matches++
	}
	if matches > 1 {
		return domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: multiple enabled targets match the release coordinates", apperrors.ErrInvalidArgument)
	}
	if matches == 0 {
		return domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: no enabled target matches the release coordinates in the application environment", apperrors.ErrInvalidArgument)
	}
	return found, nil
}

func (s *Service) findDeploymentBinding(ctx context.Context, input domainrelease.TriggerInput, appID string) (domaincatalog.ApplicationEnvironment, domaincatalog.ReleaseTarget, error) {
	var binding domaincatalog.ApplicationEnvironment
	var target domaincatalog.ReleaseTarget
	if s.floorPolicy == nil {
		return binding, target, nil
	}
	bindings, err := s.floorPolicy.ListApplicationEnvironmentsByApplication(ctx, appID)
	if err != nil {
		return binding, target, fmt.Errorf("read release bindings for floor policy: %w", err)
	}
	for _, candidate := range bindings {
		for _, candidateTarget := range candidate.Targets {
			if !isDeploymentTarget(candidateTarget) || !matchesReleaseCoordinates(candidateTarget, input) {
				continue
			}
			if binding.ID != "" {
				return binding, target, fmt.Errorf("%w: floor_policy_violation: multiple application environments match the Deployment", apperrors.ErrAccessDenied)
			}
			binding, target = candidate, candidateTarget
			break
		}
	}
	return binding, target, nil
}

func isDeploymentTarget(target domaincatalog.ReleaseTarget) bool {
	return target.WorkloadKind == "" || strings.EqualFold(target.WorkloadKind, "Deployment")
}

func matchesReleaseCoordinates(target domaincatalog.ReleaseTarget, input domainrelease.TriggerInput) bool {
	return target.ClusterID == strings.TrimSpace(input.ClusterID) &&
		target.Namespace == strings.TrimSpace(input.Namespace) &&
		target.WorkloadName == strings.TrimSpace(input.DeploymentName)
}

func (s *Service) releaseFloor(ctx context.Context, binding domaincatalog.ApplicationEnvironment) (sohaapi.DeliveryFloorPolicy, error) {
	var env domaincatalog.Environment
	if binding.EnvironmentID != "" && s.floorPolicy != nil {
		var err error
		env, err = s.floorPolicy.GetEnvironment(ctx, binding.EnvironmentID)
		if err != nil {
			return sohaapi.DeliveryFloorPolicy{}, fmt.Errorf("read release environment for floor policy: %w", err)
		}
	}
	return domaincatalog.EffectiveFloorPolicy(env, binding), nil
}

func (s *Service) authorizeFloorRelease(ctx context.Context, appID string, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, input domainrelease.TriggerInput) error {
	floor, err := s.releaseFloor(ctx, binding)
	if err != nil {
		return err
	}
	auth, ok := domainrelease.InternalAuthorizationFrom(ctx)
	governed := isGovernedFloor(floor)
	if governed || auth.ImmutableImage != "" {
		if !ok || auth.ApplicationID != appID || auth.ApplicationEnvironmentID != binding.ID ||
			(auth.TargetID != "" && target.ID != "" && auth.TargetID != target.ID) {
			return governedReleaseDenied()
		}
	}
	if !governed && shouldApplyReleaseDirectly(target) {
		return s.rejectOtherApplicationsFloor(ctx, appID, input)
	}
	return nil
}

func (s *Service) rejectOtherApplicationsFloor(ctx context.Context, appID string, input domainrelease.TriggerInput) error {
	directory, ok := s.floorPolicy.(deploymentBindingDirectory)
	if !ok {
		return nil
	}
	bindings, err := directory.ListApplicationEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("read Deployment ownership for floor policy: %w", err)
	}
	for _, binding := range bindings {
		if binding.ApplicationID == appID || !slices.ContainsFunc(binding.Targets, func(target domaincatalog.ReleaseTarget) bool {
			return isDeploymentTarget(target) && matchesReleaseCoordinates(target, input)
		}) {
			continue
		}
		floor, err := s.releaseFloor(ctx, binding)
		if err != nil {
			return err
		}
		if isGovernedFloor(floor) {
			return governedReleaseDenied()
		}
	}
	return nil
}

func governedReleaseDenied() error {
	return fmt.Errorf("%w: floor_policy_violation: direct release trigger is blocked for governed environment; confirm a frozen delivery plan", apperrors.ErrAccessDenied)
}

func isGovernedFloor(floor sohaapi.DeliveryFloorPolicy) bool {
	return floor.RequireApproval || floor.RequirePreflight || floor.RequireSignedBundle ||
		len(floor.RequiredTestPlanIDs) > 0 || len(floor.RequiredTestPlanKeys) > 0
}

func validateFrozenReleaseImage(ctx context.Context, input domainrelease.TriggerInput, image string) error {
	auth, ok := domainrelease.InternalAuthorizationFrom(ctx)
	if !ok || auth.ImmutableImage == "" {
		return nil
	}
	pinned, err := domaindelivery.ImmutableImageReference(auth.ImmutableImage, auth.ArtifactDigest)
	if image != auth.ImmutableImage || err != nil || pinned != image ||
		auth.ReleaseBundleID == "" || strings.TrimSpace(input.ReleaseBundleID) != auth.ReleaseBundleID {
		return fmt.Errorf("%w: release image or bundle disagrees with the frozen delivery plan", apperrors.ErrConflict)
	}
	return nil
}
