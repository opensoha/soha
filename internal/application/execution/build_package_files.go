package execution

import (
	"context"
	"fmt"
	"maps"
	"path"
	"strings"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
)

type buildUploadTicketLister interface {
	ListUploadTicketsByTask(context.Context, string, int) ([]domaindelivery.ArtifactUploadTicket, error)
}

type reportedBuildFile struct {
	domaindelivery.BundlePackageFile
	RelativePath string `json:"relativePath"`
	Digest       string `json:"digest"`
}

func (s *Service) validateNonOCIBuildArtifacts(ctx context.Context, task *domaindelivery.ExecutionTask, outputKind string) error {
	spec, err := artifactUploadSpec(*task, outputKind)
	if err != nil {
		return err
	}
	lister, ok := s.uploadTickets.(buildUploadTicketLister)
	if !ok {
		return fmt.Errorf("build artifact upload verification is unavailable")
	}
	attempt := maxInt(task.AttemptCount, 1)
	tickets, err := lister.ListUploadTicketsByTask(ctx, task.ID, attempt)
	if err != nil {
		return fmt.Errorf("list build artifact upload tickets: %w", err)
	}
	files, err := verifyReportedBuildFiles(task.Result, indexBuildUploadTickets(tickets, *task, attempt, spec.StorageIntegrationID), spec)
	if err != nil {
		return err
	}
	digest := domaindelivery.ComputeManifestDigest(files)
	task.Result["artifactKind"] = outputKind
	task.Result["manifestDigest"] = digest
	task.Result["packageFiles"] = files
	task.Result["imageDigest"] = digest
	return nil
}

func artifactUploadSpec(task domaindelivery.ExecutionTask, outputKind string) (domainapp.ArtifactOutputSpec, error) {
	return domainapp.ArtifactOutputConfiguration(map[string]any{"artifactOutputSpec": task.Payload["artifactUploadPlan"]}, outputKind)
}

func matchesArtifactOutputPath(patterns []string, relative string) bool {
	for _, pattern := range patterns {
		if match, _ := path.Match(pattern, relative); match {
			return true
		}
	}
	return false
}

func indexBuildUploadTickets(tickets []domaindelivery.ArtifactUploadTicket, task domaindelivery.ExecutionTask, attempt int, integrationID string) map[string][]domaindelivery.ArtifactUploadTicket {
	indexed := make(map[string][]domaindelivery.ArtifactUploadTicket)
	for _, ticket := range tickets {
		if ticket.ExecutionTaskID != task.ID || ticket.ExecutionAttempt != attempt || ticket.ReleaseBundleID != task.ReleaseBundleID ||
			ticket.Status != domaindelivery.UploadTicketStatusCompleted || ticket.StorageKey == "" || ticket.SHA256 == "" ||
			ticket.ArtifactID == "" || ticket.SizeBytes <= 0 || (integrationID != "" && ticket.StorageIntegrationID != integrationID) {
			continue
		}
		switch ticket.ArtifactKind {
		case "package_file", "build_artifact", "workspace_file":
			indexed[ticket.RelativePath] = append(indexed[ticket.RelativePath], ticket)
		}
	}
	return indexed
}

func verifyReportedBuildFiles(result map[string]any, tickets map[string][]domaindelivery.ArtifactUploadTicket, spec domainapp.ArtifactOutputSpec) ([]domaindelivery.BundlePackageFile, error) {
	var canonical []domaindelivery.BundlePackageFile
	seen := map[string]domaindelivery.BundlePackageFile{}
	var size int64
	for _, key := range []string{"packageFiles", "artifacts", "workspaceArtifacts"} {
		report, err := decodeBuildResultList[reportedBuildFile](result[key])
		if err != nil {
			return nil, fmt.Errorf("invalid build artifact list %q: %w", key, err)
		}
		for _, reported := range report {
			file, err := verifyReportedBuildFile(reported, tickets, spec)
			if err != nil {
				return nil, err
			}
			if previous, exists := seen[file.Path]; exists {
				if previous.ArtifactID != file.ArtifactID {
					return nil, fmt.Errorf("conflicting uploads for build artifact %q", file.Path)
				}
				continue
			}
			if file.SizeBytes > spec.MaxTotalBytes-size {
				return nil, fmt.Errorf("build artifacts exceed maxTotalBytes")
			}
			size += file.SizeBytes
			seen[file.Path] = file
			canonical = append(canonical, file)
		}
	}
	if len(canonical) == 0 {
		return nil, fmt.Errorf("build completion requires at least one reported, verified package file")
	}
	return canonical, nil
}

func verifyReportedBuildFile(reported reportedBuildFile, tickets map[string][]domaindelivery.ArtifactUploadTicket, spec domainapp.ArtifactOutputSpec) (domaindelivery.BundlePackageFile, error) {
	relative := reported.Path
	if relative == "" {
		relative = reported.RelativePath
	}
	clean, err := validateUploadRelativePath(relative)
	if err != nil || clean != relative || strings.TrimSpace(relative) != relative ||
		(reported.RelativePath != "" && reported.RelativePath != relative) || !matchesArtifactOutputPath(spec.OutputPaths, clean) {
		return domaindelivery.BundlePackageFile{}, fmt.Errorf("undeclared or invalid build artifact path %q", relative)
	}
	digest, err := domaindelivery.NormalizeSHA256Digest(reported.SHA256)
	if err == nil && reported.Digest != "" {
		alternate, digestErr := domaindelivery.NormalizeSHA256Digest(reported.Digest)
		if digestErr != nil || alternate != digest {
			return domaindelivery.BundlePackageFile{}, fmt.Errorf("conflicting build artifact digests for %q", relative)
		}
	}
	if err != nil {
		return domaindelivery.BundlePackageFile{}, fmt.Errorf("invalid build artifact sha256 for %q", relative)
	}
	for _, ticket := range tickets[relative] {
		storedDigest, err := domaindelivery.NormalizeSHA256Digest(ticket.SHA256)
		if err == nil && storedDigest == digest && ticket.SizeBytes == reported.SizeBytes {
			return canonicalPackageFile(reported, ticket, storedDigest, spec.RequiredMetadataKeys)
		}
	}
	return domaindelivery.BundlePackageFile{}, fmt.Errorf("no completed upload matches the reported build artifact %q", relative)
}

func canonicalPackageFile(reported reportedBuildFile, ticket domaindelivery.ArtifactUploadTicket, digest string, required []string) (domaindelivery.BundlePackageFile, error) {
	metadata := make(map[string]any)
	maps.Copy(metadata, reported.Metadata)
	for key, value := range map[string]string{"platform": reported.Platform, "arch": reported.Arch, "appVersion": reported.AppVersion} {
		if strings.TrimSpace(value) != "" {
			metadata[key] = strings.TrimSpace(value)
		}
	}
	for key, value := range ticket.FileMetadata {
		if strings.TrimSpace(value) != "" {
			metadata[key] = strings.TrimSpace(value)
		}
	}
	delete(metadata, "downloadUrl")
	metadata["storageIntegrationId"] = ticket.StorageIntegrationID
	for _, key := range required {
		if buildFileMetadataString(metadata, key) == "" {
			return domaindelivery.BundlePackageFile{}, fmt.Errorf("build artifact %q requires metadata %q", ticket.RelativePath, key)
		}
	}
	return domaindelivery.BundlePackageFile{
		ArtifactID: ticket.ArtifactID, Path: ticket.RelativePath, SHA256: digest, SizeBytes: ticket.SizeBytes,
		StorageKey: ticket.StorageKey, ContentType: ticket.ContentType, Metadata: metadata,
		Platform: buildFileMetadataString(metadata, "platform"), Arch: buildFileMetadataString(metadata, "arch"), AppVersion: buildFileMetadataString(metadata, "appVersion"),
	}, nil
}

func buildFileMetadataString(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	return strings.TrimSpace(value)
}

func applyPackageBuildResult(bundle *domaindelivery.ReleaseBundle, task domaindelivery.ExecutionTask, outputKind string) {
	bundle.ArtifactKind = outputKind
	switch strings.TrimSpace(task.Status) {
	case "completed":
		files, err := verifiedBuildManifest(task.Result, outputKind)
		if err != nil {
			bundle.Status = "failed"
			return
		}
		digest := domaindelivery.ComputeManifestDigest(files)
		bundle.ManifestDigest, bundle.ArtifactDigest, bundle.PackageFiles = digest, digest, files
		bundle.Status = "ready"
	case "failed", "canceled", "callback_timeout":
		bundle.Status = "failed"
	default:
		bundle.Status = "building"
	}
}

func buildRunnerLabels(raw any) map[string]string {
	switch labels := raw.(type) {
	case map[string]string:
		return maps.Clone(labels)
	case map[string]any:
		result := make(map[string]string, len(labels))
		for key, rawValue := range labels {
			if value, ok := rawValue.(string); ok {
				result[key] = value
			}
		}
		return result
	default:
		return nil
	}
}
