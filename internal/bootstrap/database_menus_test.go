package bootstrap

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	accessapp "github.com/opensoha/soha/internal/application/access"
	menuapp "github.com/opensoha/soha/internal/application/menu"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
)

func TestAllBuiltinMenuSeedsHaveActiveVisibilityRules(t *testing.T) {
	seeds := defaultMenuSeeds()
	if len(seeds) == 0 {
		t.Fatal("defaultMenuSeeds returned empty slice")
	}
	for _, seed := range seeds {
		rec := domainmenu.Record{
			ID:       seed.ID,
			ParentID: seed.ParentID,
			Path:     seed.Path,
			Enabled:  seed.Enabled,
		}
		perms, required, mapped := menuapp.PermissionRuleKeys(rec)
		if !mapped {
			t.Errorf("built-in menu seed %q (path=%q) has no rule in menu visibility.go", seed.ID, seed.Path)
			continue
		}
		for _, key := range append(perms, required...) {
			if !accessapp.IsActiveAssignablePermission(key) {
				t.Errorf("built-in menu seed %q visibility rule references non-active permission %q", seed.ID, key)
			}
		}
	}
	if _, _, mapped := menuapp.PermissionRuleKeys(domainmenu.Record{ID: "unmapped-orphan-menu", Path: "/unmapped"}); mapped {
		t.Fatal("expected unmapped orphan menu to return mapped=false")
	}
}

func TestDefaultComputeWorkbenchSectionsDoNotUseObservabilityGrouping(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		switch item.ID {
		case "compute-workbench", "compute-workbench-overview", "compute-workbench-tasks-operations":
			if item.Section != "" {
				t.Fatalf("compute menu %s section = %q, want empty", item.ID, item.Section)
			}
		}
	}
}

func TestDefaultDeliveryMenuSeedsUseTaskSpecificIcons(t *testing.T) {
	want := map[string]string{
		"delivery-overview":              "gauge",
		"builds":                         "blocks",
		"release-board":                  "activity",
		"delivery-testing":               "shield",
		"delivery-analysis":              "inspect",
		"release-bundles":                "clipboard-list",
		"releases":                       "file-clock",
		"delivery-blueprints":            "puzzle",
		"build-templates":                "code",
		"workflow-templates":             "sync",
		"delivery-environment-directory": "cluster",
		"registries":                     "storage",
		"delivery-templates":             "boxes",
		"delivery-infrastructure":        "wrench",
	}
	used := make(map[string]string, len(want))
	for _, item := range defaultMenuSeeds() {
		expected, ok := want[item.ID]
		if !ok {
			continue
		}
		if item.IconKey != expected {
			t.Fatalf("delivery menu %s icon = %q, want %q", item.ID, item.IconKey, expected)
		}
		if previousID, exists := used[item.IconKey]; exists {
			t.Fatalf("delivery menus %s and %s reuse icon %q", previousID, item.ID, item.IconKey)
		}
		used[item.IconKey] = item.ID
		delete(want, item.ID)
	}
	if len(want) != 0 {
		t.Fatalf("delivery menu seeds missing: %v", want)
	}
}

func TestDefaultDeliveryMenuSeedsRemoveRedundantWorkflowLists(t *testing.T) {
	removed := map[string]bool{"execution-tasks": true, "workflows": true}
	for _, item := range defaultMenuSeeds() {
		if removed[item.ID] {
			t.Fatalf("redundant delivery menu remains seeded: %s", item.ID)
		}
	}
}

func TestWorkflowCenterReplacesDeliveryBatchMenuSeeds(t *testing.T) {
	found := false
	for _, item := range defaultMenuSeeds() {
		if item.ID == "delivery-workflows" || item.ID == "delivery-batches" {
			t.Fatalf("obsolete delivery menu is still seeded: %#v", item)
		}
		if item.ID == "release-board" {
			found = item.Path == "/release-board" && item.LabelZH == "工作流中心" && item.Enabled
		}
	}
	if !found {
		t.Fatal("workflow center menu is missing")
	}
}

func TestDeliveryWorkbenchSeedsExposeHubEntries(t *testing.T) {
	want := map[string]struct {
		path    string
		labelZH string
		labelEN string
		section string
		sort    int
	}{
		"delivery-overview":       {path: "/delivery/overview", labelZH: "总览", labelEN: "Overview", section: "", sort: 0},
		"builds":                  {path: "/applications", labelZH: "应用中心", labelEN: "Application Center", section: "delivery", sort: 10},
		"release-board":           {path: "/release-board", labelZH: "工作流中心", labelEN: "Workflow Center", section: "delivery", sort: 20},
		"delivery-testing":        {path: "/delivery/testing", labelZH: "测试中心", labelEN: "Testing Center", section: "delivery", sort: 30},
		"execution-history":       {path: "/execution-history", labelZH: "交付记录", labelEN: "Delivery Records", section: "delivery-records", sort: 10},
		"release-bundles":         {path: "/delivery/release-bundles", labelZH: "制品中心", labelEN: "Artifact Center", section: "delivery-records", sort: 20},
		"delivery-templates":      {path: "/delivery/templates", labelZH: "模板中心", labelEN: "Template Center", section: "delivery-platform", sort: 10},
		"delivery-infrastructure": {path: "/delivery/infrastructure", labelZH: "基础设施", labelEN: "Infrastructure", section: "delivery-platform", sort: 20},
	}

	seeds := defaultMenuSeeds()
	byID := make(map[string]menuSeed, len(seeds))
	for _, item := range seeds {
		byID[item.ID] = item
	}
	for id, expected := range want {
		item, ok := byID[id]
		if !ok {
			t.Fatalf("delivery hub menu %q is missing", id)
		}
		if !item.Enabled || item.Path != expected.path || item.LabelZH != expected.labelZH || item.LabelEN != expected.labelEN || item.Section != expected.section || item.SortOrder != expected.sort {
			t.Fatalf("delivery hub menu %s = enabled %v path %q labels %q/%q section %q sort %d", id, item.Enabled, item.Path, item.LabelZH, item.LabelEN, item.Section, item.SortOrder)
		}
	}

	for _, id := range []string{
		"delivery-analysis",
		"releases",
		"delivery-blueprints",
		"build-templates",
		"deployment-templates",
		"workflow-templates",
		"delivery-environment-directory",
		"registries",
	} {
		item, ok := byID[id]
		if !ok {
			t.Fatalf("legacy delivery menu %q is missing", id)
		}
		if item.Enabled {
			t.Fatalf("legacy delivery menu %q must stay disabled", id)
		}
	}
}

func TestReconcileConsolidatedDeliveryMenusUpdatesUpgradeRows(t *testing.T) {
	db, mock := newMockBootstrapDB(t)
	now := time.Now().UTC()
	seeds := defaultMenuSeeds()
	enabled := map[string]bool{
		"delivery-overview": true, "builds": true, "release-board": true, "delivery-testing": true,
		"execution-history": true, "release-bundles": true, "delivery-templates": true, "delivery-infrastructure": true,
		"delivery-analysis": false, "releases": false, "delivery-blueprints": false, "build-templates": false,
		"deployment-templates": false, "workflow-templates": false, "delivery-environment-directory": false, "registries": false,
	}
	for _, item := range seeds {
		wantEnabled, ok := enabled[item.ID]
		if !ok {
			continue
		}
		mock.ExpectExec(`UPDATE menus SET label_zh = \$1, label_en = \$2, icon_key = \$3, section = \$4, sort_order = \$5, enabled = \$6, updated_at = \$7 WHERE id = \$8`).
			WithArgs(item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, wantEnabled, now, item.ID).
			WillReturnResult(sqlmock.NewResult(0, 1))
		delete(enabled, item.ID)
	}
	if len(enabled) != 0 {
		t.Fatalf("missing consolidated seeds: %v", enabled)
	}
	if err := reconcileConsolidatedDeliveryMenus(t.Context(), db, seeds, now); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInternalWorkbenchOverviewSeedUsesCanonicalPath(t *testing.T) {
	paths := map[string]string{}
	for _, item := range builtinMenuSeeds {
		if item.ID == "identity" || item.ID == "identity-overview" {
			paths[item.ID] = item.Path
		}
	}
	if paths["identity"] != "/internal-workbench" {
		t.Fatalf("internal workbench seed path = %q", paths["identity"])
	}
	if paths["identity-overview"] != "/internal-workbench/overview" {
		t.Fatalf("internal workbench overview seed path = %q", paths["identity-overview"])
	}
}

func TestNetworkAccessMenuSeedsLiveUnderInternalWorkbench(t *testing.T) {
	want := map[string]struct {
		parent  string
		path    string
		section string
		labelZH string
		labelEN string
		sort    int
	}{
		"network-access-vpn-profiles":           {parent: "network-access-vpn", path: "/network-access/vpn/profiles", section: "vpn", labelZH: "VPN 连接方案", labelEN: "VPN Profiles", sort: 10},
		"network-access-vpn-selection-policies": {parent: "network-access-vpn", path: "/network-access/vpn/selection-policies", section: "vpn", labelZH: "VPN Auto 策略", labelEN: "VPN Auto Policies", sort: 20},
		"network-access-vpn-dashboard":          {parent: "network-access-monitoring", path: "/network-access/vpn/dashboard", section: "vpn", labelZH: "VPN 看板", labelEN: "VPN Dashboard", sort: 30},
		"network-access-content-transfers":      {parent: "identity", path: "/network-access/content-transfers", section: "endpoint", labelZH: "受管内容传输", labelEN: "Managed Content Transfers", sort: 20},
		"network-access-devices":                {parent: "identity", path: "/network-access/devices", section: "endpoint", labelZH: "终端资产", labelEN: "Endpoint Assets", sort: 10},
		"network-access-user-admission":         {parent: "identity", path: "/network-access/user-admission", section: "network", labelZH: "用户入网", labelEN: "User Admission", sort: 10},
		"network-access-settings":               {parent: "identity", path: "/network-access/settings", section: "network", labelZH: "入网配置", labelEN: "Admission Configuration", sort: 20},
		"network-access-endpoint-onboarding":    {parent: "identity", path: "/network-access/endpoint-onboarding", section: "network", labelZH: "终端入网", labelEN: "Endpoint Onboarding", sort: 25},
		"network-access-endpoint-response":      {parent: "identity", path: "/network-access/endpoint-response", section: "network", labelZH: "终端联动", labelEN: "Endpoint Response", sort: 30},
		"network-access-sites":                  {parent: "network-access-infrastructure", path: "/network-access/sites", section: "vpn", labelZH: "站点", labelEN: "Sites", sort: 10},
		"network-access-spaces":                 {parent: "network-access-infrastructure", path: "/network-access/spaces", section: "vpn", labelZH: "网络空间", labelEN: "Network Spaces", sort: 20},
		"network-access-resources":              {parent: "identity", path: "/network-access/resources", section: "vpn", labelZH: "网络资源", labelEN: "Network Resources", sort: 20},
		"network-access-gateways":               {parent: "network-access-infrastructure", path: "/network-access/gateways", section: "vpn", labelZH: "网关", labelEN: "Gateways", sort: 30},
		"network-access-site-profile-bindings":  {parent: "network-access-controls", path: "/network-access/site-profile-bindings", section: "vpn", labelZH: "接入等级", labelEN: "Access Levels", sort: 30},
		"network-access-access-grants":          {parent: "network-access-controls", path: "/network-access/access-grants", section: "vpn", labelZH: "访问授权", labelEN: "Access Grants", sort: 20},
		"network-access-policy":                 {parent: "network-access-controls", path: "/network-access/policy", section: "vpn", labelZH: "策略", labelEN: "Policies", sort: 10},
		"network-access-sessions":               {parent: "network-access-monitoring", path: "/network-access/sessions", section: "vpn", labelZH: "会话", labelEN: "Sessions", sort: 10},
		"network-access-enrollments":            {parent: "identity", path: "/network-access/enrollments", section: "vpn", labelZH: "运行时接入", labelEN: "Runtime Access", sort: 60},
		"network-access-telemetry":              {parent: "network-access-monitoring", path: "/network-access/telemetry", section: "vpn", labelZH: "遥测", labelEN: "Telemetry", sort: 20},
		"network-access-mihomo-profiles":        {parent: "identity", path: "/network-access/mihomo-profiles", section: "proxy", labelZH: "代理隧道", labelEN: "Proxy Tunnels", sort: 10},
		"network-access-proxy-instances":        {parent: "identity", path: "/network-access/proxy-instances", section: "proxy", labelZH: "代理实例", labelEN: "Proxy Instances", sort: 15},
		"network-access-proxy-overview":         {parent: "identity", path: "/network-access/proxy-overview", section: "proxy", labelZH: "流量概览", labelEN: "Traffic Overview", sort: 20},
		"network-access-proxy-connections":      {parent: "identity", path: "/network-access/proxy-connections", section: "proxy", labelZH: "活动连接", labelEN: "Active Connections", sort: 30},
	}

	for _, item := range builtinMenuSeeds {
		expected, ok := want[item.ID]
		if !ok {
			continue
		}
		if item.ParentID != expected.parent || item.Path != expected.path || item.Section != expected.section || item.LabelZH != expected.labelZH || item.LabelEN != expected.labelEN || item.SortOrder != expected.sort {
			t.Fatalf("network access seed %s = parent %q path %q section %q labels %q/%q sort %d", item.ID, item.ParentID, item.Path, item.Section, item.LabelZH, item.LabelEN, item.SortOrder)
		}
		delete(want, item.ID)
	}
	if len(want) != 0 {
		t.Fatalf("network access menu seeds missing: %v", want)
	}
	for _, item := range builtinMenuSeeds {
		switch item.ID {
		case "network-access-wifi", "network-access-wired", "network-access-radius-services", "network-access-ssids", "network-access-nas-bindings":
			t.Fatalf("legacy or tab child menu remains seeded: %s", item.ID)
		}
	}
}

func TestNetworkNavigationHasSixEntriesAndPreservesLeafPaths(t *testing.T) {
	want := map[string]string{
		"network-access-infrastructure": "/network-access/infrastructure",
		"network-access-resources":      "/network-access/resources",
		"network-access-controls":       "/network-access/controls",
		"network-access-vpn":            "/network-access/vpn",
		"network-access-monitoring":     "/network-access/monitoring",
		"network-access-enrollments":    "/network-access/enrollments",
	}
	for _, item := range defaultMenuSeeds() {
		if item.ParentID != "identity" || item.Section != "vpn" {
			continue
		}
		path, ok := want[item.ID]
		if !ok || item.Path != path || !item.Enabled {
			t.Fatalf("unexpected VPN entry: %#v", item)
		}
		delete(want, item.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing scene entries: %v", want)
	}
}

func TestNetworkClassMenuSeedsOrderIngressClassesAfterIngresses(t *testing.T) {
	seeds := defaultMenuSeeds()
	sorts := map[string]int{}
	for _, item := range seeds {
		sorts[item.ID] = item.SortOrder
	}
	if sorts["network-ingressclasses"] != sorts["network-ingresses"]+1 || sorts["network-gateway-api-gatewayclasses"] != sorts["network-ingressclasses"]+1 {
		t.Fatal("IngressClasses must immediately follow Ingresses")
	}
}
