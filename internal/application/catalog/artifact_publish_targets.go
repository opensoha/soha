package catalog

import (
	"fmt"
	"strings"

	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func validateArtifactPublishTargets(targets []domaincatalog.ReleaseTargetInput) error {
	for i := range targets {
		target := &targets[i]
		config := target.ArtifactPublish
		if config == nil && strings.TrimSpace(target.ExecutorKind) != "artifact_publish" && strings.TrimSpace(target.TargetKind) != "artifact_channel" {
			continue
		}
		if config == nil || target.Docker != nil || target.Helm != nil ||
			target.ExecutorKind != "artifact_publish" || target.TargetKind != "artifact_channel" ||
			target.ClusterID != "" || target.Namespace != "" {
			return fmt.Errorf("%w: artifact channel targets require artifactPublish and no Docker, Helm, or Kubernetes fields", apperrors.ErrInvalidArgument)
		}
		if err := domaindelivery.ValidateArtifactPublishConfiguration(config); err != nil {
			return err
		}
		target.WorkloadKind = firstNonEmpty(target.WorkloadKind, "ArtifactChannel")
		target.WorkloadName = firstNonEmpty(target.WorkloadName, config.ChannelKey, string(config.ChannelKind))
	}
	return nil
}
