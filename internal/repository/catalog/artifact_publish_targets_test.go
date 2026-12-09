package catalog

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	"github.com/stretchr/testify/require"
)

func TestReleaseTargetArtifactPublishConfigurationRoundTrip(t *testing.T) {
	repo, mock := newCatalogRepository(t)
	now := time.Now().UTC()
	target := domaincatalog.ReleaseTargetInput{
		ID: "target", TargetKind: "artifact_channel", ExecutorKind: "artifact_publish",
		WorkloadKind: "ArtifactChannel", WorkloadName: "downloads", Enabled: true, Metadata: map[string]any{},
	}
	columns := []string{
		"id", "application_environment_id", "cluster_id", "namespace", "target_kind", "executor_kind", "group_key", "wave_key", "region_key", "config_ref",
		"workload_kind", "workload_name", "container_name", "metadata", "enabled", "created_at", "updated_at", "helm_configuration", "docker_configuration", "artifact_publish_config", "vm_config",
	}

	for _, channel := range []string{"downloads", "updates"} {
		target.ArtifactPublish = &sohaapi.ArtifactPublishConfiguration{
			ChannelKind: sohaapi.ArtifactPublishConfigurationChannelKindObjectStorageOrApphosting, ChannelKey: channel, StoragePrefix: "packages",
			FileSelectors: []sohaapi.ArtifactChannelFileSelector{{PathPattern: "*.zip"}},
		}
		encoded, err := json.Marshal(target.ArtifactPublish)
		require.NoError(t, err)
		mock.ExpectExec(`INSERT INTO release_targets .*artifact_publish_config.*ON CONFLICT.*artifact_publish_config=EXCLUDED.artifact_publish_config`).
			WithArgs("target", "binding", nil, "", "artifact_channel", "artifact_publish", nil, nil, nil, nil,
				"ArtifactChannel", "downloads", nil, "{}", true, now, now, "null", "null", string(encoded), "null").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec(`DELETE FROM release_targets`).WithArgs("binding", "target").WillReturnResult(sqlmock.NewResult(0, 0))
		require.NoError(t, replaceReleaseTargetsTx(repo.db, "binding", []domaincatalog.ReleaseTargetInput{target}, now))
		mock.ExpectQuery(`SELECT .*artifact_publish_config, vm_config FROM release_targets`).WithArgs("binding").WillReturnRows(sqlmock.NewRows(columns).
			AddRow("target", "binding", "", "", "artifact_channel", "artifact_publish", nil, nil, nil, nil, "ArtifactChannel", "downloads", nil, []byte("{}"), true, now, now, nil, nil, encoded, nil).
			AddRow("old", "binding", "cluster", "ns", "k8s_workload", "k8s_job_runner", nil, nil, nil, nil, "Deployment", "api", nil, []byte("{}"), true, now, now, nil, nil, nil, nil))
		targets, err := repo.listReleaseTargets(t.Context(), "binding")
		require.NoError(t, err)
		require.Len(t, targets, 2)
		require.Equal(t, target.ArtifactPublish, targets[0].ArtifactPublish)
		require.Empty(t, targets[0].ClusterID)
		require.Nil(t, targets[1].ArtifactPublish)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
