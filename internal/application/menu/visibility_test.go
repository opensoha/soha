package menu

import (
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
)

func TestNodeMenuRequiresNodeBrowsePermission(t *testing.T) {
	item := domainmenu.Record{ID: "cluster-resources-nodes", Path: "/cluster-resources/nodes"}
	if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchPlatformView, appaccess.PermPlatformNodesMetricsView}) {
		t.Fatal("metrics permission granted node browsing")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchPlatformView, appaccess.PermPlatformNodesView}) {
		t.Fatal("node browse access unexpectedly requires metrics permission")
	}
}

func TestApplicationLoginRecordsRequireAuditAndInternalWorkbenchPermissions(t *testing.T) {
	item := domainmenu.Record{ID: "identity-login-records", Path: "/identity/login-records"}
	for _, auditPermission := range []string{appaccess.PermIdentityAuditView, appaccess.PermSystemAuditView} {
		if isVisibleByPermissions(item, []string{auditPermission}) {
			t.Fatal("application login records must require the internal workbench entry")
		}
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, auditPermission}) {
			t.Fatalf("login records unavailable with audit permission %s", auditPermission)
		}
	}
	if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermIdentityApplicationsView}) {
		t.Fatal("application visibility must not grant audit access")
	}
}

func TestApplicationMenusRequireDeliveryWorkbenchEntry(t *testing.T) {
	for _, item := range []domainmenu.Record{
		{ID: "delivery-applications", Path: "/applications"},
		{ID: "delivery-blueprints", Path: "/delivery/blueprints"},
	} {
		if isVisibleByPermissions(item, []string{appaccess.PermDeliveryApplicationsView}) {
			t.Fatalf("%s should require %s", item.ID, appaccess.PermWorkbenchDeliveryView)
		}
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryApplicationsView}) {
			t.Fatalf("%s should be visible when entry and page permissions are both present", item.ID)
		}
	}
}

func TestDeliveryBatchMenusRequireWorkflowAndWorkbenchPermissions(t *testing.T) {
	for _, item := range []domainmenu.Record{
		{ID: "delivery-workflows", Path: "/delivery/workflows"},
		{ID: "delivery-batches", Path: "/delivery/batches"},
	} {
		if isVisibleByPermissions(item, []string{appaccess.PermDeliveryWorkflowsView}) ||
			isVisibleByPermissions(item, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryApplicationsView}) {
			t.Fatalf("%s bypassed delivery workflow permissions", item.ID)
		}
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryWorkflowsView}) {
			t.Fatalf("%s unavailable to delivery workflow reader", item.ID)
		}
	}
}

func TestDeliveryEnvironmentDirectoryRequiresDeliveryWorkbench(t *testing.T) {
	item := domainmenu.Record{ID: "delivery-environments", Path: "/delivery/environments", Enabled: true}
	if isVisibleByPermissions(item, []string{appaccess.PermDeliveryApplicationEnvView}) ||
		!isVisibleByPermissions(item, []string{appaccess.PermDeliveryApplicationEnvView, appaccess.PermWorkbenchDeliveryView}) {
		t.Fatal("environment directory must require both the view and Delivery workbench permissions")
	}
}

func TestDeliveryWorkbenchTaskMenusUseAnyEvidencePermission(t *testing.T) {
	overviewMenu := domainmenu.Record{ID: "delivery-overview", Path: "/delivery/overview"}
	testPlansMenu := domainmenu.Record{ID: "delivery-test-plans", Path: "/delivery/test-plans"}
	testRunsMenu := domainmenu.Record{ID: "delivery-test-runs", Path: "/delivery/test-runs"}
	qualityGatesMenu := domainmenu.Record{ID: "delivery-quality-gates", Path: "/delivery/quality-gates"}
	analysisMenu := domainmenu.Record{ID: "delivery-analysis", Path: "/delivery/analysis"}
	runnersMenu := domainmenu.Record{ID: "delivery-runners", Path: "/delivery/runners"}
	signingKeysMenu := domainmenu.Record{ID: "delivery-signing-keys", Path: "/delivery/signing-keys"}

	if isVisibleByPermissions(testPlansMenu, []string{appaccess.PermDeliveryReleaseBundlesView}) {
		t.Fatalf("delivery test plans menu should require %s", appaccess.PermWorkbenchDeliveryView)
	}
	if !isVisibleByPermissions(overviewMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryApplicationEnvView}) {
		t.Fatal("delivery overview menu should accept any delivery summary permission")
	}
	if !isVisibleByPermissions(testPlansMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryReleaseBundlesView}) {
		t.Fatalf("delivery test plans menu should be visible with release bundle evidence permission")
	}
	if !isVisibleByPermissions(testRunsMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryExecutionTasksView}) {
		t.Fatalf("delivery test runs menu should be visible with execution task evidence permission")
	}
	if !isVisibleByPermissions(qualityGatesMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryWorkflowsView}) {
		t.Fatalf("delivery quality gates menu should be visible with workflow permission")
	}
	if !isVisibleByPermissions(analysisMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryReleaseBoardView}) {
		t.Fatalf("delivery analysis menu should be visible with release board evidence permission")
	}
	if !isVisibleByPermissions(runnersMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermSettingsSystemIntegrationsView}) {
		t.Fatalf("delivery runners menu should be visible with system integrations view permission")
	}
	if !isVisibleByPermissions(signingKeysMenu, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermSettingsSystemIntegrationsView}) {
		t.Fatalf("delivery signing keys menu should be visible with system integrations view permission")
	}

	buildTpl := domainmenu.Record{ID: "delivery-build-templates", Path: "/delivery/build-templates"}
	deployTpl := domainmenu.Record{ID: "delivery-deployment-templates", Path: "/delivery/deployment-templates"}
	wfTpl := domainmenu.Record{ID: "delivery-workflow-templates", Path: "/delivery/workflow-templates"}
	registries := domainmenu.Record{ID: "delivery-registries", Path: "/delivery/registries"}
	artifacts := domainmenu.Record{ID: "delivery-artifacts", Path: "/delivery/artifacts"}
	channels := domainmenu.Record{ID: "delivery-channels", Path: "/delivery/channels"}

	if isVisibleByPermissions(buildTpl, []string{appaccess.PermDeliveryBuildTemplatesView}) {
		t.Fatalf("build templates menu should require %s", appaccess.PermWorkbenchDeliveryView)
	}
	if !isVisibleByPermissions(buildTpl, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryBuildTemplatesView}) {
		t.Fatal("build templates menu should be visible with build template view permission")
	}
	if !isVisibleByPermissions(deployTpl, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryDeploymentTemplatesView}) {
		t.Fatal("deployment templates menu should be visible with deployment template view permission")
	}
	if !isVisibleByPermissions(wfTpl, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryWorkflowTemplatesView}) {
		t.Fatal("workflow templates menu should be visible with workflow template view permission")
	}
	if !isVisibleByPermissions(registries, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryRegistriesView}) {
		t.Fatal("registries menu should be visible with registries view permission")
	}
	if !isVisibleByPermissions(artifacts, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryReleaseBundlesView}) {
		t.Fatal("artifacts menu should be visible with release bundle view permission")
	}
	if !isVisibleByPermissions(channels, []string{appaccess.PermWorkbenchDeliveryView, appaccess.PermDeliveryReleaseBundlesView}) {
		t.Fatal("channels menu should be visible with release bundle view permission")
	}
}

func TestResourceMenusRequirePlatformWorkbenchEntry(t *testing.T) {
	item := domainmenu.Record{ID: "workloads", Path: "/workloads"}
	viewDeployments := appaccess.PermPlatformDeploymentView

	if isVisibleByPermissions(item, []string{viewDeployments}) {
		t.Fatalf("resource menu should require %s", appaccess.PermWorkbenchPlatformView)
	}
	if isVisibleByPermissions(item, []string{appaccess.PermWorkspaceResourceView, viewDeployments}) {
		t.Fatal("legacy workspace permission must not act as a workbench entry")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchPlatformView, viewDeployments}) {
		t.Fatalf("resource menu should be visible when entry and page permissions are both present")
	}
}

func TestKubernetesResourceMenusUseTheirExactViewPermission(t *testing.T) {
	entry := appaccess.PermWorkbenchPlatformView
	deployments := domainmenu.Record{ID: "workloads-deployments", Path: "/workloads/deployments"}
	statefulSets := domainmenu.Record{ID: "workloads-statefulsets", Path: "/workloads/statefulsets"}
	rbacRoles := domainmenu.Record{ID: "platform-access-control-roles", Path: "/platform-access-control/roles"}

	if !isVisibleByPermissions(deployments, []string{entry, appaccess.PermPlatformDeploymentView}) {
		t.Fatal("deployment menu should accept its exact view permission")
	}
	if isVisibleByPermissions(statefulSets, []string{entry, appaccess.PermPlatformDeploymentView}) {
		t.Fatal("statefulset menu must not borrow the deployment view permission")
	}
	if !isVisibleByPermissions(statefulSets, []string{entry, appaccess.PlatformActionPermission("workloads", "StatefulSet", "view")}) {
		t.Fatal("statefulset menu should accept its exact view permission")
	}
	if isVisibleByPermissions(rbacRoles, []string{entry}) {
		t.Fatal("Kubernetes RBAC menus must not fall back to role-name visibility")
	}
}

func TestKubernetesAggregateMenusUseTheirOwnViewPermission(t *testing.T) {
	entry := appaccess.PermWorkbenchPlatformView
	overview := domainmenu.Record{ID: "workloads-overview", Path: "/workloads/overview"}
	topology := domainmenu.Record{ID: "network-topology", Path: "/network/topology"}

	if isVisibleByPermissions(overview, []string{entry, appaccess.PermPlatformPodsView}) {
		t.Fatal("workloads overview must not borrow the pod view permission")
	}
	if !isVisibleByPermissions(overview, []string{entry, appaccess.PermPlatformWorkloadsOverviewView}) {
		t.Fatal("workloads overview should accept its exact view permission")
	}
	if !isVisibleByPermissions(topology, []string{entry, appaccess.PermPlatformNetworkTopologyView}) {
		t.Fatal("network topology should accept its exact view permission")
	}
}

func TestVirtualizationMenusRequireComputeWorkbenchEntry(t *testing.T) {
	item := domainmenu.Record{ID: "virtualization-workbench-vms", Path: "/compute/virtualization/vms"}

	if isVisibleByPermissions(item, []string{appaccess.PermVirtualizationVMsView}) {
		t.Fatalf("virtualization menu should require %s", appaccess.PermWorkbenchComputeView)
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationVMsView}) {
		t.Fatalf("virtualization menu should be visible when entry and page permissions are both present")
	}
	storage := domainmenu.Record{ID: "virtualization-workbench-storage", Path: "/compute/virtualization/storage"}
	if isVisibleByPermissions(storage, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationImagesView}) {
		t.Fatalf("virtualization storage menu must not borrow the image view permission")
	}
	if !isVisibleByPermissions(storage, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationStorageView}) {
		t.Fatalf("virtualization storage menu should use the storage view permission")
	}
}

func TestVirtualizationRootMenuVisibleWithAnyVirtualizationPermission(t *testing.T) {
	item := domainmenu.Record{ID: "virtualization-workbench", Path: "/compute/virtualization"}

	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationSyncView}) {
		t.Fatalf("virtualization root menu should be visible with any virtualization view permission")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationStorageView}) {
		t.Fatalf("virtualization root menu should be visible with storage view permission")
	}
}

func TestComputeRootUsesWorkbenchEntryPermission(t *testing.T) {
	for _, menuID := range []string{"compute-workbench", "compute-workbench-overview"} {
		item := domainmenu.Record{ID: menuID, Path: "/compute/overview"}
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchComputeView}) {
			t.Fatalf("%s should be visible with the Compute workbench entry permission", menuID)
		}
		if isVisibleByPermissions(item, []string{appaccess.PermVirtualizationImagesView}) {
			t.Fatalf("%s must stay hidden without the Compute workbench entry permission", menuID)
		}
	}
}

func TestCanonicalRouteMenusUseTheirRoutePermissions(t *testing.T) {
	tests := []struct {
		id         string
		path       string
		permission string
	}{
		{id: "platform-manifests", path: "/manifests", permission: appaccess.PermDeliveryApplicationsView},
		{id: "resource-comparison", path: "/resource-comparison", permission: appaccess.PlatformActionPermission("workloads", "Deployment", "view")},
		{id: "delivery-workflows", path: "/delivery/workflows", permission: appaccess.PermDeliveryWorkflowsView},
		{id: "monitoring-workbench-integrations", path: "/monitoring-workbench/integrations", permission: appaccess.PermObserveAlertIntegrationsView},
		{id: "monitoring-workbench-oncall-settings", path: "/monitoring-workbench/oncall/settings", permission: appaccess.PermObserveOncallView},
		{id: "docker-workbench-hosts", path: "/compute/runtimes/hosts", permission: appaccess.PermDockerHostsView},
		{id: "docker-workbench-projects", path: "/compute/runtimes/projects", permission: appaccess.PermDockerProjectsView},
		{id: "access-directory-sync", path: "/access/directory-sync", permission: appaccess.PermAccessDirectoryView},
	}

	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			item := domainmenu.Record{ID: test.id, Path: test.path}
			permissions := []string{test.permission}
			if entry := workbenchPermissionForMenu(item); entry != "" {
				permissions = append(permissions, entry)
			}
			if !isVisibleByPermissions(item, permissions) {
				t.Fatalf("%s should be visible with %v", test.id, permissions)
			}
		})
	}
}

func TestRetiredComputeTaskAndTemplateMenusHaveNoVisibilityRules(t *testing.T) {
	for _, tc := range []struct {
		id   string
		path string
	}{
		{id: "compute-workbench-tasks-operations", path: "/compute/tasks"},
		{id: "compute-workbench-tasks-sync", path: "/compute/tasks"},
		{id: "compute-workbench-tasks-build", path: "/compute/tasks"},
		{id: "docker-workbench-templates", path: "/compute/runtimes/templates"},
	} {
		item := domainmenu.Record{ID: tc.id, Path: tc.path}
		if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchComputeView, appaccess.PermVirtualizationOperationsView, appaccess.PermVirtualizationSyncManage, appaccess.PermDockerOperationsView, appaccess.PermDockerProjectsView}) {
			t.Fatalf("retired compute menu %s must not have a visibility rule", tc.id)
		}
	}
}

func TestAIGatewayTokenMenuRequiresAIWorkbenchEntryAndTokenPermission(t *testing.T) {
	item := domainmenu.Record{ID: "ai-gateway-tokens", Path: "/ai-gateway/tokens"}

	if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchAIView}) {
		t.Fatalf("AI Gateway token menu should require a token permission")
	}
	if isVisibleByPermissions(item, []string{appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view")}) {
		t.Fatalf("AI Gateway menu should require %s", appaccess.PermWorkbenchAIView)
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchAIView, appaccess.ManagedActionPermission(appaccess.PermAIGatewayTokensManage, "view")}) {
		t.Fatalf("AI Gateway token menu should be visible when entry and token view permissions are both present")
	}

	for _, settingsItem := range []domainmenu.Record{
		{ID: "settings-service-accounts", Path: "/settings/service-accounts"},
		{ID: "settings-personal-tokens", Path: "/settings/personal-tokens"},
	} {
		if isVisibleByPermissions(settingsItem, []string{appaccess.PermWorkbenchSettingsView}) {
			t.Fatalf("%s menu should require token view permission", settingsItem.ID)
		}
		if !isVisibleByPermissions(settingsItem, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermAIGatewayTokensView}) {
			t.Fatalf("%s menu should be visible when settings entry and token view permissions are present", settingsItem.ID)
		}
	}

	callLogsItem := domainmenu.Record{ID: "ai-gateway-call-logs", Path: "/ai-gateway/call-logs"}
	if !isVisibleByPermissions(callLogsItem, []string{appaccess.PermWorkbenchAIView, appaccess.PermAIGatewayRelayView}) {
		t.Fatalf("ai-gateway-call-logs menu should be visible with relay view permission")
	}
}

func TestCanonicalAIMenusUseExactReadPermissions(t *testing.T) {
	tests := []struct {
		id         string
		permission string
	}{
		{id: "ai-workbench-knowledge-pipelines", permission: appaccess.PermAIKnowledgeConnectorsView},
		{id: "ai-workbench-evaluation-lifecycle", permission: appaccess.PermAIEvaluationsView},
		{id: "ai-workbench-memory", permission: appaccess.PermAIMemoryView},
		{id: "ai-workbench-provider-fleet", permission: appaccess.PermAIAgentFleetView},
		{id: "ai-workbench-environments", permission: appaccess.PermAIEnvironmentsView},
		{id: "ai-workbench-production-operations", permission: appaccess.PermAIOperationsView},
	}
	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			item := domainmenu.Record{ID: test.id, Path: "/ai-workbench"}
			if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchAIView, test.permission}) {
				t.Fatalf("%s should be visible with %s", test.id, test.permission)
			}
		})
	}
}

func TestSkillsMCPAndDataSourceMenusUseIndependentPermissions(t *testing.T) {
	entry := appaccess.PermWorkbenchAIView
	capabilities := domainmenu.Record{ID: "ai-workbench-mcp", Path: "/ai-workbench/mcp"}
	dataSources := domainmenu.Record{ID: "ai-workbench-data-sources", Path: "/ai-workbench/data-sources"}
	skills := domainmenu.Record{ID: "ai-workbench-skills", Path: "/ai-workbench/skills"}

	if !isVisibleByPermissions(capabilities, []string{entry, appaccess.PermObserveAIView}) {
		t.Fatal("Tools & Capabilities menu should accept AI observe permission")
	}
	if !isVisibleByPermissions(capabilities, []string{entry, appaccess.PermAIDataSourcesView}) {
		t.Fatal("Tools & Capabilities menu should accept data-source view permission")
	}
	if !isVisibleByPermissions(capabilities, []string{entry, appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view")}) {
		t.Fatal("Tools & Capabilities menu should accept skills view permission")
	}
	if !isVisibleByPermissions(capabilities, []string{entry, appaccess.PermSettingsAIView}) {
		t.Fatal("Tools & Capabilities menu should retain settings AI compatibility")
	}
	if !isVisibleByPermissions(dataSources, []string{entry, appaccess.PermAIDataSourcesView}) {
		t.Fatal("legacy Data Sources menu rule should retain its view permission")
	}
	if !isVisibleByPermissions(skills, []string{entry, appaccess.ManagedActionPermission(appaccess.PermAIGatewaySkillsManage, "view")}) {
		t.Fatal("legacy Skills menu rule should retain its view permission")
	}
}

func TestAIGatewayChildMenusUseSpecificPermissions(t *testing.T) {
	manifest := domainmenu.Record{ID: "ai-gateway-manifest", Path: "/ai-gateway/manifest"}
	clients := domainmenu.Record{ID: "ai-gateway-clients", Path: "/ai-gateway/clients"}
	tokens := domainmenu.Record{ID: "ai-gateway-tokens", Path: "/ai-gateway/tokens"}
	governance := domainmenu.Record{ID: "ai-gateway-governance", Path: "/ai-gateway/governance"}
	callLogs := domainmenu.Record{ID: "ai-gateway-call-logs", Path: "/ai-gateway/call-logs"}

	if !isVisibleByPermissions(manifest, []string{appaccess.PermWorkbenchAIView, appaccess.PermAIGatewayView}) {
		t.Fatalf("AI Gateway manifest should be visible with view permission")
	}
	if isVisibleByPermissions(clients, []string{appaccess.PermWorkbenchAIView, appaccess.PermAIGatewayView}) {
		t.Fatalf("AI Gateway clients should require manage permission")
	}
	if !isVisibleByPermissions(clients, []string{appaccess.PermWorkbenchAIView, appaccess.ManagedActionPermission(appaccess.PermAIGatewayClientsManage, "view")}) {
		t.Fatalf("AI Gateway clients should be visible with clients view permission")
	}
	if !isVisibleByPermissions(tokens, []string{appaccess.PermWorkbenchAIView, appaccess.PermAIGatewayInvoke}) {
		t.Fatalf("AI Gateway tokens should be visible with invoke permission")
	}
	if !isVisibleByPermissions(governance, []string{appaccess.PermWorkbenchAIView, appaccess.ManagedActionPermission(appaccess.PermAIGatewayApprovalsManage, "view")}) {
		t.Fatalf("AI Gateway governance should be visible with a governance permission")
	}
	if !isVisibleByPermissions(callLogs, []string{appaccess.PermWorkbenchAIView, appaccess.PermAIGatewayView}) {
		t.Fatalf("AI Gateway call logs should be visible with view permission")
	}
}

func TestUnifiedAIWorkbenchRootAcceptsAIOrGatewayPermissions(t *testing.T) {
	root := domainmenu.Record{ID: "ai-workbench", Path: "/ai-workbench"}
	overview := domainmenu.Record{ID: "ai-workbench-overview", Path: "/ai-workbench/overview"}

	for _, permission := range []string{
		appaccess.PermObserveAIChatUse,
		appaccess.PermAIKnowledgeView,
		appaccess.PermAIContextInspect,
		appaccess.PermAIEvaluationsView,
		appaccess.PermAIGatewayView,
		appaccess.PermAIGatewayRelayView,
	} {
		permissions := []string{appaccess.PermWorkbenchAIView, permission}
		if !isVisibleByPermissions(root, permissions) || !isVisibleByPermissions(overview, permissions) {
			t.Fatalf("unified AI workbench should be visible with %s", permission)
		}
	}
}

func TestUnifiedAIWorkbenchLeafPermissionsStayNarrow(t *testing.T) {
	companion := domainmenu.Record{ID: "ai-workbench-companion", Path: "/ai-workbench/companion"}
	knowledge := domainmenu.Record{ID: "ai-workbench-knowledge", Path: "/ai-workbench/knowledge"}
	contextInspector := domainmenu.Record{ID: "ai-workbench-context", Path: "/ai-workbench/context"}
	evaluations := domainmenu.Record{ID: "ai-workbench-evaluations", Path: "/ai-workbench/evaluations"}
	relay := domainmenu.Record{ID: "ai-gateway-relay", Path: "/ai-gateway/relay"}
	entry := appaccess.PermWorkbenchAIView

	if isVisibleByPermissions(companion, []string{entry, appaccess.PermObserveAIView}) {
		t.Fatal("Companion should not inherit generic AI view permission")
	}
	if !isVisibleByPermissions(companion, []string{entry, appaccess.PermObserveAIChatUse}) {
		t.Fatal("Companion should accept AI chat permission")
	}
	if isVisibleByPermissions(knowledge, []string{entry, appaccess.PermObserveAIView}) {
		t.Fatal("Knowledge Center should not inherit generic AI view permission")
	}
	if !isVisibleByPermissions(knowledge, []string{entry, appaccess.PermAIKnowledgeView}) {
		t.Fatal("Knowledge Center should accept knowledge view permission")
	}
	if !isVisibleByPermissions(contextInspector, []string{entry, appaccess.PermAIContextInspect}) {
		t.Fatal("Context Inspector should accept context inspect permission")
	}
	if isVisibleByPermissions(evaluations, []string{entry, appaccess.PermAIKnowledgeView}) || isVisibleByPermissions(evaluations, []string{entry, appaccess.PermAIContextInspect}) {
		t.Fatal("Evaluation should not borrow knowledge or context permissions")
	}
	if !isVisibleByPermissions(evaluations, []string{entry, appaccess.PermAIEvaluationsView}) {
		t.Fatal("Evaluation should accept its dedicated view permission")
	}
	if isVisibleByPermissions(relay, []string{entry, appaccess.PermAIGatewayView}) {
		t.Fatal("model relay should require a relay-specific permission")
	}
	if !isVisibleByPermissions(relay, []string{entry, appaccess.PermAIGatewayRelayView}) {
		t.Fatal("model relay should accept relay view permission")
	}
}

func TestExtensionMarketplaceMenuRequiresPluginViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "settings-extensions-marketplace", Path: "/plugins/marketplace"}
	if isVisibleByPermissions(item, nil) {
		t.Fatalf("%s should require %s", item.ID, appaccess.PermPluginView)
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermPluginView}) {
		t.Fatalf("%s should be visible with plugin view permission", item.ID)
	}
}

func TestRuntimeConfigurationMenuRequiresRuntimeConfigViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "settings-runtime-configuration", Path: "/settings/runtime-configuration"}
	if isVisibleByPermissions(item, nil) {
		t.Fatalf("%s should require %s", item.ID, appaccess.PermSettingsRuntimeConfigView)
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSettingsRuntimeConfigView}) {
		t.Fatalf("%s should be visible with runtime config view permission", item.ID)
	}
}

func TestBackupMenuRequiresBackupViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "settings-backup", Path: "/settings/backup"}
	if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSettingsRuntimeConfigView}) {
		t.Fatal("runtime configuration permission exposed the backup menu")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSettingsBackupView}) {
		t.Fatal("backup view permission did not expose the backup menu")
	}
}

func TestSettingsOverviewVisibleWithManagementPermission(t *testing.T) {
	item := domainmenu.Record{ID: "settings-overview", Path: "/settings/overview"}
	if isVisibleByPermissions(item, nil) {
		t.Fatal("settings overview should require a management permission")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermAccessUsersView}) {
		t.Fatal("settings overview should be visible with access management permission")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSecretView}) {
		t.Fatal("settings overview should be visible with secret view permission")
	}
	for _, permission := range []string{
		appaccess.PermSettingsBackupView,
		appaccess.PermSystemOnlineUsersView,
		appaccess.PermSystemAuditView,
		appaccess.PermSystemOperationsView,
	} {
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, permission}) {
			t.Fatalf("settings overview should be visible with %s", permission)
		}
	}
	secretStore := domainmenu.Record{ID: "settings-secrets", Path: "/settings/secrets"}
	if !isVisibleByPermissions(secretStore, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSecretView}) {
		t.Fatal("secret store should be visible with secret view permission")
	}
}

func TestMonitoringWorkbenchPermissionDoesNotExposeSettingsCenter(t *testing.T) {
	settings := domainmenu.Record{ID: "settings", Path: "/settings"}
	if isVisibleByPermissions(settings, []string{appaccess.PermObserveMonitoringView}) {
		t.Fatal("monitoring workbench permission must not act as a settings-center permission")
	}
	monitoring := domainmenu.Record{ID: "monitoring-workbench", Path: "/monitoring-workbench"}
	if !isVisibleByPermissions(monitoring, []string{appaccess.PermWorkbenchMonitoringView, appaccess.PermObserveMonitoringView}) {
		t.Fatal("monitoring workbench must remain visible with observe permission")
	}
}

func TestMonitoringSignalMenusReuseMonitoringViewPermission(t *testing.T) {
	permissions := []string{appaccess.PermWorkbenchMonitoringView, appaccess.PermObserveMonitoringView}
	for _, id := range []string{"monitoring-workbench-metrics", "monitoring-workbench-traces", "monitoring-workbench-logs"} {
		item := domainmenu.Record{ID: id, Path: "/monitoring-workbench"}
		if !isVisibleByPermissions(item, permissions) {
			t.Fatalf("%s should reuse the monitoring view permission", id)
		}
	}
	if HasPermissionRule("monitoring-workbench-explore") {
		t.Fatal("removed Explore menu must not keep a permission visibility rule")
	}
}

func TestExtensionCenterVisibleWithPluginViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "settings-extensions", Path: "/settings/extensions"}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermPluginView}) {
		t.Fatalf("extension center should be visible with %s", appaccess.PermPluginView)
	}
}

func TestSystemMenusRequireSettingsWorkbenchEntry(t *testing.T) {
	item := domainmenu.Record{ID: "menus", Path: "/system/menus"}

	if isVisibleByPermissions(item, []string{appaccess.PermSystemMenusView}) {
		t.Fatal("system menu should require the settings workbench entry")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSettingsView, appaccess.PermSystemMenusView}) {
		t.Fatal("system menu should be visible with entry and page permissions")
	}
}

func TestSoftwareMenusRequirePackageViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "identity-software", Path: "/internal-workbench/software"}
	if isVisibleByPermissions(item, nil) {
		t.Fatalf("identity-software should require %s", appaccess.PermSoftwarePackageView)
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermSoftwarePackageView}) {
		t.Fatal("identity-software should be visible with software package view permission")
	}
}

func TestAppHostingGovernanceMenuRequiresAdminPermissionAndExcludesOrdinaryPublisher(t *testing.T) {
	item := domainmenu.Record{ID: "identity-app-hosting", Path: "/internal-workbench/app-hosting"}
	parent := domainmenu.Record{ID: "identity", Path: "/internal-workbench"}
	publisherPerms := []string{
		appaccess.PermWorkbenchHomeView,
		appaccess.PermIdentityPortalView,
		appaccess.PermAppHostingAppsView,
		appaccess.PermAppHostingAppsPublish,
	}
	if isVisibleByPermissions(item, publisherPerms) || isVisibleByPermissions(parent, publisherPerms) {
		t.Fatal("ordinary app publisher must not see internal-workbench or identity-app-hosting governance menu")
	}
	if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermAppHostingAdminView}) {
		t.Fatal("identity-app-hosting should be visible with security workbench and admin view permission")
	}
}

func TestNetworkAccessMenuRequiresWorkbenchAndAnyNetworkViewPermission(t *testing.T) {
	item := domainmenu.Record{ID: "network-access", Path: "/network-access"}
	if isVisibleByPermissions(item, []string{appaccess.PermNetworkAccessMihomoProfilesView}) {
		t.Fatal("network access should require the security workbench entry")
	}
	if !isVisibleByPermissions(item, []string{
		appaccess.PermWorkbenchSecurityView,
		appaccess.PermNetworkAccessMihomoProfilesView,
	}) {
		t.Fatal("network access should accept any network view permission")
	}
	if got := workbenchPermissionForMenu(item); got != appaccess.PermWorkbenchSecurityView {
		t.Fatalf("network access workbench permission = %q", got)
	}
}

func TestNASViewPermissionReachesManagedRADIUSOnly(t *testing.T) {
	permissions := []string{appaccess.PermWorkbenchSecurityView, "network_access.nas_bindings.view"}
	for _, id := range []string{"network-access", "network-access-settings", "network-access-radius-services"} {
		if !isVisibleByPermissions(domainmenu.Record{ID: id}, permissions) {
			t.Fatalf("NAS viewer cannot reach %s", id)
		}
	}
	for _, id := range []string{"network-access-sites", "network-access-enrollments"} {
		if isVisibleByPermissions(domainmenu.Record{ID: id}, permissions) {
			t.Fatalf("NAS viewer unexpectedly reaches %s", id)
		}
	}
}

func TestNetworkAccessLeafMenusRequireTheirOwnViewPermission(t *testing.T) {
	tests := []struct {
		id         string
		path       string
		permission string
	}{
		{id: "network-access-content-transfers", path: "/network-access/content-transfers", permission: "network_access.content_transfers.view"},
		{id: "network-access-devices", path: "/network-access/devices", permission: appaccess.PermNetworkAccessEndpointDevicesView},
		{id: "network-access-sites", path: "/network-access/sites", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-user-admission", path: "/network-access/user-admission", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-settings", path: "/network-access/settings", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-endpoint-onboarding", path: "/network-access/endpoint-onboarding", permission: appaccess.PermNetworkAccessEnrollmentsView},
		{id: "network-access-endpoint-onboarding", path: "/network-access/endpoint-onboarding", permission: appaccess.PermSoftwarePackageView},
		{id: "network-access-endpoint-response", path: "/network-access/endpoint-response", permission: "network_access.endpoint_response_policies.view"},
		{id: "network-access-endpoint-response", path: "/network-access/endpoint-response", permission: "network_access.endpoint_response_events.maintenance"},
		{id: "network-access-ssids", path: "/network-access/ssids", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-wifi", path: "/network-access/wifi", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-wired", path: "/network-access/wired", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-nas-bindings", path: "/network-access/nas-bindings", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-radius-services", path: "/network-access/radius-services", permission: appaccess.PermNetworkAccessEnrollmentsView},
		{id: "network-access-site-profile-bindings", path: "/network-access/site-profile-bindings", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-sessions", path: "/network-access/sessions", permission: appaccess.PermNetworkAccessSitesView},
		{id: "network-access-telemetry", path: "/network-access/telemetry", permission: appaccess.PermNetworkAccessTelemetryView},
		{id: "network-access-spaces", path: "/network-access/spaces", permission: appaccess.PermNetworkAccessSpacesView},
		{id: "network-access-resources", path: "/network-access/resources", permission: appaccess.PermNetworkAccessResourcesView},
		{id: "network-access-gateways", path: "/network-access/gateways", permission: appaccess.PermNetworkAccessGatewaysView},
		{id: "network-access-enrollments", path: "/network-access/enrollments", permission: appaccess.PermNetworkAccessEnrollmentsView},
		{id: "network-access-access-grants", path: "/network-access/access-grants", permission: appaccess.PermNetworkAccessAccessGrantsView},
		{id: "network-access-policy", path: "/network-access/policy", permission: appaccess.PermNetworkAccessPolicyView},
		{id: "network-access-mihomo-profiles", path: "/network-access/mihomo-profiles", permission: appaccess.PermNetworkAccessMihomoProfilesView},
		{id: "network-access-proxy-instances", path: "/network-access/proxy-instances", permission: appaccess.PermNetworkAccessProxyInstancesView},
		{id: "network-access-proxy-overview", path: "/network-access/proxy-overview", permission: appaccess.PermNetworkAccessProxyInstancesView},
	}

	for _, test := range tests {
		t.Run(test.id, func(t *testing.T) {
			item := domainmenu.Record{ID: test.id, Path: test.path}
			if isVisibleByPermissions(item, []string{test.permission}) {
				t.Fatal("menu should require the security workbench entry")
			}
			if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView}) {
				t.Fatal("menu should require its view permission")
			}
			if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, test.permission}) {
				t.Fatal("menu should be visible with workbench and view permissions")
			}
		})
	}

	t.Run("network-access-proxy-connections", func(t *testing.T) {
		item := domainmenu.Record{ID: "network-access-proxy-connections", Path: "/network-access/proxy-connections"}
		if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermNetworkAccessProxyInstancesView}) {
			t.Fatal("proxy connections menu should also require proxy_connections.view")
		}
		if isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermNetworkAccessProxyConnectionsView}) {
			t.Fatal("proxy connections menu should also require proxy_instances.view")
		}
		if !isVisibleByPermissions(item, []string{appaccess.PermWorkbenchSecurityView, appaccess.PermNetworkAccessProxyInstancesView, appaccess.PermNetworkAccessProxyConnectionsView}) {
			t.Fatal("proxy connections menu should be visible with workbench, proxy_instances.view, and proxy_connections.view")
		}
	})
}

func TestWorkbenchEntryPermissionsAreMappedIndependently(t *testing.T) {
	tests := []struct {
		path       string
		permission string
	}{
		{path: "/portal", permission: appaccess.PermWorkbenchHomeView},
		{path: "/workloads", permission: appaccess.PermWorkbenchPlatformView},
		{path: "/compute", permission: appaccess.PermWorkbenchComputeView},
		{path: "/applications", permission: appaccess.PermWorkbenchDeliveryView},
		{path: "/ai-workbench", permission: appaccess.PermWorkbenchAIView},
		{path: "/monitoring-workbench", permission: appaccess.PermWorkbenchMonitoringView},
		{path: "/settings", permission: appaccess.PermWorkbenchSettingsView},
		{path: "/internal-workbench", permission: appaccess.PermWorkbenchSecurityView},
	}
	for _, test := range tests {
		if got := workbenchPermissionForMenu(domainmenu.Record{Path: test.path}); got != test.permission {
			t.Fatalf("workbenchPermissionForMenu(%q) = %q, want %q", test.path, got, test.permission)
		}
	}
}
