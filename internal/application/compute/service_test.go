package compute

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

type roleReader struct{ keys []string }

func (r roleReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return map[string][]string{"test": r.keys}, nil
}

type virtualizationFake struct {
	connections     []domainvirtualization.Connection
	vms             []domainvirtualization.VM
	tasks           []domainvirtualization.Task
	err             error
	connectionReads int
	vmReads         int
	logs            []domainvirtualization.TaskLog
	canceled        string
	retried         string
	action          VirtualizationActionInput
}

func (f *virtualizationFake) GetConnection(_ context.Context, id string) (domainvirtualization.Connection, error) {
	for _, item := range f.connections {
		if item.ID == id {
			return item, nil
		}
	}
	return domainvirtualization.Connection{}, apperrors.ErrNotFound
}
func (f *virtualizationFake) ListConnections(_ context.Context, filter domainvirtualization.ConnectionFilter) ([]domainvirtualization.Connection, error) {
	f.connectionReads++
	if f.err != nil {
		return nil, f.err
	}
	out := []domainvirtualization.Connection{}
	for _, item := range f.connections {
		if filter.Provider == "" || filter.Provider == item.Provider {
			out = append(out, item)
		}
	}
	return out, nil
}
func (f *virtualizationFake) GetVM(_ context.Context, id string) (domainvirtualization.VM, error) {
	for _, item := range f.vms {
		if item.ID == id {
			return item, nil
		}
	}
	return domainvirtualization.VM{}, apperrors.ErrNotFound
}
func (f *virtualizationFake) ListVMs(_ context.Context, filter domainvirtualization.VMFilter) ([]domainvirtualization.VM, error) {
	f.vmReads++
	if f.err != nil {
		return nil, f.err
	}
	out := []domainvirtualization.VM{}
	for _, item := range f.vms {
		if filter.ConnectionID == "" || filter.ConnectionID == item.ConnectionID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (f *virtualizationFake) GetImage(context.Context, string) (domainvirtualization.Image, error) {
	return domainvirtualization.Image{}, apperrors.ErrNotFound
}
func (f *virtualizationFake) GetFlavor(context.Context, string) (domainvirtualization.Flavor, error) {
	return domainvirtualization.Flavor{}, apperrors.ErrNotFound
}
func (f *virtualizationFake) TestConnection(context.Context, domainidentity.Principal, string) (sohaapi.ConnectionCheckResult, error) {
	return sohaapi.ConnectionCheckResult{Healthy: true, Status: "healthy", CheckedAt: time.Now().UTC()}, nil
}
func (f *virtualizationFake) SyncConnectionIdempotent(context.Context, domainidentity.Principal, string, string) (domainvirtualization.Task, error) {
	return domainvirtualization.Task{ID: "sync-1", TaskKind: "asset_sync", Status: "queued", CreatedAt: time.Now().UTC()}, nil
}
func (f *virtualizationFake) ExecuteVMAction(_ context.Context, _ domainidentity.Principal, _ string, input VirtualizationActionInput) (domainvirtualization.Task, error) {
	f.action = input
	return domainvirtualization.Task{ID: "action-1", TaskKind: "vm_action", Status: "queued", CreatedAt: time.Now().UTC()}, nil
}

type runtimeFake struct {
	hosts        []domaindocker.Host
	projects     []domaindocker.Project
	services     []domaindocker.Service
	ports        []domaindocker.PortMapping
	operations   []domaindocker.Operation
	hostReads    int
	projectReads int
	serviceReads int
	portReads    int
	logs         []domaindocker.OperationLog
	canceled     string
	retried      string
	action       domaindocker.ServiceActionInput
}

func (f *runtimeFake) GetHost(_ context.Context, id string) (domaindocker.Host, error) {
	for _, item := range f.hosts {
		if item.ID == id {
			return item, nil
		}
	}
	return domaindocker.Host{}, apperrors.ErrNotFound
}
func (f *runtimeFake) ListHosts(context.Context, domaindocker.HostFilter) ([]domaindocker.Host, error) {
	f.hostReads++
	return append([]domaindocker.Host(nil), f.hosts...), nil
}
func (f *runtimeFake) GetProject(_ context.Context, id string) (domaindocker.Project, error) {
	for _, item := range f.projects {
		if item.ID == id {
			return item, nil
		}
	}
	return domaindocker.Project{}, apperrors.ErrNotFound
}
func (f *runtimeFake) ListProjects(_ context.Context, filter domaindocker.ProjectFilter) ([]domaindocker.Project, error) {
	f.projectReads++
	out := []domaindocker.Project{}
	for _, item := range f.projects {
		if filter.HostID == "" || item.HostID == filter.HostID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (f *runtimeFake) GetService(_ context.Context, id string) (domaindocker.Service, error) {
	for _, item := range f.services {
		if item.ID == id {
			return item, nil
		}
	}
	return domaindocker.Service{}, apperrors.ErrNotFound
}
func (f *runtimeFake) ListServices(_ context.Context, filter domaindocker.ServiceFilter) ([]domaindocker.Service, error) {
	f.serviceReads++
	out := []domaindocker.Service{}
	for _, item := range f.services {
		if (filter.ProjectID == "" || item.ProjectID == filter.ProjectID) && (filter.HostID == "" || item.HostID == filter.HostID) {
			out = append(out, item)
		}
	}
	return out, nil
}
func (f *runtimeFake) GetPortMapping(_ context.Context, id string) (domaindocker.PortMapping, error) {
	for _, item := range f.ports {
		if item.ID == id {
			return item, nil
		}
	}
	return domaindocker.PortMapping{}, apperrors.ErrNotFound
}
func (f *runtimeFake) ListPortMappings(_ context.Context, filter domaindocker.PortMappingFilter) ([]domaindocker.PortMapping, error) {
	f.portReads++
	out := []domaindocker.PortMapping{}
	for _, item := range f.ports {
		if filter.ServiceID == "" || item.ServiceID == filter.ServiceID {
			out = append(out, item)
		}
	}
	return out, nil
}
func (f *runtimeFake) ServiceAction(_ context.Context, _ domainidentity.Principal, _ string, input domaindocker.ServiceActionInput) (domaindocker.Operation, error) {
	f.action = input
	return domaindocker.Operation{ID: "runtime-action-1", OperationKind: "service_action", Status: "queued", CreatedAt: time.Now().UTC()}, nil
}

func newTestService(keys ...string) (*Service, *virtualizationFake, *runtimeFake) {
	virt, runtime := &virtualizationFake{}, &runtimeFake{}
	resolver := appaccess.NewPermissionResolver(roleReader{keys: keys})
	return New(virt, runtime, resolver, Options{VirtualizationEnabled: true, RuntimeEnabled: true, VirtualizationControl: virt, RuntimeControl: runtime}), virt, runtime
}
func testPrincipal() domainidentity.Principal {
	return domainidentity.Principal{UserID: "u", Roles: []string{"test"}}
}

func TestListAccessSourcesFiltersVirtualizationProvider(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationClustersView)
	virt.connections = []domainvirtualization.Connection{{ID: "p", Provider: "pve", Name: "PVE", Enabled: true}, {ID: "k", Provider: "kubevirt", Name: "KV", Enabled: true}}
	result, err := service.ListAccessSources(context.Background(), testPrincipal(), AccessSourceFilter{ProviderKey: "pve"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || result.Items[0].ProviderKey != "pve" {
		t.Fatalf("items = %#v", result.Items)
	}
}

func TestListAccessSourcesUsesVirtualizationSyncPermission(t *testing.T) {
	for _, test := range []struct {
		permission string
		wantSync   bool
	}{
		{permission: "virtualization.sync.sync", wantSync: true},
		{permission: "virtualization.clusters.sync", wantSync: false},
		{permission: appaccess.PermVirtualizationSyncView, wantSync: false},
	} {
		t.Run(test.permission, func(t *testing.T) {
			service, virt, _ := newTestService(appaccess.PermVirtualizationClustersView, test.permission)
			virt.connections = []domainvirtualization.Connection{{ID: "p", Provider: "pve", Enabled: true}}
			result, err := service.ListAccessSources(t.Context(), testPrincipal(), AccessSourceFilter{})
			if err != nil || len(result.Items) != 1 {
				t.Fatalf("access sources = %#v, err = %v", result.Items, err)
			}
			if actions := result.Items[0].AvailableActions; slices.Contains(actions, "sync") != test.wantSync {
				t.Fatalf("actions = %v, want sync = %t", actions, test.wantSync)
			}
		})
	}
}

func TestOverviewOmitsUnauthorizedSectionsAndDegradesReadFailure(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationOverviewView)
	virt.err = errors.New("database unavailable")
	result, err := service.Overview(context.Background(), testPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	if result.Virtualization == nil || result.Virtualization.Status != sohaapi.ComputeSectionStatusUnavailable || !result.Partial {
		t.Fatalf("overview = %#v", result)
	}
	if result.Agents != nil || result.Runtimes != nil || result.RuntimeWorkloads != nil {
		t.Fatalf("unauthorized sections leaked: %#v", result)
	}
}

func TestOverviewMarksStaleAgentHeartbeatUnavailableAndReportsFreshness(t *testing.T) {
	service, _, runtime := newTestService(appaccess.PermDockerOverviewView, appaccess.PermDockerHostsView)
	stale := time.Now().UTC().Add(-3 * runtimeHostHeartbeatMaxAge)
	runtime.hosts = []domaindocker.Host{{
		ID:              "host-1",
		Name:            "stale-host",
		Status:          "online",
		AgentID:         "agent-1",
		LastHeartbeatAt: &stale,
	}}

	result, err := service.Overview(context.Background(), testPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	if result.GeneratedAt == nil || result.Freshness == nil || result.Freshness.Status != sohaapi.ComputeFreshnessStatusFresh {
		t.Fatalf("freshness = %#v generatedAt=%v", result.Freshness, result.GeneratedAt)
	}
	if result.Runtimes == nil || result.Runtimes.Summary == nil || result.Runtimes.Summary.Available != 0 || result.Runtimes.Summary.Error != 1 {
		t.Fatalf("runtime summary = %#v", result.Runtimes)
	}
	if result.Agents == nil || result.Agents.Summary == nil || result.Agents.Summary.Online != 0 || result.Agents.Summary.Offline != 1 {
		t.Fatalf("agent summary = %#v", result.Agents)
	}
	if len(result.Attention) != 1 || result.Attention[0].Code != "runtime_host_unavailable" {
		t.Fatalf("attention = %#v", result.Attention)
	}
}

func TestRuntimeHostStatusUsesHeartbeatOnlyForAgentHosts(t *testing.T) {
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-runtimeHostHeartbeatMaxAge / 2)
	stale := now.Add(-2 * runtimeHostHeartbeatMaxAge)
	tests := []struct {
		name string
		host domaindocker.Host
		want sohaapi.ComputeHealthStatus
	}{
		{name: "direct host keeps provider status", host: domaindocker.Host{Status: "online"}, want: sohaapi.ComputeHealthStatusHealthy},
		{name: "fresh agent", host: domaindocker.Host{Status: "online", AgentID: "agent", LastHeartbeatAt: &fresh}, want: sohaapi.ComputeHealthStatusHealthy},
		{name: "stale agent", host: domaindocker.Host{Status: "online", AgentID: "agent", LastHeartbeatAt: &stale}, want: sohaapi.ComputeHealthStatusUnavailable},
		{name: "agent without heartbeat", host: domaindocker.Host{Status: "online", AgentID: "agent"}, want: sohaapi.ComputeHealthStatusUnavailable},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := runtimeHostStatusAt(test.host, now); got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestOverviewDerivesVisibilityFromChildPermissions(t *testing.T) {
	for _, permission := range []string{appaccess.PermVirtualizationImagesView, appaccess.PermVirtualizationFlavorsView} {
		service, virt, runtime := newTestService(permission)
		result, err := service.Overview(context.Background(), testPrincipal())
		if err != nil {
			t.Fatal(err)
		}
		if result.Virtualization != nil || result.Runtimes != nil || virt.connectionReads != 0 || virt.vmReads != 0 || runtime.hostReads != 0 {
			t.Fatalf("%s-only overview = %#v", permission, result)
		}
	}
}

func TestOverviewReadsOnlyAuthorizedSummaryResources(t *testing.T) {
	service, virt, runtime := newTestService(appaccess.PermVirtualizationClustersView, appaccess.PermDockerProjectsView)
	result, err := service.Overview(context.Background(), testPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	if virt.connectionReads != 1 || virt.vmReads != 0 {
		t.Fatalf("virtualization reads connections=%d vms=%d", virt.connectionReads, virt.vmReads)
	}
	if runtime.projectReads != 1 || runtime.hostReads != 0 || runtime.serviceReads != 0 || runtime.portReads != 0 {
		t.Fatalf("runtime reads hosts=%d projects=%d services=%d ports=%d", runtime.hostReads, runtime.projectReads, runtime.serviceReads, runtime.portReads)
	}
	if result.Virtualization == nil || result.Virtualization.Summary == nil || result.Virtualization.Summary.VmsTotal != 0 || len(result.Virtualization.Warnings) == 0 {
		t.Fatalf("virtualization redaction = %#v", result.Virtualization)
	}
	if result.RuntimeWorkloads == nil || result.RuntimeWorkloads.Summary == nil || result.RuntimeWorkloads.Summary.Services != 0 || len(result.RuntimeWorkloads.Warnings) == 0 {
		t.Fatalf("runtime redaction = %#v", result.RuntimeWorkloads)
	}
}

func TestModuleFlagsIsolateComputeDomains(t *testing.T) {
	service, virt, runtime := newTestService(appaccess.PermVirtualizationOverviewView, appaccess.PermDockerOverviewView, appaccess.PermVirtualizationClustersView, appaccess.PermDockerHostsView)
	virt.connections = []domainvirtualization.Connection{{ID: "v", Provider: "pve", Enabled: true}}
	runtime.hosts = []domaindocker.Host{{ID: "d", Status: "docker_ready"}}
	service.virtualizationEnabled, service.runtimeEnabled = true, false
	overview, err := service.Overview(context.Background(), testPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	if overview.Virtualization == nil || overview.Runtimes != nil || overview.Agents != nil {
		t.Fatalf("virtualization-only overview = %#v", overview)
	}
	access, err := service.ListAccessSources(context.Background(), testPrincipal(), AccessSourceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(access.Items) != 1 || access.Items[0].SourceType != sohaapi.ComputeAccessSourceTypeVirtualizationConnection {
		t.Fatalf("virtualization-only access = %#v", access.Items)
	}

	service.virtualizationEnabled, service.runtimeEnabled = false, true
	overview, err = service.Overview(context.Background(), testPrincipal())
	if err != nil {
		t.Fatal(err)
	}
	if overview.Virtualization != nil || overview.Runtimes == nil || overview.Agents == nil {
		t.Fatalf("runtime-only overview = %#v", overview)
	}
}

func TestProviderResourceRelationsRespectVisibility(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationClustersView, appaccess.PermVirtualizationVMsView)
	virt.connections = []domainvirtualization.Connection{{ID: "connection-1", Provider: "pve", Name: "PVE", Enabled: true}}
	virt.vms = []domainvirtualization.VM{{ID: "vm-1", ConnectionID: "connection-1", Provider: "pve", Name: "VM"}}

	resource, err := service.GetResource(context.Background(), testPrincipal(), "virtualization", "connection", "connection-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := resource["providerRaw"]; ok {
		t.Fatalf("provider raw data leaked: %#v", resource)
	}
	relations, err := service.ListResourceRelations(context.Background(), testPrincipal(), "virtualization", "connection", "connection-1", "", 50)
	if err != nil || len(relations.Relations) != 1 || relations.Relations[0].To.ID != "vm-1" {
		t.Fatalf("relations = %#v, err = %v", relations, err)
	}

	service, virt, _ = newTestService(appaccess.PermVirtualizationClustersView)
	virt.connections = []domainvirtualization.Connection{{ID: "connection-1", Provider: "pve", Name: "PVE", Enabled: true}}
	virt.vms = []domainvirtualization.VM{{ID: "vm-1", ConnectionID: "connection-1", Provider: "pve", Name: "VM"}}
	relations, err = service.ListResourceRelations(context.Background(), testPrincipal(), "virtualization", "connection", "connection-1", "", 50)
	if err != nil || len(relations.Relations) != 0 {
		t.Fatalf("hidden VM relation leaked: %#v, err = %v", relations, err)
	}
}

func TestRuntimeHostRelationsSkipDisabledVirtualization(t *testing.T) {
	service, _, runtime := newTestService(appaccess.PermDockerHostsView, appaccess.PermVirtualizationVMsView)
	service.virtualizationEnabled = false
	service.virtualization = nil
	runtime.hosts = []domaindocker.Host{{ID: "host-1", VMID: "vm-1"}}

	relations, err := service.ListResourceRelations(context.Background(), testPrincipal(), "container_runtime", "runtime_host", "host-1", "", 50)
	if err != nil || len(relations.Relations) != 0 {
		t.Fatalf("relations = %#v, err = %v", relations, err)
	}
}

func TestProviderMutationsDelegateDurableTasks(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationVMsPower, appaccess.PermVirtualizationOperationsView)
	receipt, err := service.ExecuteResourceAction(context.Background(), testPrincipal(), "virtualization", "vm", "vm-1", "start", "compute-action-1", sohaapi.ComputeResourceActionRequest{})
	if err != nil || receipt.ID != "action-1" || receipt.Action != "start" || receipt.Status != "queued" || virt.action.Action != "start" || virt.action.IdempotencyKey != "compute-action-1" {
		t.Fatalf("receipt = %#v, delegated = %#v, err = %v", receipt, virt.action, err)
	}

	_, err = service.CheckProviderInstanceHealth(context.Background(), testPrincipal(), "container_runtime", "docker", "host-1", sohaapi.ComputeProviderReadRequest{ExpectedGeneration: generation})
	if !errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("Docker health error = %v", err)
	}
}

func TestNodeResourceAndVMHierarchyRelations(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationClustersView, appaccess.PermVirtualizationVMsView)
	virt.connections = []domainvirtualization.Connection{{ID: "conn-1", Provider: "pve", Name: "PVE-1", Enabled: true}}
	virt.vms = []domainvirtualization.VM{
		{ID: "vm-1", ConnectionID: "conn-1", Provider: "pve", Name: "vm-one", NodeName: "pve-node-01"},
		{ID: "vm-2", ConnectionID: "conn-1", Provider: "pve", Name: "vm-two", NodeName: "pve-node-01"},
	}

	nodeRes, err := service.GetResource(context.Background(), testPrincipal(), "virtualization", "node", "conn-1/pve-node-01")
	if err != nil {
		t.Fatalf("GetResource(node) error = %v", err)
	}
	nodeRef, _ := nodeRes["resource"].(sohaapi.ComputeResourceRef)
	if nodeRef.Kind != sohaapi.ComputeResourceKindNode || nodeRef.DisplayName != "pve-node-01" {
		t.Fatalf("node resource = %#v", nodeRes)
	}

	vmRels, err := service.ListResourceRelations(context.Background(), testPrincipal(), "virtualization", "vm", "vm-1", "", 50)
	if err != nil || len(vmRels.Relations) != 2 {
		t.Fatalf("vm relations = %#v, err = %v", vmRels, err)
	}
	if vmRels.Relations[0].Type != sohaapi.ComputeRelationTypeRunsOn || vmRels.Relations[0].To.Kind != sohaapi.ComputeResourceKindNode || vmRels.Relations[0].To.ID != "conn-1/pve-node-01" {
		t.Fatalf("expected VM --runs_on--> Node, got %#v", vmRels.Relations[0])
	}
	if vmRels.Relations[1].Type != sohaapi.ComputeRelationTypeConnectedBy || vmRels.Relations[1].From.Kind != sohaapi.ComputeResourceKindNode || vmRels.Relations[1].To.Kind != sohaapi.ComputeResourceKindConnection {
		t.Fatalf("expected Node --connected_by--> Connection, got %#v", vmRels.Relations[1])
	}

	nodeRels, err := service.ListResourceRelations(context.Background(), testPrincipal(), "virtualization", "node", "conn-1/pve-node-01", "", 50)
	if err != nil || len(nodeRels.Relations) != 3 {
		t.Fatalf("node relations = %#v, err = %v", nodeRels, err)
	}

	connRels, err := service.ListResourceRelations(context.Background(), testPrincipal(), "virtualization", "connection", "conn-1", "", 50)
	if err != nil || len(connRels.Relations) != 3 {
		t.Fatalf("connection relations (1 deduplicated node + 2 VMs) = %#v, err = %v", connRels, err)
	}
}

func TestRuntimeLogPermissionDoesNotAdvertiseTaskActions(t *testing.T) {
	ref := sohaapi.ComputeResourceRef{Domain: sohaapi.ComputeDomainContainerRuntime, Kind: sohaapi.ComputeResourceKindService}
	keys := []string{appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "logs")}
	if actions := availableResourceActions(keys, ref); len(actions) != 0 || dockerServiceActionVisible(keys) {
		t.Fatalf("log read advertised write actions: %v", actions)
	}
	keys = append(keys, appaccess.ManagedActionPermission(appaccess.PermDockerServicesManage, "restart"))
	if actions := availableResourceActions(keys, ref); len(actions) != 1 || actions[0] != "restart" || !dockerServiceActionVisible(keys) {
		t.Fatalf("runtime mutation actions = %v", actions)
	}
}

func TestComputeModuleGatingAndActionRBAC(t *testing.T) {
	service, virt, _ := newTestService(appaccess.PermVirtualizationVMsPower, appaccess.PermVirtualizationClustersView)
	virt.connections = []domainvirtualization.Connection{{ID: "conn-1", Provider: "pve", Name: "PVE-1", Enabled: true}}

	// Disabled virtualization module blocks ExecuteResourceAction.
	service.virtualizationEnabled = false
	if _, err := service.ExecuteResourceAction(context.Background(), testPrincipal(), "virtualization", "vm", "vm-1", "start", "k-1", sohaapi.ComputeResourceActionRequest{}); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("expected unsupported operation when virtualization disabled, got %v", err)
	}

	// Re-enable and verify missing test/sync permission fails BEFORE connection lookup.
	service.virtualizationEnabled = true
	if _, err := service.CheckProviderInstanceHealth(context.Background(), testPrincipal(), "virtualization", "pve", "missing-conn", sohaapi.ComputeProviderReadRequest{ExpectedGeneration: generation}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied before GetConnection for health check, got %v", err)
	}
	if _, err := service.DiscoverProviderInstance(context.Background(), testPrincipal(), "virtualization", "pve", "missing-conn", "k-2", sohaapi.ComputeProviderDiscoverRequest{ExpectedGeneration: generation}); !errors.Is(err, apperrors.ErrAccessDenied) {
		t.Fatalf("expected ErrAccessDenied before GetConnection for discovery, got %v", err)
	}

	// Direct lookup succeeds for existing connection and returns ErrNotFound for wrong provider.
	inst, err := service.GetProviderInstance(context.Background(), testPrincipal(), "virtualization", "pve", "conn-1")
	if err != nil || inst.InstanceRef != "conn-1" {
		t.Fatalf("GetProviderInstance = %#v, err = %v", inst, err)
	}
	if _, err := service.GetProviderInstance(context.Background(), testPrincipal(), "virtualization", "kubevirt", "conn-1"); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for mismatched provider, got %v", err)
	}

	// Disabled docker module blocks agent resource reads.
	service.runtimeEnabled = false
	if _, err := service.GetResource(context.Background(), testPrincipal(), "agent", "agent_host", "agent-1"); !errors.Is(err, apperrors.ErrUnsupportedOperation) {
		t.Fatalf("expected unsupported operation for agent read when docker disabled, got %v", err)
	}
}
