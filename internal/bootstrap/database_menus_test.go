package bootstrap

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	accessapp "github.com/opensoha/soha/internal/application/access"
	menuapp "github.com/opensoha/soha/internal/application/menu"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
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

func TestAllBuiltinMenuSeedsHaveUniquePaths(t *testing.T) {
	seen := make(map[string]string)
	for _, seed := range defaultMenuSeeds() {
		if prevID, exists := seen[seed.Path]; exists {
			t.Errorf("duplicate menu seed path %q shared by %q and %q (violates menus_path_key)", seed.Path, prevID, seed.ID)
			continue
		}
		seen[seed.Path] = seed.ID
	}
}

func TestDefaultComputeWorkbenchSectionsDoNotUseObservabilityGrouping(t *testing.T) {
	for _, item := range defaultMenuSeeds() {
		switch item.ID {
		case "compute-workbench", "compute-workbench-overview":
			if item.Section != "" {
				t.Fatalf("compute menu %s section = %q, want empty", item.ID, item.Section)
			}
		}
	}
}

func TestDefaultDeliveryMenuSeedsUseTaskSpecificIcons(t *testing.T) {
	want := map[string]string{
		"delivery-overview":             "gauge",
		"delivery-applications":         "blocks",
		"delivery-workflows":            "activity",
		"delivery-batches":              "history",
		"delivery-execution-tasks":      "file-clock",
		"delivery-analysis":             "inspect",
		"delivery-test-plans":           "clipboard-list",
		"delivery-test-runs":            "radio-tower",
		"delivery-quality-gates":        "shield",
		"delivery-release-bundles":      "boxes",
		"delivery-artifacts":            "image",
		"delivery-channels":             "megaphone",
		"delivery-blueprints":           "puzzle",
		"delivery-deployment-templates": "panels-top-left",
		"delivery-build-templates":      "code",
		"delivery-workflow-templates":   "sync",
		"delivery-environments":         "cluster",
		"delivery-registries":           "storage",
		"delivery-runners":              "server",
		"delivery-signing-keys":         "key",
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

func TestDefaultDeliveryMenuSeedsRemoveRetiredLegacyMenus(t *testing.T) {
	removed := map[string]bool{
		"execution-tasks":                true,
		"workflows":                      true,
		"builds":                         true,
		"release-board":                  true,
		"delivery-testing":               true,
		"execution-history":              true,
		"release-bundles":                true,
		"delivery-templates":             true,
		"delivery-infrastructure":        true,
		"delivery-onboarding":            true,
		"delivery-manifest-library":      true,
		"releases":                       true,
		"build-templates":                true,
		"deployment-templates":           true,
		"workflow-templates":             true,
		"delivery-environment-directory": true,
		"registries":                     true,
	}
	for _, item := range defaultMenuSeeds() {
		if removed[item.ID] {
			t.Fatalf("retired delivery menu remains seeded: %s", item.ID)
		}
	}
}

func TestDeliveryWorkbenchSeedsExposeCanonicalEntries(t *testing.T) {
	want := map[string]struct {
		path    string
		labelZH string
		labelEN string
		section string
		sort    int
	}{
		"delivery-overview":             {path: "/delivery/overview", labelZH: "总览", labelEN: "Overview", section: "", sort: 0},
		"delivery-applications":         {path: "/applications", labelZH: "应用中心", labelEN: "Application Center", section: "delivery", sort: 10},
		"delivery-workflows":            {path: "/delivery/workflows", labelZH: "工作流", labelEN: "Workflows", section: "delivery", sort: 20},
		"delivery-batches":              {path: "/delivery/batches", labelZH: "交付批次", labelEN: "Delivery Batches", section: "delivery", sort: 30},
		"delivery-execution-tasks":      {path: "/delivery/execution-tasks", labelZH: "执行队列", labelEN: "Execution Queue", section: "delivery", sort: 40},
		"delivery-analysis":             {path: "/delivery/analysis", labelZH: "问题分析", labelEN: "Issue Analysis", section: "delivery", sort: 50},
		"delivery-test-plans":           {path: "/delivery/test-plans", labelZH: "测试计划", labelEN: "Test Plans", section: "delivery-quality-artifacts", sort: 10},
		"delivery-test-runs":            {path: "/delivery/test-runs", labelZH: "测试记录", labelEN: "Test Runs", section: "delivery-quality-artifacts", sort: 20},
		"delivery-quality-gates":        {path: "/delivery/quality-gates", labelZH: "质量门禁", labelEN: "Quality Gates", section: "delivery-quality-artifacts", sort: 30},
		"delivery-release-bundles":      {path: "/delivery/release-bundles", labelZH: "版本包", labelEN: "Release Bundles", section: "delivery-quality-artifacts", sort: 40},
		"delivery-artifacts":            {path: "/delivery/artifacts", labelZH: "制品清单", labelEN: "Artifacts", section: "delivery-quality-artifacts", sort: 50},
		"delivery-channels":             {path: "/delivery/channels", labelZH: "渠道分发", labelEN: "Channels", section: "delivery-quality-artifacts", sort: 60},
		"delivery-blueprints":           {path: "/delivery/blueprints", labelZH: "应用蓝图", labelEN: "Blueprints", section: "delivery-templates", sort: 10},
		"delivery-deployment-templates": {path: "/delivery/deployment-templates", labelZH: "部署模板", labelEN: "Deployment Templates", section: "delivery-templates", sort: 20},
		"delivery-build-templates":      {path: "/delivery/build-templates", labelZH: "构建模板", labelEN: "Build Templates", section: "delivery-templates", sort: 30},
		"delivery-workflow-templates":   {path: "/delivery/workflow-templates", labelZH: "流程模板", labelEN: "Workflow Templates", section: "delivery-templates", sort: 40},
		"delivery-environments":         {path: "/delivery/environments", labelZH: "环境目录", labelEN: "Environments", section: "delivery-platform", sort: 10},
		"delivery-registries":           {path: "/delivery/registries", labelZH: "镜像仓库", labelEN: "Registries", section: "delivery-platform", sort: 20},
		"delivery-runners":              {path: "/delivery/runners", labelZH: "运行器池", labelEN: "Runner Pools", section: "delivery-platform", sort: 30},
		"delivery-signing-keys":         {path: "/delivery/signing-keys", labelZH: "验签密钥", labelEN: "Signing Keys", section: "delivery-platform", sort: 40},
	}

	seeds := defaultMenuSeeds()
	byID := make(map[string]menuSeed, len(seeds))
	for _, item := range seeds {
		byID[item.ID] = item
	}
	for id, expected := range want {
		item, ok := byID[id]
		if !ok {
			t.Fatalf("delivery menu %q is missing", id)
		}
		if !item.Enabled || item.Path != expected.path || item.LabelZH != expected.labelZH || item.LabelEN != expected.labelEN || item.Section != expected.section || item.SortOrder != expected.sort {
			t.Fatalf("delivery menu %s = enabled %v path %q labels %q/%q section %q sort %d", id, item.Enabled, item.Path, item.LabelZH, item.LabelEN, item.Section, item.SortOrder)
		}
	}
}

func TestReconcileConsolidatedDeliveryMenusUpdatesUpgradeRows(t *testing.T) {
	db, mock := newMockBootstrapDB(t)
	now := time.Now().UTC()
	seeds := defaultMenuSeeds()

	mock.ExpectExec(`UPDATE menus SET parent_id = NULL, updated_at = \$1 WHERE parent_id IN .* AND id NOT IN .*`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM menu_role_bindings WHERE menu_id IN .*`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM menus WHERE id IN .*`).
		WillReturnResult(sqlmock.NewResult(0, 0))

	for _, required := range []string{"execution-tasks", "workflows", "application-environments"} {
		found := false
		for _, id := range retiredDeliveryWorkbenchMenuIDs {
			if id == required {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("retiredDeliveryWorkbenchMenuIDs missing %q", required)
		}
	}

	remaining := len(canonicalDeliveryWorkbenchMenuIDs)
	for _, item := range seeds {
		if _, ok := canonicalDeliveryWorkbenchMenuIDs[item.ID]; !ok {
			continue
		}
		mock.ExpectExec(`(?s)INSERT INTO menus \(id, parent_id, path, label_zh, label_en, icon_key, section, sort_order, enabled, created_at, updated_at\) VALUES \(\$1, \$2, \$3, \$4, \$5, \$6, \$7, \$8, \$9, \$10, \$11\) ON CONFLICT \(id\) DO UPDATE SET parent_id = EXCLUDED\.parent_id, path = EXCLUDED\.path, label_zh = EXCLUDED\.label_zh, label_en = EXCLUDED\.label_en, icon_key = EXCLUDED\.icon_key, section = EXCLUDED\.section, sort_order = EXCLUDED\.sort_order, enabled = EXCLUDED\.enabled, updated_at = EXCLUDED\.updated_at`).
			WithArgs(item.ID, nullableMenu(item.ParentID), item.Path, item.LabelZH, item.LabelEN, item.IconKey, item.Section, item.SortOrder, item.Enabled, now, now).
			WillReturnResult(sqlmock.NewResult(0, 1))
		remaining--
	}
	if remaining != 0 {
		t.Fatalf("missing canonical delivery seeds: %d", remaining)
	}
	if err := reconcileConsolidatedDeliveryMenus(t.Context(), db, seeds, now); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReconcileRetiredSettingsMenusDeletesBrandingArtifacts(t *testing.T) {
	db, mock := newMockBootstrapDB(t)

	mock.ExpectExec(`DELETE FROM menu_role_bindings WHERE menu_id IN .*`).
		WithArgs("settings-branding").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM menus WHERE id IN .*`).
		WithArgs("settings-branding").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DELETE FROM app_settings WHERE setting_key = \$1`).
		WithArgs("branding.console").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := reconcileRetiredSettingsMenus(t.Context(), db); err != nil {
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

func TestFilterSeedMenusByModulesHandlesAssetAndCMDBAlias(t *testing.T) {
	hasMenu := func(items []menuSeed, id string) bool {
		for _, item := range items {
			if item.ID == id {
				return true
			}
		}
		return false
	}

	seeds := defaultMenuSeeds()
	cases := []struct {
		name  string
		asset bool
		cmdb  bool
		want  bool
	}{
		{name: "asset enabled", asset: true, cmdb: false, want: true},
		{name: "cmdb alias enabled", asset: false, cmdb: true, want: true},
		{name: "both disabled", asset: false, cmdb: false, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var modules cfgpkg.ModulesConfig
			modules.Asset.Enabled = tc.asset
			modules.CMDB.Enabled = tc.cmdb
			filtered := filterSeedMenusByModules(seeds, modules)
			for _, id := range []string{
				"asset-workbench",
				"asset-overview",
				"asset-fixed",
				"asset-it",
				"asset-leased",
				"asset-consumables",
				"asset-discovery",
				"asset-requests",
				"asset-audits",
				"asset-contracts",
				"asset-lease-waste",
				"asset-master-data",
				"asset-labels",
				"asset-settings",
			} {
				if got := hasMenu(filtered, id); got != tc.want {
					t.Errorf("menu %s present = %t, want %t", id, got, tc.want)
				}
			}
			if hasMenu(filtered, "asset-items") {
				t.Errorf("retired menu asset-items must not be present")
			}
		})
	}
}
