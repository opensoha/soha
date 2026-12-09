package build

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	domainapp "github.com/opensoha/soha/internal/domain/application"
	domainbuild "github.com/opensoha/soha/internal/domain/build"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainsecret "github.com/opensoha/soha/internal/domain/secret"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type artifactSigningSecretPinner struct{ calls []map[string]string }

func (p *artifactSigningSecretPinner) PinReferences(_ context.Context, _ domainidentity.Principal, refs map[string]string, _ domainsecret.Target) ([]domainsecret.Reference, error) {
	p.calls = append(p.calls, refs)
	result := make([]domainsecret.Reference, 0, len(refs))
	for alias, ref := range refs {
		result = append(result, domainsecret.Reference{Alias: alias, URI: ref})
	}
	return result, nil
}

func TestFrozenNonOCIBuildUsesBoundServiceWithoutContainers(t *testing.T) {
	config := map[string]any{
		"repositoryId":  "repo",
		"buildCommands": []any{"make packages"},
		"secretRefs":    map[string]any{"FETCH": "soha://secrets/fetch/versions/1"},
		"artifactOutputSpec": domainapp.ArtifactOutputSpec{
			OutputPaths: []string{"dist/*.dmg"}, StorageIntegrationID: "storage", MaxTotalBytes: 2048,
			RunnerLabels:      map[string]string{"os": "darwin"},
			SigningSecretRefs: map[string]string{"SIGN_Z": "soha://secrets/cert/versions/2", "SIGN_A": "soha://secrets/pass/versions/3"},
		},
	}
	fixture := buildAppFake{
		app: domainapp.App{ID: "app", Key: "client", DefaultTag: "v1", BuildSources: []domainapp.BuildSource{
			{ID: "source", Type: domainapp.BuildSourceTypeRepoDockerfile, OutputKind: "app_package", Config: config},
		}},
		service:      domainapp.Service{ID: "client", ApplicationID: "app", BuildSourceID: "source"},
		repositories: map[string]domainapp.SourceRepository{"repo": {ID: "repo", URL: "https://git.example/client", ApplicationIDs: []string{"app"}}},
	}
	runner, secrets := &frozenExecutionFake{}, &artifactSigningSecretPinner{}
	service := New(&buildRepoFake{}, fixture, nil, runner, nil, nil, nil, nil)
	service.SetRepositoryRefResolver(&buildRefFake{commit: strings.Repeat("a", 40)})
	service.SetBuildpacksRuntime(nil, secrets)

	principal := domainidentity.Principal{}
	input := domainbuild.TriggerInput{ApplicationID: "app", ServiceID: "client", ApplicationEnvironmentID: "dev", BuildSourceID: "source", RefName: "main"}
	prepared, err := service.PrepareDeliveryBuild(t.Context(), principal, input)
	require.NoError(t, err)
	require.Equal(t, "app_package://client/v1", prepared.ImageRef)
	require.Equal(t, "ci_agent_runner", prepared.ProviderKind)
	require.Equal(t, []string{"make packages"}, metadataStringSlice(prepared.Metadata, "commands"))
	require.Equal(t, []string{"dist/*.dmg"}, metadataStringSlice(metadataMap(prepared.Metadata, "workspace"), "artifactFiles"))
	require.NotContains(t, prepared.Metadata, "image")
	require.NotContains(t, prepared.Metadata, "imageDigest")
	require.Equal(t, []string{"SIGN_A", "SIGN_Z"}, metadataStringSlice(prepared.Metadata, "signingSecretAliases"))
	require.Equal(t, true, prepared.Metadata["requireTrustedRunner"])
	require.Len(t, secrets.calls, 1)
	require.Contains(t, secrets.calls[0], "FETCH")
	require.Contains(t, secrets.calls[0], "SIGN_A")
	require.Contains(t, secrets.calls[0], "SIGN_Z")

	ctx := domainworkflow.WithNodeExecution(t.Context(), domainworkflow.Run{ID: "run"}, domainworkflow.NodeRun{NodeID: "client:build", TargetID: "client", Stage: "build"})
	_, err = service.TriggerFrozen(ctx, principal, prepared)
	require.NoError(t, err)
	require.Equal(t, "app_package", runner.plan.ArtifactKind)
	require.Equal(t, domainsecret.Target{Type: "project", Ref: "app", Purpose: "artifact_signing"}, runner.secrets.Target)
	require.Equal(t, map[string]string{"os": "darwin"}, runner.plan.RequiredRunnerLabels)
	uploadPlan := metadataMap(runner.plan.Metadata, "artifactUploadPlan")
	require.Equal(t, "storage", uploadPlan["storageIntegrationId"])
	require.Equal(t, []string{"platform", "arch", "appVersion"}, metadataStringSlice(uploadPlan, "requiredMetadataKeys"))
	metadataMap(prepared.Metadata, "requiredRunnerLabels")["os"] = "linux"
	_, err = service.TriggerFrozen(ctx, principal, prepared)
	require.ErrorIs(t, err, apperrors.ErrConflict)
}

func TestNonOCIBuildRejectsInvalidSourceConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source domainapp.BuildSourceType
		config map[string]any
	}{
		{name: "missing spec", source: domainapp.BuildSourceTypeRepoDockerfile},
		{name: "path traversal", source: domainapp.BuildSourceTypeRepoDockerfile, config: map[string]any{"artifactOutputSpec": domainapp.ArtifactOutputSpec{OutputPaths: []string{"../outside"}}}},
		{name: "missing commands", source: domainapp.BuildSourceTypeRepoDockerfile, config: map[string]any{"artifactOutputSpec": domainapp.ArtifactOutputSpec{OutputPaths: []string{"dist/out"}}}},
		{name: "explicit Kubernetes job", source: domainapp.BuildSourceTypeRepoDockerfile, config: map[string]any{
			"providerKind": "k8s_job_runner", "artifactOutputSpec": domainapp.ArtifactOutputSpec{OutputPaths: []string{"dist/out"}},
			"buildCommands": []string{"make package"},
		}},
		{name: "external pipeline", source: domainapp.BuildSourceTypeExternalPipeline},
		{name: "buildpacks", source: domainapp.BuildSourceTypeBuildpacks},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := domainapp.App{ID: "app", BuildSources: []domainapp.BuildSource{
				{ID: "source", Type: tc.source, OutputKind: "file_artifact", Config: tc.config},
			}}
			repo := &buildRepoFake{}
			s := New(repo, buildAppFake{app: app}, nil, nil, nil, nil, nil, nil)
			_, err := s.Trigger(t.Context(), domainidentity.Principal{}, domainbuild.TriggerInput{ApplicationID: app.ID, BuildSourceID: "source", RefName: "main"})
			require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
			if tc.name == "explicit Kubernetes job" {
				require.ErrorContains(t, err, "k8s_job_runner")
			}
			require.Empty(t, repo.record.ID)
		})
	}
}

func TestNonOCIPlatformTemplateRendersArtifactLiteralsWithoutDockerfile(t *testing.T) {
	source := &domainapp.BuildSource{
		Type: domainapp.BuildSourceTypePlatformTemplate, OutputKind: "file_artifact",
		Config: map[string]any{"artifactOutputSpec": domainapp.ArtifactOutputSpec{OutputPaths: []string{"dist/cli", "dist/checksums"}}},
	}
	metadata := map[string]any{
		"imageTag": "v2", "buildTemplateCommands": []string{"package {{ARTIFACT_OUTPUT_KIND}} {{ARTIFACT_VERSION}} {{ARTIFACT_PATHS}}"},
	}
	commands, err := buildExecutionCommands(source, metadata, "file_artifact://client/v2")
	require.NoError(t, err)
	require.Len(t, commands, 1)
	require.Contains(t, commands[0], "package file_artifact v2 dist/cli,dist/checksums")
	require.NotContains(t, commands[0], "Dockerfile")

	delete(metadata, "buildTemplateCommands")
	metadata["buildTemplateDockerfileTemplate"] = "FROM alpine"
	_, err = buildExecutionCommands(source, metadata, "file_artifact://client/v2")
	require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
}
