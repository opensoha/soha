package resource

import "testing"

func TestGenericCRDHealthAndSensitiveRedaction(t *testing.T) {
	if got := ManifestHealth(map[string]any{
		"apiVersion": "data.example.com/v1", "kind": "Database",
		"metadata": map[string]any{"generation": int64(2)},
		"status":   map[string]any{"observedGeneration": int64(2), "conditions": []any{map[string]any{"type": "Synced", "status": "True", "observedGeneration": int64(2)}}},
	}); got != "healthy" {
		t.Fatalf("expected Synced=True CR healthy, got %q", got)
	}
	if got := ManifestHealth(map[string]any{
		"apiVersion": "data.example.com/v1", "kind": "Database",
		"metadata": map[string]any{"generation": int64(1)},
		"status":   map[string]any{"phase": "Running"},
	}); got != "healthy" {
		t.Fatalf("expected phase Running CR healthy, got %q", got)
	}
	if got := ManifestHealth(map[string]any{
		"apiVersion": "data.example.com/v1", "kind": "Database",
		"metadata": map[string]any{"generation": int64(1)},
		"status":   map[string]any{"state": "Failed"},
	}); got != "degraded" {
		t.Fatalf("expected state Failed CR degraded, got %q", got)
	}
	if got := ManifestHealth(map[string]any{
		"apiVersion": "data.example.com/v1", "kind": "Database",
		"metadata": map[string]any{"generation": int64(3)},
		"status":   map[string]any{"observedGeneration": int64(2), "phase": "Running"},
	}); got != "progressing" {
		t.Fatalf("expected stale observedGeneration CR progressing, got %q", got)
	}

	if !IsSensitiveFieldPath("v1", "Secret", "/data/db.pass") {
		t.Fatal("expected Secret /data/* to be sensitive")
	}
	if !IsSensitiveFieldPath("data.example.com/v1", "Database", "/spec/auth/adminPassword") {
		t.Fatal("expected adminPassword field to be sensitive")
	}
	if IsSensitiveFieldPath("data.example.com/v1", "Database", "/spec/replicas") {
		t.Fatal("unexpected sensitive classification for replicas")
	}
	redacted := RedactSensitiveMap("data.example.com/v1", "Database", map[string]any{
		"apiVersion": "data.example.com/v1",
		"kind":       "Database",
		"spec": map[string]any{
			"replicas":   3,
			"apiToken":   "super-secret",
			"connection": map[string]any{"dsn": "postgres://user:pass@host/db"},
		},
	})
	spec := redacted["spec"].(map[string]any)
	if spec["replicas"] != 3 || spec["apiToken"] != "[redacted]" || spec["connection"].(map[string]any)["dsn"] != "[redacted]" {
		t.Fatalf("unexpected redaction result: %#v", redacted)
	}
}
