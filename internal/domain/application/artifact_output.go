package application

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	MaxArtifactTotalBytes int64 = 2 << 30 // 2 GiB
	maxArtifactPaths            = 50
	maxArtifactMetaKeys         = 20
	maxRunnerLabelCount         = 32
)

type ArtifactOutputSpec struct {
	OutputPaths          []string          `json:"outputPaths"`
	StorageIntegrationID string            `json:"storageIntegrationId,omitempty"`
	MaxTotalBytes        int64             `json:"maxTotalBytes,omitempty"`
	RequiredMetadataKeys []string          `json:"requiredMetadataKeys,omitempty"`
	SigningSecretRefs    map[string]string `json:"signingSecretRefs,omitempty"`
	RunnerLabels         map[string]string `json:"runnerLabels,omitempty"`
}

func IsNonOCIOutputKind(outputKind string) bool {
	switch strings.TrimSpace(outputKind) {
	case string(sohaapi.BuildSourceOutputKindFileArtifact), string(sohaapi.BuildSourceOutputKindAppPackage):
		return true
	default:
		return false
	}
}

func EffectiveBuildSourceOutputKind(source *BuildSource) string {
	if source == nil {
		return string(sohaapi.BuildSourceOutputKindOciImage)
	}
	return source.EffectiveOutputKind()
}

// ArtifactOutputConfiguration validates and normalizes artifactOutputSpec for
// file_artifact and app_package build sources.
func ArtifactOutputConfiguration(config map[string]any, outputKind string) (ArtifactOutputSpec, error) {
	if !IsNonOCIOutputKind(outputKind) {
		return ArtifactOutputSpec{}, nil
	}
	spec, err := decodeArtifactOutputSpec(config)
	if err != nil {
		return ArtifactOutputSpec{}, err
	}
	if err := normalizeArtifactOutputPaths(&spec); err != nil {
		return ArtifactOutputSpec{}, err
	}
	if err := normalizeArtifactOutputLimits(&spec, outputKind); err != nil {
		return ArtifactOutputSpec{}, err
	}
	if err := normalizeArtifactRunnerLabels(&spec, config); err != nil {
		return ArtifactOutputSpec{}, err
	}
	spec.StorageIntegrationID = strings.TrimSpace(spec.StorageIntegrationID)
	if len(spec.StorageIntegrationID) > 128 {
		return ArtifactOutputSpec{}, fmt.Errorf("%w: storageIntegrationId is too long", apperrors.ErrInvalidArgument)
	}
	return spec, nil
}

func decodeArtifactOutputSpec(config map[string]any) (ArtifactOutputSpec, error) {
	var spec ArtifactOutputSpec
	if len(config) == 0 {
		return spec, nil
	}
	raw, ok := config["artifactOutputSpec"]
	if !ok || raw == nil {
		return spec, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return spec, fmt.Errorf("%w: invalid artifactOutputSpec", apperrors.ErrInvalidArgument)
	}
	if err := json.Unmarshal(encoded, &spec); err != nil {
		return spec, fmt.Errorf("%w: invalid artifactOutputSpec", apperrors.ErrInvalidArgument)
	}
	return spec, nil
}

func normalizeArtifactOutputPaths(spec *ArtifactOutputSpec) error {
	if len(spec.OutputPaths) == 0 || len(spec.OutputPaths) > maxArtifactPaths {
		return fmt.Errorf("%w: artifactOutputSpec.outputPaths must declare 1 to %d relative paths", apperrors.ErrInvalidArgument, maxArtifactPaths)
	}
	cleaned := make([]string, 0, len(spec.OutputPaths))
	for _, raw := range spec.OutputPaths {
		normalized, err := ValidateArtifactPathPattern(raw)
		if err != nil {
			return err
		}
		if !slices.Contains(cleaned, normalized) {
			cleaned = append(cleaned, normalized)
		}
	}
	spec.OutputPaths = cleaned
	return nil
}

func normalizeArtifactOutputLimits(spec *ArtifactOutputSpec, outputKind string) error {
	if spec.MaxTotalBytes == 0 {
		spec.MaxTotalBytes = MaxArtifactTotalBytes
	}
	if spec.MaxTotalBytes < 1 || spec.MaxTotalBytes > MaxArtifactTotalBytes {
		return fmt.Errorf("%w: artifactOutputSpec.maxTotalBytes must be between 1 and %d", apperrors.ErrInvalidArgument, MaxArtifactTotalBytes)
	}
	keys := make([]string, 0, len(spec.RequiredMetadataKeys)+3)
	for _, key := range spec.RequiredMetadataKeys {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" || len(trimmed) > 64 {
			return fmt.Errorf("%w: invalid requiredMetadataKeys entry", apperrors.ErrInvalidArgument)
		}
		if !slices.Contains(keys, trimmed) {
			keys = append(keys, trimmed)
		}
	}
	if outputKind == string(sohaapi.BuildSourceOutputKindAppPackage) {
		for _, required := range []string{"platform", "arch", "appVersion"} {
			if !slices.Contains(keys, required) {
				keys = append(keys, required)
			}
		}
	}
	if len(keys) > maxArtifactMetaKeys {
		return fmt.Errorf("%w: too many requiredMetadataKeys", apperrors.ErrInvalidArgument)
	}
	spec.RequiredMetadataKeys = keys
	return nil
}

func normalizeArtifactRunnerLabels(spec *ArtifactOutputSpec, config map[string]any) error {
	labels := make(map[string]string)
	if raw, ok := config["runnerLabels"]; ok && raw != nil {
		if err := mergeStringLabelMap(labels, raw); err != nil {
			return err
		}
	}
	for k, v := range spec.RunnerLabels {
		if err := putRunnerLabel(labels, k, v); err != nil {
			return err
		}
	}
	if len(labels) > maxRunnerLabelCount {
		return fmt.Errorf("%w: runnerLabels exceeds maximum %d entries", apperrors.ErrInvalidArgument, maxRunnerLabelCount)
	}
	if len(labels) == 0 {
		spec.RunnerLabels = nil
	} else {
		spec.RunnerLabels = labels
	}
	return nil
}

func mergeStringLabelMap(dst map[string]string, raw any) error {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid runnerLabels", apperrors.ErrInvalidArgument)
	}
	var parsed map[string]string
	if err := json.Unmarshal(encoded, &parsed); err != nil {
		return fmt.Errorf("%w: runnerLabels must be a string map", apperrors.ErrInvalidArgument)
	}
	for k, v := range parsed {
		if err := putRunnerLabel(dst, k, v); err != nil {
			return err
		}
	}
	return nil
}

func putRunnerLabel(dst map[string]string, key, value string) error {
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)
	if key == "" || value == "" || len(key) > 64 || len(value) > 128 ||
		strings.IndexFunc(key, unicode.IsControl) >= 0 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return fmt.Errorf("%w: invalid runner label %q", apperrors.ErrInvalidArgument, key)
	}
	dst[key] = value
	return nil
}

// ValidateArtifactPathPattern verifies a workspace-relative path or glob pattern
// cannot traverse outside the workspace root.
func ValidateArtifactPathPattern(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 256 || !utf8.ValidString(trimmed) || path.IsAbs(trimmed) ||
		strings.ContainsRune(trimmed, '\\') || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 ||
		(len(trimmed) >= 2 && trimmed[1] == ':') ||
		slices.Contains(strings.Split(trimmed, "/"), "..") {
		return "", fmt.Errorf("%w: invalid artifact output path %q", apperrors.ErrInvalidArgument, raw)
	}
	clean := path.Clean(trimmed)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("%w: artifact output path must remain inside workspace: %q", apperrors.ErrInvalidArgument, raw)
	}
	if _, err := path.Match(clean, "sample"); err != nil {
		return "", fmt.Errorf("%w: invalid artifact output path pattern %q", apperrors.ErrInvalidArgument, raw)
	}
	return clean, nil
}
