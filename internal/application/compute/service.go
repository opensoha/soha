package compute

import (
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
	appaccess "github.com/opensoha/soha/internal/application/access"
	domaindocker "github.com/opensoha/soha/internal/domain/docker"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainvirtualization "github.com/opensoha/soha/internal/domain/virtualization"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const (
	maxReadLimit               = 1000
	generation                 = int64(1)
	runtimeHostHeartbeatMaxAge = 2 * time.Minute
)

type VirtualizationReader interface {
	GetConnection(context.Context, string) (domainvirtualization.Connection, error)
	ListConnections(context.Context, domainvirtualization.ConnectionFilter) ([]domainvirtualization.Connection, error)
	GetVM(context.Context, string) (domainvirtualization.VM, error)
	ListVMs(context.Context, domainvirtualization.VMFilter) ([]domainvirtualization.VM, error)
	GetImage(context.Context, string) (domainvirtualization.Image, error)
	GetFlavor(context.Context, string) (domainvirtualization.Flavor, error)
}

type RuntimeReader interface {
	GetHost(context.Context, string) (domaindocker.Host, error)
	ListHosts(context.Context, domaindocker.HostFilter) ([]domaindocker.Host, error)
	GetProject(context.Context, string) (domaindocker.Project, error)
	ListProjects(context.Context, domaindocker.ProjectFilter) ([]domaindocker.Project, error)
	GetService(context.Context, string) (domaindocker.Service, error)
	ListServices(context.Context, domaindocker.ServiceFilter) ([]domaindocker.Service, error)
	GetPortMapping(context.Context, string) (domaindocker.PortMapping, error)
	ListPortMappings(context.Context, domaindocker.PortMappingFilter) ([]domaindocker.PortMapping, error)
}

type VirtualizationProviderController interface {
	TestConnection(context.Context, domainidentity.Principal, string) (sohaapi.ConnectionCheckResult, error)
	SyncConnectionIdempotent(context.Context, domainidentity.Principal, string, string) (domainvirtualization.Task, error)
	ExecuteVMAction(context.Context, domainidentity.Principal, string, VirtualizationActionInput) (domainvirtualization.Task, error)
}

type RuntimeProviderController interface {
	ServiceAction(context.Context, domainidentity.Principal, string, domaindocker.ServiceActionInput) (domaindocker.Operation, error)
}

type Service struct {
	virtualization        VirtualizationReader
	runtime               RuntimeReader
	virtualizationControl VirtualizationProviderController
	runtimeControl        RuntimeProviderController
	permissions           *appaccess.PermissionResolver
	virtualizationEnabled bool
	runtimeEnabled        bool
	modules               interface{ ModuleEnabled(string) bool }
}

type Options struct {
	VirtualizationEnabled bool
	RuntimeEnabled        bool
	VirtualizationControl VirtualizationProviderController
	RuntimeControl        RuntimeProviderController
	ModuleState           interface{ ModuleEnabled(string) bool }
}

func New(virtualization VirtualizationReader, runtime RuntimeReader, permissions *appaccess.PermissionResolver, options Options) *Service {
	return &Service{
		virtualization: virtualization, runtime: runtime, permissions: permissions,
		virtualizationControl: options.VirtualizationControl, runtimeControl: options.RuntimeControl,
		virtualizationEnabled: options.VirtualizationEnabled, runtimeEnabled: options.RuntimeEnabled,
		modules: options.ModuleState,
	}
}

func (s *Service) virtualizationAvailable() bool {
	if s.modules != nil {
		return s.modules.ModuleEnabled("virtualization")
	}
	return s.virtualizationEnabled
}

func (s *Service) runtimeAvailable() bool {
	if s.modules != nil {
		return s.modules.ModuleEnabled("docker")
	}
	return s.runtimeEnabled
}

func (s *Service) Overview(ctx context.Context, principal domainidentity.Principal) (sohaapi.ComputeOverview, error) {
	keys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return sohaapi.ComputeOverview{}, err
	}
	generatedAt := time.Now().UTC()
	out := sohaapi.ComputeOverview{
		Attention:      []sohaapi.ComputeAttention{},
		ProviderHealth: []sohaapi.ComputeProviderHealth{},
		Warnings:       []sohaapi.ComputeWarning{},
		GeneratedAt:    &generatedAt,
		Freshness: &sohaapi.ComputeFreshness{
			Status:        sohaapi.ComputeFreshnessStatusFresh,
			ObservedAt:    &generatedAt,
			MaxAgeSeconds: int(runtimeHostHeartbeatMaxAge.Seconds()),
		},
	}
	authorized := s.appendVirtualizationOverview(ctx, keys, &out)
	authorized = s.appendRuntimeOverview(ctx, keys, &out) || authorized
	if !authorized {
		return sohaapi.ComputeOverview{}, fmt.Errorf("%w: compute overview is not visible", apperrors.ErrAccessDenied)
	}
	if out.Partial {
		out.Freshness.Status = sohaapi.ComputeFreshnessStatusUnknown
		out.Freshness.Reason = "one or more authorized compute sources could not be refreshed"
	}
	return out, nil
}

func (s *Service) appendVirtualizationOverview(ctx context.Context, keys []string, out *sohaapi.ComputeOverview) bool {
	if !s.virtualizationAvailable() || !virtualizationDomainVisible(keys) {
		return false
	}
	readConnections := hasAny(keys, appaccess.PermVirtualizationOverviewView, appaccess.PermVirtualizationClustersView)
	readVMs := hasAny(keys, appaccess.PermVirtualizationOverviewView, appaccess.PermVirtualizationVMsView)
	if !readConnections && !readVMs {
		out.Warnings = append(out.Warnings, sohaapi.ComputeWarning{Code: "virtualization_summary_redacted", Message: "Virtualization summary is hidden by resource permissions"})
		return true
	}
	section, health, attention, failed := s.virtualizationOverview(ctx, readConnections, readVMs)
	out.Virtualization = &section
	out.ProviderHealth = append(out.ProviderHealth, health...)
	out.Attention = append(out.Attention, attention...)
	out.Partial = out.Partial || failed
	return true
}

func (s *Service) appendRuntimeOverview(ctx context.Context, keys []string, out *sohaapi.ComputeOverview) bool {
	runtimeVisible := s.runtimeAvailable() && runtimeDomainVisible(keys)
	if !runtimeVisible {
		return false
	}
	hostsAllowed := runtimeVisible && hasAny(keys, appaccess.PermDockerOverviewView, appaccess.PermDockerHostsView)
	if hostsAllowed {
		hosts, hostsErr := s.runtime.ListHosts(ctx, domaindocker.HostFilter{Limit: maxReadLimit})
		agents, runtimes, health, attention := runtimeHostOverview(hosts, hostsErr)
		out.Agents, out.Runtimes = &agents, &runtimes
		out.ProviderHealth = append(out.ProviderHealth, health)
		out.Attention = append(out.Attention, attention...)
		out.Partial = out.Partial || hostsErr != nil
	}

	readProjects := runtimeVisible && hasAny(keys, appaccess.PermDockerOverviewView, appaccess.PermDockerProjectsView)
	readServices := runtimeVisible && hasAny(keys, appaccess.PermDockerOverviewView, appaccess.PermDockerServicesView)
	readPorts := runtimeVisible && hasAny(keys, appaccess.PermDockerOverviewView, appaccess.PermDockerPortsView)
	if readProjects || readServices || readPorts {
		section, failed := s.runtimeWorkloadOverview(ctx, readProjects, readServices, readPorts)
		out.RuntimeWorkloads = &section
		out.Partial = out.Partial || failed
	} else if runtimeVisible && !hostsAllowed && !has(keys, appaccess.PermDockerOperationsView) {
		out.Warnings = append(out.Warnings, sohaapi.ComputeWarning{Code: "runtime_summary_redacted", Message: "Container runtime summary is hidden by resource permissions"})
	}
	return true
}

func (s *Service) virtualizationOverview(ctx context.Context, readConnections, readVMs bool) (sohaapi.ComputeVirtualizationOverviewSection, []sohaapi.ComputeProviderHealth, []sohaapi.ComputeAttention, bool) {
	connections := []domainvirtualization.Connection{}
	vms := []domainvirtualization.VM{}
	warnings := []sohaapi.ComputeWarning{}
	failed, successfulReads := false, 0
	if readConnections {
		items, err := s.virtualization.ListConnections(ctx, domainvirtualization.ConnectionFilter{Limit: maxReadLimit})
		if err != nil {
			failed = true
			warnings = append(warnings, sohaapi.ComputeWarning{Code: "virtualization_connections_read_failed", Message: "Virtualization connections are temporarily unavailable"})
		} else {
			connections = items
			successfulReads++
		}
	} else {
		warnings = append(warnings, sohaapi.ComputeWarning{Code: "virtualization_connections_redacted", Message: "Connection counts are hidden by permissions"})
	}
	if readVMs {
		items, err := s.virtualization.ListVMs(ctx, domainvirtualization.VMFilter{Limit: maxReadLimit})
		if err != nil {
			failed = true
			warnings = append(warnings, sohaapi.ComputeWarning{Code: "virtualization_vms_read_failed", Message: "Virtual machine counts are temporarily unavailable"})
		} else {
			vms = items
			successfulReads++
		}
	} else {
		warnings = append(warnings, sohaapi.ComputeWarning{Code: "virtualization_vms_redacted", Message: "Virtual machine counts are hidden by permissions"})
	}
	summary := sohaapi.ComputeVirtualizationSummary{ConnectionsTotal: len(connections), VmsTotal: len(vms)}
	attention := []sohaapi.ComputeAttention{}
	for _, item := range connections {
		status := connectionHealth(item)
		switch status {
		case sohaapi.ComputeHealthStatusHealthy:
			summary.ConnectionsHealthy++
		case sohaapi.ComputeHealthStatusDegraded, sohaapi.ComputeHealthStatusUnavailable:
			summary.ConnectionsDegraded++
		}
		if item.LastSyncedAt == nil {
			summary.ConnectionsUnsynced++
		}
		if status == sohaapi.ComputeHealthStatusUnavailable {
			attention = append(attention, attentionFor("virtualization_connection_unavailable", sohaapi.ComputeAttentionSeverityCritical, "Virtualization connection unavailable", connectionRef(item)))
		}
	}
	for _, item := range vms {
		switch normalizedVMState(item) {
		case "running":
			summary.VmsRunning++
		case "stopped":
			summary.VmsStopped++
		case "error":
			summary.VmsError++
		}
	}
	status := sohaapi.ComputeSectionStatusOK
	if failed {
		status = sohaapi.ComputeSectionStatusDegraded
		if successfulReads == 0 {
			status = sohaapi.ComputeSectionStatusUnavailable
		}
	}
	health := []sohaapi.ComputeProviderHealth{}
	if readConnections {
		health = builtinVirtualizationHealth(connections)
		if failed && successfulReads == 0 {
			health = builtinVirtualizationHealth(nil)
		}
	}
	return sohaapi.ComputeVirtualizationOverviewSection{Status: status, Summary: &summary, Warnings: warnings}, health, attention, failed
}

func runtimeHostOverview(hosts []domaindocker.Host, err error) (sohaapi.ComputeAgentOverviewSection, sohaapi.ComputeRuntimeOverviewSection, sohaapi.ComputeProviderHealth, []sohaapi.ComputeAttention) {
	if err != nil {
		warning := []sohaapi.ComputeWarning{{Code: "runtime_host_read_failed", Message: "Runtime hosts are temporarily unavailable"}}
		return sohaapi.ComputeAgentOverviewSection{Status: sohaapi.ComputeSectionStatusUnavailable, Warnings: warning}, sohaapi.ComputeRuntimeOverviewSection{Status: sohaapi.ComputeSectionStatusUnavailable, Warnings: warning}, providerHealth(sohaapi.ComputeProviderDomainContainerRuntime, "docker", sohaapi.ComputeHealthStatusUnavailable), nil
	}
	agents := sohaapi.ComputeAgentSummary{}
	runtimes := sohaapi.ComputeRuntimeSummary{Total: len(hosts)}
	attention := []sohaapi.ComputeAttention{}
	for _, host := range hosts {
		if strings.TrimSpace(host.AgentID) != "" {
			agents.Total++
			if runtimeHostStatus(host) == sohaapi.ComputeHealthStatusHealthy {
				agents.Online++
			} else {
				agents.Offline++
			}
		}
		switch runtimeHostStatus(host) {
		case sohaapi.ComputeHealthStatusHealthy:
			runtimes.Available++
		case sohaapi.ComputeHealthStatusPending:
			runtimes.WaitingAgent++
		case sohaapi.ComputeHealthStatusDegraded, sohaapi.ComputeHealthStatusUnavailable:
			runtimes.Error++
			attention = append(attention, attentionFor("runtime_host_unavailable", sohaapi.ComputeAttentionSeverityWarning, "Container runtime host needs attention", runtimeHostRef(host)))
		}
	}
	health := sohaapi.ComputeHealthStatusUnknown
	if len(hosts) > 0 {
		health = sohaapi.ComputeHealthStatusHealthy
		if runtimes.Error > 0 {
			health = sohaapi.ComputeHealthStatusDegraded
		}
	}
	return sohaapi.ComputeAgentOverviewSection{Status: sohaapi.ComputeSectionStatusOK, Summary: &agents, Warnings: []sohaapi.ComputeWarning{}}, sohaapi.ComputeRuntimeOverviewSection{Status: sohaapi.ComputeSectionStatusOK, Summary: &runtimes, Warnings: []sohaapi.ComputeWarning{}}, providerHealth(sohaapi.ComputeProviderDomainContainerRuntime, "docker", health), attention
}

func (s *Service) runtimeWorkloadOverview(ctx context.Context, readProjects, readServices, readPorts bool) (sohaapi.ComputeRuntimeWorkloadOverviewSection, bool) {
	projects := []domaindocker.Project{}
	services := []domaindocker.Service{}
	ports := []domaindocker.PortMapping{}
	warnings := []sohaapi.ComputeWarning{}
	failed, successfulReads := false, 0
	if readProjects {
		items, err := s.runtime.ListProjects(ctx, domaindocker.ProjectFilter{Limit: maxReadLimit})
		if err != nil {
			failed = true
			warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_projects_read_failed", Message: "Project counts are temporarily unavailable"})
		} else {
			projects = items
			successfulReads++
		}
	} else {
		warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_projects_redacted", Message: "Project counts are hidden by permissions"})
	}
	if readServices {
		items, err := s.runtime.ListServices(ctx, domaindocker.ServiceFilter{Limit: maxReadLimit})
		if err != nil {
			failed = true
			warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_services_read_failed", Message: "Service counts are temporarily unavailable"})
		} else {
			services = items
			successfulReads++
		}
	} else {
		warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_services_redacted", Message: "Service and container counts are hidden by permissions"})
	}
	if readPorts {
		items, err := s.runtime.ListPortMappings(ctx, domaindocker.PortMappingFilter{Limit: maxReadLimit})
		if err != nil {
			failed = true
			warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_ports_read_failed", Message: "Port counts are temporarily unavailable"})
		} else {
			ports = items
			successfulReads++
		}
	} else {
		warnings = append(warnings, sohaapi.ComputeWarning{Code: "runtime_ports_redacted", Message: "Port counts are hidden by permissions"})
	}
	summary := sohaapi.ComputeRuntimeWorkloadSummary{Projects: len(projects), Services: len(services), Containers: len(services), Ports: len(ports)}
	now := time.Now().UTC()
	for _, project := range projects {
		if project.ExpiresAt != nil && project.ExpiresAt.After(now) && project.ExpiresAt.Before(now.Add(72*time.Hour)) {
			summary.Expiring++
		}
	}
	status := sohaapi.ComputeSectionStatusOK
	if failed {
		status = sohaapi.ComputeSectionStatusDegraded
		if successfulReads == 0 {
			status = sohaapi.ComputeSectionStatusUnavailable
		}
	}
	return sohaapi.ComputeRuntimeWorkloadOverviewSection{Status: status, Summary: &summary, Warnings: warnings}, failed
}

type AccessSourceFilter struct {
	SourceType  string
	ProviderKey string
	Cursor      string
	Limit       int
}

func (s *Service) ListAccessSources(ctx context.Context, principal domainidentity.Principal, filter AccessSourceFilter) (sohaapi.ComputeAccessSourceListEnvelope, error) {
	keys, err := appaccess.RuntimePermissionKeys(ctx, s.permissions, principal)
	if err != nil {
		return sohaapi.ComputeAccessSourceListEnvelope{}, err
	}
	accessVisible := (s.virtualizationAvailable() && has(keys, appaccess.PermVirtualizationClustersView)) || (s.runtimeAvailable() && has(keys, appaccess.PermDockerHostsView))
	if !accessVisible {
		return sohaapi.ComputeAccessSourceListEnvelope{}, fmt.Errorf("%w: compute access sources are not visible", apperrors.ErrAccessDenied)
	}
	items, err := s.virtualizationAccessSources(ctx, keys, filter)
	if err != nil {
		return sohaapi.ComputeAccessSourceListEnvelope{}, err
	}
	runtimeItems, err := s.runtimeAccessSources(ctx, keys, filter)
	if err != nil {
		return sohaapi.ComputeAccessSourceListEnvelope{}, err
	}
	items = append(items, runtimeItems...)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	page, next, err := paginate(items, filter.Cursor, filter.Limit)
	if err != nil {
		return sohaapi.ComputeAccessSourceListEnvelope{}, err
	}
	return sohaapi.ComputeAccessSourceListEnvelope{Items: page, NextCursor: next}, nil
}

func (s *Service) virtualizationAccessSources(ctx context.Context, keys []string, filter AccessSourceFilter) ([]sohaapi.ComputeAccessSource, error) {
	wantsConnections := filter.SourceType == "" || filter.SourceType == string(sohaapi.ComputeAccessSourceTypeVirtualizationConnection)
	if !s.virtualizationAvailable() || !wantsConnections || !has(keys, appaccess.PermVirtualizationClustersView) {
		return []sohaapi.ComputeAccessSource{}, nil
	}
	connections, err := s.virtualization.ListConnections(ctx, domainvirtualization.ConnectionFilter{Provider: filter.ProviderKey, Limit: maxReadLimit})
	if err != nil {
		return nil, err
	}
	items := make([]sohaapi.ComputeAccessSource, 0, len(connections))
	actions := []string{}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "test")) {
		actions = append(actions, "test")
	}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermVirtualizationSyncManage, "sync")) {
		actions = append(actions, "sync")
	}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "update")) {
		actions = append(actions, "edit")
	}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermVirtualizationClustersManage, "delete")) {
		actions = append(actions, "delete")
	}
	for _, connection := range connections {
		items = append(items, connectionAccessSource(connection, actions))
	}
	return items, nil
}

func (s *Service) runtimeAccessSources(ctx context.Context, keys []string, filter AccessSourceFilter) ([]sohaapi.ComputeAccessSource, error) {
	wantsRuntime := filter.SourceType == "" || filter.SourceType == string(sohaapi.ComputeAccessSourceTypeRuntimeHost)
	wantsAgent := filter.SourceType == "" || filter.SourceType == string(sohaapi.ComputeAccessSourceTypeAgentHost)
	if !s.runtimeAvailable() || (!wantsRuntime && !wantsAgent) || !has(keys, appaccess.PermDockerHostsView) || !providerMatches(filter.ProviderKey, "docker") {
		return []sohaapi.ComputeAccessSource{}, nil
	}
	hosts, err := s.runtime.ListHosts(ctx, domaindocker.HostFilter{Limit: maxReadLimit})
	if err != nil {
		return nil, err
	}
	items := make([]sohaapi.ComputeAccessSource, 0, len(hosts)*2)
	actions := []string{}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "update")) {
		actions = append(actions, "edit")
	}
	if has(keys, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "delete")) {
		actions = append(actions, "delete")
	}
	for _, host := range hosts {
		if wantsRuntime {
			items = append(items, runtimeAccessSource(host, actions))
		}
		if wantsAgent && strings.TrimSpace(host.AgentID) != "" {
			items = append(items, agentAccessSource(host))
		}
	}
	return items, nil
}

func connectionAccessSource(item domainvirtualization.Connection, actions []string) sohaapi.ComputeAccessSource {
	return sohaapi.ComputeAccessSource{ID: item.ID, SourceType: sohaapi.ComputeAccessSourceTypeVirtualizationConnection, Resource: connectionRef(item), Status: connectionHealth(item), ProviderKey: item.Provider, ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderGeneration: generation, AccessMode: sohaapi.ComputeAccessModeDirect, AvailableActions: actions, LastObservedAt: item.LastSyncedAt, RelatedResources: []sohaapi.ComputeResourceRef{}}
}

func runtimeAccessSource(host domaindocker.Host, actions []string) sohaapi.ComputeAccessSource {
	return sohaapi.ComputeAccessSource{ID: host.ID, SourceType: sohaapi.ComputeAccessSourceTypeRuntimeHost, Resource: runtimeHostRef(host), Status: runtimeHostStatus(host), ProviderKey: "docker", ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderGeneration: generation, AccessMode: runtimeAccessMode(host), AvailableActions: actions, LastObservedAt: host.LastHeartbeatAt, RelatedResources: relatedHostResources(host)}
}

func agentAccessSource(host domaindocker.Host) sohaapi.ComputeAccessSource {
	return sohaapi.ComputeAccessSource{ID: host.AgentID, SourceType: sohaapi.ComputeAccessSourceTypeAgentHost, Resource: agentHostRef(host), Status: runtimeHostStatus(host), ProviderKey: "docker", ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderGeneration: generation, AccessMode: sohaapi.ComputeAccessModeAgentProxy, AvailableActions: []string{}, LastObservedAt: host.LastHeartbeatAt, RelatedResources: []sohaapi.ComputeResourceRef{runtimeHostRef(host)}}
}

func connectionRef(item domainvirtualization.Connection) sohaapi.ComputeResourceRef {
	return virtualizationResourceRef(sohaapi.ComputeResourceKindConnection, item.ID, item.Name, item.Provider, item.ID)
}
func virtualizationResourceRef(kind sohaapi.ComputeResourceKind, id, name, provider, instance string) sohaapi.ComputeResourceRef {
	return sohaapi.ComputeResourceRef{Domain: sohaapi.ComputeDomainVirtualization, Kind: kind, ID: id, DisplayName: firstNonEmpty(name, id), ProviderKey: provider, ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderInstanceRef: instance, ProviderGeneration: generation, AccessMode: sohaapi.ComputeAccessModeDirect}
}
func runtimeHostRef(item domaindocker.Host) sohaapi.ComputeResourceRef {
	ref := runtimeResourceRef(sohaapi.ComputeResourceKindRuntimeHost, item.ID, item.Name)
	ref.ProviderInstanceRef = item.ID
	ref.AccessMode = runtimeAccessMode(item)
	return ref
}
func agentHostRef(item domaindocker.Host) sohaapi.ComputeResourceRef {
	return sohaapi.ComputeResourceRef{Domain: sohaapi.ComputeDomainAgent, Kind: sohaapi.ComputeResourceKindAgentHost, ID: item.AgentID, DisplayName: firstNonEmpty(item.Name, item.AgentID), ProviderKey: "docker", ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderInstanceRef: item.ID, ProviderGeneration: generation, AccessMode: sohaapi.ComputeAccessModeAgentProxy}
}
func runtimeResourceRef(kind sohaapi.ComputeResourceKind, id, name string) sohaapi.ComputeResourceRef {
	return sohaapi.ComputeResourceRef{Domain: sohaapi.ComputeDomainContainerRuntime, Kind: kind, ID: id, DisplayName: firstNonEmpty(name, id), ProviderKey: "docker", ProviderSource: sohaapi.ComputeProviderSourceBuiltin, ProviderGeneration: generation, AccessMode: sohaapi.ComputeAccessModeAgentProxy}
}
func relatedHostResources(host domaindocker.Host) []sohaapi.ComputeResourceRef {
	out := []sohaapi.ComputeResourceRef{}
	if host.VirtualizationConnectionID != "" {
		out = append(out, virtualizationResourceRef(sohaapi.ComputeResourceKindConnection, host.VirtualizationConnectionID, host.VirtualizationConnectionID, "", host.VirtualizationConnectionID))
	}
	if host.VMID != "" {
		out = append(out, virtualizationResourceRef(sohaapi.ComputeResourceKindVM, host.VMID, firstNonEmpty(host.VMName, host.VMID), "", host.VirtualizationConnectionID))
	}
	if host.AgentID != "" {
		out = append(out, agentHostRef(host))
	}
	return out
}

func connectionHealth(item domainvirtualization.Connection) sohaapi.ComputeHealthStatus {
	if !item.Enabled {
		return sohaapi.ComputeHealthStatusUnavailable
	}
	text := strings.ToLower(firstMapString(item.Health, "status", "state"))
	switch text {
	case "healthy", "ok", "ready", "available", "connected":
		return sohaapi.ComputeHealthStatusHealthy
	case "degraded", "warning":
		return sohaapi.ComputeHealthStatusDegraded
	case "unavailable", "offline", "failed", "error":
		return sohaapi.ComputeHealthStatusUnavailable
	}
	if item.LastSyncedAt == nil {
		return sohaapi.ComputeHealthStatusPending
	}
	return sohaapi.ComputeHealthStatusHealthy
}
func runtimeHostStatus(item domaindocker.Host) sohaapi.ComputeHealthStatus {
	return runtimeHostStatusAt(item, time.Now().UTC())
}
func runtimeHostStatusAt(item domaindocker.Host, now time.Time) sohaapi.ComputeHealthStatus {
	switch strings.ToLower(strings.TrimSpace(item.Status)) {
	case "docker_ready", "online", "ready", "healthy", "running", "active":
		if strings.TrimSpace(item.AgentID) != "" {
			if item.LastHeartbeatAt == nil || item.LastHeartbeatAt.IsZero() || now.After(item.LastHeartbeatAt.UTC().Add(runtimeHostHeartbeatMaxAge)) {
				return sohaapi.ComputeHealthStatusUnavailable
			}
		}
		return sohaapi.ComputeHealthStatusHealthy
	case "provisioning", "vm_ready", "provisioned_waiting_agent", "agent_bootstrapping", "agent_registered", "pending":
		return sohaapi.ComputeHealthStatusPending
	case "degraded", "warning":
		return sohaapi.ComputeHealthStatusDegraded
	case "offline", "unavailable", "failed", "error", "agent_failed":
		return sohaapi.ComputeHealthStatusUnavailable
	default:
		return sohaapi.ComputeHealthStatusUnknown
	}
}

func runtimeAccessMode(item domaindocker.Host) sohaapi.ComputeAccessMode {
	if strings.TrimSpace(item.AgentID) != "" {
		return sohaapi.ComputeAccessModeAgentProxy
	}
	return sohaapi.ComputeAccessModeDirect
}
func normalizedVMState(item domainvirtualization.VM) string {
	status := strings.ToLower(firstNonEmpty(item.PowerState, item.Status))
	switch status {
	case "running", "active", "started":
		return "running"
	case "stopped", "halted", "shutdown":
		return "stopped"
	case "failed", "error", "unavailable":
		return "error"
	default:
		return "unknown"
	}
}

func builtinVirtualizationHealth(connections []domainvirtualization.Connection) []sohaapi.ComputeProviderHealth {
	out := make([]sohaapi.ComputeProviderHealth, 0, 2)
	for _, provider := range []string{"pve", "kubevirt"} {
		status := sohaapi.ComputeHealthStatusUnknown
		for _, item := range connections {
			if item.Provider != provider {
				continue
			}
			current := connectionHealth(item)
			if status == sohaapi.ComputeHealthStatusUnknown || current == sohaapi.ComputeHealthStatusUnavailable || current == sohaapi.ComputeHealthStatusDegraded {
				status = current
			}
		}
		out = append(out, providerHealth(sohaapi.ComputeProviderDomainVirtualization, provider, status))
	}
	return out
}
func providerHealth(domain sohaapi.ComputeProviderDomain, key string, status sohaapi.ComputeHealthStatus) sohaapi.ComputeProviderHealth {
	now := time.Now().UTC()
	return sohaapi.ComputeProviderHealth{Domain: domain, ProviderKey: key, Status: status, Generation: generation, CheckedAt: &now}
}
func attentionFor(code string, severity sohaapi.ComputeAttentionSeverity, summary string, resource sohaapi.ComputeResourceRef) sohaapi.ComputeAttention {
	return sohaapi.ComputeAttention{Code: code, Severity: severity, Summary: summary, Resources: []sohaapi.ComputeResourceRef{resource}}
}

func paginate[T any](items []T, cursor string, limit int) ([]T, string, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	if offset >= len(items) {
		return []T{}, "", nil
	}
	end := min(offset+limit, len(items))
	next := ""
	if end < len(items) {
		next = encodeCursor(end)
	}
	return items[offset:end], next, nil
}

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}
func decodeCursor(cursor string) (int, error) {
	if strings.TrimSpace(cursor) == "" {
		return 0, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid cursor", apperrors.ErrInvalidArgument)
	}
	offset, err := strconv.Atoi(string(raw))
	if err != nil || offset < 0 {
		return 0, fmt.Errorf("%w: invalid cursor", apperrors.ErrInvalidArgument)
	}
	return offset, nil
}
func has(keys []string, key string) bool { return slices.Contains(keys, key) }
func hasAny(keys []string, wanted ...string) bool {
	for _, key := range wanted {
		if has(keys, key) {
			return true
		}
	}
	return false
}
func virtualizationDomainVisible(keys []string) bool {
	return hasAny(keys, appaccess.PermVirtualizationOverviewView, appaccess.PermVirtualizationVMsView, appaccess.PermVirtualizationClustersView, appaccess.PermVirtualizationImagesView, appaccess.PermVirtualizationFlavorsView, appaccess.PermVirtualizationOperationsView, appaccess.PermVirtualizationSyncView)
}
func runtimeDomainVisible(keys []string) bool {
	return hasAny(keys, appaccess.PermDockerOverviewView, appaccess.PermDockerHostsView, appaccess.PermDockerProjectsView, appaccess.PermDockerServicesView, appaccess.PermDockerPortsView, appaccess.PermDockerOperationsView)
}
func providerMatches(filter, provider string) bool {
	return filter == "" || provider == "" || strings.EqualFold(filter, provider)
}
func firstMapString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(fmt.Sprint(values[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
