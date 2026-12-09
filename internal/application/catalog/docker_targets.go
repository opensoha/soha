package catalog

import (
	"fmt"
	"strings"

	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func validateDockerTargets(targets []domaincatalog.ReleaseTargetInput) error {
	for _, target := range targets {
		if target.Docker == nil && target.ExecutorKind != "docker_compose" {
			continue
		}
		if err := validateDockerTarget(target); err != nil {
			return err
		}
	}
	return nil
}

func validateDockerTarget(target domaincatalog.ReleaseTargetInput) error {
	config := target.Docker
	if config == nil || target.Helm != nil || target.TargetKind != "host_service" || target.ExecutorKind != "docker_compose" || target.ClusterID != "" || target.Namespace != "" || target.WorkloadKind != "DockerProject" || target.WorkloadName != config.ProjectID || strings.TrimSpace(config.HostID) == "" || strings.TrimSpace(config.ProjectID) == "" || len(config.ImageMappings) == 0 || len(config.ImageMappings) > 100 {
		return fmt.Errorf("%w: Docker target requires host/project identities, image mappings and no Kubernetes fields", apperrors.ErrInvalidArgument)
	}
	for name, container := range config.ImageMappings {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(container) == "" {
			return apperrors.ErrInvalidArgument
		}
	}
	if len(config.ConfigFileMounts) > 0 {
		mounts, err := domaindelivery.ValidateDockerConfigFileMounts(config.ConfigFileMounts)
		if err != nil {
			return err
		}
		config.ConfigFileMounts = mounts
	}
	return nil
}
