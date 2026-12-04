package bootstrap

import (
	"slices"
	"testing"

	accessapp "github.com/opensoha/soha/internal/application/access"
)

func TestAlignmentRolePermissionAdditionsCoverPostV019ActiveGrants(t *testing.T) {
	for _, key := range alignmentUpgradePermissionKeys {
		if !accessapp.IsActiveAssignablePermission(key) {
			t.Fatalf("alignment upgrade key %q must be active and assignable in permission catalog", key)
		}
	}

	additions, err := alignmentRolePermissionAdditions()
	if err != nil {
		t.Fatalf("alignmentRolePermissionAdditions returned error: %v", err)
	}

	adminKeys := additions["admin"]
	for _, required := range []string{
		accessapp.PermSettingsBackupView,
		accessapp.PermSettingsBackupManage,
		accessapp.PermSpaceMapLayoutsManage,
		accessapp.PermSpaceMapMachineRoomView,
		accessapp.PermAppHostingAdminView,
		accessapp.PermAppHostingAdminManage,
		accessapp.PermAppHostingAppsView,
		accessapp.PermAppHostingAppsPublish,
		accessapp.PermNetworkAccessProxyInstancesView,
		accessapp.PermNetworkAccessProxyConnectionsView,
		accessapp.PermNetworkAccessNASBindingsView,
		accessapp.PermAIEnvironmentsUpdate,
		"network_access.vpn_profiles.view",
		"network_access.endpoint_controls.view",
		"network_access.content_transfers.view",
	} {
		if !slices.Contains(adminKeys, required) {
			t.Errorf("admin alignment additions missing %q", required)
		}
	}
	if slices.Contains(adminKeys, accessapp.PermSpaceMapAssistantVisitsViewAll) {
		t.Errorf("admin alignment additions must not include opt-in %q", accessapp.PermSpaceMapAssistantVisitsViewAll)
	}
	if !slices.Contains(additions["auditor"], accessapp.PermAppHostingAdminView) {
		t.Errorf("auditor alignment additions missing %q", accessapp.PermAppHostingAdminView)
	}
	if !slices.Contains(additions["ops"], accessapp.PermSettingsBackupManage) {
		t.Errorf("ops alignment additions missing %q", accessapp.PermSettingsBackupManage)
	}
	if !slices.Contains(additions["developer"], accessapp.PermAppHostingAppsPublish) {
		t.Errorf("developer alignment additions missing %q", accessapp.PermAppHostingAppsPublish)
	}
}

func TestAlignmentUpgradeMenuIDsExistInBuiltinSeeds(t *testing.T) {
	seedsByID := make(map[string]menuSeed, len(builtinMenuSeeds))
	for _, item := range defaultMenuSeeds() {
		seedsByID[item.ID] = item
	}
	for _, id := range alignmentUpgradeMenuIDs {
		item, ok := seedsByID[id]
		if !ok {
			t.Fatalf("alignment upgrade menu id %q missing from builtinMenuSeeds", id)
		}
		if !item.Enabled {
			t.Errorf("alignment upgrade menu id %q expected enabled=true", id)
		}
	}
}
