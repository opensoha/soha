package identityprovider

import (
	"os"
	"strings"
	"testing"
)

func TestRedirectURIRegexMigrationAddsPersistenceColumn(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	start := strings.Index(text, "CREATE TABLE public.identity_oidc_clients (")
	if start < 0 {
		t.Fatal("baseline schema missing identity_oidc_clients")
	}
	end := strings.Index(text[start:], "\n);")
	if end < 0 || !strings.Contains(text[start:start+end], "redirect_uri_regexes jsonb DEFAULT '[]'::jsonb NOT NULL") {
		t.Fatalf("identity_oidc_clients does not define redirect_uri_regexes jsonb column")
	}
}
