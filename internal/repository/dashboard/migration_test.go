package dashboard

import (
	"os"
	"strings"
	"testing"
)

func dashboardTableDDL(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	text := string(raw)
	start := strings.Index(text, "CREATE TABLE public.observability_dashboards (")
	if start < 0 {
		t.Fatal("baseline schema missing observability_dashboards table")
	}
	end := strings.Index(text[start:], "\n);")
	if end < 0 {
		t.Fatal("malformed observability_dashboards table block")
	}
	return text[start : start+end]
}

func TestDashboardMigrationDefinesDurableJSONPanels(t *testing.T) {
	text := dashboardTableDDL(t)
	for _, expected := range []string{"CREATE TABLE public.observability_dashboards", "panels jsonb", "tags jsonb"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("migration missing %q", expected)
		}
	}
}

func TestDashboardImportIRMigrationPreservesSourceAndWarnings(t *testing.T) {
	text := dashboardTableDDL(t)
	for _, expected := range []string{"source_format text", "variables jsonb", "data_source_bindings jsonb", "import_warnings jsonb", "raw_json jsonb"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("migration missing %q", expected)
		}
	}
}
