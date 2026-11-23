package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	contractsopenapi "github.com/opensoha/soha/contracts/openapi"
	"github.com/opensoha/soha/internal/api/routes"
	appaccess "github.com/opensoha/soha/internal/application/access"
)

const schemaVersion = 1

var webAPIPathLiteralPattern = regexp.MustCompile("(?m)[`\"']((?:/api/v1)?/(?:clusters|delivery|application-environments|applications|builds|workflows|releases|registries|catalog|deployment-templates|template-sources|monitoring|observability|alerts|alert-events|alert-rules|alert-integrations|notifications|oncall|healing|logs|ai|copilot|knowledge|evaluations|mcp|ai-gateway|connectors|identity|provider|access|network|network-access|proxy|audit|operations|events|modules|menus|announcements|system|system-integrations|source-connections|secrets|plugins|software|companion|compute|virtualization|docker|auth)(?:/[^`\"'?#\\s]*)?)[`\"']")
var templateInterpolationPattern = regexp.MustCompile(`\$\{[^}]+\}`)

type RouteMapEntry struct {
	routes.RouteSurfaceDescriptor
	OpenAPIOperationID string   `json:"openApiOperationId,omitempty"`
	WebConsumerFiles   []string `json:"webConsumerFiles,omitempty"`
}

type MapSummary struct {
	TotalRoutes             int            `json:"totalRoutes"`
	MutatingProtectedRoutes int            `json:"mutatingProtectedRoutes"`
	OpenAPIMatchedRoutes    int            `json:"openApiMatchedRoutes"`
	WebConsumedRoutes       int            `json:"webConsumedRoutes"`
	ByAuthTier              map[string]int `json:"byAuthTier"`
	ByModuleGate            map[string]int `json:"byModuleGate"`
	ByDomain                map[string]int `json:"byDomain"`
}

type BackendAPIMap struct {
	SchemaVersion int             `json:"schemaVersion"`
	RoutesDigest  string          `json:"routesDigest"`
	Summary       MapSummary      `json:"summary"`
	Routes        []RouteMapEntry `json:"routes"`
}

type QueryImpactResult struct {
	Query            string          `json:"query,omitempty"`
	ChangedPaths     []string        `json:"changedPaths,omitempty"`
	Domains          []string        `json:"domains"`
	PermissionKeys   []string        `json:"permissionKeys"`
	WebConsumerFiles []string        `json:"webConsumerFiles"`
	RecommendedTests []string        `json:"recommendedTests"`
	Routes           []RouteMapEntry `json:"routes"`
}

type openAPIInfo struct {
	operationID string
	exposed     bool
	methodPath  string
}

func BuildBackendAPIMap(absRoot string) (BackendAPIMap, []string, error) {
	openAPIMap, err := loadOpenAPIOperations()
	if err != nil {
		return BackendAPIMap{}, nil, err
	}
	webConsumers, err := scanWebFeatureAPIConsumers(absRoot)
	if err != nil {
		return BackendAPIMap{}, nil, err
	}
	symbolIndex, err := buildAPISymbolFileIndex(absRoot)
	if err != nil {
		return BackendAPIMap{}, nil, err
	}
	descriptors := routes.IntrospectRegisteredRoutes()
	entries, issues := enrichAndValidateRoutes(descriptors, openAPIMap, webConsumers, symbolIndex)
	summary := summarizeRoutes(entries)
	digest, err := computeRoutesDigest(entries)
	if err != nil {
		return BackendAPIMap{}, nil, err
	}
	return BackendAPIMap{
		SchemaVersion: schemaVersion,
		RoutesDigest:  digest,
		Summary:       summary,
		Routes:        entries,
	}, issues, nil
}

func enrichAndValidateRoutes(
	descriptors []routes.RouteSurfaceDescriptor,
	openAPIMap map[string]openAPIInfo,
	webConsumers map[string][]string,
	symbolIndex apiSymbolIndex,
) ([]RouteMapEntry, []string) {
	var issues []string
	seenTierRoute := make(map[string]struct{}, len(descriptors))
	matchedOpenAPI := make(map[string]struct{})
	entries := make([]RouteMapEntry, 0, len(descriptors))

	for _, desc := range descriptors {
		if desc.HandlerFile == "" && desc.HandlerSymbol != "" {
			desc.HandlerFile = symbolIndex.resolve(desc.HandlerSymbol)
		}
		tierKey := desc.AuthTier + " " + desc.Method + " " + desc.Path
		if _, dup := seenTierRoute[tierKey]; dup {
			issues = append(issues, fmt.Sprintf("duplicate Gin route registration %s; Fix: remove duplicate route entry in internal/api/routes", tierKey))
		}
		seenTierRoute[tierKey] = struct{}{}

		normKey := desc.Method + " " + normalizeParameterizedPath(desc.Path)
		pathOnlyKey := normalizeParameterizedPath(desc.Path)
		entry := RouteMapEntry{RouteSurfaceDescriptor: desc}
		if info, ok := openAPIMap[normKey]; ok {
			entry.OpenAPIOperationID = info.operationID
			matchedOpenAPI[normKey] = struct{}{}
		}
		if files := webConsumers[pathOnlyKey]; len(files) > 0 {
			entry.WebConsumerFiles = files
		}
		if issuesForMutation := validateProtectedMutation(desc); len(issuesForMutation) > 0 {
			issues = append(issues, issuesForMutation...)
		}
		entries = append(entries, entry)
	}

	for _, key := range slices.Sorted(maps.Keys(openAPIMap)) {
		info := openAPIMap[key]
		if info.exposed {
			if _, ok := matchedOpenAPI[key]; !ok {
				issues = append(issues, fmt.Sprintf("OpenAPI exposed operation %s (%s) has no live Gin route; Fix: register the route in internal/api/routes or align contracts/openapi", info.operationID, info.methodPath))
			}
		}
	}
	return entries, issues
}

func validateProtectedMutation(desc routes.RouteSurfaceDescriptor) []string {
	if desc.AuthTier != "protected" || !desc.IsMutation || desc.IsReadOnlyPOST || strings.HasPrefix(desc.Path, "/api/v1/auth/") || strings.HasPrefix(desc.Path, "/api/v1/identity/mfa/") {
		return nil
	}
	if desc.PermissionKey == "" {
		return []string{fmt.Sprintf("protected mutating route %s %s has no declared PermissionKey; Fix: register its security surface in internal/api/routes/platform_security_surface.go and catalog key in internal/application/access/permissions.go", desc.Method, desc.Path)}
	}
	if !desc.DynamicPermission && !appaccess.IsActiveAssignablePermission(desc.PermissionKey) {
		return []string{fmt.Sprintf("protected mutating route %s %s uses unknown/inactive permission %q; Fix: add %q to internal/application/access/permissions.go and permission catalog", desc.Method, desc.Path, desc.PermissionKey, desc.PermissionKey)}
	}
	return nil
}

func loadOpenAPIOperations() (map[string]openAPIInfo, error) {
	type openAPIOp struct {
		OperationID          string          `json:"operationId"`
		Capability           json.RawMessage `json:"x-soha-capability"`
		ImplementationStatus string          `json:"x-soha-implementation-status"`
	}
	type openAPIPathItem struct {
		Get    *openAPIOp `json:"get"`
		Post   *openAPIOp `json:"post"`
		Put    *openAPIOp `json:"put"`
		Patch  *openAPIOp `json:"patch"`
		Delete *openAPIOp `json:"delete"`
	}
	var doc struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Paths map[string]openAPIPathItem `json:"paths"`
	}
	if err := json.Unmarshal(contractsopenapi.JSON(), &doc); err != nil {
		return nil, err
	}
	basePath := "/api/v1"
	if len(doc.Servers) > 0 && strings.TrimSpace(doc.Servers[0].URL) != "" {
		basePath = strings.TrimSuffix(doc.Servers[0].URL, "/")
	}
	out := make(map[string]openAPIInfo)
	for rawPath, item := range doc.Paths {
		for upper, op := range map[string]*openAPIOp{
			"GET": item.Get, "POST": item.Post, "PUT": item.Put, "PATCH": item.Patch, "DELETE": item.Delete,
		} {
			if op == nil {
				continue
			}
			fullPath := basePath + rawPath
			key := upper + " " + normalizeParameterizedPath(fullPath)
			exposed := len(op.Capability) > 0 || strings.HasPrefix(rawPath, "/compute/") || (op.ImplementationStatus == "implemented" && strings.HasPrefix(rawPath, "/virtualization/"))
			out[key] = openAPIInfo{
				operationID: op.OperationID,
				exposed:     exposed,
				methodPath:  upper + " " + fullPath,
			}
		}
	}
	return out, nil
}

func scanWebFeatureAPIConsumers(absRoot string) (map[string][]string, error) {
	featuresDir := filepath.Join(absRoot, "web", "src", "features")
	out := make(map[string][]string)
	info, err := os.Stat(featuresDir)
	if err != nil || !info.IsDir() {
		return out, nil
	}
	root, err := os.OpenRoot(featuresDir)
	if err != nil {
		return out, err
	}
	defer func() { _ = root.Close() }()
	err = fs.WalkDir(root.FS(), ".", func(relPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		if entry.Name() != "api.ts" && !strings.HasSuffix(entry.Name(), "-api.ts") {
			return nil
		}
		raw, readErr := root.ReadFile(relPath)
		if readErr != nil {
			return readErr
		}
		slashRel := filepath.ToSlash(filepath.Join("web", "src", "features", relPath))
		for _, m := range webAPIPathLiteralPattern.FindAllStringSubmatch(string(raw), -1) {
			candidate := m[1]
			if !strings.HasPrefix(candidate, "/api/v1/") {
				candidate = "/api/v1" + candidate
			}
			withParams := templateInterpolationPattern.ReplaceAllString(candidate, ":param")
			norm := normalizeParameterizedPath(strings.TrimRight(withParams, "/"))
			if !slices.Contains(out[norm], slashRel) {
				out[norm] = append(out[norm], slashRel)
			}
		}
		return nil
	})
	for k := range out {
		slices.Sort(out[k])
	}
	return out, err
}

func normalizeParameterizedPath(p string) string {
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		switch {
		case strings.HasPrefix(seg, ":"),
			strings.HasPrefix(seg, "*"),
			strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}"):
			segs[i] = ":param"
		}
	}
	return strings.Join(segs, "/")
}

func summarizeRoutes(entries []RouteMapEntry) MapSummary {
	summary := MapSummary{
		TotalRoutes:  len(entries),
		ByAuthTier:   make(map[string]int),
		ByModuleGate: make(map[string]int),
		ByDomain:     make(map[string]int),
	}
	for _, e := range entries {
		summary.ByAuthTier[e.AuthTier]++
		if e.ModuleGate != "" {
			summary.ByModuleGate[e.ModuleGate]++
		} else {
			summary.ByModuleGate["always-on"]++
		}
		summary.ByDomain[e.Domain]++
		if e.AuthTier == "protected" && e.IsMutation && !e.IsReadOnlyPOST && !strings.HasPrefix(e.Path, "/api/v1/auth/") && !strings.HasPrefix(e.Path, "/api/v1/identity/mfa/") {
			summary.MutatingProtectedRoutes++
		}
		if e.OpenAPIOperationID != "" {
			summary.OpenAPIMatchedRoutes++
		}
		if len(e.WebConsumerFiles) > 0 {
			summary.WebConsumedRoutes++
		}
	}
	return summary
}

func computeRoutesDigest(entries []RouteMapEntry) (string, error) {
	raw, err := json.Marshal(entries)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func queryAPIMap(apiMap BackendAPIMap, rawQuery string) QueryImpactResult {
	needle := strings.ToLower(strings.TrimSpace(rawQuery))
	var matched []RouteMapEntry
	for _, r := range apiMap.Routes {
		haystack := strings.ToLower(strings.Join([]string{
			r.Method + " " + r.Path, r.Domain, r.ModuleGate, r.PermissionKey,
			r.ResourceKind, r.Action, r.OpenAPIOperationID, r.HandlerSymbol, r.HandlerFile,
		}, " "))
		if strings.Contains(haystack, needle) {
			matched = append(matched, r)
		}
	}
	res := buildImpactResult(matched)
	res.Query = rawQuery
	return res
}

func selectImpactForChangedPaths(absRoot string, apiMap BackendAPIMap, rawPaths []string) QueryImpactResult {
	paths := normalizeChangedPaths(absRoot, rawPaths)
	var matched []RouteMapEntry
	broadRoutes := false
	targetDomains := make(map[string]struct{})
	subpkgPrefixes := collectUnmatchedHandlerSubpkgPrefixes(apiMap.Routes, paths)
	for _, p := range paths {
		switch {
		case strings.HasPrefix(p, "internal/api/routes/"), strings.HasPrefix(p, "contracts/openapi/"), strings.HasPrefix(p, "internal/api/middleware/"):
			broadRoutes = true
		case strings.HasPrefix(p, "internal/application/"):
			rest := strings.TrimPrefix(p, "internal/application/")
			seg, _, _ := strings.Cut(rest, "/")
			targetDomains[mapAppPackageToRouteDomain(seg)] = struct{}{}
		}
	}
	for _, r := range apiMap.Routes {
		if matchRouteAgainstChanges(r, paths, subpkgPrefixes, targetDomains, broadRoutes) {
			matched = append(matched, r)
		}
	}
	res := buildImpactResult(matched)
	res.ChangedPaths = paths
	return res
}

func matchRouteAgainstChanges(r RouteMapEntry, paths, subpkgPrefixes []string, targetDomains map[string]struct{}, broad bool) bool {
	if _, ok := targetDomains[r.Domain]; ok {
		return true
	}
	for _, p := range paths {
		if r.HandlerFile != "" && r.HandlerFile == p {
			return true
		}
		if slices.Contains(r.WebConsumerFiles, p) {
			return true
		}
	}
	for _, prefix := range subpkgPrefixes {
		if strings.HasPrefix(r.HandlerFile, prefix) {
			return true
		}
	}
	return broad && r.Domain == "platform" && r.Method == "GET" && r.Path == "/api/v1/clusters"
}

func mapAppPackageToRouteDomain(pkg string) string {
	switch pkg {
	case "resource", "cluster":
		return "platform"
	case "manifest", "execution", "build", "release", "workflow", "catalog":
		return "delivery"
	case "aigateway":
		return "ai-gateway"
	case "copilot", "knowledge", "evaluation":
		return "ai"
	case "alert", "monitoring", "observability":
		return "monitoring"
	default:
		return pkg
	}
}

func buildImpactResult(matched []RouteMapEntry) QueryImpactResult {
	domains := make(map[string]struct{})
	perms := make(map[string]struct{})
	webFiles := make(map[string]struct{})
	handlerDirs := make(map[string]struct{})
	tests := []string{"go test ./internal/api/routes -run TestRunRouteSecurityProbe"}

	for _, r := range matched {
		domains[r.Domain] = struct{}{}
		if r.PermissionKey != "" {
			perms[r.PermissionKey] = struct{}{}
		}
		if strings.HasPrefix(r.HandlerFile, "internal/api/handlers") {
			handlerDirs[path.Dir(r.HandlerFile)] = struct{}{}
		}
		for _, wf := range r.WebConsumerFiles {
			webFiles[wf] = struct{}{}
		}
	}
	sortedDomains := slices.Sorted(maps.Keys(domains))
	for _, d := range sortedDomains {
		if cmd := domainGoTestCommand(d); cmd != "" && !slices.Contains(tests, cmd) {
			tests = append(tests, cmd)
		}
	}
	for _, hd := range slices.Sorted(maps.Keys(handlerDirs)) {
		cmd := "go test ./" + hd
		if !slices.ContainsFunc(tests, func(existing string) bool {
			return existing == cmd || strings.HasSuffix(existing, " ./"+hd) || strings.Contains(existing, " ./"+hd+" ")
		}) {
			tests = append(tests, cmd)
		}
	}
	if len(webFiles) > 0 {
		tests = append(tests, "npm run typecheck --workspace web")
	}
	slices.SortFunc(matched, func(a, b RouteMapEntry) int {
		if c := cmp.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return cmp.Compare(a.Method, b.Method)
	})
	return QueryImpactResult{
		Domains:          sortedDomains,
		PermissionKeys:   slices.Sorted(maps.Keys(perms)),
		WebConsumerFiles: slices.Sorted(maps.Keys(webFiles)),
		RecommendedTests: tests,
		Routes:           matched,
	}
}

func domainGoTestCommand(domain string) string {
	switch domain {
	case "platform":
		return "go test ./internal/application/resource ./internal/api/handlers"
	case "delivery":
		return "go test ./internal/application/delivery ./internal/application/manifest"
	case "access":
		return "go test ./internal/application/access ./internal/api/handlers/access"
	case "identity":
		return "go test ./internal/application/identity"
	case "ai-gateway":
		return "go test ./internal/application/aigateway"
	case "virtualization":
		return "go test ./internal/application/virtualization"
	case "docker":
		return "go test ./internal/application/docker"
	default:
		return ""
	}
}

func renderProbeMarkdownReceipt(report routes.RouteProbeReport) string {
	var b strings.Builder
	verdict := "PASS"
	if !report.OK {
		verdict = "FAIL"
	}
	fmt.Fprintf(&b, "# Backend Gin & RBAC Security Probe Receipt\n\n")
	fmt.Fprintf(&b, "- **Verdict**: `%s` (`%d/%d` assertions passed in `%d ms`, zero external PostgreSQL required)\n",
		verdict, report.PassedSteps, report.TotalSteps, report.DurationMs)
	fmt.Fprintf(&b, "- **Command**: `go run ./scripts/backend-api-map --root . --probe`\n\n")
	b.WriteString("## 1. Middleware & RBAC Pipeline Flow\n\n")
	b.WriteString("```mermaid\nflowchart LR\n")
	b.WriteString("  Req[\"HTTP Request\"] --> PM[\"PrincipalMiddleware\\n(single Bearer / stream_ticket)\"]\n")
	b.WriteString("  PM -->|\"duplicate/invalid token\"| R401[\"401 Unauthorized\"]\n")
	b.WriteString("  PM --> RA[\"RequireAuth()\\n(protected & /api compat)\"]\n")
	b.WriteString("  RA -->|\"anonymous\"| R401\n")
	b.WriteString("  RA --> RM[\"RequireModule(moduleState)\"]\n")
	b.WriteString("  RM -->|\"module disabled\"| R404[\"404 module_disabled\"]\n")
	b.WriteString("  RM --> PR[\"PermissionResolver\\n(role permissionKeys)\"]\n")
	b.WriteString("  PR -->|\"missing permission\"| R403[\"403 Forbidden\"]\n")
	b.WriteString("  PR -->|\"authorized\"| H[\"Application Service & DTO Response\\n(200 / 201)\"]\n")
	b.WriteString("```\n\n")
	b.WriteString("## 2. Executed Route Security Assertions\n\n")
	b.WriteString("| Step ID | Category | Request | Principal | Expected | Actual | Result | Notes |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, s := range report.Steps {
		status := "PASS"
		if !s.Passed {
			status = "FAIL"
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s %s` | `%s` | `%d` | `%d` | **%s** | %s |\n",
			s.ID, s.Category, s.Method, s.Path, s.Principal, s.ExpectedStatus, s.ActualStatus, status, s.Detail)
	}
	return b.String()
}
