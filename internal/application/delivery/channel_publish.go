package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	"github.com/opensoha/soha/internal/application/deliverygovernance"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	artifactPublishExecutor       = "artifact_publish"
	channelConfigurationDigestKey = "configurationDigest"
	maxChannelManifestBytes       = 1 << 20
	maxVisibilityScanBatches      = 10
)

var channelVersionManifestMu sync.Mutex

type channelPublicationRepository interface {
	CreateChannelPublication(context.Context, domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error)
	GetChannelPublication(context.Context, string) (domaindelivery.ChannelPublication, error)
	UpdateChannelPublication(context.Context, domaindelivery.ChannelPublication) (domaindelivery.ChannelPublication, error)
	ListChannelPublications(context.Context, domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error)
}

type channelDeliveryPlanReader interface {
	ListDeliveryPlansByBundle(context.Context, string) ([]domaindelivery.DeliveryPlan, error)
}

func (s *Service) channelPublicationRepo() (channelPublicationRepository, error) {
	repo, ok := s.repository.(channelPublicationRepository)
	if !ok {
		return nil, fmt.Errorf("%w: channel publication repository is unavailable", apperrors.ErrServiceUnavailable)
	}
	return repo, nil
}

func (s *Service) ListChannelPublications(ctx context.Context, principal domainidentity.Principal, filter domaindelivery.ChannelPublicationFilter) ([]domaindelivery.ChannelPublication, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleaseBundlesView); err != nil {
		return nil, err
	}
	filter.ApplicationID = strings.TrimSpace(filter.ApplicationID)
	if filter.ApplicationID != "" {
		if err := s.authorizeRuntimeScope(ctx, principal, filter.ApplicationID, filter.ApplicationEnvironmentID); err != nil {
			return nil, err
		}
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return nil, err
	}
	limit, batches := filter.Limit, 1
	if limit > 0 {
		limit, batches = min(limit, 200), maxVisibilityScanBatches
		filter.Limit = max(limit, 50)
	}
	filter.Offset = max(filter.Offset, 0)
	visible := []domaindelivery.ChannelPublication{}
	for range batches {
		items, err := repo.ListChannelPublications(ctx, filter)
		if err != nil {
			return nil, err
		}
		for _, pub := range items {
			include, err := s.traceScopeVisible(ctx, principal, filter.ApplicationID, pub.ApplicationID, pub.ApplicationEnvironmentID)
			if err != nil {
				return nil, err
			}
			if include {
				visible = append(visible, pub)
				if len(visible) == limit {
					return visible, nil
				}
			}
		}
		if limit <= 0 || len(items) < filter.Limit || filter.Offset > math.MaxInt-len(items) {
			break
		}
		filter.Offset += len(items)
	}
	return visible, nil
}

func (s *Service) GetChannelPublication(ctx context.Context, principal domainidentity.Principal, publicationID string) (domaindelivery.ChannelPublication, error) {
	_, pub, err := s.scopedChannelPublication(ctx, principal, publicationID, appaccess.PermDeliveryReleaseBundlesView)
	return pub, err
}

func (s *Service) scopedChannelPublication(ctx context.Context, principal domainidentity.Principal, id, permission string) (channelPublicationRepository, domaindelivery.ChannelPublication, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, permission); err != nil {
		return nil, domaindelivery.ChannelPublication{}, err
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return nil, domaindelivery.ChannelPublication{}, err
	}
	pub, err := repo.GetChannelPublication(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, domaindelivery.ChannelPublication{}, err
	}
	if err := s.authorizeRuntimeScope(ctx, principal, pub.ApplicationID, pub.ApplicationEnvironmentID); err != nil {
		return nil, domaindelivery.ChannelPublication{}, err
	}
	if permission == appaccess.PermDeliveryReleasesTrigger {
		if _, err := s.authorizeChannelEnvironment(ctx, principal, pub.ApplicationID, pub.ApplicationEnvironmentID); err != nil {
			return nil, domaindelivery.ChannelPublication{}, err
		}
	}
	return repo, pub, nil
}

func (s *Service) authorizeChannelEnvironment(ctx context.Context, principal domainidentity.Principal, appID, bindingID string) (domaincatalog.ApplicationEnvironment, error) {
	if s.catalog == nil || bindingID == "" {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: application environment scope unavailable", apperrors.ErrAccessDenied)
	}
	binding, err := s.catalog.AuthorizeApplicationEnvironmentPermission(ctx, principal, bindingID, appaccess.PermDeliveryReleasesTrigger)
	if err != nil {
		return domaincatalog.ApplicationEnvironment{}, err
	}
	if binding.ApplicationID != appID || binding.ID != bindingID {
		return domaincatalog.ApplicationEnvironment{}, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrAccessDenied)
	}
	return binding, nil
}

func (s *Service) PublishChannelArtifact(ctx context.Context, principal domainidentity.Principal, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, error) {
	return s.publishChannelArtifactWithID(ctx, principal, "", input)
}

func (s *Service) publishChannelArtifactWithID(ctx context.Context, principal domainidentity.Principal, requestedID string, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, cfg, files, err := s.prepareChannelPublication(ctx, principal, requestedID, input)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, err = repo.CreateChannelPublication(ctx, pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	dispatchErr := s.dispatchChannelPublication(ctx, principal, repo, &pub, cfg, files, input.ReleaseNotes)
	// Finish the durable transition even if cancellation interrupted a channel request.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectivePendingAck {
		pub, err = finishChannelWebhook(saveCtx, repo, pub, dispatchErr)
	} else {
		if dispatchErr != nil {
			failChannelPublication(&pub, dispatchErr)
		}
		pub, err = repo.UpdateChannelPublication(saveCtx, pub)
	}
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if dispatchErr == nil {
		s.recordArtifactAction(saveCtx, principal, "delivery.channel.publish", "ChannelPublication", pub.ID)
	}
	return pub, dispatchErr
}

func failChannelPublication(pub *domaindelivery.ChannelPublication, err error) {
	pub.ExecutionStatus = domaindelivery.ChannelExecutionFailed
	pub.TargetEffectiveStatus = domaindelivery.ChannelEffectiveFailed
	pub.VerificationStatus = domaindelivery.ChannelVerificationFailed
	pub.ErrorMessage = err.Error()
	pub.AckTokenHash = ""
}

func (s *Service) prepareChannelPublication(ctx context.Context, principal domainidentity.Principal, requestedID string, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, *sohaapi.ArtifactPublishConfiguration, []domaindelivery.BundlePackageFile, error) {
	var pub domaindelivery.ChannelPublication
	appID, bindingID := strings.TrimSpace(input.ApplicationID), strings.TrimSpace(input.ApplicationEnvironmentID)
	if appID == "" || bindingID == "" {
		return pub, nil, nil, fmt.Errorf("%w: applicationId and applicationEnvironmentId are required", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeRuntimeScope(ctx, principal, appID, bindingID); err != nil {
		return pub, nil, nil, err
	}
	binding, err := s.authorizeChannelEnvironment(ctx, principal, appID, bindingID)
	if err != nil {
		return pub, nil, nil, err
	}
	env, err := s.catalog.GetEnvironment(ctx, principal, binding.EnvironmentID)
	if err != nil {
		return pub, nil, nil, err
	}
	target, err := selectChannelTarget(binding, input.TargetID, input.ServiceID)
	if err != nil {
		return pub, nil, nil, err
	}
	revision, err := target.ConfigurationRevision()
	if err != nil {
		return pub, nil, nil, fmt.Errorf("%w: invalid channel target configuration: %v", apperrors.ErrInvalidArgument, err)
	}
	bundle, err := s.scopedReleaseBundle(ctx, principal, input.ReleaseBundleID)
	if err != nil {
		return pub, nil, nil, err
	}
	digest, buildID, err := s.channelBundleManifest(ctx, principal, bundle, appID)
	if err != nil {
		return pub, nil, nil, err
	}
	cfg := target.ArtifactPublish
	files, err := domaindelivery.SelectBundleFilesForChannel(bundle, cfg.FileSelectors, input.SelectedFilePaths)
	if err != nil {
		return pub, nil, nil, err
	}
	if string(cfg.ChannelKind) == domaindelivery.ChannelKindObjectStorageOrAppHosting && strings.TrimSpace(cfg.AppHostingAppID) != "" {
		files, err = selectChannelArchive(files)
		if err != nil {
			return pub, nil, nil, err
		}
	}
	now := time.Now().UTC()
	pub = domaindelivery.ChannelPublication{
		ID: firstNonEmpty(strings.TrimSpace(requestedID), uuid.NewString()), ApplicationID: appID, ApplicationEnvironmentID: bindingID,
		ServiceID: target.ServiceID, TargetID: target.ID, ReleaseBundleID: bundle.ID, ExecutionTaskID: buildID,
		ChannelKind: string(cfg.ChannelKind), ChannelKey: strings.TrimSpace(cfg.ChannelKey), ChannelName: strings.TrimSpace(cfg.ChannelName),
		Version: firstNonEmpty(input.Version, bundle.Version), ManifestDigest: digest, SelectedFileDigests: freezeChannelFiles(files, s.channelAPIBasePath(ctx)),
		ExecutionStatus: domaindelivery.ChannelExecutionRunning, TargetEffectiveStatus: domaindelivery.ChannelEffectivePending,
		VerificationStatus: domaindelivery.ChannelVerificationPending, Metadata: map[string]any{channelConfigurationDigestKey: revision},
		CreatedBy: principal.UserID, CreatedAt: now, UpdatedAt: now,
	}
	floor := domaincatalog.EffectiveFloorPolicy(env, binding)
	pub.DeliveryPlanID, err = s.evaluateChannelGovernance(ctx, principal, pub, target, bundle, floor)
	return pub, cfg, files, err
}

func selectChannelTarget(binding domaincatalog.ApplicationEnvironment, targetID, serviceID string) (domaincatalog.ReleaseTarget, error) {
	targetID, serviceID = strings.TrimSpace(targetID), strings.TrimSpace(serviceID)
	var selected *domaincatalog.ReleaseTarget
	for _, target := range binding.Targets {
		if !target.Enabled || target.ExecutorKind != artifactPublishExecutor {
			continue
		}
		if targetID != "" && target.ID != targetID || serviceID != "" && target.ServiceID != serviceID {
			continue
		}
		if selected != nil {
			return domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: select a unique artifact_publish target", apperrors.ErrInvalidArgument)
		}
		selected = &target
	}
	if selected == nil {
		return domaincatalog.ReleaseTarget{}, fmt.Errorf("%w: no matching enabled artifact_publish target", apperrors.ErrInvalidArgument)
	}
	return *selected, domaindelivery.ValidateArtifactPublishConfiguration(selected.ArtifactPublish)
}

func (s *Service) channelBundleManifest(ctx context.Context, principal domainidentity.Principal, bundle domaindelivery.ReleaseBundle, appID string) (string, string, error) {
	if bundle.ApplicationID != appID || bundle.Status != "ready" {
		return "", "", fmt.Errorf("%w: release bundle must be ready and belong to this application", apperrors.ErrInvalidArgument)
	}
	if len(bundle.PackageFiles) == 0 {
		return "", "", fmt.Errorf("%w: release bundle has no verified package files", apperrors.ErrInvalidArgument)
	}
	computed := domaindelivery.ComputeManifestDigest(bundle.PackageFiles)
	digest, err := domaindelivery.NormalizeSHA256Digest(firstNonEmpty(bundle.EffectiveManifestDigest(), computed))
	if err != nil {
		return "", "", fmt.Errorf("%w: release bundle has an invalid manifest digest", apperrors.ErrInvalidArgument)
	}
	if bundle.ManifestDigest != "" && digest != computed {
		return "", "", fmt.Errorf("%w: package files disagree with the release bundle manifest", apperrors.ErrInvalidArgument)
	}
	buildID := firstNonEmpty(metadataString(bundle.Metadata, "sourceBuildTaskId"), metadataString(bundle.Metadata, "buildTaskId"))
	if bundle.EffectiveArtifactKind() == domaindelivery.ArtifactKindOCIImage || s.execution == nil || (buildID == "" && bundle.SourceType != "build") {
		return digest, "", nil
	}
	build, err := s.bundleBuildTask(ctx, principal, bundle)
	if err != nil {
		return "", "", err
	}
	if buildID != "" && build.ID != buildID {
		return "", "", fmt.Errorf("%w: release bundle build provenance changed", apperrors.ErrInvalidArgument)
	}
	return digest, build.ID, validateBundlePackageManifest(bundle, build)
}

func freezeChannelFiles(files []domaindelivery.BundlePackageFile, basePath string) []domaindelivery.ChannelSelectedFile {
	selected := make([]domaindelivery.ChannelSelectedFile, 0, len(files))
	for _, file := range files {
		entry := domaindelivery.ChannelSelectedFile{
			ArtifactID: file.ArtifactID, Path: file.Path, Platform: file.Platform, Arch: file.Arch, AppVersion: file.AppVersion,
			SHA256: file.SHA256, SizeBytes: file.SizeBytes,
		}
		if file.ArtifactID != "" {
			entry.DownloadURL = basePath + "/delivery/artifacts/" + url.PathEscape(file.ArtifactID) + "/download"
		}
		selected = append(selected, entry)
	}
	return selected
}

func (s *Service) evaluateChannelGovernance(ctx context.Context, principal domainidentity.Principal, pub domaindelivery.ChannelPublication, target domaincatalog.ReleaseTarget, bundle domaindelivery.ReleaseBundle, floor sohaapi.DeliveryFloorPolicy) (string, error) {
	if floor.RequireSignedBundle && bundle.SignatureStatus != domaindelivery.SignatureStatusVerified {
		return "", fmt.Errorf("%w: a verified bundle signature is required", apperrors.ErrConflict)
	}
	floor, err := s.resolveFloorTestPlans(ctx, pub.ApplicationID, floor)
	if err != nil {
		return "", err
	}
	plan, err := s.channelGovernancePlan(ctx, pub, target, floor)
	if err != nil {
		return "", err
	}
	if s.governance == nil {
		if floor.RequireSignedBundle || floor.RequirePreflight || len(floor.RequiredTestPlanIDs) > 0 {
			return "", fmt.Errorf("%w: governance is unavailable to verify required test plans, preflight or bundle signature", apperrors.ErrConflict)
		}
		return plan.ID, nil
	}
	req := deliverygovernance.Request{
		PlanID: firstNonEmpty(plan.ID, pub.ID), Action: artifactPublishExecutor, ApplicationID: pub.ApplicationID,
		ApplicationEnvironmentID: pub.ApplicationEnvironmentID, ReleaseBundleID: pub.ReleaseBundleID,
		RequiresApproval: floor.RequireApproval, ApprovalStatus: approvalStatus(plan), ApproverID: deliveryPlanApproverID(plan),
		RequireSignedBundle: floor.RequireSignedBundle, RequiredTestPlanIDs: floor.RequiredTestPlanIDs,
		AllowedTestSourceEnvIDs: floor.AllowedTestSourceEnvIDs, ExpectedArtifactDigest: firstNonEmpty(bundle.EffectiveManifestDigest(), bundle.ArtifactDigest),
		RequiresValidation: floor.RequirePreflight || len(floor.RequiredTestPlanIDs) > 0, AIStatus: "available",
	}
	if floor.RequirePreflight {
		req.ValidatedPreflightTaskIDs, err = s.deliveryPreflightEvidence(ctx, principal, plan)
		if err != nil {
			return "", err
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
		return "", fmt.Errorf("%w: channel publication governance blocked: %s", apperrors.ErrConflict, strings.Join(decision.Reasons, "; "))
	}
	return plan.ID, nil
}

func (s *Service) channelGovernancePlan(ctx context.Context, pub domaindelivery.ChannelPublication, target domaincatalog.ReleaseTarget, floor sohaapi.DeliveryFloorPolicy) (domaindelivery.DeliveryPlan, error) {
	var empty domaindelivery.DeliveryPlan
	if !floor.RequireApproval && !floor.RequirePreflight {
		return empty, nil
	}
	gate := "an approved delivery plan is required"
	if floor.RequirePreflight {
		gate = "a delivery plan with required approval and preflight evidence is required"
	}
	reader, ok := s.repository.(channelDeliveryPlanReader)
	if !ok {
		return empty, fmt.Errorf("%w: %s", apperrors.ErrConflict, gate)
	}
	plans, err := reader.ListDeliveryPlansByBundle(ctx, pub.ReleaseBundleID)
	if err != nil {
		return empty, err
	}
	targetSnapshot, err := packageTargetSnapshot(target)
	if err != nil {
		return empty, err
	}
	for _, plan := range plans {
		if plan.ApplicationID != pub.ApplicationID || plan.ApplicationEnvironmentID != pub.ApplicationEnvironmentID || plan.ReleaseBundleID != pub.ReleaseBundleID {
			continue
		}
		if !matchesChannelGovernancePlan(plan, pub, targetSnapshot, floor.RequirePreflight) || (floor.RequireApproval && approvalStatus(plan) != "approved") {
			continue
		}
		return plan, nil
	}
	return empty, fmt.Errorf("%w: %s", apperrors.ErrConflict, gate)
}

func matchesChannelGovernancePlan(plan domaindelivery.DeliveryPlan, pub domaindelivery.ChannelPublication, targetSnapshot packagePreflightSnapshot, requirePreflight bool) bool {
	switch plan.Status {
	case "canceled", "cancelled", "failed":
		return false
	}
	if !slices.Contains(planPreflightTargetIDs(plan), pub.TargetID) {
		return false
	}
	if plan.Action == domaindelivery.ApplicationDeliveryActionDeploy || plan.Action == artifactPublishExecutor {
		if snapshots, err := frozenPackagePreflights(plan); err == nil {
			if snapshot, ok := snapshots[pub.TargetID]; ok && snapshot.ExecutorKind == artifactPublishExecutor && snapshot.ConfigDigest == targetSnapshot.ConfigDigest {
				if !requirePreflight {
					return true
				}
				return snapshot.PreflightTaskID != "" && snapshot.ManifestDigest == pub.ManifestDigest && preflightCoversPlanTargets(plan)
			}
		}
	}
	revision := metadataString(pub.Metadata, channelConfigurationDigestKey)
	if plan.Action != artifactPublishExecutor || revision == "" || metadataString(plan.Impact, channelConfigurationDigestKey) != revision {
		return false
	}
	return !requirePreflight || preflightCoversPlanTargets(plan)
}

func (s *Service) dispatchChannelPublication(ctx context.Context, principal domainidentity.Principal, repo channelPublicationRepository, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, files []domaindelivery.BundlePackageFile, releaseNotes string) error {
	switch pub.ChannelKind {
	case domaindelivery.ChannelKindControlledWebhook:
		return s.dispatchChannelWebhook(ctx, principal, repo, pub, cfg, releaseNotes)
	case domaindelivery.ChannelKindSoftwareLibrary:
		if err := s.publishChannelSoftware(ctx, principal, pub, cfg, files, releaseNotes); err != nil {
			return err
		}
	case domaindelivery.ChannelKindObjectStorageOrAppHosting:
		if strings.TrimSpace(cfg.AppHostingAppID) != "" {
			if err := s.publishChannelAppHosting(ctx, principal, pub, cfg, files, releaseNotes); err != nil {
				return err
			}
		} else if err := s.publishChannelManifests(ctx, pub, cfg); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%w: unsupported publication channel", apperrors.ErrInvalidArgument)
	}
	pub.ExecutionStatus = domaindelivery.ChannelExecutionCompleted
	markChannelVisible(pub, time.Now().UTC())
	return nil
}

func markChannelVisible(pub *domaindelivery.ChannelPublication, at time.Time) {
	pub.TargetEffectiveStatus = domaindelivery.ChannelEffectivePublishedVisible
	pub.VerificationStatus = domaindelivery.ChannelVerificationPassed
	if pub.PublishedAt == nil {
		pub.PublishedAt = &at
	}
	pub.ErrorMessage = ""
	pub.AckTokenHash = ""
}

func (s *Service) openChannelArtifact(ctx context.Context, file domaindelivery.BundlePackageFile) (io.ReadCloser, error) {
	if !validArtifactObjectKey(file.StorageKey) {
		return nil, fmt.Errorf("%w: invalid artifact storage key", apperrors.ErrInvalidArgument)
	}
	stream, err := s.artifactStorage.Open(ctx, metadataString(file.Metadata, "storageIntegrationId"), file.StorageKey)
	if err != nil {
		return nil, channelSoftwareError(err, "verified artifact could not be opened")
	}
	return stream, nil
}

func (s *Service) publishChannelSoftware(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, files []domaindelivery.BundlePackageFile, releaseNotes string) error {
	if s.channelSoftware == nil || s.artifactStorage == nil {
		return fmt.Errorf("%w: software library or artifact storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	if err := validateChannelSoftwareFiles(files); err != nil {
		return err
	}
	packageIDs := make([]string, 0, len(files))
	for i, file := range files {
		stream, err := s.openChannelArtifact(ctx, file)
		if err != nil {
			return err
		}
		receipt, err := s.channelSoftware.PublishFile(ctx, principal, ChannelSoftwareUploadRequest{
			StorageIntegrationID: strings.TrimSpace(cfg.StorageIntegrationID), SoftwareID: strings.TrimSpace(cfg.SoftwareID),
			Name: strings.TrimSpace(cfg.SoftwareName), Description: releaseNotes, Publisher: cfg.Publisher, Category: cfg.Category,
			Visibility: cfg.Visibility, Version: pub.Version, Platform: file.Platform, Arch: file.Arch, FileName: path.Base(file.Path),
		}, stream)
		_ = stream.Close()
		if err != nil {
			return channelSoftwareError(err, "software library publication failed")
		}
		if !traceDigestMatches(receipt.SHA256, file.SHA256) {
			return fmt.Errorf("%w: software library reported a different artifact digest", apperrors.ErrConflict)
		}
		if strings.TrimSpace(receipt.PackageID) != "" {
			packageIDs = append(packageIDs, strings.TrimSpace(receipt.PackageID))
			if pub.Metadata == nil {
				pub.Metadata = map[string]any{}
			}
			pub.Metadata["softwarePackageIds"] = append([]string(nil), packageIDs...)
		}
		pub.SelectedFileDigests[i].DownloadURL = receipt.DownloadPath
		if i == 0 {
			pub.DownloadURL, pub.ExternalReferenceID = receipt.DownloadPath, receipt.PackageID
		}
	}
	return nil
}

func validateChannelSoftwareFiles(files []domaindelivery.BundlePackageFile) error {
	type installerTarget struct{ platform, arch string }
	seenTargets := make(map[installerTarget]string, len(files))
	for _, file := range files {
		target := installerTarget{strings.TrimSpace(file.Platform), strings.TrimSpace(file.Arch)}
		relativePath := strings.TrimSpace(file.Path)
		// The software library stores one installer per version, platform and architecture.
		if previous, exists := seenTargets[target]; exists {
			if previous == relativePath {
				return fmt.Errorf("%w: duplicate software library installer path for platform and architecture", apperrors.ErrConflict)
			}
			return fmt.Errorf("%w: multiple software library installer paths for one platform and architecture", apperrors.ErrConflict)
		}
		seenTargets[target] = relativePath
	}
	return nil
}

func channelSoftwareError(err error, message string) error {
	if _, ok := errors.AsType[*apperrors.BusinessError](err); ok {
		return err
	}
	for _, businessError := range []error{apperrors.ErrAccessDenied, apperrors.ErrConflict, apperrors.ErrInvalidArgument,
		apperrors.ErrUnauthorized, apperrors.ErrMFARequired, apperrors.ErrNotFound, apperrors.ErrGone, apperrors.ErrUnsupportedOperation} {
		if errors.Is(err, businessError) {
			return err
		}
	}
	return fmt.Errorf("%w: %s", apperrors.ErrServiceUnavailable, message)
}

func selectChannelArchive(files []domaindelivery.BundlePackageFile) ([]domaindelivery.BundlePackageFile, error) {
	for i, file := range files {
		name := strings.ToLower(file.Path)
		if strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz") || strings.HasSuffix(name, ".zip") {
			return files[i : i+1], nil
		}
	}
	return nil, fmt.Errorf("%w: app hosting requires a selected archive", apperrors.ErrInvalidArgument)
}

func (s *Service) publishChannelAppHosting(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, files []domaindelivery.BundlePackageFile, releaseNotes string) error {
	if s.channelAppHosting == nil || s.artifactStorage == nil {
		return fmt.Errorf("%w: app hosting or artifact storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	file := files[0]
	stream, err := s.openChannelArtifact(ctx, file)
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	receipt, err := s.channelAppHosting.PublishStaticBundle(ctx, principal, strings.TrimSpace(cfg.AppHostingAppID), path.Base(file.Path), pub.Version, releaseNotes, stream)
	if err != nil {
		return fmt.Errorf("%w: app hosting publication failed", apperrors.ErrServiceUnavailable)
	}
	pub.ExternalReferenceID, pub.PreviewURL, pub.ExternalURL = receipt.RevisionID, receipt.PreviewURL, receipt.PreviewURL
	if pub.Metadata == nil {
		pub.Metadata = map[string]any{}
	}
	pub.Metadata["appHostingAppId"] = strings.TrimSpace(cfg.AppHostingAppID)
	return nil
}

func (s *Service) publishChannelManifests(ctx context.Context, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration) error {
	if s.channelObjectStore == nil || s.artifactStorage == nil {
		return fmt.Errorf("%w: channel object storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	if !validArtifactObjectKey(pub.Version) || strings.ContainsAny(pub.Version, "/%") {
		return fmt.Errorf("%w: version must be a single object key segment", apperrors.ErrInvalidArgument)
	}
	prefix := strings.TrimSuffix(strings.TrimSpace(cfg.StoragePrefix), "/")
	manifestKey, latestKey := path.Join(prefix, "versions", pub.Version, "manifest.json"), path.Join(prefix, "latest.json")
	if !validArtifactObjectKey(manifestKey) || !validArtifactObjectKey(latestKey) {
		return fmt.Errorf("%w: invalid channel storage prefix", apperrors.ErrInvalidArgument)
	}
	body, err := json.Marshal(struct {
		ApplicationID            string                               `json:"applicationId"`
		ApplicationEnvironmentID string                               `json:"applicationEnvironmentId"`
		ChannelKey               string                               `json:"channelKey"`
		Version                  string                               `json:"version"`
		ManifestDigest           string                               `json:"manifestDigest"`
		ReleaseBundleID          string                               `json:"releaseBundleId"`
		PublishedAt              time.Time                            `json:"publishedAt"`
		Files                    []domaindelivery.ChannelSelectedFile `json:"files"`
	}{pub.ApplicationID, pub.ApplicationEnvironmentID, pub.ChannelKey, pub.Version, pub.ManifestDigest, pub.ReleaseBundleID, pub.CreatedAt, pub.SelectedFileDigests})
	if err != nil {
		return fmt.Errorf("%w: channel manifest could not be encoded", apperrors.ErrInvalidArgument)
	}
	if len(body) > maxChannelManifestBytes {
		return fmt.Errorf("%w: channel manifest is too large", apperrors.ErrInvalidArgument)
	}
	if base := strings.TrimSpace(cfg.PublicBaseURL); base != "" {
		pub.DownloadURL, err = channelObjectURL(base, manifestKey)
		if err != nil {
			return fmt.Errorf("%w: invalid public manifest URL", apperrors.ErrInvalidArgument)
		}
		pub.PreviewURL, err = channelObjectURL(base, latestKey)
		if err != nil {
			return fmt.Errorf("%w: invalid public latest URL", apperrors.ErrInvalidArgument)
		}
	}
	integrationID := strings.TrimSpace(cfg.StorageIntegrationID)
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()
	body, err = s.ensureChannelVersionManifest(ctx, integrationID, manifestKey, pub.ManifestDigest, body)
	if err != nil {
		return err
	}
	if _, _, err := s.channelObjectStore.Put(ctx, integrationID, latestKey, bytes.NewReader(body)); err != nil {
		return fmt.Errorf("%w: channel latest manifest write failed", apperrors.ErrServiceUnavailable)
	}
	if pub.Metadata == nil {
		pub.Metadata = map[string]any{}
	}
	pub.Metadata["manifestObjectKey"], pub.Metadata["latestObjectKey"], pub.Metadata["storageIntegrationId"] = manifestKey, latestKey, integrationID
	return nil
}

func (s *Service) ensureChannelVersionManifest(ctx context.Context, integrationID, key, digest string, body []byte) ([]byte, error) {
	// shortcut: serialize writers in this process until the storage port supports conditional creation.
	channelVersionManifestMu.Lock()
	defer channelVersionManifestMu.Unlock()
	stream, err := s.artifactStorage.Open(ctx, integrationID, key)
	switch {
	case err == nil:
		return readExistingChannelManifest(stream, digest)
	case !channelManifestMissing(err):
		return nil, fmt.Errorf("%w: channel version manifest could not be checked", apperrors.ErrServiceUnavailable)
	}
	if _, _, err := s.channelObjectStore.Put(ctx, integrationID, key, bytes.NewReader(body)); err != nil {
		return nil, fmt.Errorf("%w: channel version manifest write failed", apperrors.ErrServiceUnavailable)
	}
	return body, nil
}

func channelManifestMissing(err error) bool {
	var objectError interface{ ErrorCode() string }
	return errors.Is(err, apperrors.ErrNotFound) || errors.Is(err, fs.ErrNotExist) ||
		(errors.As(err, &objectError) && objectError.ErrorCode() == "NoSuchKey")
}

func readExistingChannelManifest(stream io.ReadCloser, digest string) ([]byte, error) {
	defer func() { _ = stream.Close() }()
	body, err := io.ReadAll(io.LimitReader(stream, maxChannelManifestBytes+1))
	if err != nil || len(body) > maxChannelManifestBytes {
		return nil, fmt.Errorf("%w: existing channel version manifest could not be read", apperrors.ErrServiceUnavailable)
	}
	var manifest struct {
		Digest string `json:"manifestDigest"`
	}
	if err := json.Unmarshal(body, &manifest); err != nil || !traceDigestMatches(manifest.Digest, digest) {
		return nil, fmt.Errorf("%w: version manifest already exists with a different digest", apperrors.ErrConflict)
	}
	return body, nil
}

func channelObjectURL(base, key string) (string, error) {
	parts := strings.Split(key, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return url.JoinPath(base, parts...)
}

func (s *Service) WithdrawChannelPublication(ctx context.Context, principal domainidentity.Principal, publicationID string, input domaindelivery.ChannelWithdrawInput) (domaindelivery.ChannelPublication, error) {
	repo, pub, err := s.scopedChannelPublication(ctx, principal, publicationID, appaccess.PermDeliveryReleasesTrigger)
	if err != nil {
		return pub, err
	}
	if pub.ExecutionStatus == domaindelivery.ChannelExecutionRunning {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: running channel publication cannot be withdrawn", apperrors.ErrConflict)
	}
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveWithdrawn {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: channel publication is already withdrawn", apperrors.ErrConflict)
	}
	now := time.Now().UTC()
	reason := strings.TrimSpace(input.Reason)
	if pub.Metadata == nil {
		pub.Metadata = map[string]any{}
	}
	cfg := s.lookupChannelTargetConfig(ctx, principal, pub)
	if err := s.executeChannelWithdrawSideEffects(ctx, principal, repo, &pub, cfg, reason, now); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub.TargetEffectiveStatus, pub.WithdrawnAt = domaindelivery.ChannelEffectiveWithdrawn, &now
	pub.AckTokenHash = ""
	if reason != "" {
		pub.Metadata["withdrawReason"] = reason
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	pub, err = repo.UpdateChannelPublication(saveCtx, pub)
	if err == nil {
		s.recordArtifactAction(saveCtx, principal, "delivery.channel.withdraw", "ChannelPublication", pub.ID)
	}
	return pub, err
}

func (s *Service) lookupChannelTargetConfig(ctx context.Context, principal domainidentity.Principal, pub domaindelivery.ChannelPublication) *sohaapi.ArtifactPublishConfiguration {
	if s.catalog == nil || pub.ApplicationEnvironmentID == "" || pub.TargetID == "" {
		return nil
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, pub.ApplicationEnvironmentID)
	if err != nil {
		return nil
	}
	for _, target := range binding.Targets {
		if target.ID == pub.TargetID && target.ArtifactPublish != nil {
			return target.ArtifactPublish
		}
	}
	return nil
}

func (s *Service) executeChannelWithdrawSideEffects(ctx context.Context, principal domainidentity.Principal, repo channelPublicationRepository, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, reason string, withdrawnAt time.Time) error {
	switch pub.ChannelKind {
	case domaindelivery.ChannelKindSoftwareLibrary:
		return s.withdrawChannelSoftware(ctx, principal, pub)
	case domaindelivery.ChannelKindObjectStorageOrAppHosting:
		var cfgAppHostingID, cfgIntegrationID string
		if cfg != nil {
			cfgAppHostingID = strings.TrimSpace(cfg.AppHostingAppID)
			cfgIntegrationID = strings.TrimSpace(cfg.StorageIntegrationID)
		}
		if appHostingAppID := firstNonEmpty(cfgAppHostingID, metadataString(pub.Metadata, "appHostingAppId")); appHostingAppID != "" {
			return s.withdrawChannelAppHosting(ctx, principal, pub, appHostingAppID, reason)
		}
		return s.withdrawChannelManifests(ctx, repo, pub, cfgIntegrationID)
	case domaindelivery.ChannelKindControlledWebhook:
		if err := s.dispatchChannelWithdrawWebhook(ctx, principal, *pub, cfg, reason, withdrawnAt); err != nil {
			return err
		}
		pub.Metadata["withdrawWebhookDispatched"] = true
		return nil
	default:
		return nil
	}
}

func (s *Service) withdrawChannelSoftware(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication) error {
	packageIDs := metadataStringSlice(pub.Metadata, "softwarePackageIds")
	if len(packageIDs) == 0 && strings.TrimSpace(pub.ExternalReferenceID) != "" {
		packageIDs = []string{strings.TrimSpace(pub.ExternalReferenceID)}
	}
	if len(packageIDs) == 0 {
		return nil
	}
	if s.channelSoftware == nil {
		return fmt.Errorf("%w: software library is unavailable", apperrors.ErrServiceUnavailable)
	}
	remover, ok := s.channelSoftware.(ChannelSoftwareRemover)
	if !ok {
		return fmt.Errorf("%w: software library withdrawal is unavailable", apperrors.ErrServiceUnavailable)
	}
	for _, pkgID := range packageIDs {
		if err := remover.DeletePackage(ctx, principal, pkgID); err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return channelSoftwareError(err, "software library withdrawal failed")
		}
	}
	pub.Metadata["withdrawnSoftwarePackageIds"] = packageIDs
	return nil
}

func (s *Service) withdrawChannelAppHosting(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, appHostingAppID, reason string) error {
	if s.channelAppHosting == nil {
		return fmt.Errorf("%w: app hosting is unavailable", apperrors.ErrServiceUnavailable)
	}
	if strings.TrimSpace(pub.ExternalReferenceID) == "" {
		return nil
	}
	reverter, ok := s.channelAppHosting.(ChannelAppHostingReverter)
	if !ok {
		return fmt.Errorf("%w: app hosting rollback during withdrawal is unavailable", apperrors.ErrServiceUnavailable)
	}
	revertedTo, err := reverter.RevertStaticRevision(ctx, principal, appHostingAppID, pub.ExternalReferenceID, reason)
	if err != nil {
		return fmt.Errorf("%w: app hosting rollback during withdrawal failed", apperrors.ErrServiceUnavailable)
	}
	if revertedTo != "" {
		pub.Metadata["revertedToRevisionId"] = revertedTo
	}
	return nil
}

func (s *Service) withdrawChannelManifests(ctx context.Context, repo channelPublicationRepository, pub *domaindelivery.ChannelPublication, cfgIntegrationID string) error {
	manifestKey := metadataString(pub.Metadata, "manifestObjectKey")
	latestKey := metadataString(pub.Metadata, "latestObjectKey")
	if manifestKey == "" && latestKey == "" {
		return nil
	}
	if s.channelObjectStore == nil {
		return fmt.Errorf("%w: channel object storage is unavailable", apperrors.ErrServiceUnavailable)
	}
	deleter, ok := s.channelObjectStore.(ChannelObjectDeleter)
	if !ok {
		return fmt.Errorf("%w: channel object deletion is unavailable", apperrors.ErrServiceUnavailable)
	}
	integrationID := firstNonEmpty(cfgIntegrationID, metadataString(pub.Metadata, "storageIntegrationId"))
	ctx, cancel := context.WithTimeout(ctx, channelHTTPTimeout)
	defer cancel()

	channelVersionManifestMu.Lock()
	defer channelVersionManifestMu.Unlock()

	if manifestKey != "" {
		if err := deleter.Delete(ctx, integrationID, manifestKey); err != nil && !channelManifestMissing(err) {
			return fmt.Errorf("%w: channel version manifest deletion failed", apperrors.ErrServiceUnavailable)
		}
		pub.Metadata["manifestObjectDeleted"] = true
	}
	if latestKey == "" || s.artifactStorage == nil {
		return nil
	}
	matches, err := s.latestManifestMatches(ctx, integrationID, latestKey, pub.ManifestDigest, pub.Version)
	if err != nil || !matches {
		return err
	}
	restoredVersion, restored, err := s.restorePriorChannelLatest(ctx, repo, *pub, integrationID, latestKey)
	if err != nil {
		return err
	}
	if restored {
		pub.Metadata["latestRolledBackToVersion"] = restoredVersion
		return nil
	}
	if err := deleter.Delete(ctx, integrationID, latestKey); err != nil && !channelManifestMissing(err) {
		return fmt.Errorf("%w: channel latest manifest deletion failed", apperrors.ErrServiceUnavailable)
	}
	pub.Metadata["latestObjectDeleted"] = true
	return nil
}

func (s *Service) latestManifestMatches(ctx context.Context, integrationID, key, digest, version string) (bool, error) {
	stream, err := s.artifactStorage.Open(ctx, integrationID, key)
	if err != nil {
		if channelManifestMissing(err) {
			return false, nil
		}
		return false, fmt.Errorf("%w: channel latest manifest could not be checked", apperrors.ErrServiceUnavailable)
	}
	defer func() { _ = stream.Close() }()
	body, err := io.ReadAll(io.LimitReader(stream, maxChannelManifestBytes+1))
	if err != nil || len(body) > maxChannelManifestBytes {
		return false, fmt.Errorf("%w: channel latest manifest could not be read", apperrors.ErrServiceUnavailable)
	}
	var current struct {
		ManifestDigest string `json:"manifestDigest"`
		Version        string `json:"version"`
	}
	if err := json.Unmarshal(body, &current); err != nil {
		return false, nil
	}
	return traceDigestMatches(current.ManifestDigest, digest) && (version == "" || current.Version == version), nil
}

func (s *Service) restorePriorChannelLatest(ctx context.Context, repo channelPublicationRepository, withdrawn domaindelivery.ChannelPublication, integrationID, latestKey string) (string, bool, error) {
	items, err := repo.ListChannelPublications(ctx, domaindelivery.ChannelPublicationFilter{
		ApplicationID:            withdrawn.ApplicationID,
		ApplicationEnvironmentID: withdrawn.ApplicationEnvironmentID,
		ChannelKey:               withdrawn.ChannelKey,
		Limit:                    50,
	})
	if err != nil {
		return "", false, fmt.Errorf("%w: list prior channel publications: %v", apperrors.ErrServiceUnavailable, err)
	}
	var candidates []domaindelivery.ChannelPublication
	for _, item := range items {
		if item.ID == withdrawn.ID || item.TargetID != withdrawn.TargetID || item.TargetEffectiveStatus != domaindelivery.ChannelEffectivePublishedVisible {
			continue
		}
		if metadataString(item.Metadata, "manifestObjectKey") == "" {
			continue
		}
		candidates = append(candidates, item)
	}
	slices.SortFunc(candidates, func(a, b domaindelivery.ChannelPublication) int {
		at, bt := a.CreatedAt, b.CreatedAt
		if a.PublishedAt != nil {
			at = *a.PublishedAt
		}
		if b.PublishedAt != nil {
			bt = *b.PublishedAt
		}
		if at.After(bt) {
			return -1
		}
		if at.Before(bt) {
			return 1
		}
		return 0
	})
	for _, prior := range candidates {
		priorKey := metadataString(prior.Metadata, "manifestObjectKey")
		priorIntegration := firstNonEmpty(metadataString(prior.Metadata, "storageIntegrationId"), integrationID)
		stream, err := s.artifactStorage.Open(ctx, priorIntegration, priorKey)
		if err != nil {
			continue
		}
		body, readErr := readExistingChannelManifest(stream, prior.ManifestDigest)
		if readErr != nil {
			continue
		}
		if _, _, err := s.channelObjectStore.Put(ctx, integrationID, latestKey, bytes.NewReader(body)); err != nil {
			return "", false, fmt.Errorf("%w: channel latest manifest rollback failed", apperrors.ErrServiceUnavailable)
		}
		return prior.Version, true, nil
	}
	return "", false, nil
}
