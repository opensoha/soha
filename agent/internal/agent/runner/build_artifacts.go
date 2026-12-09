package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"mime"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

type buildArtifactUploadPlan struct {
	OutputPaths          []string `json:"outputPaths"`
	StorageIntegrationID string   `json:"storageIntegrationId"`
	MaxTotalBytes        int64    `json:"maxTotalBytes"`
	RequiredMetadataKeys []string `json:"requiredMetadataKeys"`
}

func nonOCIBuildOutputKind(task ExecutionTask) string {
	kind := stringMapValue(task.Payload, "outputKind")
	if task.TaskKind == "build" && (kind == "file_artifact" || kind == "app_package") {
		return kind
	}
	return ""
}

func parseBuildArtifactUploadPlan(task ExecutionTask, outputKind string) (buildArtifactUploadPlan, error) {
	var plan buildArtifactUploadPlan
	encoded, err := json.Marshal(task.Payload["artifactUploadPlan"])
	if err != nil {
		return plan, fmt.Errorf("encode artifact upload plan: %w", err)
	}
	if err := json.Unmarshal(encoded, &plan); err != nil {
		return plan, fmt.Errorf("decode artifact upload plan: %w", err)
	}
	if len(plan.OutputPaths) == 0 || len(plan.OutputPaths) > 50 {
		return plan, errors.New("artifact upload plan must declare 1 to 50 output paths")
	}
	if plan.MaxTotalBytes == 0 {
		plan.MaxTotalBytes = maxArtifactUploadBytes
	}
	if plan.MaxTotalBytes < 1 || plan.MaxTotalBytes > maxArtifactUploadBytes {
		return plan, errors.New("artifact upload plan has an invalid maxTotalBytes")
	}
	if outputKind == "app_package" {
		plan.RequiredMetadataKeys = append(plan.RequiredMetadataKeys, "platform", "arch", "appVersion")
	}
	return plan, nil
}

func (r *Runner) uploadWorkspaceBuildArtifacts(ctx context.Context, task ExecutionTask, workspacePath, outputKind string) ([]map[string]any, error) {
	plan, err := parseBuildArtifactUploadPlan(task, outputKind)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(workspacePath)
	if err != nil {
		return nil, fmt.Errorf("open artifact workspace: %w", err)
	}
	defer func() { _ = root.Close() }()

	paths, err := resolveBuildArtifactPaths(root, plan.OutputPaths)
	if err != nil {
		return nil, err
	}
	metadata, err := readBuildArtifactMetadata(root)
	if err != nil {
		return nil, err
	}
	artifacts := make([]map[string]any, 0, len(paths))
	remaining := plan.MaxTotalBytes
	for _, relative := range paths {
		artifact, size, err := r.uploadWorkspaceBuildFile(ctx, task, root, relative, remaining, plan, metadata)
		if err != nil {
			return nil, fmt.Errorf("upload build artifact %q: %w", relative, err)
		}
		artifacts = append(artifacts, artifact)
		remaining -= size
	}
	return artifacts, nil
}

func (r *Runner) uploadWorkspaceBuildFile(ctx context.Context, task ExecutionTask, root *os.Root, relative string, remaining int64, plan buildArtifactUploadPlan, metadata buildArtifactMetadata) (map[string]any, int64, error) {
	info, err := root.Lstat(relative)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > remaining {
		return nil, 0, errors.New("artifact must be a non-empty regular file within the build upload limit")
	}
	fileMetadata := inferBuildArtifactMetadata(relative, stringMapValue(task.Payload, "imageTag"))
	maps.Copy(fileMetadata, metadata.defaults)
	maps.Copy(fileMetadata, metadata.files[relative])
	for _, key := range plan.RequiredMetadataKeys {
		if strings.TrimSpace(fileMetadata[key]) == "" {
			return nil, 0, fmt.Errorf("missing required artifact metadata %q", key)
		}
	}
	contentType := firstNonEmpty(mime.TypeByExtension(path.Ext(relative)), "application/octet-stream")
	ticket, err := uploadBuildArtifactWithTicket(ctx, r.apiClient(), task, root, relative, contentType, plan.StorageIntegrationID, fileMetadata)
	if err != nil {
		return nil, 0, err
	}
	if ticket.SizeBytes != info.Size() {
		return nil, 0, errors.New("artifact file size changed during upload")
	}
	return map[string]any{
		"kind": "package_file", "path": relative, "uploadTicketId": ticket.ID, "artifactId": ticket.ArtifactID,
		"sha256": ticket.Sha256, "sizeBytes": ticket.SizeBytes, "contentType": contentType,
		"platform": fileMetadata["platform"], "arch": fileMetadata["arch"], "appVersion": fileMetadata["appVersion"],
		"metadata": fileMetadata,
	}, ticket.SizeBytes, nil
}

func resolveBuildArtifactPaths(root *os.Root, patterns []string) ([]string, error) {
	matches := map[string]struct{}{}
	for _, raw := range patterns {
		pattern, err := cleanUploadPath(strings.TrimSpace(raw))
		if err != nil || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("invalid artifact output pattern %q", raw)
		}
		if _, err := path.Match(pattern, ""); err != nil {
			return nil, fmt.Errorf("invalid artifact output pattern %q: %w", raw, err)
		}
		if err := matchWorkspaceArtifactPattern(root, ".", strings.Split(pattern, "/"), matches); err != nil {
			return nil, err
		}
	}
	if len(matches) == 0 {
		return nil, errors.New("no build artifact files matched artifactUploadPlan.outputPaths")
	}
	return slices.Sorted(maps.Keys(matches)), nil
}

func matchWorkspaceArtifactPattern(root *os.Root, dir string, segments []string, matches map[string]struct{}) error {
	pattern := segments[0]
	wildcard := strings.ContainsAny(pattern, "*?[")
	names := []string{pattern}
	if wildcard {
		entries, err := fs.ReadDir(root.FS(), dir)
		if err != nil {
			return fmt.Errorf("list artifact directory %q: %w", dir, err)
		}
		names = names[:0]
		for _, entry := range entries {
			if matched, _ := path.Match(pattern, entry.Name()); matched {
				names = append(names, entry.Name())
			}
		}
	}
	for _, name := range names {
		if err := matchWorkspaceArtifactEntry(root, path.Join(dir, name), segments[1:], wildcard, matches); err != nil {
			return err
		}
	}
	return nil
}

func matchWorkspaceArtifactEntry(root *os.Root, relative string, remaining []string, wildcard bool, matches map[string]struct{}) error {
	clean, err := cleanUploadPath(relative)
	if err != nil || clean != relative || strings.TrimSpace(relative) != relative {
		return fmt.Errorf("invalid artifact path %q", relative)
	}
	info, err := root.Lstat(relative)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat build artifact %q: %w", relative, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("build artifact path %q contains a symbolic link", relative)
	}
	if len(remaining) != 0 {
		if info.IsDir() {
			return matchWorkspaceArtifactPattern(root, relative, remaining, matches)
		}
		if wildcard && info.Mode().IsRegular() {
			return nil
		}
		return fmt.Errorf("build artifact path %q must be a directory", relative)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("build artifact %q must be a regular file", relative)
	}
	matches[relative] = struct{}{}
	return nil
}

type buildArtifactMetadata struct {
	defaults map[string]string
	files    map[string]map[string]string
}

func readBuildArtifactMetadata(root *os.Root) (buildArtifactMetadata, error) {
	const maxMetadataBytes = 1 << 20
	var result buildArtifactMetadata
	file, _, err := openArtifactUploadFile(".soha-artifact-meta.json", root, maxMetadataBytes)
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("open build artifact metadata: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxMetadataBytes+1))
	if err != nil || len(data) > maxMetadataBytes {
		return result, errors.New("could not read build artifact metadata within its size limit")
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("decode build artifact metadata: %w", err)
	}
	return result, nil
}

func (m *buildArtifactMetadata) UnmarshalJSON(data []byte) error {
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(data, &entries); err != nil {
		return err
	}
	m.defaults, m.files = map[string]string{}, map[string]map[string]string{}
	if raw, ok := entries["files"]; ok {
		if err := json.Unmarshal(raw, &m.files); err != nil {
			return err
		}
		if m.files == nil {
			m.files = map[string]map[string]string{}
		}
	}
	for key, raw := range entries {
		if key == "files" {
			continue
		}
		var value string
		if len(raw) != 0 && raw[0] == '"' && json.Unmarshal(raw, &value) == nil {
			m.defaults[key] = strings.TrimSpace(value)
			continue
		}
		var fields map[string]string
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
		m.files[key] = fields
	}
	return nil
}

var artifactVersionPattern = regexp.MustCompile(`(?i)(?:^|[-_])v?([0-9]+\.[0-9]+(?:\.[0-9]+)*)(?:[-_.]|$)`)

func inferBuildArtifactMetadata(relative, imageTag string) map[string]string {
	name := strings.ToLower(path.Base(relative))
	metadata := map[string]string{}
	for _, token := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' || r == '.' }) {
		switch token {
		case "mac", "macos", "osx", "darwin":
			metadata["platform"] = "darwin"
		case "win", "windows":
			metadata["platform"] = "windows"
		case "linux", "android", "ios":
			metadata["platform"] = token
		case "amd64", "x64", "aarch64", "arm64":
			metadata["arch"] = normalizeRunnerArchitecture(token)
		case "x86", "386":
			metadata["arch"] = "386"
		case "arm", "universal":
			metadata["arch"] = token
		}
	}
	if strings.Contains(name, "x86_64") {
		metadata["arch"] = "amd64"
	}
	if metadata["platform"] == "" {
		metadata["platform"] = map[string]string{".dmg": "darwin", ".pkg": "darwin", ".apk": "android", ".aab": "android", ".ipa": "ios", ".exe": "windows", ".msi": "windows"}[path.Ext(name)]
	}
	metadata["appVersion"] = strings.TrimSpace(imageTag)
	if version := artifactVersionPattern.FindStringSubmatch(path.Base(relative)); len(version) > 1 {
		metadata["appVersion"] = version[1]
	}
	return metadata
}
