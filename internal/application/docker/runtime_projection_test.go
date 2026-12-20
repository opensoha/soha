package docker

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindelivery "github.com/opensoha/soha/internal/domain/delivery"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainworkflow "github.com/opensoha/soha/internal/domain/workflow"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
	"github.com/stretchr/testify/require"
)

func TestGetDeliveryProjectRuntimeProjectsScopedInventory(t *testing.T) {
	ctx := t.Context()
	repo := newMemoryDockerRepo()
	now := time.Now().UTC()
	repo.hosts["host"] = domaindocker.Host{ID: "host", Name: "Edge", Status: "online", IPAddress: "2001:db8::1"}
	repo.projects["project"] = domaindocker.Project{ID: "project", HostID: "host", Name: "Storefront", Slug: "store", Status: "running", LastDeployedAt: &now}
	imageDigest := "sha256:" + strings.Repeat("a", 64)
	repo.services["web"] = domaindocker.Service{
		ID: "web", Name: "frontend", HostID: "host", ProjectID: "project", ContainerID: "container",
		Image: "app@" + imageDigest, Status: "running", RestartCount: 3, CPUPercent: 12.5, MemoryBytes: 2048,
		Config: map[string]any{"healthStatus": "healthy"}, LastSeenAt: &now,
	}
	repo.services["other"] = domaindocker.Service{ID: "other", Name: "unrelated", HostID: "host", ProjectID: "other-project"}
	public := domaindocker.PortMapping{
		Name: "frontend", HostID: "host", ProjectID: "project", ServiceID: "web", HostPort: 443,
		ContainerPort: 8080, Protocol: "TCP", ExposureScope: "public", DomainName: "store.example", DomainTLSEnabled: true,
	}
	repo.ports["public"] = public
	repo.ports["duplicate"] = public
	repo.ports["internal"] = domaindocker.PortMapping{
		Name: "metrics", HostID: "host", ProjectID: "project", HostIP: "::", HostPort: 9000, ContainerPort: 9000, ExposureScope: "internal",
	}
	repo.ports["local"] = domaindocker.PortMapping{
		Name: "local", HostID: "host", ProjectID: "project", ServiceID: "web", HostIP: "127.0.0.1", HostPort: 8125, ContainerPort: 8125, Protocol: "udp",
	}
	repo.ports["foreign"] = domaindocker.PortMapping{HostID: "foreign", ProjectID: "project", ServiceID: "web"}

	s := New(repo, composeProjectionPermissions(), nil)
	got, err := s.GetDeliveryProjectRuntime(ctx, domainidentity.Principal{Roles: []string{"reader"}}, "host", "project")
	require.NoError(t, err)
	publicEndpoint := domaindelivery.ComposeEndpoint{
		Name: "frontend", URL: "https://store.example", Scope: "external", Protocol: "tcp", HostPort: 443, ContainerPort: 8080, DomainName: "store.example",
	}
	localEndpoint := domaindelivery.ComposeEndpoint{
		Name: "local", URL: "udp://127.0.0.1:8125", Scope: "internal", Protocol: "udp", HostIP: "127.0.0.1", HostPort: 8125, ContainerPort: 8125,
	}
	require.ElementsMatch(t, []domaindelivery.ComposeEndpoint{publicEndpoint, localEndpoint, {
		Name: "metrics", URL: "http://[2001:db8::1]:9000", Scope: "internal", Protocol: "tcp", HostIP: "::", HostPort: 9000, ContainerPort: 9000,
	}}, got.Endpoints)
	require.Len(t, got.Containers, 1)
	container := got.Containers[0]
	require.ElementsMatch(t, []domaindelivery.ComposeEndpoint{publicEndpoint, localEndpoint}, container.Ports)
	container.Ports = nil
	require.Equal(t, domaindelivery.ComposeContainer{
		ID: "web", ServiceName: "frontend", ContainerID: "container", Image: "app@" + imageDigest, ImageDigest: imageDigest, Status: "running",
		HealthStatus: "healthy", RestartCount: 3, CPUPercent: 12.5, MemoryBytes: 2048, LastSeenAt: &now,
	}, container)
	got.Containers, got.Endpoints = nil, nil
	require.Equal(t, domaindelivery.ComposeProjectRuntime{
		HostID: "host", HostName: "Edge", HostStatus: "online", ProjectID: "project", ProjectName: "Storefront", ProjectSlug: "store",
		ProjectStatus: "running", LastDeployedAt: &now,
	}, got)
}

func TestGetDeliveryProjectRuntimeEnforcesPermissionAndScope(t *testing.T) {
	repo := newMemoryDockerRepo()
	repo.projects["project"] = domaindocker.Project{ID: "project", HostID: "host"}
	s := New(repo, composeProjectionPermissions(), nil)
	reader := domainidentity.Principal{Roles: []string{"reader"}}
	for _, test := range []struct {
		name, host string
		principal  domainidentity.Principal
		denyScope  bool
		want       error
	}{
		{"no project permission", "host", domainidentity.Principal{Roles: []string{"inventory"}}, false, apperrors.ErrAccessDenied},
		{"wrong host", "elsewhere", reader, false, apperrors.ErrConflict},
		{"project scope", "host", reader, true, apperrors.ErrAccessDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			if test.denyScope {
				ctx = domaindocker.WithScopeCheck(ctx, func(scope map[string]string) error {
					require.Equal(t, map[string]string{"hostId": "host", "projectId": "project"}, scope)
					return apperrors.ErrAccessDenied
				})
			}
			_, err := s.GetDeliveryProjectRuntime(ctx, test.principal, test.host, "project")
			require.ErrorIs(t, err, test.want)
		})
	}
	got, err := s.GetDeliveryProjectRuntime(t.Context(), reader, "host", "project")
	require.NoError(t, err)
	require.Empty(t, got.HostName)
	require.NotNil(t, got.Containers)
	require.NotNil(t, got.Endpoints)
}

func composeProjectionPermissions() *appaccess.PermissionResolver {
	return appaccess.NewPermissionResolver(dockerTestRoleReader{matrix: map[string][]string{
		"reader":    {appaccess.PermDockerProjectsView},
		"inventory": {appaccess.PermDockerHostsView, appaccess.PermDockerServicesView, appaccess.PermDockerPortsView},
	}})
}

func TestDockerDeliveryMaterializesAndHydratesConfigFiles(t *testing.T) {
	repo := newMemoryDockerRepo()
	now := time.Now().UTC()
	repo.hosts["host"] = domaindocker.Host{ID: "host", Status: "online", AgentID: "agent", DockerVersion: "28", ComposeVersion: "2", LastHeartbeatAt: &now}
	image := "registry.example/web@sha256:" + strings.Repeat("c", 64)
	repo.projects["project"] = domaindocker.Project{ID: "project", HostID: "host", Slug: "stable", ComposeContent: "services:\n  web:\n    image: " + image + "\n    volumes:\n      - ./config/site.ini:/etc/site.ini:ro\n"}
	key, err := keyring.NewKey("test", "docker-delivery-config-test-key", now.Add(-time.Hour), nil)
	require.NoError(t, err)
	keys, err := keyring.New(key, nil)
	require.NoError(t, err)
	s := New(repo, dockerTestPermissions(), nil, WithCredentialEncryptionKeys(keys))
	principal := dockerTestPrincipal()
	frozen, err := s.FreezeDeliveryProject(t.Context(), principal, "host", "project")
	require.NoError(t, err)

	content := []byte("mode=prod\n")
	sum := sha256.Sum256(content)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	digests := map[string]string{"config/site.ini": digest}
	files := []domaindocker.MaterializedConfigFile{{
		TargetRelativePath: "config/site.ini",
		SHA256:             digest,
		Mode:               "0640",
		ContentBase64:      base64.StdEncoding.EncodeToString(content),
	}}
	mappings := map[string]string{"web": "main"}

	// Legacy digest-only seal still fails closed at dispatch because contents are missing.
	digestOnly, err := s.PrepareDeliveryProjectWithConfigFiles(t.Context(), principal, frozen.Ciphertext, mappings, nil, digests)
	require.NoError(t, err)
	snapshot := sohaapi.DockerDeliverySnapshot{
		DeliveryPlanID: "plan", TargetID: "target", HostID: "host", ProjectID: "project",
		ProjectDigest: digestOnly.ProjectDigest, RenderedDigest: digestOnly.RenderedDigest, ConfigFileDigests: digests,
	}
	run := domainworkflow.Run{ID: "run", Scope: domainworkflow.ScopeDeliveryBatch}
	deployCtx := domainworkflow.WithNodeExecution(t.Context(), run, domainworkflow.NodeRun{NodeID: "node", TargetID: "target", Stage: "deploy"})
	_, err = s.QueueDeliveryProject(deployCtx, principal, snapshot, digestOnly.Ciphertext, "delivery_deploy")
	require.ErrorIs(t, err, apperrors.ErrConflict)

	// Full materialization succeeds, seals contents, queues, and hydrates into Agent payload.
	prepared, err := s.PrepareDeliveryProjectWithConfigFileContents(t.Context(), principal, frozen.Ciphertext, mappings, nil, digests, files)
	require.NoError(t, err)
	require.Equal(t, image, prepared.Images["web"])
	changed := map[string]string{"config/site.ini": "sha256:" + strings.Repeat("b", 64)}
	_, err = s.PrepareDeliveryProjectWithConfigFileContents(t.Context(), principal, prepared.Ciphertext, mappings, nil, changed, files)
	require.ErrorIs(t, err, apperrors.ErrConflict)

	snapshot.ProjectDigest = prepared.ProjectDigest
	snapshot.RenderedDigest = prepared.RenderedDigest
	originalClaim, err := deliveryProjectClaim(principal, snapshot, "validate")
	require.NoError(t, err)
	mismatched := snapshot
	mismatched.ConfigFileDigests = changed
	changedClaim, err := deliveryProjectClaim(principal, mismatched, "validate")
	require.NoError(t, err)
	require.Equal(t, originalClaim.id, changedClaim.id)
	require.NotEqual(t, originalClaim.inputHash, changedClaim.inputHash)

	op, err := s.QueueDeliveryProject(deployCtx, principal, snapshot, prepared.Ciphertext, "delivery_deploy")
	require.NoError(t, err)
	hydrated, err := s.hydrateDeliveryOperation(op)
	require.NoError(t, err)
	require.Equal(t, files, hydrated.Payload["configFiles"])
	require.Equal(t, digests, hydrated.Payload["configFileDigests"])

	// Native rollback works even after live project config drifts.
	drifted := repo.projects["project"]
	drifted.ComposeContent = "services:\n  web:\n    image: registry.example/web@sha256:" + strings.Repeat("d", 64) + "\n"
	repo.projects["project"] = drifted
	rollbackOp, err := s.QueueDeliveryRollback(t.Context(), principal, snapshot, prepared.Ciphertext, "bad release", "rollback-key-1")
	require.NoError(t, err)
	require.Equal(t, "plan", rollbackOp.Payload["rollbackFromPlanId"])
	require.Equal(t, "delivery_deploy", rollbackOp.Payload["action"])
}
