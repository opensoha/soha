package catalog

import (
	"context"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

func TestValidateArtifactPublishTargetsDefaults(t *testing.T) {
	for _, test := range []struct{ name, key, workload, want string }{
		{name: "channel key", key: "downloads", want: "downloads"},
		{name: "channel kind", want: "soha_software_library"},
		{name: "explicit workload", key: "downloads", workload: "existing", want: "existing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := artifactPublishTestTarget()
			target.ArtifactPublish.ChannelKey, target.WorkloadName = test.key, test.workload
			targets := []domaincatalog.ReleaseTargetInput{{ExecutorKind: "k8s_job_runner"}, target}
			require.NoError(t, validateArtifactPublishTargets(targets))
			require.Empty(t, targets[0].WorkloadKind)
			require.Equal(t, "ArtifactChannel", targets[1].WorkloadKind)
			require.Equal(t, test.want, targets[1].WorkloadName)
		})
	}
}

func TestValidateArtifactPublishTargetsRejectsInvalidTargets(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domaincatalog.ReleaseTargetInput)
	}{
		{"executor without configuration", func(t *domaincatalog.ReleaseTargetInput) { t.ArtifactPublish, t.TargetKind = nil, "" }},
		{"kind without configuration", func(t *domaincatalog.ReleaseTargetInput) { t.ArtifactPublish, t.ExecutorKind = nil, "" }},
		{"trimmed executor without configuration", func(t *domaincatalog.ReleaseTargetInput) {
			t.ArtifactPublish, t.TargetKind, t.ExecutorKind = nil, "", " artifact_publish "
		}},
		{"configuration on unrelated target", func(t *domaincatalog.ReleaseTargetInput) { t.TargetKind, t.ExecutorKind = "", "" }},
		{"Docker configuration", func(t *domaincatalog.ReleaseTargetInput) { t.Docker = &sohaapi.DockerDeliveryConfiguration{} }},
		{"Helm configuration", func(t *domaincatalog.ReleaseTargetInput) { t.Helm = &sohaapi.HelmDeliveryConfiguration{} }},
		{"cluster", func(t *domaincatalog.ReleaseTargetInput) { t.ClusterID = "cluster" }},
		{"namespace", func(t *domaincatalog.ReleaseTargetInput) { t.Namespace = "namespace" }},
		{"invalid channel config", func(t *domaincatalog.ReleaseTargetInput) { t.ArtifactPublish.SoftwareID = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := artifactPublishTestTarget()
			test.change(&target)
			require.ErrorIs(t, validateArtifactPublishTargets([]domaincatalog.ReleaseTargetInput{target}), apperrors.ErrInvalidArgument)
		})
	}
}

func artifactPublishTestTarget() domaincatalog.ReleaseTargetInput {
	return domaincatalog.ReleaseTargetInput{
		TargetKind: "artifact_channel", ExecutorKind: "artifact_publish",
		ArtifactPublish: &sohaapi.ArtifactPublishConfiguration{
			ChannelKind: sohaapi.ArtifactPublishConfigurationChannelKindSohaSoftwareLibrary, SoftwareID: "app",
		},
	}
}

type artifactPublishCatalogRepo struct {
	stubCatalogRepository
	targets []domaincatalog.ReleaseTargetInput
}

func (r *artifactPublishCatalogRepo) CreateApplicationEnvironment(_ context.Context, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	r.targets = input.Targets
	return domaincatalog.ApplicationEnvironment{}, nil
}

func (r *artifactPublishCatalogRepo) UpdateApplicationEnvironment(_ context.Context, _ string, input domaincatalog.ApplicationEnvironmentInput) (domaincatalog.ApplicationEnvironment, error) {
	r.targets = input.Targets
	return domaincatalog.ApplicationEnvironment{}, nil
}

func TestApplicationEnvironmentArtifactPublishTargetWiring(t *testing.T) {
	target := artifactPublishTestTarget()
	repo := &artifactPublishCatalogRepo{stubCatalogRepository: stubCatalogRepository{applicationEnvironments: map[string]domaincatalog.ApplicationEnvironment{
		"binding": {ID: "binding", ApplicationID: "app", EnvironmentID: "dev", Targets: []domaincatalog.ReleaseTarget{{
			ID: "target", TargetKind: target.TargetKind, ExecutorKind: target.ExecutorKind, ArtifactPublish: target.ArtifactPublish,
		}}},
	}}}
	service := New(repo, nil, nil, catalogPermissions(
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "create"),
		appaccess.ManagedActionPermission(appaccess.PermDeliveryApplicationEnvManage, "update"),
	), nil, nil)
	actor := domainidentity.Principal{Roles: []string{"admin"}}
	input := domaincatalog.ApplicationEnvironmentInput{ApplicationID: "app", EnvironmentID: "dev", Targets: []domaincatalog.ReleaseTargetInput{target}}
	_, err := service.CreateApplicationEnvironment(t.Context(), actor, input)
	require.NoError(t, err)
	require.Equal(t, "ArtifactChannel", repo.targets[0].WorkloadKind)
	_, err = service.UpdateApplicationEnvironment(t.Context(), actor, "binding", input)
	require.NoError(t, err)
	require.Equal(t, "soha_software_library", repo.targets[0].WorkloadName)
	input.Targets = nil
	_, err = service.UpdateApplicationEnvironment(t.Context(), actor, "binding", input)
	require.NoError(t, err)
	require.Nil(t, repo.targets)
}

func TestValidateDockerTargetsConfigFileMounts(t *testing.T) {
	for _, test := range []struct {
		name, source, destination string
		invalid                   bool
	}{
		{"normalization", " ./bundle/config.yaml ", "./config/settings.yaml", false},
		{"source traversal", "../config.yaml", "config/settings.yaml", true},
		{"target traversal", "config.yaml", "config/../settings.yaml", true},
		{"env overwrite", "config.yaml", "./.env", true},
		{"nested env overwrite", "config.yaml", "config/.ENV.production", true},
		{"Compose overwrite", "config.yaml", "compose.yaml", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := &sohaapi.DockerDeliveryConfiguration{
				HostID: "host", ProjectID: "project", ImageMappings: map[string]string{"web": "main"},
				ConfigFileMounts: []sohaapi.DockerConfigFileMount{{ReleaseBundleFilePath: test.source, TargetRelativePath: test.destination, Mode: " 0640 "}},
			}
			target := domaincatalog.ReleaseTargetInput{
				TargetKind: "host_service", ExecutorKind: "docker_compose", WorkloadKind: "DockerProject", WorkloadName: "project", Docker: config,
			}
			err := validateDockerTargets([]domaincatalog.ReleaseTargetInput{target})
			if test.invalid {
				require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []sohaapi.DockerConfigFileMount{{
				ReleaseBundleFilePath: "bundle/config.yaml", TargetRelativePath: "config/settings.yaml", Mode: "0640",
			}}, config.ConfigFileMounts)
		})
	}
}
