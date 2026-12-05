package observability

import (
	"context"
	"errors"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domainaccess "github.com/opensoha/soha/internal/domain/access"
	domaincluster "github.com/opensoha/soha/internal/domain/cluster"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainobservability "github.com/opensoha/soha/internal/domain/observability"
	domainresource "github.com/opensoha/soha/internal/domain/resource"
	"github.com/opensoha/soha/internal/platform/apperrors"
	"github.com/opensoha/soha/internal/platform/keyring"
)

type memoryCollectionSettings struct {
	values map[string]map[string]any
}

func (m *memoryCollectionSettings) Get(_ context.Context, key string) (map[string]any, bool, error) {
	value, ok := m.values[key]
	return value, ok, nil
}

func (m *memoryCollectionSettings) Upsert(_ context.Context, key, _ string, value map[string]any, _ string) error {
	m.values[key] = value
	return nil
}

type staticCollectionConnection struct{ connection domaincluster.Connection }

func (s staticCollectionConnection) GetConnection(context.Context, string) (domaincluster.Connection, error) {
	return s.connection, nil
}

type collectionAuthorizer func(domainaccess.Request) domainaccess.Decision

func (a collectionAuthorizer) Authorize(_ context.Context, request domainaccess.Request) (domainaccess.Decision, error) {
	return a(request), nil
}

type recordingCollectionHelm struct {
	installs int
	updates  int
	deletes  int
	values   []string
}

func (h *recordingCollectionHelm) InstallHelmChart(_ context.Context, _ domainidentity.Principal, _ string, input domainresource.HelmChartInstallInput) (domainresource.HelmChartInstallResult, error) {
	h.installs++
	h.values = append(h.values, input.ValuesYAML)
	return domainresource.HelmChartInstallResult{}, nil
}

func (h *recordingCollectionHelm) UpdateHelmReleaseValues(_ context.Context, _ domainidentity.Principal, _, _, _, values string) (domainresource.HelmValuesView, error) {
	h.updates++
	h.values = append(h.values, values)
	return domainresource.HelmValuesView{}, nil
}

func (h *recordingCollectionHelm) DeleteHelmRelease(context.Context, domainidentity.Principal, string, string, string) error {
	h.deletes++
	return nil
}

type recordingCollectionPortForwards struct {
	sessions      []domainresource.PortForwardSessionView
	registrations int
}

func (p *recordingCollectionPortForwards) ListPortForwards(context.Context, domainidentity.Principal, string) ([]domainresource.PortForwardSessionView, error) {
	return append([]domainresource.PortForwardSessionView(nil), p.sessions...), nil
}

func (p *recordingCollectionPortForwards) RegisterPortForward(_ context.Context, principal domainidentity.Principal, clusterID string, input domainresource.PortForwardRegisterInput) (domainresource.PortForwardSessionView, error) {
	p.registrations++
	view := domainresource.PortForwardSessionView{
		SessionID: "managed-loki", ClusterID: clusterID, Namespace: input.Namespace, TargetKind: input.TargetKind,
		TargetName: input.TargetName, LocalPort: input.LocalPort, RemotePort: input.RemotePort, Status: "active", CreatedBy: principal.UserID,
	}
	p.sessions = append(p.sessions, view)
	return view, nil
}

func newCollectionTestService(t *testing.T, now time.Time, authorizer domainaccess.Authorizer, helm CollectionHelm) (*Service, domainidentity.Principal) {
	t.Helper()
	key, err := keyring.NewKey("collection.test", "01234567890123456789012345678901", now.Add(-time.Hour), nil)
	require.NoError(t, err)
	keys, err := keyring.New(key, nil)
	require.NoError(t, err)
	service, err := New(Dependencies{
		DataSources: &memoryDataSources{items: map[string]domainobservability.DataSource{}},
		Permissions: appaccess.NewPermissionResolver(observabilityRoleReader{"admin": {
			appaccess.PermPlatformClustersView,
			"platform.observability.logging.enable",
			"platform.observability.logging.disable",
			appaccess.ManagedActionPermission(appaccess.PermObserveLogDataSourcesManage, "create"),
			appaccess.ManagedActionPermission(appaccess.PermObserveLogDataSourcesManage, "update"),
			appaccess.ManagedActionPermission(appaccess.PermObserveLogDataSourcesManage, "validate"),
		}}),
		Logs: &recordingLogRegistry{}, Keys: keys,
	})
	require.NoError(t, err)
	service.now = func() time.Time { return now }
	service.ConfigureCollection(CollectionDependencies{
		Settings: &memoryCollectionSettings{values: map[string]map[string]any{}},
		Connections: staticCollectionConnection{connection: domaincluster.Connection{Summary: domaincluster.Summary{
			ID: "cluster-a", Region: "cn-east", Environment: "prod", Labels: map[string]string{"team": "platform"},
		}}},
		Helm: helm, PortForwards: &recordingCollectionPortForwards{}, Access: authorizer,
	})
	return service, domainidentity.Principal{UserID: "user-1", Roles: []string{"admin"}}
}

func starterCollectionInput(namespaces ...string) sohaapi.LogCollectionPreflightInput {
	return sohaapi.LogCollectionPreflightInput{
		Profile: sohaapi.LogCollectionProfileStarter, Namespace: "soha-observability",
		NamespaceAllowlist: namespaces, RetentionDays: 7, StorageSize: "10Gi",
	}
}

func TestManagedLokiDoesNotAdoptRetiredDataSource(t *testing.T) {
	const id = "ds:soha-managed:cluster-a"
	legacy := domainobservability.DataSource{
		ID: id, SourceKind: dataSourceKindLogs, BackendType: "elasticsearch", Enabled: true,
		CredentialRef: "legacy-credential-reference", Config: map[string]any{"endpoint": "https://legacy.example"},
	}
	store := &memoryDataSources{items: map[string]domainobservability.DataSource{id: legacy}}
	service := &Service{dataSources: store, now: time.Now}

	_, err := service.ensureManagedLokiDataSource(context.Background(), "cluster-a", collectionPlan{
		DataSourceID: id, DestinationEndpoint: "http://loki.example",
	})
	require.ErrorIs(t, err, apperrors.ErrConflict)
	require.Equal(t, legacy, store.items[id])
}

func TestCollectionPreflightEnforcesPodLogScopeAndDeclaresNoKubernetesRBAC(t *testing.T) {
	now := time.Date(2026, 7, 31, 8, 0, 0, 0, time.UTC)
	authorizer := collectionAuthorizer(func(request domainaccess.Request) domainaccess.Decision {
		allowed := request.Resource.Kind == "HelmRelease" || request.Resource.Kind == "PortForward" || request.Namespace.Namespace == "team-a"
		return domainaccess.Decision{Allowed: allowed, Reason: "test policy"}
	})
	service, principal := newCollectionTestService(t, now, authorizer, &recordingCollectionHelm{})

	allowed, err := service.PreflightLogCollection(context.Background(), principal, "cluster-a", starterCollectionInput("team-a"))
	if err != nil || !allowed.CanEnable || allowed.PlanToken == "" || len(allowed.RBACRules) != 0 {
		t.Fatalf("authorized preflight = %#v, error = %v", allowed, err)
	}
	for name, input := range map[string]sohaapi.LogCollectionPreflightInput{
		"cluster-wide":    starterCollectionInput(),
		"other namespace": starterCollectionInput("team-b"),
	} {
		t.Run(name, func(t *testing.T) {
			plan, err := service.PreflightLogCollection(context.Background(), principal, "cluster-a", input)
			if err != nil || plan.CanEnable || plan.PlanToken != "" || len(plan.Blockers) == 0 {
				t.Fatalf("restricted preflight = %#v, error = %v", plan, err)
			}
		})
	}
}

func TestCollectionPlanTokenRejectsTamperingWrongPrincipalAndExpiry(t *testing.T) {
	now := time.Date(2026, 7, 31, 8, 0, 0, 0, time.UTC)
	service, _ := newCollectionTestService(t, now, collectionAuthorizer(func(domainaccess.Request) domainaccess.Decision {
		return domainaccess.Decision{Allowed: true}
	}), &recordingCollectionHelm{})
	plan := collectionPlan{ClusterID: "cluster-a", UserID: "user-1", ExpiresAt: now.Add(time.Minute)}
	token, err := service.signCollectionPlan(plan)
	require.NoError(t, err)
	if _, err := service.verifyCollectionPlan(token, "cluster-a", "user-1"); err != nil {
		t.Fatalf("valid token error = %v", err)
	}
	tampered := token[:len(token)-1] + map[bool]string{true: "B", false: "A"}[strings.HasSuffix(token, "A")]
	if _, err := service.verifyCollectionPlan(tampered, "cluster-a", "user-1"); !errors.Is(err, apperrors.ErrInvalidArgument) {
		t.Fatalf("tampered token error = %v", err)
	}
	if _, err := service.verifyCollectionPlan(token, "cluster-a", "user-2"); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("wrong principal error = %v", err)
	}
	service.now = func() time.Time { return now.Add(2 * time.Minute) }
	if _, err := service.verifyCollectionPlan(token, "cluster-a", "user-1"); !errors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("expired token error = %v", err)
	}
}

func TestCollectionLifecycleResumesReleaseAndPreservesHistory(t *testing.T) {
	now := time.Date(2026, 7, 31, 8, 0, 0, 0, time.UTC)
	helm := &recordingCollectionHelm{}
	service, principal := newCollectionTestService(t, now, collectionAuthorizer(func(domainaccess.Request) domainaccess.Decision {
		return domainaccess.Decision{Allowed: true}
	}), helm)

	preflight, err := service.PreflightLogCollection(context.Background(), principal, "cluster-a", starterCollectionInput("team-a"))
	require.NoError(t, err)
	state, err := service.EnableLogCollection(context.Background(), principal, "cluster-a", sohaapi.LogCollectionEnableInput{PlanToken: preflight.PlanToken})
	if err != nil || state.Status != sohaapi.LogCollectionStatusHealthy || helm.installs != 1 {
		t.Fatalf("enable state=%#v installs=%d error=%v", state, helm.installs, err)
	}
	forwards, ok := service.collection.PortForwards.(*recordingCollectionPortForwards)
	require.True(t, ok, "unexpected collection port-forward adapter %T", service.collection.PortForwards)
	if forwards.registrations != 1 || !strings.Contains(helm.values[0], managedLokiEndpoint("soha-observability")) {
		t.Fatalf("managed Loki forward=%#v values=%q", forwards.sessions, helm.values[0])
	}
	dataSource, err := service.dataSources.GetDataSource(context.Background(), state.DataSourceID)
	require.NoError(t, err)
	endpoint, ok := dataSource.Config["endpoint"].(string)
	require.True(t, ok, "unexpected Loki endpoint %T", dataSource.Config["endpoint"])
	require.True(t, strings.HasPrefix(endpoint, "http://127.0.0.1:"), "managed Loki endpoint=%q", endpoint)
	state, err = service.DisableLogCollection(context.Background(), principal, "cluster-a", sohaapi.LogCollectionDisableInput{Action: sohaapi.LogCollectionDisableActionStop})
	if err != nil || state.Status != sohaapi.LogCollectionStatusDisabled || !state.HistoryPreserved || helm.updates != 1 {
		t.Fatalf("stop state=%#v updates=%d error=%v", state, helm.updates, err)
	}

	preflight, err = service.PreflightLogCollection(context.Background(), principal, "cluster-a", starterCollectionInput("team-a"))
	require.NoError(t, err)
	state, err = service.EnableLogCollection(context.Background(), principal, "cluster-a", sohaapi.LogCollectionEnableInput{PlanToken: preflight.PlanToken})
	if err != nil || state.Status != sohaapi.LogCollectionStatusHealthy || helm.installs != 1 || helm.updates != 2 {
		t.Fatalf("resume state=%#v installs=%d updates=%d error=%v", state, helm.installs, helm.updates, err)
	}
	if forwards.registrations != 1 {
		t.Fatalf("managed Loki tunnel registrations=%d, want 1", forwards.registrations)
	}
	state, err = service.DisableLogCollection(context.Background(), principal, "cluster-a", sohaapi.LogCollectionDisableInput{Action: sohaapi.LogCollectionDisableActionUninstall})
	if err != nil || state.Mode != sohaapi.LogCollectionModeRuntimeOnly || !state.HistoryPreserved || helm.deletes != 1 {
		t.Fatalf("uninstall state=%#v deletes=%d error=%v", state, helm.deletes, err)
	}
}
