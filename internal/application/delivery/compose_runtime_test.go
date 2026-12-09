package delivery

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainapp "github.com/opensoha/soha/internal/domain/application"
	domaincatalog "github.com/opensoha/soha/internal/domain/catalog"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/stretchr/testify/require"
)

type composeRuntimeFixture struct {
	batchDockerFixture
	project   domaindelivery.ComposeProjectRuntime
	principal domainidentity.Principal
	hostID    string
	projectID string
	err       error
}

func (r *composeRuntimeFixture) GetDeliveryProjectRuntime(_ context.Context, principal domainidentity.Principal, hostID, projectID string) (domaindelivery.ComposeProjectRuntime, error) {
	r.principal, r.hostID, r.projectID = principal, hostID, projectID
	return r.project, r.err
}

func TestGetServiceComposeRuntimeGatesActions(t *testing.T) {
	binding := composeRuntimeBinding()
	target := binding.Targets[len(binding.Targets)-1]
	logs := appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "logs")
	terminal := appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "terminal")
	principal := deliveryActionPrincipal()
	for _, test := range []struct {
		name                        string
		grants                      []string
		canLogs, canTerm, canDeploy bool
		fallback                    bool
	}{
		{name: "all actions", grants: []string{logs, terminal, appaccess.PermDeliveryReleasesTrigger}, canLogs: true, canTerm: true, canDeploy: true},
		{name: "view only", fallback: true},
		{name: "logs only", grants: []string{logs}, canLogs: true},
		{name: "terminal only", grants: []string{terminal}, canTerm: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &composeRuntimeFixture{project: domaindelivery.ComposeProjectRuntime{
				HostID: target.Docker.HostID, HostName: "Edge", HostStatus: "online",
				ProjectID: target.Docker.ProjectID, ProjectName: "Compose stack", ProjectSlug: "stack", ProjectStatus: "running",
				Containers: []domaindelivery.ComposeContainer{{ID: "web", ServiceName: "web & api", LogsStreamURL: "reader log URL", TerminalURL: "reader terminal URL"}},
				Endpoints:  []domaindelivery.ComposeEndpoint{{Name: "web", URL: "https://store.example", Scope: "public"}},
			}}
			permissions := deliveryActionPermissions(append([]string{appaccess.PermDeliveryApplicationEnvView}, test.grants...)...)
			service := &Service{catalog: stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}, permissions: permissions}
			if test.fallback {
				service.docker = reader
			} else {
				service.dockerRuntime = reader
				service.docker = &composeRuntimeFixture{err: apperrors.ErrConflict}
			}
			got, err := service.GetServiceComposeRuntime(t.Context(), principal, " app ", "env", "service")
			require.NoError(t, err)
			require.Equal(t, principal, reader.principal)
			require.Equal(t, "host", reader.hostID)
			require.Equal(t, "project#1", reader.projectID)
			assertComposeRuntimeIdentity(t, got, target)
			require.Equal(t, reader.project.Endpoints, got.Endpoints)
			require.Equal(t, test.canLogs, got.CanViewLogs)
			require.Equal(t, test.canTerm, got.CanOpenTerminal)
			require.Equal(t, test.canDeploy, got.CanDeploy)
			require.Len(t, got.Containers, 1)
			assertComposeActionURL(t, test.canLogs, got.Containers[0].LogsStreamURL, "/api/v1/docker/projects/project%231/logs/stream?serviceName=web+%26+api")
			assertComposeActionURL(t, test.canTerm, got.Containers[0].TerminalURL, "/api/v1/docker/projects/project%231/runtime/terminal?serviceName=web+%26+api")
			require.Equal(t, "reader log URL", reader.project.Containers[0].LogsStreamURL)
		})
	}
}

func assertComposeRuntimeIdentity(t *testing.T, got domaindelivery.ComposeRuntime, target domaincatalog.ReleaseTarget) {
	t.Helper()
	require.Equal(t, "app", got.ApplicationID)
	require.Equal(t, "env", got.ApplicationEnvironmentID)
	require.Equal(t, "service", got.ServiceID)
	require.Equal(t, target.ID, got.TargetID)
	require.Equal(t, target.Docker.ConfigFileMounts, got.ConfigFileMounts)
	require.Equal(t, "Edge", got.HostName)
	require.Equal(t, "Compose stack", got.ProjectName)
}

func assertComposeActionURL(t *testing.T, allowed bool, got, expected string) {
	t.Helper()
	if !allowed {
		expected = ""
	}
	require.Equal(t, expected, got)
}

func TestGetServiceComposeRuntimeRejectsUnscopedReads(t *testing.T) {
	for _, test := range []struct {
		name, app, env, serviceID string
		noPermission, noReader    bool
		readerError, want         error
	}{
		{name: "missing view permission", app: "app", env: "env", serviceID: "service", noPermission: true, want: apperrors.ErrAccessDenied},
		{name: "catalog scope denial", app: "app", env: "restricted", serviceID: "service", want: apperrors.ErrAccessDenied},
		{name: "cross application binding", app: "other", env: "env", serviceID: "service", want: apperrors.ErrAccessDenied},
		{name: "invalid coordinates", app: "app", env: "env", serviceID: " ", want: apperrors.ErrInvalidArgument},
		{name: "no Compose target", app: "app", env: "env", serviceID: "other-service", want: apperrors.ErrNotFound},
		{name: "no runtime reader", app: "app", env: "env", serviceID: "service", noReader: true, want: apperrors.ErrServiceUnavailable},
		{name: "Docker denies read", app: "app", env: "env", serviceID: "service", readerError: apperrors.ErrAccessDenied, want: apperrors.ErrAccessDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &composeRuntimeFixture{err: test.readerError}
			catalog := stubCatalogReader{
				bindings: []domaincatalog.ApplicationEnvironment{composeRuntimeBinding()}, getErrByBindingID: map[string]error{"restricted": apperrors.ErrAccessDenied},
			}
			service := &Service{catalog: catalog}
			if !test.noPermission {
				service.permissions = deliveryActionPermissions(appaccess.PermDeliveryApplicationEnvView)
			}
			if !test.noReader {
				service.dockerRuntime = reader
			}
			_, err := service.GetServiceComposeRuntime(t.Context(), deliveryActionPrincipal(), test.app, test.env, test.serviceID)
			require.ErrorIs(t, err, test.want)
			require.Equal(t, test.readerError != nil, reader.projectID != "")
		})
	}
}

func composeRuntimeBinding() domaincatalog.ApplicationEnvironment {
	config := &sohaapi.DockerDeliveryConfiguration{
		HostID: "host", ProjectID: "project#1",
		ConfigFileMounts: []sohaapi.DockerConfigFileMount{{ReleaseBundleFilePath: "bundle/settings.ini", TargetRelativePath: "config/settings.ini"}},
		ImageMappings:    map[string]string{"web": "main"},
	}
	return domaincatalog.ApplicationEnvironment{ID: "env", ApplicationID: "app", Targets: []domaincatalog.ReleaseTarget{
		{ID: "disabled", ServiceID: "service", ExecutorKind: "docker_compose", Docker: config},
		{ID: "unrelated", ServiceID: "service", Enabled: true, ExecutorKind: "helm_sdk"},
		{ID: "target", Enabled: true, ExecutorKind: "docker_compose", Docker: config, Metadata: map[string]any{"serviceId": "service"}},
	}}
}

type composeConfigFileFixture struct {
	batchDockerFixture
	frozenDigests map[string]string
}

func (f *composeConfigFileFixture) PrepareDeliveryProjectWithConfigFiles(_ context.Context, _ domainidentity.Principal, ciphertext string, _, images, digests map[string]string) (domaindocker.PreparedDeliveryProject, error) {
	if images != nil || ciphertext == "config-frozen" && !maps.Equal(f.frozenDigests, digests) {
		return domaindocker.PreparedDeliveryProject{}, apperrors.ErrConflict
	}
	f.frozenDigests = maps.Clone(digests)
	return domaindocker.PreparedDeliveryProject{
		HostID: "host", ProjectID: "project#1", ProjectDigest: "frozen", RenderedDigest: "rendered", Ciphertext: "config-frozen",
	}, nil
}

func TestDockerDeliveryFreezesAndRevalidatesConfigFileDigests(t *testing.T) {
	s, repo, bundle := artifactB3Fixture(appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryReleasesTrigger)
	binding := composeRuntimeBinding()
	s.catalog = stubCatalogReader{bindings: []domaincatalog.ApplicationEnvironment{binding}}
	service := domainapp.Service{ID: "service", ApplicationID: "app", BuildSourceID: "build-source"}
	s.applications = stubApplicationReader{services: []domainapp.Service{service}}
	docker := &composeConfigFileFixture{}
	s.docker = docker
	target := binding.Targets[len(binding.Targets)-1]
	bundle.ApplicationEnvironmentID = binding.ID
	bundle.ArtifactKind = domaindelivery.ArtifactKindFileArtifact
	bundle.PackageFiles = []domaindelivery.BundlePackageFile{{Path: "bundle/settings.ini", SHA256: strings.Repeat("A", 64), SizeBytes: 8}}
	setComposeConfigBundle(repo, bundle)

	ctx, principal := t.Context(), deliveryActionPrincipal()
	frozen := domainworkflow.DeliveryTargetSnapshot{Target: domainworkflow.DeliveryTargetInput{ReleaseBundleID: bundle.ID, Action: "deploy"}}
	require.NoError(t, s.freezeDockerDeployment(ctx, principal, service, binding, target, &frozen))
	expected := map[string]string{"config/settings.ini": "sha256:" + strings.Repeat("a", 64)}
	require.Equal(t, expected, docker.frozenDigests)
	input := domaindelivery.DeliveryPlanInput{
		ID: "plan", Action: domaindelivery.ApplicationDeliveryActionDeploy, Source: domainworkflow.ScopeDeliveryBatch,
		FrozenDockerCiphertext: frozenDockerCiphertext(frozen), ReleaseBundleID: bundle.ID,
	}
	snapshots, prepared, err := s.prepareDockerDelivery(ctx, principal, binding, []domaincatalog.ReleaseTarget{target}, input)
	require.NoError(t, err)
	require.Len(t, snapshots, 1)
	snapshot := snapshots[0]
	require.Equal(t, expected, snapshot.ConfigFileDigests)
	require.NotEqual(t, snapshot.PreflightOperationID, snapshot.DeployOperationID)
	require.NoError(t, s.validateDockerSnapshot(ctx, principal, snapshot, prepared[target.ID], false))

	bundle.PackageFiles[0].SHA256 = strings.Repeat("b", 64)
	setComposeConfigBundle(repo, bundle)
	_, _, err = s.prepareDockerDelivery(ctx, principal, binding, []domaincatalog.ReleaseTarget{target}, input)
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.ErrorIs(t, s.validateDockerSnapshot(ctx, principal, snapshot, prepared[target.ID], false), apperrors.ErrConflict)
}

func setComposeConfigBundle(repo *artifactB3Repository, bundle domaindelivery.ReleaseBundle) {
	bundle.ManifestDigest = domaindelivery.ComputeManifestDigest(bundle.PackageFiles)
	bundle.ArtifactDigest = bundle.ManifestDigest
	repo.bundles[bundle.ID] = bundle
	repo.build.Result["manifestDigest"] = bundle.ManifestDigest
}

func TestDockerConfigFileDigestsRejectsUnverifiedFiles(t *testing.T) {
	mounts := []sohaapi.DockerConfigFileMount{
		{ReleaseBundleFilePath: "bundle/settings.ini", TargetRelativePath: "config/settings.ini"},
		{ReleaseBundleFilePath: "bundle/extra.ini", TargetRelativePath: "config/extra.ini"},
	}
	verified := domaindelivery.BundlePackageFile{Path: "bundle/settings.ini", SHA256: strings.Repeat("a", 64)}
	for _, test := range []struct {
		name  string
		files []domaindelivery.BundlePackageFile
	}{
		{name: "missing second file", files: []domaindelivery.BundlePackageFile{verified}},
		{name: "invalid second digest", files: []domaindelivery.BundlePackageFile{verified, {Path: "bundle/extra.ini", SHA256: "invalid"}}},
		{name: "ambiguous source", files: []domaindelivery.BundlePackageFile{verified, verified, {Path: "bundle/extra.ini", SHA256: verified.SHA256}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := dockerConfigFileDigests(mounts, test.files)
			require.ErrorIs(t, err, apperrors.ErrInvalidArgument)
			require.Nil(t, got)
		})
	}
}
