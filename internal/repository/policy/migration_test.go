package policy

import (
	"os"
	"strings"
	"testing"
)

func TestPolicyBaselineSchemaDefinesPermissionKeysWithoutLegacyCapabilities(t *testing.T) {
	raw, err := os.ReadFile("../../../migrations/postgres/0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	migration := string(raw)
	start := strings.Index(migration, "CREATE TABLE public.roles (")
	if start < 0 {
		t.Fatal("baseline schema missing public.roles")
	}
	end := strings.Index(migration[start:], "\n);")
	if end < 0 {
		t.Fatal("malformed public.roles table block")
	}
	rolesDDL := migration[start : start+end]
	if !strings.Contains(rolesDDL, "permission_keys json DEFAULT '[]'::json NOT NULL") {
		t.Fatal("public.roles missing permission_keys column")
	}
	if strings.Contains(rolesDDL, "capabilities") {
		t.Fatal("public.roles still defines removed legacy capabilities column")
	}
	for _, table := range []string{
		"CREATE TABLE public.personal_access_tokens (",
		"CREATE TABLE public.service_account_tokens (",
		"CREATE TABLE public.mcp_tool_grants (",
		"CREATE TABLE public.policies (",
		"CREATE TABLE public.scope_grants (",
	} {
		if !strings.Contains(migration, table) {
			t.Fatalf("baseline schema missing %q", table)
		}
	}
}
