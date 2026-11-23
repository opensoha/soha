package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/opensoha/soha/internal/api/routes"
)

func TestBuildBackendAPIMapHasZeroIntegrityIssues(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	apiMap, issues, err := BuildBackendAPIMap(repoRoot)
	if err != nil {
		t.Fatalf("BuildBackendAPIMap failed: %v", err)
	}
	if len(issues) > 0 {
		t.Fatalf("expected 0 integrity issues, got %d:\n%s", len(issues), strings.Join(issues, "\n"))
	}
	if apiMap.Summary.TotalRoutes < 500 || apiMap.Summary.MutatingProtectedRoutes < 100 || apiMap.Summary.OpenAPIMatchedRoutes < 50 {
		t.Fatalf("unexpected summary counts: %+v", apiMap.Summary)
	}
}

func TestValidateProtectedMutationRejectsMissingOrUnknownPermission(t *testing.T) {
	t.Parallel()
	missing := validateProtectedMutation(routes.RouteSurfaceDescriptor{
		Method:     "POST",
		Path:       "/api/v1/delivery/orphan-action",
		AuthTier:   "protected",
		IsMutation: true,
	})
	if len(missing) != 1 || !strings.Contains(missing[0], "has no declared PermissionKey") {
		t.Fatalf("expected missing PermissionKey error, got %v", missing)
	}

	unknown := validateProtectedMutation(routes.RouteSurfaceDescriptor{
		Method:        "POST",
		Path:          "/api/v1/delivery/typo-action",
		AuthTier:      "protected",
		IsMutation:    true,
		PermissionKey: "delivery.nonexistent.permission",
	})
	if len(unknown) != 1 || !strings.Contains(unknown[0], "unknown/inactive permission") {
		t.Fatalf("expected unknown permission error, got %v", unknown)
	}
}

func TestQueryAndImpactLookupResolveRoutesAndTests(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	apiMap, _, err := BuildBackendAPIMap(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	queried := queryAPIMap(apiMap, "/api/v1/access/roles")
	if len(queried.Routes) == 0 || !slices.Contains(queried.Domains, "access") {
		t.Fatalf("unexpected query result: %+v", queried)
	}

	impact := selectImpactForChangedPaths(repoRoot, apiMap, []string{"internal/application/delivery/service.go"})
	if len(impact.Routes) == 0 || !slices.Contains(impact.Domains, "delivery") {
		t.Fatalf("unexpected impact result: %+v", impact)
	}

	probeReport, err := routes.RunRouteSecurityProbe()
	if err != nil || !probeReport.OK {
		t.Fatalf("probe failed: err=%v report=%+v", err, probeReport)
	}
	receipt := renderProbeMarkdownReceipt(probeReport)
	if !strings.Contains(receipt, "flowchart LR") || !strings.Contains(receipt, "rbac-readonly-create-role-denied") {
		t.Fatalf("unexpected probe receipt:\n%s", receipt)
	}
}

func TestSecuritySurfaceAlignsUnshadowedRevokeAndAIHandlerPermissions(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	apiMap, _, err := BuildBackendAPIMap(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	permByRoute := make(map[string]string, len(apiMap.Routes))
	for _, r := range apiMap.Routes {
		permByRoute[r.Method+" "+r.Path] = r.PermissionKey
	}
	expected := map[string]string{
		"POST /api/v1/network-access/enrollments/:enrollmentID/revoke":                        "network_access.enrollments.revoke",
		"POST /api/v1/network-access/access-grants/:grantID/revoke":                           "network_access.access_grants.revoke",
		"POST /api/v1/identity/users/:identityUserID/mfa/reset":                               "access.users.update",
		"POST /api/v1/identity/users/:identityUserID/mfa/credentials/:mfaCredentialID/revoke": "access.users.update",
		"POST /api/v1/access/directory-connections/:connectionID/validate":                    "access.directory.validate",
		"POST /api/v1/ai/evaluations/executor-profiles":                                       "ai.evaluations.execute",
		"POST /api/v1/ai/evaluations/gates/evaluate":                                          "ai.evaluations.gates.evaluate",
		"POST /api/v1/ai/evaluations/runs/:runID/complete":                                    "ai.evaluations.complete",
		"POST /api/v1/ai/knowledge-bases/:baseID/sources":                                     "ai.knowledge.update",
		"POST /api/v1/ai/knowledge-bases/:baseID/sources/:sourceID/sync":                      "ai.knowledge.ingestion.operate",
		"POST /api/v1/ai/knowledge/connectors/:connectorID/validate":                          "ai.knowledge.connectors.validate",
		"POST /api/v1/ai/knowledge/connectors":                                                "ai.knowledge.connectors.validate",
	}
	for routeKey, wantPerm := range expected {
		if got := permByRoute[routeKey]; got != wantPerm {
			t.Errorf("%s PermissionKey = %q, want %q", routeKey, got, wantPerm)
		}
	}
}

func TestHandlerFileResolutionAndChangedImpactLookup(t *testing.T) {
	t.Parallel()
	absRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	apiMap, _, err := BuildBackendAPIMap(absRoot)
	if err != nil {
		t.Fatal(err)
	}
	withFile := 0
	for _, r := range apiMap.Routes {
		if r.HandlerFile != "" {
			withFile++
		}
	}
	if withFile != len(apiMap.Routes) {
		t.Fatalf("expected 100%% routes to resolve HandlerFile, got %d/%d", withFile, len(apiMap.Routes))
	}
	for _, check := range []struct {
		changed    string
		wantDomain string
	}{
		{changed: "internal/api/handlers/access/handler.go", wantDomain: "access"},
		{changed: "internal/api/handlers/ai_production.go", wantDomain: "ai"},
		{changed: filepath.Join(absRoot, "internal/api/handlers/runtime_config.go"), wantDomain: "settings"},
	} {
		impact := selectImpactForChangedPaths(absRoot, apiMap, []string{check.changed})
		if len(impact.Routes) == 0 || !slices.Contains(impact.Domains, check.wantDomain) {
			t.Fatalf("changed %q -> got %d routes (domains=%v), want domain %q",
				check.changed, len(impact.Routes), impact.Domains, check.wantDomain)
		}
	}
}
