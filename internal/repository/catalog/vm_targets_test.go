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

func TestReleaseTargetVMConfigurationRoundTrip(t *testing.T) {
	repo, mock := newCatalogRepository(t)
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	target := domaincatalog.ReleaseTargetInput{
		ID: "target", TargetKind: "vm_host", ExecutorKind: "vm_package",
		WorkloadKind: "VirtualMachineGroup", WorkloadName: "vm-1", Enabled: true, Metadata: map[string]any{},
		VM: &sohaapi.VMDeliveryConfiguration{
			VMIDs: []string{"vm-1", "vm-2"}, DeployDir: "/opt/soha/frontend", KeepReleases: 5,
			TransportMode: sohaapi.VMDeliveryConfigurationTransportModeSSHRelay,
		},
	}
	columns := []string{
		"id", "application_environment_id", "cluster_id", "namespace", "target_kind", "executor_kind", "group_key", "wave_key", "region_key", "config_ref",
		"workload_kind", "workload_name", "container_name", "metadata", "enabled", "created_at", "updated_at", "helm_configuration", "docker_configuration", "artifact_publish_config", "vm_config",
	}
	for _, tc := range []struct {
		name     string
		command  string
		revision int
	}{
		{"insert", "", 1},
		{"update", "echo reload", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target.VM.CommandRevision, target.VM.ReloadCommand = tc.revision, tc.command
			encoded, err := json.Marshal(target.VM)
			require.NoError(t, err)
			mock.ExpectExec(`INSERT INTO release_targets .*artifact_publish_config, vm_config.*\$21::jsonb.*ON CONFLICT.*vm_config=EXCLUDED.vm_config`).
				WithArgs("target", "binding", nil, "", "vm_host", "vm_package", nil, nil, nil, nil,
					"VirtualMachineGroup", "vm-1", nil, "{}", true, now, now, "null", "null", "null", string(encoded)).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`DELETE FROM release_targets`).WithArgs("binding", "target").WillReturnResult(sqlmock.NewResult(0, 0))
			require.NoError(t, replaceReleaseTargetsTx(repo.db, "binding", []domaincatalog.ReleaseTargetInput{target}, now))
			mock.ExpectQuery(`SELECT .*artifact_publish_config, vm_config FROM release_targets`).WithArgs("binding").
				WillReturnRows(sqlmock.NewRows(columns).
					AddRow("target", "binding", "", "", "vm_host", "vm_package", nil, nil, nil, nil,
						"VirtualMachineGroup", "vm-1", nil, []byte("{}"), true, now, now, nil, nil, nil, encoded).
					AddRow("legacy", "binding", "cluster", "ns", "k8s_workload", "k8s_job_runner", nil, nil, nil, nil,
						"Deployment", "api", nil, []byte("{}"), true, now, now, nil, nil, nil, nil))
			items, err := repo.listReleaseTargets(t.Context(), "binding")
			require.NoError(t, err)
			require.Len(t, items, 2)
			require.Equal(t, target.VM, items[0].VM)
			require.Empty(t, items[0].ClusterID)
			require.Nil(t, items[1].VM)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
