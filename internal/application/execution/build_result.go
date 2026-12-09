package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
)

func (s *Service) updateExecutionTask(ctx context.Context, task domaindelivery.ExecutionTask) (domaindelivery.ExecutionTask, error) {
	if task.TaskKind == "build" {
		task.Result = buildResultWithProvenance(task)
		if task.Status == "completed" {
			if err := s.validateBuildCompletion(ctx, &task); err != nil {
				task.Status = "failed"
				now := time.Now().UTC()
				task.FinishedAt = &now
				task.Result["executionTaskStatus"] = task.Status
				task.Result["failureReason"] = "invalid_artifact"
				task.Result["error"] = err.Error()
			}
		}
		if domainapp.IsNonOCIOutputKind(buildOutputKind(task)) {
			for _, key := range []string{"image", "artifact", "artifacts", "workspaceArtifacts"} {
				delete(task.Result, key)
			}
			if task.Status != "completed" {
				for _, key := range []string{"artifactKind", "manifestDigest", "packageFiles", "imageDigest"} {
					delete(task.Result, key)
				}
			}
		}
	}
	return s.repo.UpdateExecutionTask(ctx, task)
}

func (s *Service) validateBuildCompletion(ctx context.Context, task *domaindelivery.ExecutionTask) error {
	switch outputKind := buildOutputKind(*task); outputKind {
	case domaindelivery.ArtifactKindOCIImage:
		_, err := BuildArtifactImage(*task)
		return err
	case domaindelivery.ArtifactKindFileArtifact, domaindelivery.ArtifactKindAppPackage:
		return s.validateNonOCIBuildArtifacts(ctx, task, outputKind)
	default:
		return fmt.Errorf("unsupported build output kind %q", outputKind)
	}
}

func buildOutputKind(task domaindelivery.ExecutionTask) string {
	return firstNonEmpty(valueAsString(task.Payload["outputKind"]), domaindelivery.ArtifactKindOCIImage)
}

func ValidateCompletedBuildResult(task domaindelivery.ExecutionTask) error {
	switch outputKind := buildOutputKind(task); outputKind {
	case domaindelivery.ArtifactKindOCIImage:
		_, err := BuildArtifactImage(task)
		return err
	case domaindelivery.ArtifactKindFileArtifact, domaindelivery.ArtifactKindAppPackage:
		_, err := verifiedBuildManifest(task.Result, outputKind)
		return err
	default:
		return fmt.Errorf("unsupported build output kind %q", outputKind)
	}
}

func verifiedBuildManifest(result map[string]any, outputKind string) ([]domaindelivery.BundlePackageFile, error) {
	raw := valueAsString(result["manifestDigest"])
	digest, err := domaindelivery.NormalizeSHA256Digest(raw)
	if err != nil || !strings.HasPrefix(strings.ToLower(raw), "sha256:") {
		return nil, fmt.Errorf("non-OCI build completed without a verified manifest digest")
	}
	files, err := decodeBuildResultList[domaindelivery.BundlePackageFile](result["packageFiles"])
	if err != nil || len(files) == 0 || domaindelivery.ComputeManifestDigest(files) != digest {
		return nil, fmt.Errorf("non-OCI build manifest does not match its package files")
	}
	if outputKind == domaindelivery.ArtifactKindAppPackage {
		for _, file := range files {
			if strings.TrimSpace(file.Platform) == "" || strings.TrimSpace(file.Arch) == "" || strings.TrimSpace(file.AppVersion) == "" {
				return nil, fmt.Errorf("app package file %q requires platform, arch and appVersion", file.Path)
			}
		}
	}
	return files, nil
}

func decodeBuildResultList[T any](raw any) ([]T, error) {
	if items, ok := raw.([]T); ok {
		return items, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var items []T
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil, err
	}
	return items, nil
}

// BuildArtifactImage validates both the runner result and the server-selected
// output repository. Callers still enforce task and bundle ownership.
func BuildArtifactImage(task domaindelivery.ExecutionTask) (string, error) {
	ref, digest := resolveArtifactRef(task.Result, task.Payload), resolveArtifactDigest(task.Result, nil)
	image, err := domaindelivery.ImmutableImageReference(ref, digest)
	if err != nil {
		return "", err
	}
	if expected := valueAsString(task.Payload["image"]); expected != "" {
		selected, err := domaindelivery.ImmutableImageReference(expected, digest)
		if err != nil || selected != image {
			return "", fmt.Errorf("build artifact does not match the selected output repository")
		}
	}
	return image, nil
}

func buildResultWithProvenance(task domaindelivery.ExecutionTask) map[string]any {
	result := maps.Clone(task.Result)
	if result == nil {
		result = map[string]any{}
	}
	for _, key := range []string{"serviceId", "containerName", "buildSourceId", "repositoryId", "repositoryRefs", "repositoryBindings", "resolvedCommit", "refType", "refName", "buildTemplateId", "buildTemplateVersion", "workflowRunId", "workflowNodeId", "buildRecordId"} {
		result[key] = task.Payload[key]
	}
	result["applicationId"] = task.ApplicationID
	result["applicationEnvironmentId"] = task.ApplicationEnvironmentID
	result["executionTaskId"] = task.ID
	result["releaseBundleId"] = task.ReleaseBundleID
	return result
}
