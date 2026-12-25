package routes

import (
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	contractsauth "github.com/opensoha/soha/contracts/auth"
	contractsopenapi "github.com/opensoha/soha/contracts/openapi"
)

type openAPIPermissionExtension struct {
	Mode string   `json:"mode"`
	Keys []string `json:"keys"`
}

type openAPIRouteOperation struct {
	OperationID          string                      `json:"operationId"`
	Deprecated           bool                        `json:"deprecated"`
	Security             json.RawMessage             `json:"security"`
	Capability           json.RawMessage             `json:"x-soha-capability"`
	ImplementationStatus string                      `json:"x-soha-implementation-status"`
	Permissions          *openAPIPermissionExtension `json:"x-soha-permissions"`
}

type openAPIRoutePathItem struct {
	Get     *openAPIRouteOperation `json:"get"`
	Post    *openAPIRouteOperation `json:"post"`
	Put     *openAPIRouteOperation `json:"put"`
	Patch   *openAPIRouteOperation `json:"patch"`
	Delete  *openAPIRouteOperation `json:"delete"`
	Head    *openAPIRouteOperation `json:"head"`
	Options *openAPIRouteOperation `json:"options"`
}

type openAPIDocument struct {
	Servers []struct {
		URL string `json:"url"`
	} `json:"servers"`
	Paths map[string]openAPIRoutePathItem `json:"paths"`
}

type openAPIRouteExclusionGroup struct {
	Category string   `json:"category"`
	Reason   string   `json:"reason"`
	Routes   []string `json:"routes"`
}

type openAPIPrefixExclusion struct {
	Category   string `json:"category"`
	Reason     string `json:"reason"`
	PathPrefix string `json:"pathPrefix"`
}

type openAPIRouteExclusionSnapshot struct {
	Description      string                       `json:"description"`
	PrefixExclusions []openAPIPrefixExclusion     `json:"prefixExclusions"`
	Groups           []openAPIRouteExclusionGroup `json:"groups"`
}

func decodeOpenAPIDocument(t *testing.T) openAPIDocument {
	t.Helper()
	var document openAPIDocument
	if err := json.Unmarshal(contractsopenapi.JSON(), &document); err != nil {
		t.Fatalf("decode OpenAPI: %v", err)
	}
	if len(document.Servers) == 0 {
		t.Fatal("OpenAPI has no server base path")
	}
	return document
}

func pathItemOperations(item openAPIRoutePathItem) map[string]*openAPIRouteOperation {
	return map[string]*openAPIRouteOperation{
		"GET":     item.Get,
		"POST":    item.Post,
		"PUT":     item.Put,
		"PATCH":   item.Patch,
		"DELETE":  item.Delete,
		"HEAD":    item.Head,
		"OPTIONS": item.Options,
	}
}

func TestOpenAPIRouteConformance(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	baseURL := strings.TrimSuffix(document.Servers[0].URL, "/")
	router := gin.New()
	registerPublicRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	registerProtectedRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	liveRoutes := routeMethodPaths(router.Routes())

	remaining := map[string]struct{}{
		"uploadExecutionArtifactPart":            {},
		"completeChunkedExecutionArtifactUpload": {},
		"promoteDeliveryReleaseBundle":           {},
		"attachReleaseBundleSignature":           {},
		"traceDeliveryArtifactByDigest":          {},
		"downloadDeliveryArtifact":               {},
		"listDeliverySigningKeys":                {},
		"createDeliverySigningKey":               {},
		"deleteDeliverySigningKey":               {},
		"listDeliveryRunnerIdentities":           {},
		"upsertDeliveryRunnerIdentity":           {},
		"deleteDeliveryRunnerIdentity":           {},
	}
	ginParams := strings.NewReplacer("{", ":", "}", "")
	for path, pathItem := range document.Paths {
		for method, operation := range pathItemOperations(pathItem) {
			if operation == nil {
				continue
			}
			if _, ok := remaining[operation.OperationID]; !ok {
				continue
			}
			want := method + " " + baseURL + ginParams.Replace(path)
			if !slices.Contains(liveRoutes, want) {
				t.Errorf("OpenAPI operation %s has no exact live route %s", operation.OperationID, want)
			}
			delete(remaining, operation.OperationID)
		}
	}
	for id := range remaining {
		t.Errorf("missing B3 OpenAPI operation %s", id)
	}
}

func TestOpenAPIExposedOperationsHaveLiveRoutes(t *testing.T) {
	document := decodeOpenAPIDocument(t)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group(document.Servers[0].URL), allRoutesEnabledConfig(), routeTestDependencies())
	registerProtectedRoutes(router.Group(document.Servers[0].URL), allRoutesEnabledConfig(), routeTestDependencies())
	liveRoutes := make(map[string]struct{})
	for _, route := range router.Routes() {
		liveRoutes[route.Method+" "+normalizeRoutePattern(route.Path)] = struct{}{}
	}

	checked := 0
	for path, pathItem := range document.Paths {
		for method, operation := range pathItemOperations(pathItem) {
			if operation == nil {
				continue
			}
			exposed := len(operation.Capability) > 0 || strings.HasPrefix(path, "/compute/") || (operation.ImplementationStatus == "implemented" && strings.HasPrefix(path, "/virtualization/"))
			exposed = exposed || path == "/portal/inbox" || strings.HasPrefix(path, "/portal/inbox/") ||
				path == "/portal/onboarding" || strings.HasPrefix(path, "/portal/onboarding/") ||
				strings.HasPrefix(path, "/space-map/") ||
				path == "/settings/backups" || strings.HasPrefix(path, "/settings/backups/")
			if !exposed {
				continue
			}
			checked++
			want := method + " " + normalizeRoutePattern(strings.TrimSuffix(document.Servers[0].URL, "/")+path)
			if _, ok := liveRoutes[want]; !ok {
				t.Errorf("OpenAPI exposed operation has no live route: %s", want)
			}
		}
	}
	if checked == 0 {
		t.Fatal("OpenAPI has no exposed operations")
	}
}

func TestLiveRoutesCoveredByOpenAPIOrExplicitExclusion(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	baseURL := strings.TrimSuffix(document.Servers[0].URL, "/")

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	registerProtectedRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())

	liveRoutes := make(map[string]struct{})
	for _, route := range router.Routes() {
		liveRoutes[route.Method+" "+normalizeBidirectionalRoutePattern(route.Path)] = struct{}{}
	}

	openAPIRoutes := make(map[string]struct{})
	for path, pathItem := range document.Paths {
		for method, operation := range pathItemOperations(pathItem) {
			if operation == nil {
				continue
			}
			openAPIRoutes[method+" "+normalizeBidirectionalRoutePattern(baseURL+path)] = struct{}{}
		}
	}

	const snapshotPath = "testdata/openapi_route_exclusions.json"
	if os.Getenv("UPDATE_OPENAPI_ROUTE_EXCLUSIONS") == "1" {
		snapshot := buildOpenAPIRouteExclusionSnapshot(liveRoutes, openAPIRoutes)
		encoded, err := json.MarshalIndent(snapshot, "", "  ")
		if err != nil {
			t.Fatalf("marshal exclusion snapshot: %v", err)
		}
		if err := os.WriteFile(snapshotPath, append(encoded, '\n'), 0o600); err != nil {
			t.Fatalf("write exclusion snapshot: %v", err)
		}
	}

	raw, err := os.ReadFile(snapshotPath)
	if err != nil {
		t.Fatalf("read %s: %v", snapshotPath, err)
	}
	var snapshot openAPIRouteExclusionSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("decode %s: %v", snapshotPath, err)
	}

	undocumented, stale := checkBidirectionalOpenAPICoverage(liveRoutes, openAPIRoutes, snapshot)
	if len(undocumented) > 0 {
		t.Errorf("live Gin routes missing from OpenAPI and %s (%d):\n%s", snapshotPath, len(undocumented), strings.Join(undocumented, "\n"))
	}
	if len(stale) > 0 {
		t.Errorf("stale exclusions in %s (already in OpenAPI or no longer live) (%d):\n%s", snapshotPath, len(stale), strings.Join(stale, "\n"))
	}
}

func TestBidirectionalOpenAPICoverageRejectsUndocumentedAndStaleRoutes(t *testing.T) {
	live := map[string]struct{}{
		"GET /api/v1/documented":              {},
		"POST /api/v1/undocumented/new-route": {},
		"GET /api/v1/internal/excluded":       {},
	}
	openAPI := map[string]struct{}{
		"GET /api/v1/documented": {},
	}
	snapshot := openAPIRouteExclusionSnapshot{
		Groups: []openAPIRouteExclusionGroup{
			{
				Category: "internal",
				Reason:   "test exclusion",
				Routes: []string{
					"GET /api/v1/internal/excluded",
					"GET /api/v1/documented",
					"DELETE /api/v1/removed/route",
				},
			},
		},
	}

	undocumented, stale := checkBidirectionalOpenAPICoverage(live, openAPI, snapshot)
	if !slices.Equal(undocumented, []string{"POST /api/v1/undocumented/new-route"}) {
		t.Fatalf("undocumented = %v, want [POST /api/v1/undocumented/new-route]", undocumented)
	}
	wantStale := []string{"DELETE /api/v1/removed/route", "GET /api/v1/documented"}
	if !slices.Equal(stale, wantStale) {
		t.Fatalf("stale = %v, want %v", stale, wantStale)
	}
}

func TestOpenAPIPermissionExtensionsUseActiveCatalogKeys(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	activeKeys := loadActivePermissionCatalogKeys(t)

	violations := validateOpenAPIPermissionExtensions(document, activeKeys, nil)
	if len(violations) > 0 {
		t.Fatalf("OpenAPI x-soha-permissions contains non-active or unknown keys (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

var validOpenAPIPermissionModes = map[string]bool{
	"all":            true,
	"any":            true,
	"authenticated":  true,
	"subject":        true,
	"resource":       true,
	"install-ticket": true,
}

func isExplicitEmptySecurity(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var requirements []map[string][]string
	if err := json.Unmarshal(raw, &requirements); err != nil {
		return false
	}
	return len(requirements) == 0
}

func validateOpenAPIProtectedOperationPermissions(document openAPIDocument, baseURL string, protectedRoutes map[string]struct{}) []string {
	var violations []string
	for p, pathItem := range document.Paths {
		for method, op := range pathItemOperations(pathItem) {
			if op == nil || op.Deprecated {
				continue
			}
			routeKey := method + " " + normalizeBidirectionalRoutePattern(strings.TrimSuffix(baseURL, "/")+p)
			_, isProtectedRoute := protectedRoutes[routeKey]
			if isExplicitEmptySecurity(op.Security) {
				if isProtectedRoute {
					violations = append(violations, method+" "+p+" ("+op.OperationID+"): declares security: [] but is registered under protected routes")
				}
				continue
			}
			if op.Permissions == nil {
				violations = append(violations, method+" "+p+" ("+op.OperationID+"): missing x-soha-permissions")
				continue
			}
			mode := strings.TrimSpace(op.Permissions.Mode)
			if !validOpenAPIPermissionModes[mode] {
				violations = append(violations, method+" "+p+" ("+op.OperationID+"): unsupported x-soha-permissions.mode "+mode)
				continue
			}
			if (mode == "all" || mode == "any") && len(op.Permissions.Keys) == 0 {
				violations = append(violations, method+" "+p+" ("+op.OperationID+"): x-soha-permissions.mode "+mode+" requires non-empty keys")
			}
		}
	}
	sort.Strings(violations)
	return violations
}

func TestOpenAPIProtectedOperationsDeclarePermissions(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	baseURL := strings.TrimSuffix(document.Servers[0].URL, "/")

	gin.SetMode(gin.TestMode)
	protectedRouter := gin.New()
	registerProtectedRoutes(protectedRouter.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	protectedRoutes := make(map[string]struct{})
	for _, route := range protectedRouter.Routes() {
		protectedRoutes[route.Method+" "+normalizeBidirectionalRoutePattern(route.Path)] = struct{}{}
	}

	violations := validateOpenAPIProtectedOperationPermissions(document, baseURL, protectedRoutes)
	if len(violations) > 0 {
		t.Fatalf("protected OpenAPI operations failed x-soha-permissions validation (%d):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}

func TestValidateOpenAPIProtectedOperationPermissionsRejectsBypasses(t *testing.T) {
	synthetic := openAPIDocument{
		Paths: map[string]openAPIRoutePathItem{
			"/demo/empty-keys": {
				Post: &openAPIRouteOperation{
					OperationID: "emptyKeys",
					Permissions: &openAPIPermissionExtension{Mode: "all"},
				},
			},
			"/demo/bad-mode": {
				Get: &openAPIRouteOperation{
					OperationID: "badMode",
					Permissions: &openAPIPermissionExtension{Mode: "bogus"},
				},
			},
			"/demo/public-spoof": {
				Delete: &openAPIRouteOperation{
					OperationID: "spoofPublicOnProtected",
					Security:    json.RawMessage(`[]`),
				},
			},
		},
	}
	protectedRoutes := map[string]struct{}{
		"DELETE /api/v1/demo/public-spoof": {},
	}
	violations := validateOpenAPIProtectedOperationPermissions(synthetic, "/api/v1", protectedRoutes)
	if len(violations) != 3 {
		t.Fatalf("expected 3 bypass violations, got %d: %v", len(violations), violations)
	}
}

func TestOpenAPIPermissionExtensionRejectsLegacyOrUnknownKey(t *testing.T) {
	activeKeys := loadActivePermissionCatalogKeys(t)
	synthetic := openAPIDocument{
		Paths: map[string]openAPIRoutePathItem{
			"/demo/bad": {
				Post: &openAPIRouteOperation{
					OperationID: "badOp",
					Permissions: &openAPIPermissionExtension{
						Mode: "all",
						Keys: []string{"plugin.install", "plugin.manage", "nonexistent.perm.view"},
					},
				},
			},
			"/demo/deprecated": {
				Delete: &openAPIRouteOperation{
					OperationID: "deprecatedOp",
					Deprecated:  true,
					Permissions: &openAPIPermissionExtension{
						Mode: "all",
						Keys: []string{"plugin.manage"},
					},
				},
			},
		},
	}
	violations := validateOpenAPIPermissionExtensions(synthetic, activeKeys, nil)
	if len(violations) != 2 {
		t.Fatalf("expected 2 violations for legacy+unknown keys, got %d: %v", len(violations), violations)
	}
}

func loadActivePermissionCatalogKeys(t *testing.T) map[string]bool {
	t.Helper()
	var catalog struct {
		Permissions []struct {
			Key        string `json:"key"`
			Status     string `json:"status"`
			Assignable bool   `json:"assignable"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(contractsauth.PermissionCatalogJSON(), &catalog); err != nil {
		t.Fatalf("decode permission catalog: %v", err)
	}
	active := make(map[string]bool, len(catalog.Permissions))
	for _, perm := range catalog.Permissions {
		if perm.Status == "active" && perm.Assignable {
			active[perm.Key] = true
		}
	}
	return active
}

func validateOpenAPIPermissionExtensions(document openAPIDocument, activeKeys map[string]bool, allowExpandedLegacy map[string]bool) []string {
	var violations []string
	paths := make([]string, 0, len(document.Paths))
	for p := range document.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		ops := pathItemOperations(document.Paths[p])
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
			op := ops[method]
			if op == nil || op.Deprecated || op.Permissions == nil {
				continue
			}
			for _, key := range op.Permissions.Keys {
				if activeKeys[key] || allowExpandedLegacy[method+" "+p+"::"+key] {
					continue
				}
				violations = append(violations, method+" "+p+" ("+op.OperationID+"): non-active or unknown permission key "+key)
			}
		}
	}
	return violations
}

func checkBidirectionalOpenAPICoverage(
	liveRoutes map[string]struct{},
	openAPIRoutes map[string]struct{},
	snapshot openAPIRouteExclusionSnapshot,
) (undocumented []string, stale []string) {
	excludedExact := make(map[string]struct{})
	for _, group := range snapshot.Groups {
		for _, route := range group.Routes {
			excludedExact[route] = struct{}{}
		}
	}

	for route := range liveRoutes {
		if _, ok := openAPIRoutes[route]; ok {
			continue
		}
		if _, ok := excludedExact[route]; ok {
			continue
		}
		if matchesPrefixExclusion(route, snapshot.PrefixExclusions) {
			continue
		}
		undocumented = append(undocumented, route)
	}

	for route := range excludedExact {
		_, isLive := liveRoutes[route]
		_, inOpenAPI := openAPIRoutes[route]
		if !isLive || inOpenAPI {
			stale = append(stale, route)
		}
	}

	sort.Strings(undocumented)
	sort.Strings(stale)
	return undocumented, stale
}

func matchesPrefixExclusion(route string, prefixes []openAPIPrefixExclusion) bool {
	parts := strings.SplitN(route, " ", 2)
	if len(parts) != 2 {
		return false
	}
	path := parts[1]
	for _, ex := range prefixes {
		if ex.PathPrefix != "" && strings.HasPrefix(path, ex.PathPrefix) {
			return true
		}
	}
	return false
}

func buildOpenAPIRouteExclusionSnapshot(liveRoutes, openAPIRoutes map[string]struct{}) openAPIRouteExclusionSnapshot {
	prefixes := []openAPIPrefixExclusion{
		{
			Category:   "llm_provider_aliases",
			Reason:     "OpenAI-compatible multi-provider aliases covered generically by OpenAPI /ai-gateway/llm/{openaiCompatibleProvider}/v1/* and Gemini stream path",
			PathPrefix: "/api/v1/ai-gateway/llm/",
		},
	}

	grouped := map[string][]string{}
	for route := range liveRoutes {
		if _, ok := openAPIRoutes[route]; ok {
			continue
		}
		if matchesPrefixExclusion(route, prefixes) {
			continue
		}
		cat := classifyExcludedRoute(route)
		grouped[cat] = append(grouped[cat], route)
	}

	reasons := map[string]string{
		"kubernetes_passthrough_crud_and_yaml":    "Dynamically typed Kubernetes resource CRUD/YAML/exec/port-forward/scale/restart/rollback and Helm chart values/install endpoints governed by Kubernetes API schemas",
		"protocol_and_oauth_oidc_proxy":           "Protocol endpoints governed by OIDC/OAuth2 specs, browser login redirects, HTTP reverse proxy catch-all verbs, and Outpost internal control-plane protocol",
		"streaming_and_terminal_endpoints":        "Long-lived SSE log streams and WebSocket interactive terminal endpoints across Delivery, Docker, and Kubernetes",
		"internal_executor_and_webhook_callbacks": "Internal worker executor claim/callback/status endpoints and external webhook/connector ingestion receivers",
		"parameterized_route_aliases":             "Concrete Gin action routes already covered generically by parameterized OpenAPI paths",
	}
	order := []string{
		"kubernetes_passthrough_crud_and_yaml",
		"protocol_and_oauth_oidc_proxy",
		"streaming_and_terminal_endpoints",
		"internal_executor_and_webhook_callbacks",
		"parameterized_route_aliases",
	}

	groups := make([]openAPIRouteExclusionGroup, 0, len(order))
	for _, cat := range order {
		routes := grouped[cat]
		if len(routes) == 0 {
			continue
		}
		sort.Strings(routes)
		groups = append(groups, openAPIRouteExclusionGroup{
			Category: cat,
			Reason:   reasons[cat],
			Routes:   routes,
		})
	}
	return openAPIRouteExclusionSnapshot{
		Description:      "Reviewed explicit exclusions for live Gin routes intentionally excluded from static OpenAPI REST DTOs (Task148 B4 finalized). Any new live route must be added to OpenAPI or explicitly reviewed here; stale entries are rejected automatically.",
		PrefixExclusions: prefixes,
		Groups:           groups,
	}
}

func classifyExcludedRoute(route string) string {
	parts := strings.SplitN(route, " ", 2)
	if len(parts) != 2 {
		return "internal_executor_and_webhook_callbacks"
	}
	p := strings.TrimPrefix(parts[1], "/api/v1")
	switch {
	case strings.HasSuffix(p, "/logs/stream"), strings.HasSuffix(p, "/terminal"):
		return "streaming_and_terminal_endpoints"
	case strings.HasPrefix(p, "/ai-gateway/approval-requests/"):
		return "parameterized_route_aliases"
	case strings.HasPrefix(p, "/provider"), strings.HasPrefix(p, "/oauth2"), strings.HasPrefix(p, "/scim"), strings.HasPrefix(p, "/saml"), strings.HasPrefix(p, "/.well-known"), strings.HasPrefix(p, "/auth/providers/"):
		return "protocol_and_oauth_oidc_proxy"
	case strings.HasPrefix(p, "/clusters"):
		return "kubernetes_passthrough_crud_and_yaml"
	default:
		return "internal_executor_and_webhook_callbacks"
	}
}

func normalizeRoutePattern(path string) string {
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		if strings.HasPrefix(segment, ":") || (strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")) {
			segments[index] = ":param"
		}
	}
	return strings.Join(segments, "/")
}

func normalizeBidirectionalRoutePattern(path string) string {
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		if strings.HasPrefix(segment, ":") || strings.HasPrefix(segment, "*") || (strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}")) {
			segments[index] = ":param"
		}
	}
	return strings.Join(segments, "/")
}

func TestLegacyMCPCapabilitiesRouteRemoved(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	baseURL := strings.TrimSuffix(document.Servers[0].URL, "/")

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	registerProtectedRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	for _, route := range router.Routes() {
		if route.Method == "GET" && normalizeRoutePattern(route.Path) == baseURL+"/mcp/capabilities" {
			t.Fatalf("legacy route %s %s must remain removed from Core runtime", route.Method, route.Path)
		}
	}
	if _, ok := document.Paths["/mcp/capabilities"]; ok {
		t.Fatalf("OpenAPI /mcp/capabilities tombstone must remain removed")
	}
}

func TestCLILegacyPasswordRouteRemoved(t *testing.T) {
	document := decodeOpenAPIDocument(t)
	baseURL := strings.TrimSuffix(document.Servers[0].URL, "/")

	gin.SetMode(gin.TestMode)
	router := gin.New()
	registerPublicRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	registerProtectedRoutes(router.Group(baseURL), allRoutesEnabledConfig(), routeTestDependencies())
	for _, route := range router.Routes() {
		if route.Method == "POST" && normalizeRoutePattern(route.Path) == baseURL+"/auth/cli/password" {
			t.Fatalf("legacy route %s %s must remain removed from Core runtime", route.Method, route.Path)
		}
	}
	if _, ok := document.Paths["/auth/cli/password"]; ok {
		t.Fatalf("OpenAPI /auth/cli/password must remain removed")
	}
}
