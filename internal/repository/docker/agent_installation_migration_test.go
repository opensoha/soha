package docker

import (
	"os"
	"strings"
	"testing"
)

func TestHostAgentInstallationMigrationStoresOnlyHashesAndCiphertext(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	migration := string(raw)
	start := strings.Index(migration, "CREATE TABLE public.docker_host_agent_installations (")
	if start < 0 {
		t.Fatal("baseline schema missing docker_host_agent_installations")
	}
	end := strings.Index(migration[start:], "\n);")
	if end < 0 {
		t.Fatal("malformed docker_host_agent_installations table block")
	}
	tableDDL := migration[start : start+end]
	for _, expected := range []string{
		"download_token_hash text NOT NULL",
		"enrollment_token_hash text",
		"agent_token_ciphertext text",
		"runtime_token_hash text",
	} {
		if !strings.Contains(tableDDL, expected) {
			t.Fatalf("table missing %q", expected)
		}
	}
	if !strings.Contains(migration, "WHERE ((runtime_token_hash IS NOT NULL) AND (revoked_at IS NULL))") {
		t.Fatalf("baseline schema missing active runtime_token_hash partial index")
	}
	for _, forbidden := range []string{"download_token text", "enrollment_token text", "runtime_token text", "agent_token text"} {
		if strings.Contains(tableDDL, forbidden) {
			t.Fatalf("migration stores plaintext credential column %q", forbidden)
		}
	}
}
