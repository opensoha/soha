package runner

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxDeliveryConfigFiles      = 32
	maxDeliveryConfigFileBytes  = 256 << 10
	maxDeliveryConfigTotalBytes = 1 << 20
)

var deliveryConfigFileModePattern = regexp.MustCompile(`^0?[4-7][0-7]{2}$`)

type deliveryMaterializedConfigFile struct {
	TargetRelativePath string `json:"targetRelativePath"`
	SHA256             string `json:"sha256"`
	Mode               string `json:"mode,omitempty"`
	ContentBase64      string `json:"contentBase64"`
}

// Validation uses a private temporary directory, so a preflight cannot replace
// the live project's Compose or .env files before approval.
func (r *Runner) validateDeliveryCompose(ctx context.Context, operation DockerOperation) ([]string, error) {
	if err := validateBoundProjectNamespace(ctx, operation); err != nil {
		return nil, err
	}
	payload, err := decodeDockerComposePayload(operation.Payload)
	if err != nil {
		return nil, err
	}
	payload.ComposeContent, err = boundComposeContent(operation, payload.ComposeContent)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "soha-compose-preflight-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(payload.ComposeContent), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(payload.EnvContent), 0o600); err != nil {
		return nil, err
	}
	configLogs, err := materializeDeliveryConfigFiles(dir, operation.Payload)
	if err != nil {
		return configLogs, err
	}
	logs, err := runCommand(ctx, dir, "docker", "info", "--format", "{{.ServerVersion}}")
	logs = append(configLogs, logs...)
	if err != nil {
		return logs, fmt.Errorf("docker preflight requires a reachable daemon: %w", err)
	}
	output, err := runComposeOperation(ctx, dir, operation, composeArgsForAction("validate"))
	return append(logs, output...), err
}

func materializeDeliveryConfigFiles(dir string, payload map[string]any) ([]string, error) {
	var envelope struct {
		Mounts  []json.RawMessage                `json:"configFileMounts"`
		Digests map[string]string                `json:"configFileDigests"`
		Files   []deliveryMaterializedConfigFile `json:"configFiles"`
	}
	raw, err := json.Marshal(map[string]any{
		"configFileMounts":  payload["configFileMounts"],
		"configFileDigests": payload["configFileDigests"],
		"configFiles":       payload["configFiles"],
	})
	if err != nil || json.Unmarshal(raw, &envelope) != nil {
		return nil, fmt.Errorf("invalid docker compose config file payload")
	}
	if len(envelope.Mounts) == 0 && len(envelope.Digests) == 0 && len(envelope.Files) == 0 {
		return nil, nil
	}
	if len(envelope.Files) == 0 {
		return nil, fmt.Errorf("docker compose configFileMounts require materialized configFiles")
	}
	if len(envelope.Files) > maxDeliveryConfigFiles {
		return nil, fmt.Errorf("docker compose configFiles exceed %d entries", maxDeliveryConfigFiles)
	}
	if len(envelope.Digests) == 0 {
		return nil, fmt.Errorf("docker compose configFileMounts require configFileDigests")
	}
	if len(envelope.Digests) != len(envelope.Files) {
		return nil, fmt.Errorf("docker compose configFiles count does not match configFileDigests")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve compose workspace: %w", err)
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, fmt.Errorf("resolve compose workspace symlinks: %w", err)
	}
	type preparedConfigFile struct {
		rel        string
		targetPath string
		content    []byte
		mode       os.FileMode
		actual     string
	}
	seen := make(map[string]struct{}, len(envelope.Files))
	prepared := make([]preparedConfigFile, 0, len(envelope.Files))
	total := 0
	for _, file := range envelope.Files {
		rel, err := cleanDeliveryConfigPath(file.TargetRelativePath)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[rel]; dup {
			return nil, fmt.Errorf("duplicate docker compose config file %q", rel)
		}
		seen[rel] = struct{}{}
		normalizedDigest, err := normalizeDeliveryConfigSHA256(file.SHA256)
		if err != nil {
			return nil, fmt.Errorf("invalid sha256 for docker compose config file %q", rel)
		}
		expected, ok := envelope.Digests[rel]
		if !ok || !strings.EqualFold(expected, normalizedDigest) {
			return nil, fmt.Errorf("docker compose config file %q digest does not match frozen digest", rel)
		}
		content, err := base64.StdEncoding.DecodeString(file.ContentBase64)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 content for docker compose config file %q", rel)
		}
		if len(content) > maxDeliveryConfigFileBytes {
			return nil, fmt.Errorf("docker compose config file %q exceeds %d bytes", rel, maxDeliveryConfigFileBytes)
		}
		total += len(content)
		if total > maxDeliveryConfigTotalBytes {
			return nil, fmt.Errorf("docker compose config files exceed %d bytes", maxDeliveryConfigTotalBytes)
		}
		sum := sha256.Sum256(content)
		actual := "sha256:" + hex.EncodeToString(sum[:])
		if !strings.EqualFold(actual, normalizedDigest) {
			return nil, fmt.Errorf("docker compose config file %q failed SHA-256 verification", rel)
		}
		mode, err := parseDeliveryConfigMode(file.Mode)
		if err != nil {
			return nil, fmt.Errorf("invalid mode for docker compose config file %q: %w", rel, err)
		}
		targetPath, err := resolveSafeConfigTarget(realDir, rel)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, preparedConfigFile{rel: rel, targetPath: targetPath, content: content, mode: mode, actual: actual})
	}
	logs := make([]string, 0, len(prepared))
	writtenPaths := make([]string, 0, len(prepared))
	cleanupWritten := func() {
		for _, p := range writtenPaths {
			_ = os.Remove(p)
		}
	}
	for _, file := range prepared {
		// #nosec G301 -- The Docker daemon can run as a different user and must traverse the source path; each file retains its requested mode.
		if err := os.MkdirAll(filepath.Dir(file.targetPath), 0o755); err != nil {
			cleanupWritten()
			return logs, fmt.Errorf("create parent directory for config file %q: %w", file.rel, err)
		}
		// Re-check resolved parent after MkdirAll to ensure no symlink escaped workspace root.
		realParent, err := filepath.EvalSymlinks(filepath.Dir(file.targetPath))
		if err != nil || (realParent != realDir && !strings.HasPrefix(realParent, realDir+string(filepath.Separator))) {
			cleanupWritten()
			return logs, fmt.Errorf("docker compose config file %q escapes workspace root", file.rel)
		}
		finalPath := filepath.Join(realParent, filepath.Base(file.targetPath))
		if err := writeAtomicConfigFile(finalPath, file.content, file.mode); err != nil {
			cleanupWritten()
			return logs, fmt.Errorf("write docker compose config file %q: %w", file.rel, err)
		}
		writtenPaths = append(writtenPaths, finalPath)
		logs = append(logs, fmt.Sprintf("materialized config file %s (%s)", file.rel, file.actual))
	}
	return logs, nil
}

func cleanDeliveryConfigPath(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, "\\\x00:") {
		return "", fmt.Errorf("invalid docker compose config file path %q", raw)
	}
	cleaned := path.Clean(value)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return "", fmt.Errorf("docker compose config file path %q escapes workspace root", raw)
	}
	cleanedLower := strings.ToLower(cleaned)
	base := path.Base(cleanedLower)
	switch cleanedLower {
	case "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml",
		"compose.override.yaml", "compose.override.yml", "docker-compose.override.yaml", "docker-compose.override.yml", ".env":
		return "", fmt.Errorf("docker compose config file path %q cannot overwrite protected compose files", cleaned)
	}
	if strings.HasPrefix(cleanedLower, ".soha") || base == ".env" {
		return "", fmt.Errorf("docker compose config file path %q targets a protected path", cleaned)
	}
	return cleaned, nil
}

func normalizeDeliveryConfigSHA256(value string) (string, error) {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	trimmed = strings.TrimPrefix(trimmed, "sha256:")
	if len(trimmed) != 64 {
		return "", fmt.Errorf("expected 64 hex chars")
	}
	if _, err := hex.DecodeString(trimmed); err != nil {
		return "", err
	}
	return "sha256:" + trimmed, nil
}

func parseDeliveryConfigMode(value string) (os.FileMode, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0o600, nil
	}
	if !deliveryConfigFileModePattern.MatchString(trimmed) {
		return 0, fmt.Errorf("mode must be octal between 0400 and 0777")
	}
	parsed, err := strconv.ParseUint(trimmed, 8, 32)
	if err != nil {
		return 0, err
	}
	mode := os.FileMode(parsed)
	if mode < 0o400 || mode > 0o755 {
		return 0, fmt.Errorf("mode must be between 0400 and 0755")
	}
	return mode, nil
}

func resolveSafeConfigTarget(realDir, rel string) (string, error) {
	target := filepath.Join(realDir, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, realDir+string(filepath.Separator)) {
		return "", fmt.Errorf("docker compose config file %q escapes workspace root", rel)
	}
	// Check existing target/ancestors are not symlinks escaping workspace root.
	cursor := target
	for {
		if info, err := os.Lstat(cursor); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				resolved, rErr := filepath.EvalSymlinks(cursor)
				if rErr != nil || (resolved != realDir && !strings.HasPrefix(resolved, realDir+string(filepath.Separator))) {
					return "", fmt.Errorf("docker compose config file %q traverses an external symlink", rel)
				}
			}
			break
		}
		parent := filepath.Dir(cursor)
		if parent == cursor || parent == realDir || !strings.HasPrefix(parent, realDir+string(filepath.Separator)) {
			break
		}
		cursor = parent
	}
	if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("docker compose config file %q cannot overwrite a symlink", rel)
	}
	return target, nil
}

func writeAtomicConfigFile(targetPath string, content []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(targetPath), ".soha-cfg-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}
