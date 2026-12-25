package docker

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	dockerruntime "github.com/opensoha/soha/contracts/docker/runtime"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/secretcrypto"
	"sigs.k8s.io/yaml"
)

type frozenDeliveryProject struct {
	Project           domaindocker.Project                  `json:"project"`
	ProjectDigest     string                                `json:"projectDigest"`
	RuntimeBinding    *dockerruntime.ProjectBinding         `json:"runtimeBinding,omitempty"`
	ConfigFileDigests map[string]string                     `json:"configFileDigests,omitempty"`
	ConfigFiles       []domaindocker.MaterializedConfigFile `json:"configFiles,omitempty"`
}

const (
	maxMaterializedConfigFiles      = 32
	maxMaterializedConfigFileBytes  = 256 << 10
	maxMaterializedConfigTotalBytes = 1 << 20
)

var materializedConfigFileModePattern = regexp.MustCompile(`^0?[4-7][0-7]{2}$`)

func dockerDeliveryDigest(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func projectConfigurationDigest(project domaindocker.Project) (string, error) {
	return dockerDeliveryDigest(struct {
		HostID, Slug, SourceKind, Compose, Env string
		Config                                 map[string]any
	}{project.HostID, project.Slug, project.SourceKind, project.ComposeContent, project.EnvContent, project.Config})
}

func (s *Service) FreezeDeliveryProject(ctx context.Context, principal domainidentity.Principal, hostID, projectID string) (domaindocker.PreparedDeliveryProject, error) {
	project, err := s.GetProject(ctx, principal, projectID)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	if hostID == "" || project.HostID != hostID {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrInvalidArgument
	}
	digest, err := projectConfigurationDigest(project)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	frozen := frozenDeliveryProject{Project: project, ProjectDigest: digest}
	if project.RuntimeIdentityVersion != 0 {
		host, err := s.repo.GetHost(ctx, project.HostID)
		if err != nil {
			return domaindocker.PreparedDeliveryProject{}, err
		}
		binding, err := dockerruntime.NewProjectBinding(host.ResourceUID, project.ResourceUID)
		if err != nil || project.RuntimeIdentityVersion != 1 {
			return domaindocker.PreparedDeliveryProject{}, apperrors.ErrConflict
		}
		frozen.RuntimeBinding = &binding
	}
	return s.sealDeliveryProject(frozen, nil)
}

func (s *Service) sealDeliveryProject(frozen frozenDeliveryProject, images map[string]string) (domaindocker.PreparedDeliveryProject, error) {
	encoded, err := json.Marshal(frozen)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	ciphertext, err := secretcrypto.EncryptStringWithKeyring(s.credentialEncryptionKeys, string(encoded))
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	renderedDigest, err := dockerDeliveryDigest(struct{ Compose, Env string }{frozen.Project.ComposeContent, frozen.Project.EnvContent})
	return domaindocker.PreparedDeliveryProject{HostID: frozen.Project.HostID, ProjectID: frozen.Project.ID, ProjectDigest: frozen.ProjectDigest, RenderedDigest: renderedDigest, Ciphertext: ciphertext, ExpectedServices: composeServiceNames(frozen.Project.ComposeContent), Images: images}, err
}

func (s *Service) openDeliveryProject(ciphertext string) (frozenDeliveryProject, error) {
	var frozen frozenDeliveryProject
	plaintext, err := secretcrypto.DecryptStringWithKeyring(s.credentialEncryptionKeys, ciphertext)
	if err != nil {
		return frozen, apperrors.ErrConflict
	}
	if err := json.Unmarshal([]byte(plaintext), &frozen); err != nil {
		return frozen, apperrors.ErrConflict
	}
	return frozen, nil
}

func (s *Service) PrepareDeliveryProject(ctx context.Context, principal domainidentity.Principal, ciphertext string, mappings, artifacts map[string]string) (domaindocker.PreparedDeliveryProject, error) {
	return s.prepareDeliveryProject(ctx, principal, ciphertext, mappings, artifacts, nil, nil)
}

func (s *Service) PrepareDeliveryProjectWithConfigFiles(ctx context.Context, principal domainidentity.Principal, ciphertext string, mappings, artifacts, configFileDigests map[string]string) (domaindocker.PreparedDeliveryProject, error) {
	if len(configFileDigests) == 0 {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrInvalidArgument
	}
	return s.prepareDeliveryProject(ctx, principal, ciphertext, mappings, artifacts, configFileDigests, nil)
}

func (s *Service) PrepareDeliveryProjectWithConfigFileContents(ctx context.Context, principal domainidentity.Principal, ciphertext string, mappings, artifacts, configFileDigests map[string]string, configFiles []domaindocker.MaterializedConfigFile) (domaindocker.PreparedDeliveryProject, error) {
	if len(configFileDigests) == 0 {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrInvalidArgument
	}
	validated, err := validateMaterializedConfigFiles(configFileDigests, configFiles)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	return s.prepareDeliveryProject(ctx, principal, ciphertext, mappings, artifacts, configFileDigests, validated)
}

func (s *Service) prepareDeliveryProject(ctx context.Context, principal domainidentity.Principal, ciphertext string, mappings, artifacts, configFileDigests map[string]string, configFiles []domaindocker.MaterializedConfigFile) (domaindocker.PreparedDeliveryProject, error) {
	frozen, err := s.openDeliveryProject(ciphertext)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	if err := s.validateDeliveryProject(ctx, principal, frozen); err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	if hasComposeInterpolation(frozen.Project.EnvContent) {
		return domaindocker.PreparedDeliveryProject{}, fmt.Errorf("%w: provide resolved Docker environment values before freezing delivery", apperrors.ErrInvalidArgument)
	}
	if len(frozen.ConfigFileDigests) > 0 && !maps.Equal(frozen.ConfigFileDigests, configFileDigests) {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrConflict
	}
	usePinnedImages := len(configFileDigests) > 0 && artifacts == nil
	compose, images, err := renderDeliveryComposeImages(frozen.Project.ComposeContent, frozen.Project.Slug, mappings, artifacts, usePinnedImages, configFileDigests)
	if err != nil {
		return domaindocker.PreparedDeliveryProject{}, err
	}
	frozen.Project.ComposeContent = compose
	frozen.ConfigFileDigests = maps.Clone(configFileDigests)
	if len(configFiles) > 0 {
		frozen.ConfigFiles = slices.Clone(configFiles)
	}
	return s.sealDeliveryProject(frozen, images)
}

func validateMaterializedConfigFiles(digests map[string]string, files []domaindocker.MaterializedConfigFile) ([]domaindocker.MaterializedConfigFile, error) {
	if len(digests) > maxMaterializedConfigFiles || len(files) != len(digests) {
		return nil, fmt.Errorf("%w: materialized configFiles count must match configFileDigests", apperrors.ErrInvalidArgument)
	}
	seen := make(map[string]struct{}, len(files))
	validated := make([]domaindocker.MaterializedConfigFile, 0, len(files))
	total := 0
	for _, file := range files {
		rel, err := validateMaterializedConfigPath(file.TargetRelativePath)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[rel]; dup {
			return nil, fmt.Errorf("%w: duplicate config file path %q", apperrors.ErrInvalidArgument, rel)
		}
		seen[rel] = struct{}{}
		expectedDigest, ok := digests[rel]
		if !ok {
			return nil, fmt.Errorf("%w: unexpected config file %q", apperrors.ErrConflict, rel)
		}
		normalized, err := domaindelivery.NormalizeSHA256Digest(file.SHA256)
		if err != nil || !strings.EqualFold(normalized, expectedDigest) {
			return nil, fmt.Errorf("%w: config file %q digest mismatch", apperrors.ErrConflict, rel)
		}
		mode := strings.TrimSpace(file.Mode)
		if mode != "" {
			if !materializedConfigFileModePattern.MatchString(mode) {
				return nil, fmt.Errorf("%w: invalid mode %q for config file %q", apperrors.ErrInvalidArgument, mode, rel)
			}
			parsed, pErr := strconv.ParseUint(mode, 8, 32)
			if pErr != nil || parsed < 0o400 || parsed > 0o755 {
				return nil, fmt.Errorf("%w: invalid mode %q for config file %q", apperrors.ErrInvalidArgument, mode, rel)
			}
		}
		decoded, err := base64.StdEncoding.DecodeString(file.ContentBase64)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid base64 content for config file %q", apperrors.ErrInvalidArgument, rel)
		}
		if len(decoded) > maxMaterializedConfigFileBytes {
			return nil, fmt.Errorf("%w: config file %q exceeds %d bytes", apperrors.ErrInvalidArgument, rel, maxMaterializedConfigFileBytes)
		}
		total += len(decoded)
		if total > maxMaterializedConfigTotalBytes {
			return nil, fmt.Errorf("%w: total materialized config files exceed %d bytes", apperrors.ErrInvalidArgument, maxMaterializedConfigTotalBytes)
		}
		sum := sha256.Sum256(decoded)
		if !strings.EqualFold("sha256:"+hex.EncodeToString(sum[:]), normalized) {
			return nil, fmt.Errorf("%w: config file %q content failed SHA-256 verification", apperrors.ErrConflict, rel)
		}
		validated = append(validated, domaindocker.MaterializedConfigFile{
			TargetRelativePath: rel,
			SHA256:             normalized,
			Mode:               mode,
			ContentBase64:      file.ContentBase64,
		})
	}
	return validated, nil
}

func validateMaterializedConfigPath(targetPath string) (string, error) {
	rel := strings.TrimSpace(targetPath)
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsAny(rel, "\\\x00:") {
		return "", fmt.Errorf("%w: invalid config file path %q", apperrors.ErrInvalidArgument, targetPath)
	}
	rel = path.Clean(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "/../") {
		return "", fmt.Errorf("%w: config file path %q escapes project directory", apperrors.ErrInvalidArgument, targetPath)
	}
	relLower := strings.ToLower(rel)
	switch relLower {
	case "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
		"compose.override.yaml", "compose.override.yml", "docker-compose.override.yaml", "docker-compose.override.yml", ".env":
		return "", fmt.Errorf("%w: config file path %q cannot overwrite protected compose files", apperrors.ErrInvalidArgument, rel)
	}
	if strings.HasPrefix(relLower, ".soha") || path.Base(relLower) == ".env" {
		return "", fmt.Errorf("%w: config file path %q cannot overwrite protected compose files", apperrors.ErrInvalidArgument, rel)
	}
	return rel, nil
}

func (s *Service) validateDeliveryProject(ctx context.Context, principal domainidentity.Principal, frozen frozenDeliveryProject) error {
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsDeploy); err != nil {
		return err
	}
	current, err := s.GetProject(ctx, principal, frozen.Project.ID)
	if err != nil {
		return err
	}
	digest, err := projectConfigurationDigest(current)
	if err != nil {
		return err
	}
	if digest != frozen.ProjectDigest || current.HostID != frozen.Project.HostID {
		return fmt.Errorf("%w: Docker project configuration changed; create a new delivery batch", apperrors.ErrConflict)
	}
	host, err := s.GetHost(ctx, principal, current.HostID)
	if err != nil {
		return err
	}
	if err := validateFrozenRuntimeIdentity(current, host, frozen.RuntimeBinding); err != nil {
		return err
	}
	return validateDeliveryAgentHeartbeat(host)
}

func validateDeliveryAgentHeartbeat(host domaindocker.Host) error {
	if host.AgentID == "" || host.DockerVersion == "" || host.ComposeVersion == "" || host.LastHeartbeatAt == nil || time.Since(*host.LastHeartbeatAt) > 2*time.Minute || host.LastHeartbeatAt.After(time.Now().Add(5*time.Second)) || !slices.Contains([]string{"online", "docker_ready"}, host.Status) {
		return fmt.Errorf("%w: Docker host requires a fresh ready Agent heartbeat", apperrors.ErrClusterUnready)
	}
	return nil
}

// The domain queue owns execution. Deterministic IDs also allow a batch to
// recover or cancel an operation after losing its enqueue response.
func deliveryProjectClaim(principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, action string) (operationClaim, error) {
	input := struct {
		PlanID, TargetID, Digest, Action string
		ConfigFileDigests                map[string]string `json:",omitempty"`
	}{snapshot.DeliveryPlanID, snapshot.TargetID, snapshot.RenderedDigest, action, snapshot.ConfigFileDigests}
	return operationClaimFor("docker.delivery:"+snapshot.ProjectID, principal, "delivery:"+snapshot.DeliveryPlanID+":"+snapshot.TargetID+":"+action, input)
}

func DeliveryProjectOperationID(principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, action string) (string, error) {
	claim, err := deliveryProjectClaim(principal, snapshot, action)
	return claim.id, err
}

func (s *Service) ValidateDeliveryProject(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, ciphertext string) error {
	frozen, err := s.openDeliveryProject(ciphertext)
	if err != nil {
		return err
	}
	return s.validateDeliveryProjectSnapshot(ctx, principal, snapshot, frozen)
}

func (s *Service) validateDeliveryProjectSnapshot(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, frozen frozenDeliveryProject) error {
	rendered, err := dockerDeliveryDigest(struct{ Compose, Env string }{frozen.Project.ComposeContent, frozen.Project.EnvContent})
	if err != nil {
		return err
	}
	if frozen.Project.ID != snapshot.ProjectID || frozen.Project.HostID != snapshot.HostID || frozen.ProjectDigest != snapshot.ProjectDigest || rendered != snapshot.RenderedDigest {
		return apperrors.ErrConflict
	}
	if len(frozen.ConfigFileDigests) > 0 && !maps.Equal(frozen.ConfigFileDigests, snapshot.ConfigFileDigests) {
		return apperrors.ErrConflict
	}
	return s.validateDeliveryProject(ctx, principal, frozen)
}

func (s *Service) QueueDeliveryProject(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, ciphertext, action string) (domaindocker.Operation, error) {
	if !slices.Contains([]string{"validate", "delivery_deploy"}, action) {
		return domaindocker.Operation{}, apperrors.ErrInvalidArgument
	}
	frozen, err := s.openDeliveryProject(ciphertext)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := s.validateDeliveryProjectSnapshot(ctx, principal, snapshot, frozen); err != nil {
		return domaindocker.Operation{}, err
	}
	if err := validateDeliveryDispatchConfigFiles(snapshot.ConfigFileDigests, frozen); err != nil {
		return domaindocker.Operation{}, err
	}
	claim, err := deliveryProjectClaim(principal, snapshot, action)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if operation, found, err := s.findClaimedOperation(ctx, claim); found || err != nil {
		return operation, err
	}
	node, ok := domainworkflow.NodeExecutionFrom(ctx)
	if !ok || node.Scope != domainworkflow.ScopeDeliveryBatch || (action == "validate" && node.Stage != "plan") || (action == "delivery_deploy" && node.Stage != "deploy" && node.Stage != "rollback") {
		return domaindocker.Operation{}, apperrors.ErrConflict
	}
	payload := node.Metadata(map[string]any{"action": action, "applicationId": snapshot.ApplicationID, "applicationEnvironmentId": snapshot.ApplicationEnvironmentID, "deliveryPlanId": snapshot.DeliveryPlanID, "releaseTargetId": snapshot.TargetID, "renderedDigest": snapshot.RenderedDigest, "deliveryCiphertext": ciphertext})
	if len(snapshot.ConfigFileDigests) > 0 {
		payload["configFileDigests"] = maps.Clone(snapshot.ConfigFileDigests)
	}
	if frozen.RuntimeBinding != nil {
		payload["runtimeBinding"] = *frozen.RuntimeBinding
	}
	return s.enqueueClaimedOperation(ctx, principal, OperationKindProjectDeploy, snapshot.HostID, snapshot.ProjectID, "", payload, claim)
}

func validateDeliveryDispatchConfigFiles(digests map[string]string, frozen frozenDeliveryProject) error {
	if len(digests) > 0 {
		if !maps.Equal(frozen.ConfigFileDigests, digests) || len(frozen.ConfigFiles) != len(digests) {
			return fmt.Errorf("%w: Docker config file contents were not materialized for dispatch", apperrors.ErrConflict)
		}
		_, err := validateMaterializedConfigFiles(digests, frozen.ConfigFiles)
		return err
	}
	if len(frozen.ConfigFileDigests) > 0 || len(frozen.ConfigFiles) > 0 {
		return apperrors.ErrConflict
	}
	return nil
}

func (s *Service) QueueDeliveryRollback(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, ciphertext, reason, idempotencyKey string) (domaindocker.Operation, error) {
	if err := s.authorize(ctx, principal, appaccess.PermDockerProjectsDeploy); err != nil {
		return domaindocker.Operation{}, err
	}
	frozen, err := s.openDeliveryProject(ciphertext)
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if err := s.validateDeliveryRollbackTarget(ctx, principal, snapshot, frozen); err != nil {
		return domaindocker.Operation{}, err
	}
	if len(snapshot.ConfigFileDigests) > 0 {
		if !maps.Equal(frozen.ConfigFileDigests, snapshot.ConfigFileDigests) || len(frozen.ConfigFiles) != len(snapshot.ConfigFileDigests) {
			return domaindocker.Operation{}, fmt.Errorf("%w: Docker config file contents were not materialized for rollback", apperrors.ErrConflict)
		}
		if _, err := validateMaterializedConfigFiles(snapshot.ConfigFileDigests, frozen.ConfigFiles); err != nil {
			return domaindocker.Operation{}, err
		}
	} else if len(frozen.ConfigFiles) > 0 || len(frozen.ConfigFileDigests) > 0 {
		return domaindocker.Operation{}, fmt.Errorf("%w: unexpected Docker config files in rollback payload", apperrors.ErrConflict)
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" {
		key = "rollback:" + snapshot.DeliveryPlanID + ":" + snapshot.TargetID
	}
	claim, err := operationClaimFor("docker.delivery.rollback:"+snapshot.ProjectID, principal, key, struct {
		PlanID, TargetID, Digest string
		ConfigFileDigests        map[string]string `json:",omitempty"`
	}{snapshot.DeliveryPlanID, snapshot.TargetID, snapshot.RenderedDigest, snapshot.ConfigFileDigests})
	if err != nil {
		return domaindocker.Operation{}, err
	}
	if operation, found, err := s.findClaimedOperation(ctx, claim); found || err != nil {
		return operation, err
	}
	payload := map[string]any{
		"action":                   "delivery_deploy",
		"applicationId":            snapshot.ApplicationID,
		"applicationEnvironmentId": snapshot.ApplicationEnvironmentID,
		"deliveryPlanId":           snapshot.DeliveryPlanID,
		"rollbackFromPlanId":       snapshot.DeliveryPlanID,
		"releaseTargetId":          snapshot.TargetID,
		"renderedDigest":           snapshot.RenderedDigest,
		"deliveryCiphertext":       ciphertext,
	}
	if strings.TrimSpace(reason) != "" {
		payload["reason"] = strings.TrimSpace(reason)
	}
	if len(snapshot.ConfigFileDigests) > 0 {
		payload["configFileDigests"] = maps.Clone(snapshot.ConfigFileDigests)
	}
	if frozen.RuntimeBinding != nil {
		payload["runtimeBinding"] = *frozen.RuntimeBinding
	}
	if node, ok := domainworkflow.NodeExecutionFrom(ctx); ok && node.Scope == domainworkflow.ScopeDeliveryBatch {
		payload = node.Metadata(payload)
	}
	return s.enqueueClaimedOperation(ctx, principal, OperationKindProjectDeploy, snapshot.HostID, snapshot.ProjectID, "", payload, claim)
}

func (s *Service) validateDeliveryRollbackTarget(ctx context.Context, principal domainidentity.Principal, snapshot sohaapi.DockerDeliverySnapshot, frozen frozenDeliveryProject) error {
	rendered, err := dockerDeliveryDigest(struct{ Compose, Env string }{frozen.Project.ComposeContent, frozen.Project.EnvContent})
	if err != nil {
		return err
	}
	if frozen.Project.ID != snapshot.ProjectID || frozen.Project.HostID != snapshot.HostID || rendered != snapshot.RenderedDigest {
		return apperrors.ErrConflict
	}
	if strings.TrimSpace(snapshot.ProjectDigest) != "" && frozen.ProjectDigest != snapshot.ProjectDigest {
		return apperrors.ErrConflict
	}
	current, err := s.GetProject(ctx, principal, frozen.Project.ID)
	if err != nil {
		return err
	}
	if current.HostID != frozen.Project.HostID {
		return apperrors.ErrConflict
	}
	host, err := s.GetHost(ctx, principal, current.HostID)
	if err != nil {
		return err
	}
	if err := validateFrozenRuntimeIdentity(current, host, frozen.RuntimeBinding); err != nil {
		return err
	}
	return validateDeliveryAgentHeartbeat(host)
}

func (s *Service) CancelDeliveryProject(ctx context.Context, operationID, planID, reason string) (domaindocker.Operation, error) {
	node, ok := domainworkflow.NodeExecutionFrom(ctx)
	if !ok || node.Scope != domainworkflow.ScopeDeliveryBatch {
		return domaindocker.Operation{}, apperrors.ErrConflict
	}
	item, err := s.repo.GetOperation(ctx, operationID)
	if err != nil {
		return item, err
	}
	if item.Payload["deliveryPlanId"] != planID || item.Payload["workflowRunId"] != node.RunID || item.Payload["workflowNodeId"] != node.NodeID {
		return item, apperrors.ErrConflict
	}
	if operationTerminal(item.Status) || item.Status == OperationStatusCanceling {
		return item, nil
	}
	return s.cancelOperation(ctx, domainidentity.Principal{UserID: item.RequestedBy}, item.ID, OperationMutationInput{Reason: reason})
}

func (s *Service) hydrateDeliveryOperation(item domaindocker.Operation) (domaindocker.Operation, error) {
	ciphertext, _ := item.Payload["deliveryCiphertext"].(string)
	if ciphertext == "" {
		return item, nil
	}
	frozen, err := s.openDeliveryProject(ciphertext)
	if err != nil {
		return item, err
	}
	if frozen.Project.ID != item.ProjectID || frozen.Project.HostID != item.HostID {
		return item, apperrors.ErrConflict
	}
	item.Payload = mergeMap(item.Payload, buildProjectDeployPayload(frozen.Project, stringValue(item.Payload, "action")))
	if len(frozen.ConfigFiles) > 0 {
		item.Payload["configFiles"] = slices.Clone(frozen.ConfigFiles)
		item.Payload["configFileDigests"] = maps.Clone(frozen.ConfigFileDigests)
	}
	delete(item.Payload, "deliveryCiphertext")
	return item, nil
}

func mapDeliveryComposeImages(content, slug string, mappings, artifacts map[string]string) (string, map[string]string, error) {
	return renderDeliveryComposeImages(content, slug, mappings, artifacts, false, nil)
}

func renderDeliveryComposeImages(content, slug string, mappings, artifacts map[string]string, usePinnedImages bool, configFileDigests map[string]string) (string, map[string]string, error) {
	invalid := func(message string) (string, map[string]string, error) {
		return "", nil, fmt.Errorf("%w: %s", apperrors.ErrInvalidArgument, message)
	}
	encoded, err := yaml.YAMLToJSONStrict([]byte(content))
	if err != nil {
		return invalid("invalid Compose document")
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		return invalid("invalid Compose object")
	}
	if err := validateDeliveryComposeSources(document, string(encoded), configFileDigests); err != nil {
		return "", nil, err
	}
	if _, ok := document["include"]; ok {
		return invalid("delivery Compose must contain its complete configuration; include is unsupported")
	}
	services, ok := document["services"].(map[string]any)
	if !ok || len(services) == 0 || len(services) > 100 || len(mappings) == 0 {
		return invalid("delivery requires services and explicit image mappings")
	}
	for name := range mappings {
		if _, ok := services[name]; !ok {
			return invalid("image mapping refers to an unknown Compose service")
		}
	}
	images := map[string]string{}
	for name, raw := range services {
		service, ok := raw.(map[string]any)
		if !ok {
			return invalid("invalid Compose service")
		}
		for _, key := range []string{"build", "extends", "profiles"} {
			if _, ok := service[key]; ok {
				return invalid("delivery Compose does not support service " + key + "; materialize configuration and build through continuous delivery")
			}
		}
		image, _ := service["image"].(string)
		if container, mapped := mappings[name]; mapped && !usePinnedImages {
			image = artifacts[container]
		}
		_, digest, pinned := strings.Cut(image, "@")
		immutable, err := domaindelivery.ImmutableImageReference(image, digest)
		if err != nil || !pinned {
			return invalid("every Compose service requires a verified or explicitly pinned immutable image")
		}
		service["image"] = immutable
		images[name] = immutable
	}
	// A fixed name keeps validation in an isolated directory and deployment in
	// the existing workspace bound to the same Docker Compose project identity.
	document["name"] = slug
	encoded, err = json.Marshal(document)
	if err != nil {
		return "", nil, err
	}
	return string(encoded), images, nil
}

func hasComposeInterpolation(value string) bool {
	for i := 0; i+1 < len(value); i++ {
		if value[i] != '$' {
			continue
		}
		next := value[i+1]
		if next == '$' {
			i++
			continue
		}
		if next == '{' || next == '_' || next >= 'a' && next <= 'z' || next >= 'A' && next <= 'Z' {
			return true
		}
	}
	return false
}

func validateDeliveryComposeSources(document map[string]any, encoded string, configFileDigests map[string]string) error {
	if hasComposeInterpolation(encoded) {
		return fmt.Errorf("%w: resolve Compose interpolation before freezing delivery; use $$ for container variables", apperrors.ErrInvalidArgument)
	}
	for _, kind := range []string{"configs", "secrets"} {
		entries, _ := document[kind].(map[string]any)
		for _, entry := range entries {
			value, _ := entry.(map[string]any)
			if value["file"] != nil || value["environment"] != nil {
				return fmt.Errorf("%w: Compose file/environment sources must be resolved before delivery", apperrors.ErrInvalidArgument)
			}
		}
	}
	services, _ := document["services"].(map[string]any)
	for _, entry := range services {
		service, _ := entry.(map[string]any)
		if err := validateFrozenComposeEnvironment(service); err != nil {
			return err
		}
		volumes, _ := service["volumes"].([]any)
		for _, volume := range volumes {
			if relativeComposeBind(volume) && !isMaterializedConfigBind(volume, configFileDigests) {
				return fmt.Errorf("%w: Compose bind mounts require absolute host paths", apperrors.ErrInvalidArgument)
			}
		}
	}
	return nil
}

func isMaterializedConfigBind(volume any, configFileDigests map[string]string) bool {
	if len(configFileDigests) == 0 {
		return false
	}
	var source string
	if text, ok := volume.(string); ok {
		src, _, found := strings.Cut(text, ":")
		if !found {
			return false
		}
		source = src
	} else if value, ok := volume.(map[string]any); ok && value["type"] == "bind" {
		source, _ = value["source"].(string)
	} else {
		return false
	}
	source = strings.TrimSpace(source)
	if source == "" || strings.HasPrefix(source, "/") || strings.HasPrefix(source, "~") || strings.ContainsAny(source, "\\\x00") {
		return false
	}
	cleaned := path.Clean(source)
	_, ok := configFileDigests[cleaned]
	return ok
}

func relativeComposeBind(volume any) bool {
	if text, ok := volume.(string); ok {
		source, _, found := strings.Cut(text, ":")
		return found && !strings.HasPrefix(source, "/") && (strings.Contains(source, "/") || strings.HasPrefix(source, ".") || strings.HasPrefix(source, "~"))
	}
	value, _ := volume.(map[string]any)
	if value["type"] != "bind" {
		return false
	}
	source, _ := value["source"].(string)
	return !strings.HasPrefix(source, "/")
}

func validateFrozenComposeEnvironment(service map[string]any) error {
	invalid := func() error {
		return fmt.Errorf("%w: Compose environment must be explicit; only the bundled .env file is supported", apperrors.ErrInvalidArgument)
	}
	switch env := service["environment"].(type) {
	case map[string]any:
		for _, value := range env {
			if value == nil {
				return invalid()
			}
		}
	case []any:
		for _, value := range env {
			text, ok := value.(string)
			if !ok || !strings.Contains(text, "=") {
				return invalid()
			}
		}
	}
	if file, ok := service["env_file"]; ok {
		if text, ok := file.(string); ok && text == ".env" {
			return nil
		}
		files, ok := file.([]any)
		if !ok || len(files) != 1 || files[0] != ".env" {
			return invalid()
		}
	}
	return nil
}
