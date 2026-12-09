package build

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func validateBuildOutputSource(source *domainapp.BuildSource) error {
	if !domainapp.IsNonOCIOutputKind(domainapp.EffectiveBuildSourceOutputKind(source)) {
		return nil
	}
	if configString(source, "providerKind") == "k8s_job_runner" {
		return fmt.Errorf("%w: k8s_job_runner only supports OCI images", apperrors.ErrInvalidArgument)
	}
	switch source.Type {
	case domainapp.BuildSourceTypeBuildpacks, domainapp.BuildSourceTypeExternalPipeline:
		return fmt.Errorf("%w: build source %s only supports OCI images", apperrors.ErrInvalidArgument, source.Type)
	default:
		return nil
	}
}

func setBuildOutputMetadata(source *domainapp.BuildSource, metadata map[string]any, ref string) error {
	outputKind := domainapp.EffectiveBuildSourceOutputKind(source)
	if !domainapp.IsNonOCIOutputKind(outputKind) {
		metadata["image"], metadata["imageDigest"] = ref, "pending"
		metadata["artifacts"] = []map[string]any{{"kind": "image", "ref": ref, "status": "planned"}}
		return nil
	}
	spec, err := domainapp.ArtifactOutputConfiguration(source.Config, outputKind)
	if err != nil {
		return err
	}
	metadata["outputKind"], metadata["artifactOutputSpec"], metadata["artifactRef"] = outputKind, spec, ref
	metadata["artifactUploadPlan"] = map[string]any{
		"outputKind": outputKind, "outputPaths": spec.OutputPaths, "storageIntegrationId": spec.StorageIntegrationID,
		"maxTotalBytes": spec.MaxTotalBytes, "requiredMetadataKeys": spec.RequiredMetadataKeys,
	}
	metadata["artifacts"] = []map[string]any{{"kind": outputKind, "ref": ref, "status": "planned"}}
	if len(spec.RunnerLabels) > 0 {
		metadata["requiredRunnerLabels"] = spec.RunnerLabels
	}
	if len(spec.SigningSecretRefs) == 0 {
		return nil
	}
	refs, err := readBuildSecretRefs(metadata)
	if err != nil {
		return err
	}
	if refs == nil {
		refs = make(map[string]string, len(spec.SigningSecretRefs))
	}
	maps.Copy(refs, spec.SigningSecretRefs)
	metadata["secretRefs"] = refs
	metadata["signingSecretAliases"] = slices.Sorted(maps.Keys(spec.SigningSecretRefs))
	metadata["requireTrustedRunner"] = true
	return nil
}

func metadataRunnerLabels(metadata map[string]any) (map[string]string, error) {
	raw := metadata["requiredRunnerLabels"]
	if raw == nil {
		return nil, nil
	}
	if labels, ok := raw.(map[string]string); ok {
		return labels, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var labels map[string]string
	if err := json.Unmarshal(encoded, &labels); err != nil {
		return nil, fmt.Errorf("%w: invalid required runner labels", apperrors.ErrInvalidArgument)
	}
	return labels, nil
}

func configuredArtifactBuildCommands(source *domainapp.BuildSource) ([]string, error) {
	var commands []string
	switch raw := source.Config["buildCommands"].(type) {
	case []string:
		commands = slices.Clone(raw)
	case []any:
		for _, item := range raw {
			command, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("%w: buildCommands must contain strings", apperrors.ErrInvalidArgument)
			}
			commands = append(commands, command)
		}
	}
	commands = slices.DeleteFunc(commands, func(command string) bool { return strings.TrimSpace(command) == "" })
	if len(commands) == 0 {
		return nil, fmt.Errorf("%w: buildCommands are required for non-OCI build sources", apperrors.ErrInvalidArgument)
	}
	return commands, nil
}

func defaultBuildJobImage(source *domainapp.BuildSource) string {
	if domainapp.IsNonOCIOutputKind(domainapp.EffectiveBuildSourceOutputKind(source)) {
		return "alpine:3.20"
	}
	return "gcr.io/kaniko-project/executor:v1.23.2-debug"
}
