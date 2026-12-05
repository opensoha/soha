package bootstrap

import (
	"context"
	"slices"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	accessapp "github.com/opensoha/soha/internal/application/access"
	menuapp "github.com/opensoha/soha/internal/application/menu"
	domainmenu "github.com/opensoha/soha/internal/domain/menu"
	cfgpkg "github.com/opensoha/soha/internal/infrastructure/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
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
		if item.ParentID != "" {
			if _, ok := seedsByID[item.ParentID]; !ok {
				t.Errorf("alignment upgrade menu id %q references unknown parent %q", id, item.ParentID)
			}
		}
	}
}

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
	// Negative counterexample: unmapped orphan menu must report mapped=false.
	if _, _, mapped := menuapp.PermissionRuleKeys(domainmenu.Record{ID: "unmapped-orphan-menu", Path: "/unmapped"}); mapped {
		t.Fatal("expected unmapped orphan menu to return mapped=false")
	}
}

func TestAlignmentUpgradesSkipWhenVersionMarkerMatches(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("new sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm postgres mock: %v", err)
	}

	mock.ExpectQuery(`SELECT value #>> '\{version\}' FROM app_settings WHERE setting_key = \$1`).
		WithArgs(alignmentPermissionsVersionKey).
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(alignmentPermissionsVersion))
	mock.ExpectQuery(`SELECT value #>> '\{version\}' FROM app_settings WHERE setting_key = \$1`).
		WithArgs(alignmentMenusVersionKey).
		WillReturnRows(sqlmock.NewRows([]string{"version"}).AddRow(alignmentMenusVersion))

	if err := upgradeAlignmentSeeds(context.Background(), db, cfgpkg.ModulesConfig{Security: cfgpkg.ModuleToggleConfig{Enabled: true}}); err != nil {
		t.Fatalf("upgradeAlignmentSeeds returned error when already up to date: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sql expectations: %v", err)
	}
}
