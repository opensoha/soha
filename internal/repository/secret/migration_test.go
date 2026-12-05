package secret

import (
	"os"
	"strings"
	"testing"
)

func TestVaultKV2MigrationKeepsExactlyOneVersionSource(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	start := strings.Index(text, "CREATE TABLE public.secret_versions (")
	if start < 0 {
		t.Fatal("baseline schema missing public.secret_versions")
	}
	end := strings.Index(text[start:], "\n);")
	if end < 0 {
		t.Fatal("malformed public.secret_versions table block")
	}
	tableDDL := text[start : start+end]
	if strings.Contains(tableDDL, "ciphertext text NOT NULL") {
		t.Fatal("secret_versions.ciphertext must remain nullable for vault_kv2 versions")
	}
	for _, required := range []string{
		"ciphertext text,",
		"source_type text DEFAULT 'local'::text NOT NULL",
		"(source_type = 'local'::text) AND (ciphertext IS NOT NULL)",
		"(source_type = 'vault_kv2'::text) AND (ciphertext IS NULL)",
		"(vault_version > 0)",
	} {
		if !strings.Contains(tableDDL, required) {
			t.Fatalf("secret_versions table missing %q", required)
		}
	}
}
