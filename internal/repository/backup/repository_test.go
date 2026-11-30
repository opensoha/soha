package backup

import (
	"testing"

	domainbackup "github.com/opensoha/soha/internal/domain/backup"
)

func TestMigrationVersion(t *testing.T) {
	cases := map[string]int{
		"0178_control_plane_backups.sql":           178,
		"migrations/postgres/0001_init.sql":        1,
		"0044_compute_workbench_menu_sections.sql": 44,
		"not_a_migration.sql":                      0,
		"":                                         0,
	}
	for filename, want := range cases {
		if got := migrationVersion(filename); got != want {
			t.Fatalf("migrationVersion(%q) = %d, want %d", filename, got, want)
		}
	}
}

func TestSnapshotTableSpecsCoverRequiredGovernanceTables(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range snapshotTableSpecs {
		if seen[spec.name] {
			t.Fatalf("duplicate snapshot table %q", spec.name)
		}
		seen[spec.name] = true
		if spec.selectSQL == "" || spec.apply == nil {
			t.Fatalf("table %q is missing a query or apply function", spec.name)
		}
	}
	for _, name := range []string{
		"settings", "roles", "role_permissions", "access_policies",
		"scope_grants", "identity_providers", "identity_applications", "menus",
	} {
		if !seen[name] {
			t.Fatalf("snapshot table spec %q is missing", name)
		}
	}
}

func TestCountRowsAndFindTable(t *testing.T) {
	count, err := countRows([]byte(`[{"a":1},{"a":2}]`))
	if err != nil {
		t.Fatalf("countRows returned error: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	snapshot := domainbackup.Snapshot{Tables: []domainbackup.TableSnapshot{{Name: "roles", RowCount: 1}}}
	if findTable(snapshot, "roles") == nil {
		t.Fatal("expected roles table in snapshot")
	}
	if findTable(snapshot, "menus") != nil {
		t.Fatal("unexpected menus table in snapshot")
	}
}
