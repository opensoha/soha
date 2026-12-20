package menu

import (
	"context"
	"testing"

	appaccess "github.com/opensoha/soha/internal/application/access"
	domainidentity "github.com/opensoha/soha/internal/domain/identity"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
)

type stubRepository struct {
	items []domainmenu.Record
}

func (s stubRepository) List(context.Context) ([]domainmenu.Record, error) {
	return append([]domainmenu.Record(nil), s.items...), nil
}

func (s stubRepository) Get(context.Context, string) (domainmenu.Record, error) {
	return domainmenu.Record{}, nil
}

func (s stubRepository) Create(context.Context, domainmenu.Record) (domainmenu.Record, error) {
	return domainmenu.Record{}, nil
}

func (s stubRepository) Update(context.Context, string, domainmenu.Record) (domainmenu.Record, error) {
	return domainmenu.Record{}, nil
}

func (s stubRepository) Delete(context.Context, string) error {
	return nil
}

type stubRolePermissionReader struct {
	matrix map[string][]string
}

type fixedModuleState map[string]bool

func (s fixedModuleState) ModuleEnabled(id string) bool { return s[id] }

type captureRepository struct {
	stubRepository
	created domainmenu.Record
}

func (s *captureRepository) Create(_ context.Context, item domainmenu.Record) (domainmenu.Record, error) {
	s.created = item
	return item, nil
}

func (s stubRolePermissionReader) ListRolePermissions(context.Context) (map[string][]string, error) {
	return s.matrix, nil
}

func TestBuildTreePreservesThirdLevelMenus(t *testing.T) {
	items := buildTree([]domainmenu.Record{
		{ID: "compute-workbench", Path: "/compute", Enabled: true},
		{ID: "virtualization-workbench", ParentID: "compute-workbench", Path: "/compute/virtualization", Enabled: true},
		{ID: "virtualization-workbench-vms", ParentID: "virtualization-workbench", Path: "/compute/virtualization/vms", Enabled: true},
	})
	if len(items) != 1 || len(items[0].Children) != 1 || len(items[0].Children[0].Children) != 1 {
		t.Fatalf("nested menu tree = %#v, want root -> group -> leaf", items)
	}
	if items[0].Children[0].Children[0].ID != "virtualization-workbench-vms" {
		t.Fatalf("nested leaf = %q, want virtualization-workbench-vms", items[0].Children[0].Children[0].ID)
	}
}

func TestHomeWorkbenchMenuFollowsRuntimeModuleState(t *testing.T) {
	service := New(stubRepository{}, appaccess.NewPermissionResolver(nil), nil, nil)
	menu := domainmenu.Record{ID: "home-workbench", Path: "/portal", Enabled: true}

	service.SetModuleState(fixedModuleState{"home": false})
	if service.moduleAvailable(menu) {
		t.Fatal("home menu must be unavailable while home module is disabled")
	}
	service.SetModuleState(fixedModuleState{"home": true})
	if !service.moduleAvailable(menu) {
		t.Fatal("home menu must be available while home module is enabled")
	}
}

func TestListVisibleUsesModuleStateForMergedAIMenus(t *testing.T) {
	service := New(stubRepository{items: []domainmenu.Record{
		{ID: "ai-workbench", Path: "/ai-workbench", Enabled: true},
		{ID: "ai-gateway-call-logs", ParentID: "ai-workbench", Path: "/ai-gateway/call-logs", Enabled: true},
		{ID: "settings", Path: "/settings", Enabled: true},
		{ID: "settings-service-accounts", ParentID: "settings", Path: "/settings/service-accounts", Enabled: true},
		{ID: "settings-personal-tokens", ParentID: "settings", Path: "/settings/personal-tokens", Enabled: true},
	}}, appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{
		"operator": {appaccess.PermWorkbenchAIView, appaccess.PermAIOperationsView, appaccess.PermAIGatewayRelayView, appaccess.PermWorkbenchSettingsView, appaccess.PermAIGatewayTokensView},
	}}), nil, nil)
	for _, test := range []struct {
		name      string
		ai        bool
		aiGateway bool
	}{
		{name: "AI only", ai: true},
		{name: "Gateway only", aiGateway: true},
		{name: "both disabled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			service.SetModuleState(fixedModuleState{"ai": test.ai, "aiGateway": test.aiGateway})
			items, err := service.ListVisible(t.Context(), domainidentity.Principal{Roles: []string{"operator"}})
			if err != nil {
				t.Fatal(err)
			}
			ai := findMenu(items, "ai-workbench")
			if got := ai != nil && findMenu(ai.Children, "ai-gateway-call-logs") != nil; got != (test.ai || test.aiGateway) {
				t.Fatalf("call logs visibility = %t", got)
			}
			settings := findMenu(items, "settings")
			for _, id := range []string{"settings-service-accounts", "settings-personal-tokens"} {
				if got := settings != nil && findMenu(settings.Children, id) != nil; got != test.aiGateway {
					t.Fatalf("%s visibility = %t, want %t", id, got, test.aiGateway)
				}
			}
		})
	}
}

func TestListVisibleDerivesMenusFromPermissionKeys(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "dashboard", Path: "/", SortOrder: 1, Enabled: true},
			{ID: "workloads", Path: "/workloads", SortOrder: 2, Enabled: true},
			{ID: "workloads-pods", ParentID: "workloads", Path: "/workloads/pods", SortOrder: 1, Enabled: true},
			{ID: "settings", Path: "/settings", SortOrder: 3, Enabled: true},
			{ID: "settings-login", ParentID: "settings", Path: "/settings/login", SortOrder: 1, Enabled: true},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"custom": {
				appaccess.PermWorkbenchPlatformView,
				appaccess.PermWorkbenchSettingsView,
				appaccess.PermPlatformPodsView,
				appaccess.PermSettingsIdentityView,
			},
		},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"custom"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("root menus = %d, want 2", len(items))
	}
	workloads := findMenu(items, "workloads")
	if workloads == nil {
		t.Fatalf("workloads menu not found: %#v", items)
	}
	if len(workloads.Children) != 1 || workloads.Children[0].ID != "workloads-pods" {
		t.Fatalf("workloads children = %#v, want workloads-pods", workloads.Children)
	}
	settings := findMenu(items, "settings")
	if settings == nil {
		t.Fatalf("settings menu not found: %#v", items)
	}
	if len(settings.Children) != 1 || settings.Children[0].ID != "settings-login" {
		t.Fatalf("settings children = %#v, want settings-login", settings.Children)
	}
}

func TestListVisibleDoesNotLetRoleBindingsBypassMappedPermissions(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "system", Path: "/system", Enabled: true},
			{ID: "announcements", ParentID: "system", Path: "/system/announcements", Enabled: true, RoleIDs: []string{"ops"}},
			{ID: "menus", ParentID: "system", Path: "/system/menus", Enabled: true},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"ops": {},
		},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"ops"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("mapped menu role binding bypassed permission checks: %#v", items)
	}
}

func TestListVisibleDoesNotExposeSettingsWithoutAdminRole(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "settings", Path: "/settings", Enabled: true, RoleIDs: []string{"admin"}},
			{ID: "settings-login", ParentID: "settings", Path: "/settings/login", Enabled: true, RoleIDs: []string{"admin"}},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{"readonly": {}},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"readonly"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if settings := findMenu(items, "settings"); settings != nil {
		t.Fatalf("settings menu must not be visible to readonly users: %#v", items)
	}
}

func TestListVisibleIncludesNetworkTopologyUnderNetwork(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "network", Path: "/network", SortOrder: 50, Enabled: true},
			{ID: "network-topology", ParentID: "network", Path: "/network/topology", SortOrder: 40, Enabled: true},
			{ID: "network-services", ParentID: "network", Path: "/network/services", SortOrder: 41, Enabled: true},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"custom": {appaccess.PermWorkbenchPlatformView, appaccess.PermPlatformNetworkTopologyView, appaccess.PermPlatformNetworkServicesView},
		},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"custom"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("root menus = %d, want 1", len(items))
	}
	network := findMenu(items, "network")
	if network == nil {
		t.Fatalf("network menu not found: %#v", items)
	}
	if len(network.Children) != 2 {
		t.Fatalf("network children = %#v, want topology and services", network.Children)
	}
	if network.Children[0].ID != "network-topology" || network.Children[1].ID != "network-services" {
		t.Fatalf("network children order = %#v, want network-topology then network-services", network.Children)
	}
}

func TestListVisibleDerivesRBACMenusFromPlatformPermissions(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "platform-access-control", Path: "/platform-access-control", Enabled: true, RoleIDs: []string{"admin", "ops", "developer", "readonly"}},
			{ID: "platform-access-control-clusterroles", ParentID: "platform-access-control", Path: "/platform-access-control/clusterroles", Enabled: true, RoleIDs: []string{"admin", "ops", "developer", "readonly"}},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"readonly": {appaccess.PermWorkbenchPlatformView, appaccess.PlatformActionPermission("access-control", "ClusterRole", "view")},
			"auditor":  {},
		},
	}), nil, nil)

	readonlyItems, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"readonly"}})
	if err != nil {
		t.Fatalf("ListVisible returned error for readonly: %v", err)
	}
	if len(readonlyItems) != 1 {
		t.Fatalf("readonly visible roots = %d, want 1", len(readonlyItems))
	}
	if readonlyItems[0].ID != "platform-access-control" {
		t.Fatalf("readonly root = %s, want platform-access-control", readonlyItems[0].ID)
	}
	if len(readonlyItems[0].Children) != 1 || readonlyItems[0].Children[0].ID != "platform-access-control-clusterroles" {
		t.Fatalf("readonly children = %#v, want clusterroles child", readonlyItems[0].Children)
	}

	auditorItems, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"auditor"}})
	if err != nil {
		t.Fatalf("ListVisible returned error for auditor: %v", err)
	}
	if len(auditorItems) != 0 {
		t.Fatalf("auditor visible menus = %#v, want none", auditorItems)
	}
}

func TestListVisibleKeepsExplicitBindingsForUnmappedCustomMenus(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "custom-ops", Path: "/custom/ops", Enabled: true, RoleIDs: []string{"ops"}},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{"ops": {}},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"ops"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if len(items) != 1 || items[0].ID != "custom-ops" {
		t.Fatalf("custom explicit menu = %#v, want custom-ops", items)
	}
}

func findMenu(items []domainmenu.Record, menuID string) *domainmenu.Record {
	for index := range items {
		if items[index].ID == menuID {
			return &items[index]
		}
	}
	return nil
}

func TestListVisibleHidesUnmappedMenusWithoutBindings(t *testing.T) {
	service := New(stubRepository{
		items: []domainmenu.Record{
			{ID: "custom-catalog", Path: "/custom-catalog", Enabled: true},
			{ID: "custom-delivery", Path: "/custom-delivery", Enabled: true},
		},
	}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"readonly": {},
		},
	}), nil, nil)

	items, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"readonly"}})
	if err != nil {
		t.Fatalf("ListVisible returned error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("unmapped menus without explicit bindings must stay hidden: %#v", items)
	}
}

func TestCreateAllowsEmptyMenuSection(t *testing.T) {
	repo := &captureRepository{}
	service := New(repo, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"admin": {appaccess.ManagedActionPermission(appaccess.PermSystemMenusManage, "create")},
		},
	}), nil, nil)

	created, err := service.Create(context.Background(), domainidentity.Principal{Roles: []string{"admin"}}, domainmenu.Input{
		ID:      "plain-platform-entry",
		Path:    "/plain-platform-entry",
		LabelZH: "平台入口",
		LabelEN: "Platform Entry",
		IconKey: "gauge",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if created.Section != "" || repo.created.Section != "" {
		t.Fatalf("created section = %q, stored section = %q, want empty", created.Section, repo.created.Section)
	}
}

func TestCreateDropsRoleBindingsFromMappedMenus(t *testing.T) {
	repo := &captureRepository{}
	service := New(repo, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"admin": {appaccess.ManagedActionPermission(appaccess.PermSystemMenusManage, "create")},
		},
	}), nil, nil)

	created, err := service.Create(context.Background(), domainidentity.Principal{Roles: []string{"admin"}}, domainmenu.Input{
		ID:      "access-directory-sync",
		Path:    "/access/directory-sync",
		LabelZH: "目录同步",
		LabelEN: "Directory Sync",
		IconKey: "sync",
		Enabled: true,
		RoleIDs: []string{"admin"},
	})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if len(created.RoleIDs) != 0 || len(repo.created.RoleIDs) != 0 {
		t.Fatalf("mapped menu retained role bindings: created=%v stored=%v", created.RoleIDs, repo.created.RoleIDs)
	}
}

func TestNetworkSceneContainersFollowOnlyAccessibleChildren(t *testing.T) {
	tests := []struct{ group, leaf, path, permission string }{
		{group: "network-access-infrastructure", leaf: "network-access-spaces", path: "/network-access/spaces", permission: appaccess.PermNetworkAccessSpacesView},
		{group: "network-access-controls", leaf: "network-access-access-grants", path: "/network-access/access-grants", permission: appaccess.PermNetworkAccessAccessGrantsView},
		{group: "network-access-vpn", leaf: "network-access-vpn-profiles", path: "/network-access/vpn/profiles", permission: "network_access.vpn_profiles.view"},
		{group: "network-access-monitoring", leaf: "network-access-vpn-dashboard", path: "/network-access/vpn/dashboard", permission: "network_access.vpn_dashboard.view"},
	}
	for _, tc := range tests {
		t.Run(tc.group, func(t *testing.T) {
			items := []domainmenu.Record{{ID: "identity", Path: "/internal-workbench", Enabled: true}}
			for _, other := range tests {
				items = append(items, domainmenu.Record{ID: other.group, ParentID: "identity", Path: "/network-access/" + other.group, Enabled: true}, domainmenu.Record{ID: other.leaf, ParentID: other.group, Path: other.path, Enabled: true})
			}
			permissions := []string{appaccess.PermWorkbenchSecurityView, tc.permission}
			if isVisibleByPermissions(domainmenu.Record{ID: tc.group, Path: "/network-access/group"}, permissions) {
				t.Fatal("a structural container must not grant its own visibility")
			}
			service := New(stubRepository{items: items}, appaccess.NewPermissionResolver(stubRolePermissionReader{matrix: map[string][]string{"limited": permissions}}), nil, nil)
			visible, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"limited"}})
			if err != nil {
				t.Fatal(err)
			}
			if len(visible) != 1 || len(visible[0].Children) != 1 {
				t.Fatalf("unexpected roots or sibling groups: %#v", visible)
			}
			group := visible[0].Children[0]
			if group.ID != tc.group || len(group.Children) != 1 || group.Children[0].ID != tc.leaf {
				t.Fatalf("unexpected visible group: %#v", group)
			}
		})
	}
}

func TestAssetWorkbenchMenuFollowsRuntimeModuleState(t *testing.T) {
	items := []domainmenu.Record{
		{ID: "asset-workbench", Path: "/assets", Enabled: true},
		{ID: "asset-overview", ParentID: "asset-workbench", Path: "/assets/overview", Enabled: true},
	}
	service := New(stubRepository{items: items}, appaccess.NewPermissionResolver(stubRolePermissionReader{
		matrix: map[string][]string{
			"asset-user": {appaccess.PermWorkbenchAssetView, appaccess.PermAssetAssetsView},
		},
	}), nil, nil)

	service.SetModuleState(fixedModuleState{"asset": false})
	for _, item := range items {
		if service.moduleAvailable(item) {
			t.Fatalf("%s must be unavailable while asset module is disabled", item.ID)
		}
	}
	hidden, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"asset-user"}})
	if err != nil {
		t.Fatalf("ListVisible(disabled) error = %v", err)
	}
	if len(hidden) != 0 {
		t.Fatalf("ListVisible(disabled) = %#v, want empty", hidden)
	}

	service.SetModuleState(fixedModuleState{"asset": true})
	for _, item := range items {
		if !service.moduleAvailable(item) {
			t.Fatalf("%s must be available while asset module is enabled", item.ID)
		}
	}
	visible, err := service.ListVisible(context.Background(), domainidentity.Principal{Roles: []string{"asset-user"}})
	if err != nil {
		t.Fatalf("ListVisible(enabled) error = %v", err)
	}
	root := findMenu(visible, "asset-workbench")
	if root == nil || findMenu(root.Children, "asset-overview") == nil {
		t.Fatalf("ListVisible(enabled) = %#v, want asset-workbench -> asset-overview", visible)
	}
}
