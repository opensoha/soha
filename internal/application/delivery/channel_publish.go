package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const artifactPublishExecutor = "artifact_publish"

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
	items, err := repo.ListChannelPublications(ctx, filter)
	if err != nil {
		return nil, err
	}
	visible := make([]domaindelivery.ChannelPublication, 0, len(items))
	for _, pub := range items {
		include, err := s.traceScopeVisible(ctx, principal, filter.ApplicationID, pub.ApplicationID, pub.ApplicationEnvironmentID)
		if err != nil {
			return nil, err
		}
		if include {
			visible = append(visible, pub)
		}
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
	return repo, pub, nil
}

func (s *Service) PublishChannelArtifact(ctx context.Context, principal domainidentity.Principal, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, error) {
	if err := appaccess.AuthorizeRuntimePermission(ctx, s.permissions, principal, appaccess.PermDeliveryReleasesTrigger); err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	repo, err := s.channelPublicationRepo()
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, cfg, files, err := s.prepareChannelPublication(ctx, principal, input)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	pub, err = repo.CreateChannelPublication(ctx, pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	dispatchErr := s.dispatchChannelPublication(ctx, principal, &pub, cfg, files, input.ReleaseNotes)
	if dispatchErr != nil {
		pub.ExecutionStatus = domaindelivery.ChannelExecutionFailed
		pub.TargetEffectiveStatus = domaindelivery.ChannelEffectiveFailed
		pub.VerificationStatus = domaindelivery.ChannelVerificationFailed
		pub.ErrorMessage = dispatchErr.Error()
		pub.AckTokenHash = ""
	}
	// Finish the durable transition even if cancellation interrupted a channel request.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	pub, err = repo.UpdateChannelPublication(saveCtx, pub)
	if err != nil {
		return domaindelivery.ChannelPublication{}, err
	}
	if dispatchErr == nil {
		s.recordArtifactAction(saveCtx, principal, "delivery.channel.publish", "ChannelPublication", pub.ID)
	}
	return pub, dispatchErr
}

func (s *Service) prepareChannelPublication(ctx context.Context, principal domainidentity.Principal, input domaindelivery.ChannelPublishInput) (domaindelivery.ChannelPublication, *sohaapi.ArtifactPublishConfiguration, []domaindelivery.BundlePackageFile, error) {
	var pub domaindelivery.ChannelPublication
	appID, bindingID := strings.TrimSpace(input.ApplicationID), strings.TrimSpace(input.ApplicationEnvironmentID)
	if appID == "" || bindingID == "" {
		return pub, nil, nil, fmt.Errorf("%w: applicationId and applicationEnvironmentId are required", apperrors.ErrInvalidArgument)
	}
	if err := s.authorizeRuntimeScope(ctx, principal, appID, bindingID); err != nil {
		return pub, nil, nil, err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, bindingID)
	if err != nil {
		return pub, nil, nil, err
	}
	if binding.ApplicationID != appID || binding.ID != bindingID {
		return pub, nil, nil, fmt.Errorf("%w: application environment does not belong to application", apperrors.ErrAccessDenied)
	}
	env, err := s.catalog.GetEnvironment(ctx, principal, binding.EnvironmentID)
	if err != nil {
		return pub, nil, nil, err
	}
	target, err := selectChannelTarget(binding, input.TargetID, input.ServiceID)
	if err != nil {
		return pub, nil, nil, err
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
		ID: uuid.NewString(), ApplicationID: appID, ApplicationEnvironmentID: bindingID,
		ServiceID: target.ServiceID, TargetID: target.ID, ReleaseBundleID: bundle.ID, ExecutionTaskID: buildID,
		ChannelKind: string(cfg.ChannelKind), ChannelKey: strings.TrimSpace(cfg.ChannelKey), ChannelName: strings.TrimSpace(cfg.ChannelName),
		Version: firstNonEmpty(input.Version, bundle.Version), ManifestDigest: digest, SelectedFileDigests: freezeChannelFiles(files),
		ExecutionStatus: domaindelivery.ChannelExecutionRunning, TargetEffectiveStatus: domaindelivery.ChannelEffectivePending,
		VerificationStatus: domaindelivery.ChannelVerificationPending, Metadata: map[string]any{},
		CreatedBy: principal.UserID, CreatedAt: now, UpdatedAt: now,
	}
	floor := domaincatalog.EffectiveFloorPolicy(env, binding)
	pub.DeliveryPlanID, err = s.evaluateChannelGovernance(ctx, principal, pub, bundle, floor)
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

func freezeChannelFiles(files []domaindelivery.BundlePackageFile) []domaindelivery.ChannelSelectedFile {
	selected := make([]domaindelivery.ChannelSelectedFile, 0, len(files))
	for _, file := range files {
		entry := domaindelivery.ChannelSelectedFile{
			ArtifactID: file.ArtifactID, Path: file.Path, Platform: file.Platform, Arch: file.Arch, AppVersion: file.AppVersion,
			SHA256: file.SHA256, SizeBytes: file.SizeBytes,
		}
		if file.ArtifactID != "" {
			entry.DownloadURL = "/api/v1/delivery/artifacts/" + url.PathEscape(file.ArtifactID) + "/download"
		}
		selected = append(selected, entry)
	}
	return selected
}

func (s *Service) evaluateChannelGovernance(ctx context.Context, principal domainidentity.Principal, pub domaindelivery.ChannelPublication, bundle domaindelivery.ReleaseBundle, floor sohaapi.DeliveryFloorPolicy) (string, error) {
	if floor.RequireSignedBundle && bundle.SignatureStatus != domaindelivery.SignatureStatusVerified {
		return "", fmt.Errorf("%w: a verified bundle signature is required", apperrors.ErrConflict)
	}
	floor, err := s.resolveFloorTestPlans(ctx, pub.ApplicationID, floor)
	if err != nil {
		return "", err
	}
	plan, err := s.channelGovernancePlan(ctx, pub, floor)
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
		AllowedTestSourceEnvIDs: floor.AllowedTestSourceEnvIDs, ExpectedArtifactDigest: bundle.ArtifactDigest,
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

func (s *Service) channelGovernancePlan(ctx context.Context, pub domaindelivery.ChannelPublication, floor sohaapi.DeliveryFloorPolicy) (domaindelivery.DeliveryPlan, error) {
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
	for _, plan := range plans {
		if plan.ApplicationID != pub.ApplicationID || plan.ApplicationEnvironmentID != pub.ApplicationEnvironmentID || plan.ReleaseBundleID != pub.ReleaseBundleID {
			continue
		}
		if floor.RequireApproval && approvalStatus(plan) != "approved" {
			continue
		}
		if floor.RequirePreflight && (!preflightCoversPlanTargets(plan) || (plan.TargetID != pub.TargetID && !slices.Contains(plan.TargetIDs, pub.TargetID))) {
			continue
		}
		return plan, nil
	}
	return empty, fmt.Errorf("%w: %s", apperrors.ErrConflict, gate)
}

func (s *Service) dispatchChannelPublication(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, files []domaindelivery.BundlePackageFile, releaseNotes string) error {
	switch pub.ChannelKind {
	case domaindelivery.ChannelKindControlledWebhook:
		return s.dispatchChannelWebhook(ctx, principal, pub, cfg, releaseNotes)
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
		return nil, fmt.Errorf("%w: verified artifact could not be opened", apperrors.ErrServiceUnavailable)
	}
	return stream, nil
}

func (s *Service) publishChannelSoftware(ctx context.Context, principal domainidentity.Principal, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration, files []domaindelivery.BundlePackageFile, releaseNotes string) error {
	if s.channelSoftware == nil || s.artifactStorage == nil {
		return fmt.Errorf("%w: software library or artifact storage is unavailable", apperrors.ErrServiceUnavailable)
	}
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
			return fmt.Errorf("%w: software library publication failed", apperrors.ErrServiceUnavailable)
		}
		if !traceDigestMatches(receipt.SHA256, file.SHA256) {
			return fmt.Errorf("%w: software library reported a different artifact digest", apperrors.ErrConflict)
		}
		pub.SelectedFileDigests[i].DownloadURL = receipt.DownloadPath
		if i == 0 {
			pub.DownloadURL, pub.ExternalReferenceID = receipt.DownloadPath, receipt.PackageID
		}
	}
	return nil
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
	defer stream.Close()
	receipt, err := s.channelAppHosting.PublishStaticBundle(ctx, principal, strings.TrimSpace(cfg.AppHostingAppID), path.Base(file.Path), pub.Version, releaseNotes, stream)
	if err != nil {
		return fmt.Errorf("%w: app hosting publication failed", apperrors.ErrServiceUnavailable)
	}
	pub.ExternalReferenceID, pub.PreviewURL, pub.ExternalURL = receipt.RevisionID, receipt.PreviewURL, receipt.PreviewURL
	return nil
}

func (s *Service) publishChannelManifests(ctx context.Context, pub *domaindelivery.ChannelPublication, cfg *sohaapi.ArtifactPublishConfiguration) error {
	if s.channelObjectStore == nil {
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
	for _, key := range []string{manifestKey, latestKey} {
		if _, _, err := s.channelObjectStore.Put(ctx, strings.TrimSpace(cfg.StorageIntegrationID), key, bytes.NewReader(body)); err != nil {
			return fmt.Errorf("%w: channel manifest write failed", apperrors.ErrServiceUnavailable)
		}
	}
	pub.Metadata["manifestObjectKey"], pub.Metadata["latestObjectKey"] = manifestKey, latestKey
	return nil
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
	if pub.TargetEffectiveStatus == domaindelivery.ChannelEffectiveWithdrawn {
		return domaindelivery.ChannelPublication{}, fmt.Errorf("%w: channel publication is already withdrawn", apperrors.ErrConflict)
	}
	now := time.Now().UTC()
	pub.TargetEffectiveStatus, pub.WithdrawnAt = domaindelivery.ChannelEffectiveWithdrawn, &now
	pub.AckTokenHash = ""
	if reason := strings.TrimSpace(input.Reason); reason != "" {
		if pub.Metadata == nil {
			pub.Metadata = map[string]any{}
		}
		pub.Metadata["withdrawReason"] = reason
	}
	pub, err = repo.UpdateChannelPublication(ctx, pub)
	if err == nil {
		s.recordArtifactAction(ctx, principal, "delivery.channel.withdraw", "ChannelPublication", pub.ID)
	}
	return pub, err
}
