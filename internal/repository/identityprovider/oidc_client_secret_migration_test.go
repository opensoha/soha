package identityprovider

import (
	"os"
	"strings"
	"testing"
)

func TestOIDCClientSecretMigrationAddsEncryptedMaterialColumns(t *testing.T) {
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
	if end < 0 {
		t.Fatal("malformed identity_oidc_clients table block")
	}
	tableDDL := text[start : start+end]
	for _, column := range []string{"client_secret_ciphertext text", "client_secret_hash_at_encryption text"} {
		if !strings.Contains(tableDDL, column) {
			t.Fatalf("identity_oidc_clients missing %q", column)
		}
	}
	if strings.Contains(tableDDL, "client_secret_plaintext") {
		t.Fatal("identity_oidc_clients must not define a plaintext column")
	}
}
