package delivery

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"time"

	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

// A shared build keeps its original environment and provenance. Each other
// environment receives a bundle derived by the active plan node, before approval.
func (s *Service) batchTargetBundle(ctx context.Context, principal domainidentity.Principal, target domainworkflow.DeliveryTargetInput, bundleID string) (string, error) {
	return s.batchTargetBundleWithOptions(ctx, principal, target, bundleID, false)
}

func (s *Service) batchTargetBundleWithOptions(ctx context.Context, principal domainidentity.Principal, target domainworkflow.DeliveryTargetInput, bundleID string, allowFileArtifact bool) (string, error) {
	bundle, err := s.GetReleaseBundle(ctx, principal, bundleID)
	if err != nil {
		return "", err
	}
	if _, err := s.serviceBundleManifestArtifacts(ctx, principal, target.ApplicationID, target.ServiceID, bundleID, allowFileArtifact); err != nil {
		return "", err
	}
	if bundle.ApplicationEnvironmentID == target.ApplicationEnvironmentID {
		return bundle.ID, nil
	}
	node, ok := domainworkflow.NodeExecutionFrom(ctx)
	if !ok || node.Stage != "plan" || node.TargetID != target.ID {
		return "", fmt.Errorf("%w: bundle promotion requires its active delivery plan node", apperrors.ErrConflict)
	}
	build, err := s.bundleBuildTask(ctx, principal, bundle)
	if err != nil {
		return "", err
	}
	bundle = promotedBuildBundle(bundle, build, node.ResourceID("bundle"), target.ApplicationEnvironmentID)
	promoted, err := s.repository.CreateReleaseBundle(ctx, bundle)
	if err != nil {
		return "", err
	}
	if !matchesBatchPromotion(bundle, promoted) {
		return "", fmt.Errorf("%w: recovered promotion does not match the frozen build", apperrors.ErrConflict)
	}
	return promoted.ID, nil
}

func promotedBuildBundle(bundle domaindelivery.ReleaseBundle, build domaindelivery.ExecutionTask, id, environmentID string) domaindelivery.ReleaseBundle {
	bundle.Metadata = maps.Clone(bundle.Metadata)
	if bundle.Metadata == nil {
		bundle.Metadata = map[string]any{}
	}
	bundle.Metadata["sourceReleaseBundleId"], bundle.Metadata["sourceBuildTaskId"] = build.ReleaseBundleID, build.ID
	bundle.ID, bundle.ApplicationEnvironmentID = id, environmentID
	bundle.SourceType, bundle.Artifacts = "promotion", nil
	bundle.CreatedAt, bundle.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	return bundle
}

func matchesBatchPromotion(bundle, persisted domaindelivery.ReleaseBundle) bool {
	return persisted.ApplicationID == bundle.ApplicationID && persisted.ApplicationEnvironmentID == bundle.ApplicationEnvironmentID &&
		persisted.ArtifactRef == bundle.ArtifactRef && persisted.ArtifactDigest == bundle.ArtifactDigest &&
		persisted.EffectiveArtifactKind() == bundle.EffectiveArtifactKind() && persisted.EffectiveManifestDigest() == bundle.EffectiveManifestDigest() &&
		((len(persisted.PackageFiles) == 0 && len(bundle.PackageFiles) == 0) || reflect.DeepEqual(persisted.PackageFiles, bundle.PackageFiles)) &&
		persisted.Metadata["sourceReleaseBundleId"] == bundle.Metadata["sourceReleaseBundleId"] &&
		persisted.Metadata["sourceBuildTaskId"] == bundle.Metadata["sourceBuildTaskId"]
}
