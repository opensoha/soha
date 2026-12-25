package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appdocker "github.com/opensoha/soha/internal/application/docker"
	domainaigateway "github.com/opensoha/soha/internal/domain/aigateway"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmanifest "github.com/opensoha/soha/internal/domain/manifest"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type DockerDelivery interface {
	DeliveryProjectAccess(context.Context, domainidentity.Principal, sohaapi.DockerDeliverySnapshot, string) ([]domaindelivery.AccessCandidate, error)
	FreezeDeliveryProject(context.Context, domainidentity.Principal, string, string) (domaindocker.PreparedDeliveryProject, error)
	PrepareDeliveryProject(context.Context, domainidentity.Principal, string, map[string]string, map[string]string) (domaindocker.PreparedDeliveryProject, error)
	ValidateDeliveryProject(context.Context, domainidentity.Principal, sohaapi.DockerDeliverySnapshot, string) error
	QueueDeliveryProject(context.Context, domainidentity.Principal, sohaapi.DockerDeliverySnapshot, string, string) (domaindocker.Operation, error)
	GetOperation(context.Context, domainidentity.Principal, string) (domaindocker.Operation, error)
	CancelDeliveryProject(context.Context, string, string, string) (domaindocker.Operation, error)
	AssessProject(context.Context, domainidentity.Principal, appdocker.ProjectAssessmentInput) (domainaigateway.CapabilityAssessment, error)
}

type dockerConfigFilePreparer interface {
	PrepareDeliveryProjectWithConfigFiles(context.Context, domainidentity.Principal, string, map[string]string, map[string]string, map[string]string) (domaindocker.PreparedDeliveryProject, error)
}

type dockerConfigFileContentPreparer interface {
	PrepareDeliveryProjectWithConfigFileContents(context.Context, domainidentity.Principal, string, map[string]string, map[string]string, map[string]string, []domaindocker.MaterializedConfigFile) (domaindocker.PreparedDeliveryProject, error)
}

const (
	maxDockerConfigFileBytes  = 256 << 10
	maxDockerConfigTotalBytes = 1 << 20
)

func (s *Service) SetDockerDelivery(runtime DockerDelivery) { s.docker = runtime }

func frozenDockerCiphertext(snapshot domainworkflow.DeliveryTargetSnapshot) string {
	if snapshot.FrozenDocker == nil {
		return ""
	}
	return snapshot.FrozenDocker.Ciphertext
}

func (s *Service) freezeDockerDeployment(ctx context.Context, principal domainidentity.Principal, service domainapp.Service, binding domaincatalog.ApplicationEnvironment, target domaincatalog.ReleaseTarget, snapshot *domainworkflow.DeliveryTargetSnapshot) error {
	if s.docker == nil {
		return apperrors.ErrClusterUnready
	}
	if snapshot.Target.HelmRevision > 0 {
		return apperrors.ErrInvalidArgument
	}
	if err := s.authorizeApplicationDeliveryAction(ctx, principal, binding.ID, domaindelivery.ApplicationDeliveryActionDeploy); err != nil {
		return err
	}
	frozen, err := s.docker.FreezeDeliveryProject(ctx, principal, target.Docker.HostID, target.Docker.ProjectID)
	if err != nil {
		return err
	}
	bundleID := snapshot.Target.ReleaseBundleID
	if snapshot.Target.Action != "build_deploy" && bundleID == "" {
		return fmt.Errorf("%w: Docker deployment requires a verified release bundle", apperrors.ErrInvalidArgument)
	}
	if bundleID != "" && (snapshot.Target.Action != "build_deploy" || len(target.Docker.ConfigFileMounts) > 0) {
		artifacts, digests, files, err := s.dockerDeliveryArtifactsWithContents(ctx, principal, service.ApplicationID, service.ID, bundleID, target.Docker.ConfigFileMounts)
		if err != nil {
			return err
		}
		project, err := s.prepareDockerProject(ctx, principal, frozen.Ciphertext, target.Docker, artifacts, digests, files)
		if err != nil {
			return err
		}
		if len(digests) > 0 {
			frozen = project
		}
	}
	snapshot.FrozenDocker, snapshot.FrozenReleaseTarget, snapshot.Target.ReleaseTargetID = &frozen, &target, target.ID
	return nil
}

func (s *Service) prepareDockerDelivery(ctx context.Context, principal domainidentity.Principal, binding domaincatalog.ApplicationEnvironment, targets []domaincatalog.ReleaseTarget, input domaindelivery.DeliveryPlanInput) ([]sohaapi.DockerDeliverySnapshot, map[string]string, error) {
	var snapshots []sohaapi.DockerDeliverySnapshot
	prepared := map[string]string{}
	for _, target := range targets {
		if target.Docker == nil {
			continue
		}
		if s.docker == nil || input.Action != domaindelivery.ApplicationDeliveryActionDeploy || input.Source != domainworkflow.ScopeDeliveryBatch || input.FrozenDockerCiphertext == "" || len(targets) != 1 {
			return nil, nil, fmt.Errorf("%w: create a delivery batch to deploy this Docker target", apperrors.ErrInvalidArgument)
		}
		serviceID := target.ResolvedServiceID()
		artifacts, digests, files, err := s.dockerDeliveryArtifactsWithContents(ctx, principal, binding.ApplicationID, serviceID, input.ReleaseBundleID, target.Docker.ConfigFileMounts)
		if err != nil {
			return nil, nil, err
		}
		project, err := s.prepareDockerProject(ctx, principal, input.FrozenDockerCiphertext, target.Docker, artifacts, digests, files)
		if err != nil {
			return nil, nil, err
		}
		if project.HostID != target.Docker.HostID || project.ProjectID != target.Docker.ProjectID {
			return nil, nil, apperrors.ErrConflict
		}
		snapshot := sohaapi.DockerDeliverySnapshot{DeliveryPlanID: input.ID, ApplicationID: binding.ApplicationID, ApplicationEnvironmentID: binding.ID, ServiceID: serviceID, TargetID: target.ID, HostID: project.HostID, ProjectID: project.ProjectID, ProjectDigest: project.ProjectDigest, RenderedDigest: project.RenderedDigest, ReleaseBundleID: input.ReleaseBundleID, ExpectedServices: project.ExpectedServices, Images: project.Images}
		snapshot.ConfigFileDigests = digests
		snapshot.PreflightOperationID, err = appdocker.DeliveryProjectOperationID(principal, snapshot, "validate")
		if err != nil {
			return nil, nil, err
		}
		snapshot.DeployOperationID, err = appdocker.DeliveryProjectOperationID(principal, snapshot, "delivery_deploy")
		if err != nil {
			return nil, nil, err
		}
		snapshots = append(snapshots, snapshot)
		prepared[target.ID] = project.Ciphertext
	}
	return snapshots, prepared, nil
}

func (s *Service) prepareDockerProject(ctx context.Context, principal domainidentity.Principal, ciphertext string, config *sohaapi.DockerDeliveryConfiguration, artifacts domainmanifest.DeliveryArtifacts, digests map[string]string, configFiles []domaindocker.MaterializedConfigFile) (domaindocker.PreparedDeliveryProject, error) {
	if len(digests) == 0 {
		return s.docker.PrepareDeliveryProject(ctx, principal, ciphertext, config.ImageMappings, artifacts.ContainerImages)
	}
	images := artifacts.ContainerImages
	if artifacts.ArtifactKind == domaindelivery.ArtifactKindFileArtifact {
		images = nil
	}
	if preparer, ok := s.docker.(dockerConfigFileContentPreparer); ok {
		return preparer.PrepareDeliveryProjectWithConfigFileContents(ctx, principal, ciphertext, config.ImageMappings, images, digests, configFiles)
	}
	preparer, ok := s.docker.(dockerConfigFilePreparer)
	if !ok {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrServiceUnavailable
	}
	return preparer.PrepareDeliveryProjectWithConfigFiles(ctx, principal, ciphertext, config.ImageMappings, images, digests)
}

func (s *Service) dockerDeliveryArtifacts(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID, bundleID string, mounts []sohaapi.DockerConfigFileMount) (domainmanifest.DeliveryArtifacts, map[string]string, error) {
	artifacts, digests, _, err := s.dockerDeliveryArtifactsWithContents(ctx, principal, applicationID, serviceID, bundleID, mounts)
	return artifacts, digests, err
}

func (s *Service) dockerDeliveryArtifactsWithContents(ctx context.Context, principal domainidentity.Principal, applicationID, serviceID, bundleID string, mounts []sohaapi.DockerConfigFileMount) (domainmanifest.DeliveryArtifacts, map[string]string, []domaindocker.MaterializedConfigFile, error) {
	artifacts, err := s.serviceBundleManifestArtifacts(ctx, principal, applicationID, serviceID, bundleID, len(mounts) > 0)
	if err != nil || len(mounts) == 0 {
		return artifacts, nil, nil, err
	}
	if bundleID == "" {
		return artifacts, nil, nil, fmt.Errorf("%w: Docker config files require a verified release bundle", apperrors.ErrInvalidArgument)
	}
	bundle, err := s.repository.GetReleaseBundle(ctx, bundleID)
	if err != nil {
		return artifacts, nil, nil, err
	}
	if bundle.Status != "ready" || bundle.ApplicationID != applicationID || bundle.EffectiveArtifactKind() != artifacts.ArtifactKind ||
		bundle.EffectiveManifestDigest() != artifacts.ManifestDigest {
		return artifacts, nil, nil, fmt.Errorf("%w: Docker config file bundle changed during verification", apperrors.ErrConflict)
	}
	digests, err := dockerConfigFileDigests(mounts, bundle.PackageFiles)
	if err != nil {
		return artifacts, nil, nil, err
	}
	if artifacts.ArtifactKind != domaindelivery.ArtifactKindOCIImage && domaindelivery.ComputeManifestDigest(bundle.PackageFiles) != artifacts.ManifestDigest {
		return artifacts, nil, nil, fmt.Errorf("%w: Docker config file manifest changed during verification", apperrors.ErrConflict)
	}
	var materialized []domaindocker.MaterializedConfigFile
	if _, needsContents := s.docker.(dockerConfigFileContentPreparer); needsContents {
		materialized, err = s.materializeDockerConfigFiles(ctx, bundle, mounts)
		if err != nil {
			return artifacts, nil, nil, err
		}
	}
	return artifacts, digests, materialized, nil
}

func (s *Service) materializeDockerConfigFiles(ctx context.Context, bundle domaindelivery.ReleaseBundle, mounts []sohaapi.DockerConfigFileMount) ([]domaindocker.MaterializedConfigFile, error) {
	if s.artifactStorage == nil {
		return nil, apperrors.ErrServiceUnavailable
	}
	validatedMounts, err := domaindelivery.ValidateDockerConfigFileMounts(mounts)
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]domaindelivery.BundlePackageFile, len(bundle.PackageFiles))
	for _, file := range bundle.PackageFiles {
		byPath[file.Path] = file
	}
	files := make([]domaindocker.MaterializedConfigFile, 0, len(validatedMounts))
	total := 0
	for _, mount := range validatedMounts {
		pkgFile, ok := byPath[mount.ReleaseBundleFilePath]
		if !ok || strings.TrimSpace(pkgFile.StorageKey) == "" {
			return nil, fmt.Errorf("%w: Docker config file %q is missing object storage reference", apperrors.ErrConflict, mount.ReleaseBundleFilePath)
		}
		if !validArtifactObjectKey(pkgFile.StorageKey) {
			return nil, fmt.Errorf("%w: invalid object storage key for Docker config file %q", apperrors.ErrInvalidArgument, mount.ReleaseBundleFilePath)
		}
		expectedDigest, err := domaindelivery.NormalizeSHA256Digest(pkgFile.SHA256)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid digest for Docker config file %q", apperrors.ErrConflict, mount.ReleaseBundleFilePath)
		}
		stream, err := s.artifactStorage.Open(ctx, metadataString(pkgFile.Metadata, "storageIntegrationId"), pkgFile.StorageKey)
		if err != nil {
			return nil, fmt.Errorf("%w: open Docker config file %q: %v", apperrors.ErrServiceUnavailable, mount.ReleaseBundleFilePath, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(stream, maxDockerConfigFileBytes+1))
		_ = stream.Close()
		if readErr != nil {
			return nil, fmt.Errorf("%w: read Docker config file %q: %v", apperrors.ErrServiceUnavailable, mount.ReleaseBundleFilePath, readErr)
		}
		if len(data) > maxDockerConfigFileBytes {
			return nil, fmt.Errorf("%w: Docker config file %q exceeds %d bytes", apperrors.ErrInvalidArgument, mount.ReleaseBundleFilePath, maxDockerConfigFileBytes)
		}
		total += len(data)
		if total > maxDockerConfigTotalBytes {
			return nil, fmt.Errorf("%w: Docker config files exceed %d bytes", apperrors.ErrInvalidArgument, maxDockerConfigTotalBytes)
		}
		sum := sha256.Sum256(data)
		if !strings.EqualFold("sha256:"+hex.EncodeToString(sum[:]), expectedDigest) {
			return nil, fmt.Errorf("%w: Docker config file %q failed SHA-256 verification", apperrors.ErrConflict, mount.ReleaseBundleFilePath)
		}
		files = append(files, domaindocker.MaterializedConfigFile{
			TargetRelativePath: mount.TargetRelativePath,
			SHA256:             expectedDigest,
			Mode:               mount.Mode,
			ContentBase64:      base64.StdEncoding.EncodeToString(data),
		})
	}
	return files, nil
}

func dockerConfigFileDigests(mounts []sohaapi.DockerConfigFileMount, files []domaindelivery.BundlePackageFile) (map[string]string, error) {
	mounts, err := domaindelivery.ValidateDockerConfigFileMounts(mounts)
	if err != nil {
		return nil, err
	}
	fileDigests := make(map[string]string, len(files))
	for _, file := range files {
		if _, duplicate := fileDigests[file.Path]; duplicate {
			fileDigests[file.Path] = ""
			continue
		}
		fileDigests[file.Path], _ = domaindelivery.NormalizeSHA256Digest(file.SHA256)
	}
	digests := make(map[string]string, len(mounts))
	for _, mount := range mounts {
		digest := fileDigests[mount.ReleaseBundleFilePath]
		if digest == "" {
			return nil, fmt.Errorf("%w: missing or unverified Docker config file %q", apperrors.ErrInvalidArgument, mount.ReleaseBundleFilePath)
		}
		digests[mount.TargetRelativePath] = digest
	}
	return digests, nil
}

func (s *Service) ensureDockerPreflights(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) error {
	for _, snapshot := range plan.DockerSnapshots {
		if _, err := s.docker.QueueDeliveryProject(ctx, principal, snapshot, plan.DockerPrepared[snapshot.TargetID], "validate"); err != nil {
			return err
		}
	}
	return nil
}

func validDockerOperation(operation domaindocker.Operation, snapshot sohaapi.DockerDeliverySnapshot, action string) bool {
	id := snapshot.PreflightOperationID
	if action == "delivery_deploy" {
		id = snapshot.DeployOperationID
	}
	return operation.ID == id && operation.HostID == snapshot.HostID && operation.ProjectID == snapshot.ProjectID && operation.OperationKind == "project_deploy" && operation.Payload["deliveryPlanId"] == snapshot.DeliveryPlanID && operation.Payload["renderedDigest"] == snapshot.RenderedDigest && operation.Payload["releaseTargetId"] == snapshot.TargetID && operation.Payload["action"] == action &&
		matchesDockerConfigFileDigests(operation.Payload["configFileDigests"], snapshot.ConfigFileDigests)
}

func matchesDockerConfigFileDigests(value any, expected map[string]string) bool {
	switch actual := value.(type) {
	case nil:
		return len(expected) == 0
	case map[string]string:
		return maps.Equal(actual, expected)
	case map[string]any:
		if len(actual) != len(expected) {
			return false
		}
		for path, digest := range expected {
			if actual[path] != digest {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (s *Service) validateDockerSnapshot(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, ciphertext string, requirePreflight bool) error {
	if s.docker == nil {
		return apperrors.ErrClusterUnready
	}
	if err := s.docker.ValidateDeliveryProject(ctx, principal, snapshot, ciphertext); err != nil {
		return err
	}
	binding, err := s.catalog.GetApplicationEnvironment(ctx, principal, snapshot.ApplicationEnvironmentID)
	if err != nil {
		return err
	}
	if binding.ApplicationID != snapshot.ApplicationID {
		return apperrors.ErrConflict
	}
	for _, target := range binding.Targets {
		if target.ID != snapshot.TargetID || !target.Enabled {
			continue
		}
		if target.Docker == nil || target.ExecutorKind != "docker_compose" || target.ResolvedServiceID() != snapshot.ServiceID || target.Docker.HostID != snapshot.HostID || target.Docker.ProjectID != snapshot.ProjectID {
			return apperrors.ErrConflict
		}
		if err := s.validateDockerSnapshotArtifacts(ctx, principal, snapshot, target.Docker); err != nil {
			return err
		}
		if !requirePreflight {
			return nil
		}
		return s.validateDockerPreflight(ctx, principal, snapshot)
	}
	return apperrors.ErrConflict
}

func (s *Service) validateDockerSnapshotArtifacts(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, config *sohaapi.DockerDeliveryConfiguration) error {
	artifacts, digests, err := s.dockerDeliveryArtifacts(ctx, principal, snapshot.ApplicationID, snapshot.ServiceID, snapshot.ReleaseBundleID, config.ConfigFileMounts)
	if err != nil {
		if (len(config.ConfigFileMounts) > 0 || len(snapshot.ConfigFileDigests) > 0) && (errors.Is(err, apperrors.ErrInvalidArgument) || errors.Is(err, apperrors.ErrNotFound)) {
			return fmt.Errorf("%w: Docker config file bundle changed: %v", apperrors.ErrConflict, err)
		}
		return err
	}
	if !maps.Equal(snapshot.ConfigFileDigests, digests) {
		return fmt.Errorf("%w: Docker config file digests changed", apperrors.ErrConflict)
	}
	if len(digests) > 0 && artifacts.ArtifactKind == domaindelivery.ArtifactKindFileArtifact {
		return nil
	}
	for service, container := range config.ImageMappings {
		if artifacts.ContainerImages[container] == "" || snapshot.Images[service] != artifacts.ContainerImages[container] {
			return apperrors.ErrConflict
		}
	}
	return nil
}

func (s *Service) validateDockerPreflight(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot) error {
	operation, err := s.docker.GetOperation(ctx, principal, snapshot.PreflightOperationID)
	if err != nil {
		return err
	}
	if !validDockerOperation(operation, snapshot, "validate") || operation.Status != "completed" || operation.Result["validatedRenderedDigest"] != snapshot.RenderedDigest {
		return fmt.Errorf("%w: frozen Docker preflight has not passed", apperrors.ErrConflict)
	}
	return nil
}

func (s *Service) validateDockerDelivery(ctx context.Context, principal domainidentity.Principal, targets []domaincatalog.ReleaseTarget, input domaindelivery.ApplicationDeliveryActionInput) error {
	count := 0
	for _, target := range targets {
		if target.Docker == nil && target.ExecutorKind != "docker_compose" {
			continue
		}
		count++
		found := false
		for _, snapshot := range input.DockerSnapshots {
			if snapshot.TargetID != target.ID {
				continue
			}
			found = true
			if err := s.validateDockerSnapshot(ctx, principal, snapshot, input.DockerPrepared[target.ID], true); err != nil {
				return err
			}
		}
		if !found {
			return fmt.Errorf("%w: Docker deployments require a confirmed delivery plan", apperrors.ErrConflict)
		}
	}
	if count != len(input.DockerSnapshots) {
		return apperrors.ErrConflict
	}
	return nil
}

func (s *Service) applyDockerDelivery(ctx context.Context, principal domainidentity.Principal, targetID string, input domaindelivery.ApplicationDeliveryActionInput, result *domaindelivery.ApplicationDeliveryActionResult) error {
	for _, snapshot := range input.DockerSnapshots {
		if snapshot.TargetID != targetID {
			continue
		}
		operation, err := s.docker.QueueDeliveryProject(ctx, principal, snapshot, input.DockerPrepared[targetID], "delivery_deploy")
		if err != nil {
			return err
		}
		result.DockerOperationIDs = append(result.DockerOperationIDs, operation.ID)
		return nil
	}
	return apperrors.ErrConflict
}

func projectDockerOperation(node domainworkflow.NodeRun, operation domaindocker.Operation) domainworkflow.NodeRun {
	node.DockerOperationID = operation.ID
	switch operation.Status {
	case "completed":
		node.Status, node.Summary = "completed", "Docker operation completed"
	case "failed", "callback_timeout":
		node.Status, node.Summary = "failed", "Docker operation failed"
	case "canceled":
		if operation.Result["cancellationAcknowledged"] == true {
			node.Status, node.Summary = "canceled", "Docker executor stop confirmed"
		} else {
			node.Status, node.Summary = "canceling", "Docker stop requires executor confirmation"
		}
	case "canceling":
		node.Status, node.Summary = "canceling", "waiting for Docker executor stop"
	default:
		node.Status, node.Summary = "waiting_execution", "waiting for Docker operation"
	}
	return node
}

func (s *Service) batchDockerPreflight(ctx context.Context, principal domainidentity.Principal, frozen domainworkflow.DeliveryTargetSnapshot, plan domaindelivery.DeliveryPlan, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if len(plan.DockerSnapshots) != 1 || len(plan.HelmSnapshots)+len(plan.ManifestSnapshots) != 0 {
		return node, apperrors.ErrConflict
	}
	snapshot := plan.DockerSnapshots[0]
	if err := validateDockerDispatchConfigFiles(frozen, snapshot); err != nil {
		return node, err
	}
	if frozen.FrozenDocker.ProjectDigest != snapshot.ProjectDigest || !reflect.DeepEqual(frozen.ResourceKeys(), []string{"docker:" + snapshot.HostID + ":" + snapshot.ProjectID}) {
		return node, apperrors.ErrConflict
	}
	operation, err := s.docker.GetOperation(ctx, principal, snapshot.PreflightOperationID)
	if errors.Is(err, apperrors.ErrNotFound) {
		if err := s.ensureDockerPreflights(ctx, principal, plan); err != nil {
			return node, err
		}
		operation, err = s.docker.GetOperation(ctx, principal, snapshot.PreflightOperationID)
	}
	if err != nil {
		return node, err
	}
	if !validDockerOperation(operation, snapshot, "validate") {
		return node, apperrors.ErrConflict
	}
	return projectDockerOperation(node, operation), nil
}

func (s *Service) executeBatchDockerDeploy(ctx context.Context, principal domainidentity.Principal, frozen domainworkflow.DeliveryTargetSnapshot, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	plan, err := s.repository.GetDeliveryPlan(ctx, node.DeliveryPlanID)
	if err != nil {
		return node, err
	}
	if len(plan.DockerSnapshots) != 1 {
		return node, apperrors.ErrConflict
	}
	snapshot := plan.DockerSnapshots[0]
	if err := validateDockerDispatchConfigFiles(frozen, snapshot); err != nil {
		return node, err
	}
	operation, err := s.docker.GetOperation(ctx, principal, snapshot.DeployOperationID)
	if errors.Is(err, apperrors.ErrNotFound) {
		if err := s.validateBatchConfiguration(ctx, principal, frozen); err != nil {
			return node, err
		}
		if _, err := s.ConfirmDeliveryPlan(ctx, principal, plan.ID); err != nil {
			return node, err
		}
		operation, err = s.docker.GetOperation(ctx, principal, snapshot.DeployOperationID)
	}
	if err != nil {
		return node, err
	}
	if !validDockerOperation(operation, snapshot, "delivery_deploy") {
		return node, apperrors.ErrConflict
	}
	if plan.Status == domaindelivery.DeliveryPlanStatusConfirming {
		if _, err := s.ConfirmDeliveryPlan(ctx, principal, plan.ID); err != nil {
			return node, err
		}
	}
	return projectDockerOperation(node, operation), nil
}

func validateDockerDispatchConfigFiles(frozen domainworkflow.DeliveryTargetSnapshot, snapshot sohaapi.DockerDeliverySnapshot) error {
	target := frozen.FrozenReleaseTarget
	if target == nil || target.Docker == nil {
		if len(snapshot.ConfigFileDigests) > 0 {
			return apperrors.ErrConflict
		}
		return nil
	}
	if len(target.Docker.ConfigFileMounts) != len(snapshot.ConfigFileDigests) {
		return fmt.Errorf("%w: Docker configFileMounts changed since delivery freeze", apperrors.ErrConflict)
	}
	for _, mount := range target.Docker.ConfigFileMounts {
		if snapshot.ConfigFileDigests[mount.TargetRelativePath] == "" {
			return fmt.Errorf("%w: Docker config file digest missing for %q", apperrors.ErrConflict, mount.TargetRelativePath)
		}
	}
	return nil
}

func (s *Service) recoverDockerPlanConfirmation(ctx context.Context, principal domainidentity.Principal, plan domaindelivery.DeliveryPlan) (domaindelivery.DeliveryPlanConfirmResult, bool, error) {
	result := domaindelivery.DeliveryPlanConfirmResult{Plan: plan}
	if plan.Status != domaindelivery.DeliveryPlanStatusConfirming || len(plan.DockerSnapshots) == 0 {
		return result, false, nil
	}
	for _, snapshot := range plan.DockerSnapshots {
		operation, err := s.docker.GetOperation(ctx, principal, snapshot.DeployOperationID)
		if errors.Is(err, apperrors.ErrNotFound) {
			return result, false, nil
		}
		if err != nil {
			return result, false, err
		}
		if !validDockerOperation(operation, snapshot, "delivery_deploy") {
			return result, false, apperrors.ErrConflict
		}
		result.Result.DockerOperationIDs = append(result.Result.DockerOperationIDs, operation.ID)
	}
	now := time.Now().UTC()
	plan.Status, plan.ConfirmedAt, plan.UpdatedAt = domaindelivery.DeliveryPlanStatusConfirmed, &now, now
	var err error
	result.Plan, err = s.repository.UpdateDeliveryPlan(ctx, plan)
	return result, true, err
}

func (s *Service) observeBatchDockerRuntime(ctx context.Context, principal domainidentity.Principal, frozen domainworkflow.DeliveryTargetSnapshot, previous, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	plan, err := s.repository.GetDeliveryPlan(ctx, previous.DeliveryPlanID)
	if err != nil {
		return node, err
	}
	if len(plan.DockerSnapshots) != 1 {
		return node, apperrors.ErrConflict
	}
	snapshot := plan.DockerSnapshots[0]
	if err := validateDockerDispatchConfigFiles(frozen, snapshot); err != nil {
		return node, err
	}
	assessment, err := s.docker.AssessProject(ctx, principal, appdocker.ProjectAssessmentInput{ProjectID: snapshot.ProjectID, AfterOperationID: snapshot.DeployOperationID, ExpectedServices: snapshot.ExpectedServices, ExpectedImages: snapshot.Images})
	if err != nil {
		return node, err
	}
	node.DockerOperationID = snapshot.DeployOperationID
	node.Status, node.Summary = "waiting_execution", assessment.Summary
	if assessment.Verdict == "satisfied" {
		node.Status = "completed"
	}
	timeout := frozen.HealthTimeoutSeconds
	if timeout <= 0 {
		timeout = 300
	}
	if started, err := time.Parse(time.RFC3339, node.StartedAt); err == nil && node.Status != "completed" && time.Since(started) > time.Duration(timeout)*time.Second {
		node.Status, node.Summary = "failed", "fresh Docker runtime evidence did not satisfy the deployment before timeout"
	}
	return node, nil
}

func (s *Service) cancelBatchDockerStage(ctx context.Context, run domainworkflow.Run, node domainworkflow.NodeRun) (domainworkflow.NodeRun, error) {
	if node.Stage == "health" {
		node.Status, node.Summary = "canceled", "runtime observation stopped; deployed containers retained"
		return node, nil
	}
	ctx = domainworkflow.WithNodeExecution(ctx, run, node)
	execution, _ := domainworkflow.NodeExecutionFrom(ctx)
	if node.Stage == "rollback" {
		if node.DockerOperationID == "" {
			node.Status, node.Summary = "canceled", "Docker rollback stopped before dispatch"
			return node, nil
		}
		operation, err := s.docker.CancelDeliveryProject(ctx, node.DockerOperationID, node.DeliveryPlanID, run.StopSummary)
		if errors.Is(err, apperrors.ErrNotFound) {
			node.Status, node.Summary = "canceled", "Docker rollback stopped before dispatch"
			return node, nil
		}
		if err != nil {
			return node, err
		}
		return projectDockerOperation(node, operation), nil
	}
	planID := node.DeliveryPlanID
	if node.Stage == "plan" {
		planID = execution.ResourceID("plan")
	}
	if node.Stage == "deploy" && planID == "" {
		planID = batchStageNode(run, node.TargetID, "plan").DeliveryPlanID
	}
	if planID == "" {
		return node, apperrors.ErrConflict
	}
	plan, err := s.repository.GetDeliveryPlan(ctx, planID)
	if errors.Is(err, apperrors.ErrNotFound) {
		node.Status, node.Summary = "canceled", "Docker stage stopped before plan creation"
		return node, nil
	}
	if err != nil {
		return node, err
	}
	if len(plan.DockerSnapshots) != 1 {
		return node, apperrors.ErrConflict
	}
	operationID := plan.DockerSnapshots[0].PreflightOperationID
	if node.Stage == "deploy" {
		operationID = plan.DockerSnapshots[0].DeployOperationID
	}
	operation, err := s.docker.CancelDeliveryProject(ctx, operationID, plan.ID, run.StopSummary)
	if errors.Is(err, apperrors.ErrNotFound) {
		node.Status, node.Summary = "canceled", "Docker stage stopped before dispatch"
		return node, nil
	}
	if err != nil {
		return node, err
	}
	if node.Stage == "plan" && operation.Status == "completed" {
		node.Status, node.Summary = "canceled", "delivery stopped after Docker preflight"
		return node, nil
	}
	return projectDockerOperation(node, operation), nil
}
