package menu

import (
	"os"
	"strings"
	"testing"
)

func TestMenuBaselineSchemaDefinesMenusAndRoleBindings(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	migration := string(raw)
	for _, expected := range []string{
		"CREATE TABLE public.menus (",
		"CREATE TABLE public.menu_role_bindings (",
		"menu_role_bindings_menu_id_fkey FOREIGN KEY (menu_id) REFERENCES public.menus(id) ON DELETE CASCADE",
		"menu_role_bindings_role_id_fkey FOREIGN KEY (role_id) REFERENCES public.roles(id) ON DELETE CASCADE",
	} {
		if !strings.Contains(migration, expected) {
			t.Fatalf("baseline schema missing %q", expected)
		}
	}
}

func TestAssetManagementMigrationTargetsPublicMenusTable(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0009_asset_management.sql")
	if err != nil {
		t.Fatal(err)
	}
	migration := string(raw)
	if strings.Contains(migration, "menu_items") {
		t.Fatal("0009_asset_management.sql must target public.menus, not nonexistent menu_items")
	}
	for _, expected := range []string{
		"INSERT INTO public.menus (",
		"('asset-workbench', NULL, '/assets',",
		"('asset-overview', 'asset-workbench', '/assets/overview',",
		"ON CONFLICT DO NOTHING;",
	} {
		if !strings.Contains(migration, expected) {
			t.Fatalf("0009_asset_management.sql missing %q", expected)
		}
	}
}
