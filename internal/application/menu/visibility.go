package menu

import (
	"slices"
	"strings"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
)

type visibilityRule struct {
	permissions         []string
	requiredPermissions []string
}

func workbenchPermissionForMenu(item domainmenu.Record) string {
	path := strings.TrimSpace(item.Path)
	switch {
	case hasMenuPathPrefix(path, []string{"/portal"}):
		return appaccess.PermWorkbenchHomeView
	case path == "/" || hasMenuPathPrefix(path, platformWorkbenchMenuPrefixes):
		return appaccess.PermWorkbenchPlatformView
	case hasMenuPathPrefix(path, []string{"/compute"}):
		return appaccess.PermWorkbenchComputeView
	case hasMenuPathPrefix(path, deliveryWorkbenchMenuPrefixes):
		return appaccess.PermWorkbenchDeliveryView
	case hasMenuPathPrefix(path, []string{"/ai-gateway", "/ai-workbench"}):
		return appaccess.PermWorkbenchAIView
	case hasMenuPathPrefix(path, []string{"/monitoring-workbench", "/observability"}):
		return appaccess.PermWorkbenchMonitoringView
	case hasMenuPathPrefix(path, []string{"/identity/audit", "/access", "/plugins", "/settings", "/system"}):
		return appaccess.PermWorkbenchSettingsView
	case hasMenuPathPrefix(path, []string{"/identity", "/internal-workbench", "/network-access"}):
		return appaccess.PermWorkbenchSecurityView
	default:
		return ""
	}
}

var platformWorkbenchMenuPrefixes = []string{
	"/cluster-resources", "/workloads", "/configuration", "/network", "/storage",
	"/platform-access-control", "/helm", "/extensions", "/clusters", "/manifests",
	"/resource-monitoring", "/resource-comparison",
}

var deliveryWorkbenchMenuPrefixes = []string{
	"/delivery/workflows", "/delivery/batches",
	"/applications", "/application-environments", "/build-templates", "/deployment-templates", "/delivery/overview", "/delivery/onboarding",
	"/delivery/manifests", "/delivery/testing", "/delivery/templates", "/delivery/infrastructure", "/delivery/analysis", "/delivery/blueprints", "/delivery/environments", "/delivery/release-bundles",
	"/delivery/execution-tasks", "/workflow-templates", "/release-board", "/execution-history", "/workflows", "/releases", "/registries",
}

func hasMenuPathPrefix(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func permissionRuleForMenu(item domainmenu.Record) (visibilityRule, bool) {
	resolvers := []func(string) (visibilityRule, bool){
		coreDeliveryMenuRule,
		observabilityAIMenuRule,
		virtualizationAccessMenuRule,
		identitySystemMenuRule,
		platformFamilyMenuRule,
	}
	for _, resolve := range resolvers {
		if rule, ok := resolve(item.ID); ok {
			return rule, true
		}
	}
	return visibilityRule{}, false
}

func HasPermissionRule(menuID string) bool {
	_, ok := permissionRuleForMenu(domainmenu.Record{ID: strings.TrimSpace(menuID)})
	return ok
}

var coreDeliveryMenuRules = map[string]visibilityRule{
	"home-workbench":                 {permissions: []string{appaccess.PermIdentityPortalView}},
	"dashboard":                      {permissions: []string{appaccess.PermOverviewView}},
	"cluster-resources-nodes":        {permissions: []string{appaccess.PermPlatformNodesView}},
	"cluster-resources-namespaces":   {permissions: []string{appaccess.PermPlatformNamespacesView}},
	"extensions":                     {permissions: []string{appaccess.PermPlatformExtensionsView}},
	"clusters":                       {permissions: []string{appaccess.PermPlatformClustersView}},
	"builds":                         {permissions: []string{appaccess.PermDeliveryApplicationsView}},
	"delivery-blueprints":            {permissions: []string{appaccess.PermDeliveryApplicationsView}},
	"delivery-onboarding":            {permissions: []string{appaccess.PermDeliveryApplicationsView}},
	"delivery-manifest-library":      {permissions: []string{appaccess.PermDeliveryApplicationsView}},
	"platform-manifests":             {permissions: []string{appaccess.PermDeliveryApplicationsView}},
	"delivery-overview":              {permissions: []string{appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryReleaseBoardView, appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView}},
	"delivery-testing":               {permissions: []string{appaccess.PermDeliveryReleaseBundlesView, appaccess.PermDeliveryExecutionTasksView, appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryApplicationsView}},
	"delivery-analysis":              {permissions: []string{appaccess.PermDeliveryExecutionTasksView, appaccess.PermDeliveryReleaseBoardView, appaccess.PermDeliveryReleaseBundlesView}},
	"deployment-templates":           {permissions: []string{appaccess.PermDeliveryDeploymentTemplatesView}},
	"build-templates":                {permissions: []string{appaccess.PermDeliveryBuildTemplatesView}},
	"release-bundles":                {permissions: []string{appaccess.PermDeliveryReleaseBundlesView}},
	"workflow-templates":             {permissions: []string{appaccess.PermDeliveryWorkflowTemplatesView}},
	"delivery-workflows":             {permissions: []string{appaccess.PermDeliveryWorkflowsView}},
	"delivery-batches":               {permissions: []string{appaccess.PermDeliveryWorkflowsView}},
	"release-board":                  {permissions: []string{appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryApplicationsView}},
	"execution-history":              {permissions: []string{appaccess.PermDeliveryWorkflowsView, appaccess.PermDeliveryApplicationsView, appaccess.PermDeliveryReleasesView, appaccess.PermDeliveryExecutionTasksView, appaccess.PermDeliveryReleaseBoardView, appaccess.PermDeliveryReleaseBundlesView}},
	"delivery-templates":             {permissions: []string{appaccess.PermDeliveryBuildTemplatesView, appaccess.PermDeliveryDeploymentTemplatesView, appaccess.PermDeliveryWorkflowTemplatesView, appaccess.PermDeliveryApplicationsView}},
	"delivery-infrastructure":        {permissions: []string{appaccess.PermDeliveryApplicationEnvView, appaccess.PermDeliveryRegistriesView}},
	"application-environments":       {permissions: []string{appaccess.PermDeliveryApplicationEnvView}},
	"delivery-environment-directory": {permissions: []string{appaccess.PermDeliveryApplicationEnvView}},
	"releases":                       {permissions: []string{appaccess.PermDeliveryReleasesView}},
	"registries":                     {permissions: []string{appaccess.PermDeliveryRegistriesView}},
}

func coreDeliveryMenuRule(id string) (visibilityRule, bool) {
	rule, ok := coreDeliveryMenuRules[id]
	return rule, ok
}

func observabilityAIMenuRule(id string) (visibilityRule, bool) {
	if rule, ok := aiWorkbenchMenuRule(id); ok {
		return rule, true
	}
	switch id {
	case "monitoring-workbench":
		return visibilityRule{permissions: []string{
			appaccess.PermObserveMonitoringView,
			appaccess.PermObserveAlertIntegrationsView,
			appaccess.PermObserveAlertRulesView,
			appaccess.PermObserveAlertsView,
			appaccess.PermObserveNotificationsView,
			appaccess.PermObserveOncallView,
			appaccess.PermObserveHealingView,
			appaccess.PermObserveEventsView,
			appaccess.PermObserveLogDataSourcesView,
		}}, true
	case "monitoring-workbench-overview", "monitoring-workbench-services", "monitoring-workbench-metrics", "monitoring-workbench-traces", "monitoring-workbench-logs", "monitoring-workbench-dashboards", "monitoring-workbench-providers":
		return visibilityRule{permissions: []string{appaccess.PermObserveMonitoringView}}, true
	case "monitoring-workbench-log-data-sources":
		return visibilityRule{permissions: []string{appaccess.PermObserveLogDataSourcesView}}, true
	case "monitoring-workbench-integrations":
		return visibilityRule{permissions: []string{appaccess.PermObserveAlertIntegrationsView}}, true
	case "monitoring-workbench-alerts":
		return visibilityRule{permissions: []string{appaccess.PermObserveAlertsView}}, true
	case "monitoring-workbench-rules":
		return visibilityRule{permissions: []string{appaccess.PermObserveAlertRulesView}}, true
	case "monitoring-workbench-notifications":
		return visibilityRule{permissions: []string{appaccess.PermObserveNotificationsView}}, true
	case "monitoring-workbench-oncall", "monitoring-workbench-oncall-settings":
		return visibilityRule{permissions: []string{appaccess.PermObserveOncallView}}, true
	case "monitoring-workbench-healing":
		return visibilityRule{permissions: []string{appaccess.PermObserveHealingView}}, true
	case "monitoring-workbench-events":
		return visibilityRule{permissions: []string{appaccess.PermObserveEventsView}}, true
	case "settings-extensions":
		return visibilityRule{permissions: []string{appaccess.PermPluginView}}, true
	case "settings-extensions-marketplace":
		return visibilityRule{permissions: []string{appaccess.PermPluginView}}, true
	default:
		return visibilityRule{}, false
	}
}

func aiWorkbenchMenuRule(id string) (visibilityRule, bool) {
	if rule, ok := aiWorkbenchCapabilityMenuRule(id); ok {
		return rule, true
	}
	return aiGatewayMenuRule(id)
}

func aiWorkbenchCapabilityMenuRule(id string) (visibilityRule, bool) {
	switch id {
	case "ai-workbench", "ai-workbench-overview":
		return visibilityRule{permissions: []string{
			appaccess.PermObserveAIView,
			appaccess.PermObserveAIChatUse,
			appaccess.PermAIKnowledgeView,
			appaccess.PermAIKnowledgeConnectorsView,
			appaccess.PermAIKnowledgeIngestionOperate,
			appaccess.PermAIContextInspect,
			appaccess.PermAIDataSourcesView,
			appaccess.PermAIEvaluationsView,
			appaccess.PermAIAgentProvidersView,
			appaccess.PermAIAgentFleetView,
			appaccess.PermAIEnvironmentsView,
			appaccess.PermAIMemoryView,
			appaccess.PermAIOperationsView,
			appaccess.PermSettingsAIView,
			appaccess.PermAIGatewayView,
			appaccess.PermAIGatewayInvoke,
			appaccess.PermAIGatewayRelayView,
			appaccess.PermAIGatewayRelayInvoke,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayApprovalsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayClientsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayGrantsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view"),
		}}, true
	case "ai-workbench-chat", "ai-workbench-companion", "ai-workbench-investigation":
		return visibilityRule{permissions: []string{appaccess.PermObserveAIChatUse}}, true
	case "ai-workbench-tasks":
		return visibilityRule{permissions: []string{appaccess.PermAIGatewayInvoke, appaccess.PermObserveAIView}}, true
	case "ai-workbench-agent-providers":
		return visibilityRule{permissions: []string{
			appaccess.PermAIAgentProvidersView,
			appaccess.PermAIAgentFleetView,
			appaccess.PermAIEnvironmentsView,
			appaccess.PermSettingsAIView,
		}}, true
	case "ai-workbench-provider-fleet":
		return visibilityRule{permissions: []string{appaccess.PermAIAgentFleetView}}, true
	case "ai-workbench-environments":
		return visibilityRule{permissions: []string{appaccess.PermAIEnvironmentsView}}, true
	case "ai-workbench-inspection", "ai-workbench-agent-runs", "ai-workbench-operations", "ai-workbench-tools":
		return visibilityRule{permissions: []string{appaccess.PermObserveAIView}}, true
	case "ai-workbench-tool-settings":
		return visibilityRule{permissions: []string{
			appaccess.PermObserveAIView,
			appaccess.PermAIContextInspect,
			appaccess.PermAIMemoryView,
		}}, true
	case "ai-workbench-mcp":
		return visibilityRule{permissions: []string{
			appaccess.PermObserveAIView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
			appaccess.PermAIDataSourcesView,
			appaccess.PermSettingsAIView,
		}}, true
	case "ai-workbench-data-sources":
		return visibilityRule{permissions: []string{appaccess.PermAIDataSourcesView, appaccess.PermSettingsAIView}}, true
	case "ai-workbench-skills":
		return visibilityRule{permissions: []string{
			appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view"),
			appaccess.PermSettingsAIView,
		}}, true
	case "ai-workbench-knowledge":
		return visibilityRule{permissions: []string{
			appaccess.PermAIKnowledgeView,
			appaccess.PermAIKnowledgeConnectorsView,
			appaccess.PermAIKnowledgeIngestionOperate,
		}}, true
	case "ai-workbench-knowledge-pipelines":
		return visibilityRule{permissions: []string{appaccess.PermAIKnowledgeConnectorsView, appaccess.PermAIKnowledgeIngestionOperate}}, true
	case "ai-workbench-context":
		return visibilityRule{permissions: []string{appaccess.PermAIContextInspect}}, true
	case "ai-workbench-evaluations", "ai-workbench-evaluation-lifecycle":
		return visibilityRule{permissions: []string{appaccess.PermAIEvaluationsView}}, true
	case "ai-workbench-memory":
		return visibilityRule{permissions: []string{appaccess.PermAIMemoryView}}, true
	case "ai-workbench-production-operations":
		return visibilityRule{permissions: []string{appaccess.PermAIOperationsView}}, true
	case "ai-workbench-model-settings":
		return visibilityRule{permissions: []string{appaccess.PermSettingsAIView}}, true
	default:
		return visibilityRule{}, false
	}
}

func aiGatewayMenuRule(id string) (visibilityRule, bool) {
	switch id {
	case "ai-gateway-tokens":
		return visibilityRule{permissions: []string{
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayClientsManage, "view"),
			appaccess.PermAIGatewayInvoke,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view"),
		}}, true
	case "ai-gateway-manifest":
		return visibilityRule{permissions: []string{appaccess.PermAIGatewayView}}, true
	case "ai-gateway-relay":
		return visibilityRule{permissions: []string{
			appaccess.PermAIGatewayRelayView,
			appaccess.PermAIGatewayRelayInvoke,
			appaccess.PermSettingsAIView,
		}}, true
	case "ai-gateway-clients":
		return visibilityRule{permissions: []string{appaccess.ManagedActionPermission(appaccess.PermAIGatewayClientsManage, "view")}}, true
	case "ai-gateway-governance":
		return visibilityRule{permissions: []string{
			appaccess.PermAIGatewayView,
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayApprovalsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayGrantsManage, "view"),
			appaccess.ManagedActionPermission(appaccess.PermAIGatewayPoliciesManage, "view"),
		}}, true
	case "ai-gateway-call-logs":
		return visibilityRule{permissions: []string{
			appaccess.PermAIGatewayView,
			appaccess.PermAIGatewayRelayView,
			appaccess.PermAIOperationsView,
		}}, true
	default:
		return visibilityRule{}, false
	}
}

func virtualizationAccessMenuRule(id string) (visibilityRule, bool) {
	if rule, ok := computeMenuRule(id); ok {
		return rule, true
	}
	switch id {
	case "virtualization-workbench":
		return visibilityRule{permissions: []string{
			appaccess.PermVirtualizationOverviewView,
			appaccess.PermVirtualizationVMsView,
			appaccess.PermVirtualizationClustersView,
			appaccess.PermVirtualizationImagesView,
			appaccess.PermVirtualizationStorageView,
			appaccess.PermVirtualizationFlavorsView,
			appaccess.PermVirtualizationOperationsView,
			appaccess.PermVirtualizationSyncView,
		}}, true
	case "virtualization-workbench-vms":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationVMsView}}, true
	case "virtualization-workbench-clusters":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationClustersView}}, true
	case "virtualization-workbench-images":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationImagesView}}, true
	case "virtualization-workbench-storage":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationStorageView}}, true
	case "virtualization-workbench-flavors":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationFlavorsView}}, true
	case "docker-workbench":
		return visibilityRule{permissions: []string{
			appaccess.PermDockerOverviewView,
			appaccess.PermDockerHostsView,
			appaccess.PermDockerProjectsView,
			appaccess.PermDockerServicesView,
			appaccess.PermDockerPortsView,
			appaccess.PermDockerTemplatesView,
			appaccess.PermDockerOperationsView,
		}}, true
	case "docker-workbench-hosts":
		return visibilityRule{permissions: []string{appaccess.PermDockerHostsView}}, true
	case "docker-workbench-projects":
		return visibilityRule{permissions: []string{appaccess.PermDockerProjectsView}}, true
	case "docker-workbench-templates":
		return visibilityRule{permissions: []string{appaccess.PermDockerTemplatesView}}, true
	case "access":
		return visibilityRule{permissions: []string{
			appaccess.PermAccessUsersView,
			appaccess.PermAccessRolesView,
			appaccess.PermAccessGroupsView,
			appaccess.PermAccessPoliciesView,
			appaccess.PermAccessScopeGrantsView,
		}}, true
	case "access-users":
		return visibilityRule{permissions: []string{appaccess.PermAccessUsersView}}, true
	case "access-roles":
		return visibilityRule{permissions: []string{appaccess.PermAccessRolesView}}, true
	case "access-teams":
		return visibilityRule{permissions: []string{appaccess.PermAccessGroupsView}}, true
	case "access-policies":
		return visibilityRule{permissions: []string{appaccess.PermAccessPoliciesView}}, true
	case "access-directory-sync":
		return visibilityRule{permissions: []string{appaccess.PermAccessDirectoryView}}, true
	default:
		return visibilityRule{}, false
	}
}

func computeMenuRule(id string) (visibilityRule, bool) {
	switch id {
	case "compute-workbench", "compute-workbench-overview":
		return visibilityRule{permissions: []string{appaccess.PermWorkbenchComputeView}}, true
	case "compute-workbench-tasks-operations":
		return visibilityRule{permissions: []string{appaccess.PermVirtualizationOperationsView, appaccess.PermVirtualizationSyncView, appaccess.PermDockerOperationsView}}, true
	default:
		return visibilityRule{}, false
	}
}

var networkAccessMenuRules = map[string]visibilityRule{
	// Structural containers are included only through their visible descendants.
	"network-access-infrastructure": {},
	"network-access-controls":       {},
	"network-access-vpn":            {},
	"network-access-monitoring":     {},
	"network-access": {permissions: []string{
		appaccess.PermSoftwarePackageView,
		appaccess.PermNetworkAccessEndpointDevicesView,
		appaccess.PermNetworkAccessContentTransfersView,
		appaccess.PermNetworkAccessContentDestinationsView,
		appaccess.PermNetworkAccessContentTransferEventsView,
		appaccess.PermNetworkAccessSitesView,
		appaccess.PermNetworkAccessSpacesView,
		appaccess.PermNetworkAccessResourcesView,
		appaccess.PermNetworkAccessGatewaysView,
		appaccess.PermNetworkAccessMihomoProfilesView,
		appaccess.PermNetworkAccessProxyInstancesView,
		appaccess.PermNetworkAccessTelemetryView,
		appaccess.PermNetworkAccessEnrollmentsView,
		appaccess.PermNetworkAccessNASBindingsView,
		appaccess.PermNetworkAccessAccessGrantsView,
		appaccess.PermNetworkAccessPolicyView,
		appaccess.PermNetworkAccessEndpointResponsePoliciesView, appaccess.PermNetworkAccessEndpointResponseEventsView, appaccess.PermNetworkAccessEndpointResponseEventsMaintenance,
		appaccess.PermNetworkAccessVPNProfilesView, appaccess.PermNetworkAccessVPNSelectionPoliciesView, appaccess.PermNetworkAccessVPNDashboardView,
	}},
	"network-access-vpn-profiles":           {permissions: []string{appaccess.PermNetworkAccessVPNProfilesView}},
	"network-access-vpn-selection-policies": {permissions: []string{appaccess.PermNetworkAccessVPNSelectionPoliciesView}},
	"network-access-vpn-dashboard":          {permissions: []string{appaccess.PermNetworkAccessVPNDashboardView}},
	"network-access-devices":                {permissions: []string{appaccess.PermNetworkAccessEndpointDevicesView}},
	"network-access-user-admission":         {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-sites":                  {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-ssids":                  {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-wifi":                   {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-wired":                  {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-nas-bindings":           {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-site-profile-bindings":  {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-sessions":               {permissions: []string{appaccess.PermNetworkAccessSitesView}},
	"network-access-content-transfers":      {permissions: []string{appaccess.PermNetworkAccessContentTransfersView, appaccess.PermNetworkAccessContentDestinationsView, appaccess.PermNetworkAccessContentTransferEventsView}},
	"network-access-endpoint-response":      {permissions: []string{appaccess.PermNetworkAccessEndpointResponsePoliciesView, appaccess.PermNetworkAccessEndpointResponseEventsView, appaccess.PermNetworkAccessEndpointResponseEventsMaintenance}},
	"network-access-spaces":                 {permissions: []string{appaccess.PermNetworkAccessSpacesView}},
	"network-access-resources":              {permissions: []string{appaccess.PermNetworkAccessResourcesView}},
	"network-access-gateways":               {permissions: []string{appaccess.PermNetworkAccessGatewaysView}},
	"network-access-mihomo-profiles":        {permissions: []string{appaccess.PermNetworkAccessMihomoProfilesView}},
	"network-access-telemetry":              {permissions: []string{appaccess.PermNetworkAccessTelemetryView}},
	"network-access-proxy-instances":        {permissions: []string{appaccess.PermNetworkAccessProxyInstancesView}},
	"network-access-proxy-overview":         {permissions: []string{appaccess.PermNetworkAccessProxyInstancesView}},
	"network-access-proxy-connections": {
		permissions:         []string{appaccess.PermNetworkAccessProxyInstancesView},
		requiredPermissions: []string{appaccess.PermNetworkAccessProxyConnectionsView},
	},
	"network-access-enrollments":   {permissions: []string{appaccess.PermNetworkAccessEnrollmentsView}},
	"network-access-access-grants": {permissions: []string{appaccess.PermNetworkAccessAccessGrantsView}},
	"network-access-policy":        {permissions: []string{appaccess.PermNetworkAccessPolicyView}},
}

func networkAccessMenuRule(id string) (visibilityRule, bool) {
	if id == "network-access-settings" || id == "network-access-radius-services" || id == "network-access-endpoint-onboarding" {
		return networkAccessAdmissionMenuRule(id), true
	}
	rule, ok := networkAccessMenuRules[id]
	return rule, ok
}

func networkAccessAdmissionMenuRule(id string) visibilityRule {
	if id == "network-access-endpoint-onboarding" {
		return visibilityRule{permissions: []string{appaccess.PermNetworkAccessEnrollmentsView, appaccess.PermSoftwarePackageView}}
	}
	permissions := []string{appaccess.PermNetworkAccessEnrollmentsView, appaccess.PermNetworkAccessNASBindingsView}
	if id == "network-access-settings" {
		permissions = append(permissions, appaccess.PermNetworkAccessSitesView)
	}
	return visibilityRule{permissions: permissions}
}

var identityOverviewMenuRule = visibilityRule{permissions: []string{
	appaccess.PermSoftwarePackageView,
	appaccess.PermAppHostingAdminView,
	appaccess.PermAppHostingAdminManage,
	appaccess.PermIdentityApplicationsView,
	appaccess.PermIdentityProvidersView,
	appaccess.PermIdentityOutpostsView,
	appaccess.PermIdentityPoliciesView,
	appaccess.PermIdentityAuditView,
	appaccess.PermSystemAuditView,
	appaccess.PermNetworkAccessEndpointDevicesView,
	appaccess.PermNetworkAccessSitesView,
	appaccess.PermNetworkAccessSpacesView,
	appaccess.PermNetworkAccessResourcesView,
	appaccess.PermNetworkAccessGatewaysView,
	appaccess.PermNetworkAccessMihomoProfilesView,
	appaccess.PermNetworkAccessProxyInstancesView,
	appaccess.PermNetworkAccessTelemetryView,
	appaccess.PermNetworkAccessEnrollmentsView,
	appaccess.PermNetworkAccessNASBindingsView,
	appaccess.PermNetworkAccessAccessGrantsView,
	appaccess.PermNetworkAccessPolicyView,
	appaccess.PermNetworkAccessContentTransfersView, appaccess.PermNetworkAccessContentDestinationsView, appaccess.PermNetworkAccessContentTransferEventsView,
	appaccess.PermNetworkAccessEndpointResponsePoliciesView, appaccess.PermNetworkAccessEndpointResponseEventsView, appaccess.PermNetworkAccessEndpointResponseEventsMaintenance,
	appaccess.PermNetworkAccessVPNProfilesView, appaccess.PermNetworkAccessVPNSelectionPoliciesView, appaccess.PermNetworkAccessVPNDashboardView,
}}

var settingsOverviewMenuRule = visibilityRule{permissions: []string{
	appaccess.PermAccessUsersView,
	appaccess.PermAccessRolesView,
	appaccess.PermAccessGroupsView,
	appaccess.PermAccessPoliciesView,
	appaccess.PermAccessDirectoryView,
	appaccess.PermSettingsIdentityView,
	appaccess.PermAIGatewayTokensView,
	appaccess.PermSettingsAIView,
	appaccess.PermSettingsBrandingView,
	appaccess.PermSettingsSystemIntegrationsView,
	appaccess.PermSettingsRuntimeConfigView,
	appaccess.PermSettingsBackupView,
	appaccess.PermSystemAnnouncementsView,
	appaccess.PermSystemMenusView,
	appaccess.PermSystemOnlineUsersView,
	appaccess.PermSystemAuditView,
	appaccess.PermSystemOperationsView,
	appaccess.PermSecretView,
}}

var identitySystemMenuRules = map[string]visibilityRule{
	"system": {permissions: []string{
		appaccess.PermSystemOnlineUsersView,
		appaccess.PermSystemAnnouncementsView,
		appaccess.PermSystemMenusView,
		appaccess.PermSystemAuditView,
		appaccess.PermSystemOperationsView,
	}},
	"identity":                       identityOverviewMenuRule,
	"identity-overview":              identityOverviewMenuRule,
	"identity-software":              {permissions: []string{appaccess.PermSoftwarePackageView}},
	"identity-app-hosting":           {permissions: []string{appaccess.PermAppHostingAdminView, appaccess.PermAppHostingAdminManage}},
	"identity-applications":          {permissions: []string{appaccess.PermIdentityApplicationsView}},
	"identity-providers":             {permissions: []string{appaccess.PermIdentityProvidersView}},
	"identity-outposts":              {permissions: []string{appaccess.PermIdentityOutpostsView}},
	"identity-policies":              {permissions: []string{appaccess.PermIdentityPoliciesView}},
	"identity-login-records":         {permissions: []string{appaccess.PermIdentityAuditView, appaccess.PermSystemAuditView}},
	"system-online-users":            {permissions: []string{appaccess.PermSystemOnlineUsersView}},
	"announcements":                  {permissions: []string{appaccess.PermSystemAnnouncementsView}},
	"menus":                          {permissions: []string{appaccess.PermSystemMenusView}},
	"audit":                          {permissions: []string{appaccess.PermSystemAuditView}},
	"operations":                     {permissions: []string{appaccess.PermSystemOperationsView}},
	"settings":                       settingsOverviewMenuRule,
	"settings-overview":              settingsOverviewMenuRule,
	"settings-login":                 {permissions: []string{appaccess.PermSettingsIdentityView}},
	"settings-service-accounts":      {permissions: []string{appaccess.PermAIGatewayTokensView}},
	"settings-personal-tokens":       {permissions: []string{appaccess.PermAIGatewayTokensView}},
	"settings-branding":              {permissions: []string{appaccess.PermSettingsBrandingView}},
	"settings-source-control":        {permissions: []string{appaccess.PermSettingsSystemIntegrationsView}},
	"settings-secrets":               {permissions: []string{appaccess.PermSecretView}},
	"settings-backup":                {permissions: []string{appaccess.PermSettingsBackupView}},
	"settings-runtime-configuration": {permissions: []string{appaccess.PermSettingsRuntimeConfigView}},
}

func identitySystemMenuRule(id string) (visibilityRule, bool) {
	if rule, ok := networkAccessMenuRule(id); ok {
		return rule, true
	}
	rule, ok := identitySystemMenuRules[id]
	return rule, ok
}

var platformResourceMenus = map[string]struct {
	group string
	kind  string
}{
	"workloads-deployments":                         {group: "workloads", kind: "Deployment"},
	"workloads-pods":                                {group: "workloads", kind: "Pod"},
	"workloads-statefulsets":                        {group: "workloads", kind: "StatefulSet"},
	"workloads-daemonsets":                          {group: "workloads", kind: "DaemonSet"},
	"workloads-jobs":                                {group: "workloads", kind: "Job"},
	"workloads-cronjobs":                            {group: "workloads", kind: "CronJob"},
	"workloads-replicasets":                         {group: "workloads", kind: "ReplicaSet"},
	"workloads-replicationcontrollers":              {group: "workloads", kind: "ReplicationController"},
	"configuration-configmaps":                      {group: "configuration", kind: "ConfigMap"},
	"configuration-secrets":                         {group: "configuration", kind: "Secret"},
	"configuration-resourcequotas":                  {group: "configuration", kind: "ResourceQuota"},
	"configuration-limitranges":                     {group: "configuration", kind: "LimitRange"},
	"configuration-hpas":                            {group: "configuration", kind: "HorizontalPodAutoscaler"},
	"configuration-poddisruptionbudgets":            {group: "configuration", kind: "PodDisruptionBudget"},
	"configuration-priorityclasses":                 {group: "configuration", kind: "PriorityClass"},
	"configuration-runtimeclasses":                  {group: "configuration", kind: "RuntimeClass"},
	"configuration-leases":                          {group: "configuration", kind: "Lease"},
	"configuration-mutatingwebhookconfigurations":   {group: "configuration", kind: "MutatingWebhookConfiguration"},
	"configuration-validatingwebhookconfigurations": {group: "configuration", kind: "ValidatingWebhookConfiguration"},
	"network-services":                              {group: "network", kind: "Service"},
	"network-ingresses":                             {group: "network", kind: "Ingress"},
	"network-gateway-api-gatewayclasses":            {group: "network", kind: "GatewayClass"},
	"network-gateway-api-gateways":                  {group: "network", kind: "Gateway"},
	"network-gateway-api-httproutes":                {group: "network", kind: "HTTPRoute"},
	"network-gateway-api-backendtlspolicies":        {group: "network", kind: "BackendTLSPolicy"},
	"network-gateway-api-grpcroutes":                {group: "network", kind: "GRPCRoute"},
	"network-gateway-api-referencegrants":           {group: "network", kind: "ReferenceGrant"},
	"network-endpointslices":                        {group: "network", kind: "EndpointSlice"},
	"network-ingressclasses":                        {group: "network", kind: "IngressClass"},
	"network-networkpolicies":                       {group: "network", kind: "NetworkPolicy"},
	"network-port-forward":                          {group: "network", kind: "PortForward"},
	"storage-pvc":                                   {group: "storage", kind: "PersistentVolumeClaim"},
	"storage-pv":                                    {group: "storage", kind: "PersistentVolume"},
	"storage-classes":                               {group: "storage", kind: "StorageClass"},
	"platform-access-control-serviceaccounts":       {group: "access-control", kind: "ServiceAccount"},
	"platform-access-control-clusterroles":          {group: "access-control", kind: "ClusterRole"},
	"platform-access-control-roles":                 {group: "access-control", kind: "Role"},
	"platform-access-control-clusterrolebindings":   {group: "access-control", kind: "ClusterRoleBinding"},
	"platform-access-control-rolebindings":          {group: "access-control", kind: "RoleBinding"},
}

var resourceMonitoringMenuPermissions = map[string]string{
	"overview":  appaccess.PermPlatformResourceMonitoringOverviewView,
	"cpu":       appaccess.PermPlatformResourceMonitoringCPUView,
	"memory":    appaccess.PermPlatformResourceMonitoringMemoryView,
	"conntrack": appaccess.PermPlatformResourceMonitoringConntrackView,
	"pods":      appaccess.PermPlatformResourceMonitoringPodsView,
}

func platformFamilyMenuRule(id string) (visibilityRule, bool) {
	if resource, ok := platformResourceMenus[id]; ok {
		return visibilityRule{permissions: []string{appaccess.PlatformActionPermission(resource.group, resource.kind, "view")}}, true
	}
	switch {
	case id == "helm" || strings.HasPrefix(id, "helm-"):
		return visibilityRule{permissions: []string{appaccess.PermPlatformHelmView}}, true
	case id == "workloads-overview":
		return visibilityRule{permissions: []string{appaccess.PermPlatformWorkloadsOverviewView}}, true
	case id == "workloads":
		return visibilityRule{permissions: platformResourceViewPermissions("workloads")}, true
	case id == "configuration":
		return visibilityRule{permissions: platformResourceViewPermissions("configuration")}, true
	case id == "network-topology":
		return visibilityRule{permissions: []string{appaccess.PermPlatformNetworkTopologyView}}, true
	case id == "network-tls-certificates":
		return visibilityRule{permissions: []string{appaccess.PermPlatformNetworkIngressesView, appaccess.PermPlatformNetworkGatewaysView}}, true
	case id == "network-routing":
		return visibilityRule{permissions: []string{appaccess.PermPlatformNetworkIngressesView, appaccess.PermPlatformNetworkIngressClassesView, appaccess.PermPlatformNetworkGatewayClassesView, appaccess.PermPlatformNetworkGatewaysView, appaccess.PermPlatformNetworkHTTPRoutesView, appaccess.PermPlatformNetworkGRPCRoutesView, appaccess.PermPlatformNetworkBackendTLSPoliciesView, appaccess.PermPlatformNetworkReferenceGrantsView}}, true
	case id == "network-backends":
		return visibilityRule{permissions: []string{appaccess.PermPlatformNetworkServicesView, appaccess.PermPlatformNetworkEndpointSlicesView}}, true
	case id == "resource-monitoring":
		return visibilityRule{requiredPermissions: []string{appaccess.PermPlatformNodesView}, permissions: []string{appaccess.PermPlatformResourceMonitoringOverviewView, appaccess.PermPlatformResourceMonitoringCPUView, appaccess.PermPlatformResourceMonitoringMemoryView, appaccess.PermPlatformResourceMonitoringConntrackView, appaccess.PermPlatformResourceMonitoringPodsView}}, true
	case id == "resource-comparison":
		return visibilityRule{permissions: []string{
			appaccess.PlatformActionPermission("workloads", "Deployment", "view"),
			appaccess.PlatformActionPermission("workloads", "Pod", "view"),
			appaccess.PlatformActionPermission("workloads", "ReplicaSet", "view"),
			appaccess.PlatformActionPermission("workloads", "ReplicationController", "view"),
			appaccess.PlatformActionPermission("workloads", "StatefulSet", "view"),
			appaccess.PlatformActionPermission("workloads", "DaemonSet", "view"),
			appaccess.PlatformActionPermission("workloads", "Job", "view"),
			appaccess.PlatformActionPermission("workloads", "CronJob", "view"),
			appaccess.PlatformActionPermission("configuration", "ConfigMap", "view"),
		}}, true
	case strings.HasPrefix(id, "resource-monitoring-"):
		if permissionKey, ok := resourceMonitoringMenuPermissions[strings.TrimPrefix(id, "resource-monitoring-")]; ok {
			return visibilityRule{requiredPermissions: []string{appaccess.PermPlatformNodesView}, permissions: []string{permissionKey}}, true
		}
		return visibilityRule{}, false
	case id == "network":
		return visibilityRule{permissions: platformResourceViewPermissions("network")}, true
	case id == "storage":
		return visibilityRule{permissions: platformResourceViewPermissions("storage")}, true
	case id == "platform-access-control":
		return visibilityRule{permissions: platformResourceViewPermissions("access-control")}, true
	default:
		return visibilityRule{}, false
	}
}

func platformResourceViewPermissions(group string) []string {
	permissions := make([]string, 0)
	for _, resource := range platformResourceMenus {
		if resource.group == group {
			permissions = append(permissions, appaccess.PlatformActionPermission(resource.group, resource.kind, "view"))
		}
	}
	if group == "workloads" {
		permissions = append(permissions, appaccess.PermPlatformWorkloadsOverviewView)
	}
	if group == "network" {
		permissions = append(permissions, appaccess.PermPlatformNetworkTopologyView)
	}
	return permissions
}

func isVisibleByPermissions(item domainmenu.Record, permissionKeys []string) bool {
	if workbenchPermission := workbenchPermissionForMenu(item); workbenchPermission != "" && !slices.Contains(permissionKeys, workbenchPermission) {
		return false
	}
	rule, ok := permissionRuleForMenu(item)
	if !ok {
		return false
	}
	for _, permissionKey := range rule.requiredPermissions {
		if !slices.Contains(permissionKeys, permissionKey) {
			return false
		}
	}
	for _, permissionKey := range rule.permissions {
		if slices.Contains(permissionKeys, permissionKey) {
			return true
		}
	}
	return false
}

// PermissionRuleKeys exposes the configured visibility permission keys for one
// built-in menu so bootstrap and parity guard tests can verify coverage and
// active-permission alignment without duplicating visibility rules.
func PermissionRuleKeys(item domainmenu.Record) (permissions []string, required []string, mapped bool) {
	rule, ok := permissionRuleForMenu(item)
	if !ok {
		return nil, nil, false
	}
	return append([]string(nil), rule.permissions...), append([]string(nil), rule.requiredPermissions...), true
}
