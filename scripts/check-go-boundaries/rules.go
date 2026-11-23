package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var dynamicSQLVerbPattern = regexp.MustCompile(`(?i)\b(SELECT|INSERT|UPDATE|DELETE|ALTER|DROP|TRUNCATE)\b`)

type ruleState struct {
	fullMode           bool
	appLegacy          map[string]map[string]string
	apiLegacy          map[string]map[string]string
	httpLegacy         map[string]map[string]string
	execSupervisor     map[string]string
	repoSQLBudget      map[string]int
	seenRepoSQLVisited map[string]int
}

func newRuleState(fullMode bool) *ruleState {
	return &ruleState{
		fullMode:           fullMode,
		appLegacy:          cloneNestedMap(defaultApplicationLegacy()),
		apiLegacy:          cloneNestedMap(defaultAPILegacy()),
		httpLegacy:         cloneNestedMap(defaultUnboundedHTTPLegacy()),
		execSupervisor:     maps.Clone(defaultExecSupervisorAllowlist()),
		repoSQLBudget:      maps.Clone(defaultRepositoryDynamicSQLBudget()),
		seenRepoSQLVisited: make(map[string]int),
	}
}

func defaultApplicationLegacy() map[string]map[string]string {
	return map[string]map[string]string{
		"internal/application/delivery/batch_access.go": {
			"k8s.io/api/core/v1":                "Delivery decodes Service access candidates",
			"k8s.io/api/networking/v1":          "Delivery decodes Ingress access candidates",
			"k8s.io/apimachinery/pkg/util/yaml": "Delivery reads multi-document workload inputs",
		},
		"internal/application/manifest/delivery_gitops.go": {
			"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured": "Manifest reads GitOps document projections",
		},
		"internal/application/manifest/rollout.go": {
			"k8s.io/apimachinery/pkg/api/errors": "Manifest recognizes rollout conflicts",
		},
		"internal/application/virtualization/worker.go": {
			"k8s.io/apimachinery/pkg/api/resource": "Virtualization converts KubeVirt CPU and memory quantities",
		},
		"internal/application/aigateway/connector_runtime_provider.go": {
			"net/http.Client":                "Gateway connector manifest and action client",
			"net/http.DefaultClient":         "Gateway connector client fallback",
			"net/http.NewRequestWithContext": "Gateway connector manifest and action requests",
		},
	}
}

func defaultAPILegacy() map[string]map[string]string {
	return map[string]map[string]string{
		"internal/api/handlers/directorysync/connectors.go": {
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/dingtalk": "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu":   "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/ldap":     "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/wecom":    "Directory sync connector registry factory",
		},
		"internal/api/handlers/directorysync/handler.go": {
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/dingtalk": "Directory sync webhook verification",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu":   "Directory sync webhook verification",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/wecom":    "Directory sync webhook verification",
		},
	}
}

func defaultUnboundedHTTPLegacy() map[string]map[string]string {
	return map[string]map[string]string{
		"internal/application/aigateway/connector_runtime_provider.go": {
			"net/http.DefaultClient": "Gateway connector client fallback",
		},
	}
}

func defaultExecSupervisorAllowlist() map[string]string {
	return map[string]string{
		"internal/networkproxyruntime/adapter_stdio.go":   "Process-group supervised via ownedProcessFence",
		"internal/networkproxyruntime/engine.go":          "Process-group supervised via ownedProcessFence",
		"internal/networkproxyruntime/kernel_artifact.go": "Process-group supervised via runOwnedCommand",
		"internal/radiusruntime/supervisor.go":            "FreeRADIUS daemon lifecycle supervised by Supervisor",
	}
}

func defaultRepositoryDynamicSQLBudget() map[string]int {
	return map[string]int{
		"internal/repository/aigateway/llm_relay.go":       1,
		"internal/repository/alert/advanced.go":            1,
		"internal/repository/catalog/repository.go":        1,
		"internal/repository/delivery/repository.go":       1,
		"internal/repository/docker/repository.go":         3,
		"internal/repository/user/repository.go":           1,
		"internal/repository/virtualization/repository.go": 2,
	}
}

func cloneNestedMap(src map[string]map[string]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(src))
	for k, inner := range src {
		out[k] = maps.Clone(inner)
	}
	return out
}

func scopeMatches(rel string, scopes []string) bool {
	if len(scopes) == 0 {
		return true
	}
	for _, s := range scopes {
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(s)), "./")
		if rel == clean || strings.HasPrefix(rel, clean+"/") || strings.HasPrefix(clean, rel+"/") {
			return true
		}
	}
	return false
}

func checkStandaloneModules(absRoot string, scopes []string) (int, []Violation, error) {
	checked := 0
	var violations []Violation
	for _, mod := range []string{"contracts", "cli", "agent"} {
		if !scopeMatches(mod, scopes) {
			continue
		}
		dir := filepath.Join(absRoot, mod)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			violations = append(violations, Violation{
				File:    mod,
				Rule:    "module-isolation",
				Symbol:  mod,
				Message: "standalone module directory is missing or redirected via symlink",
				FixHint: "Keep contracts/, cli/, and agent/ as real directories with independent go.mod files.",
			})
			continue
		}
		c, v, walkErr := walkStandaloneModule(absRoot, dir, scopes)
		if walkErr != nil {
			return checked, nil, walkErr
		}
		checked += c
		violations = append(violations, v...)
	}
	return checked, violations, nil
}

func walkStandaloneModule(absRoot, dir string, scopes []string) (int, []Violation, error) {
	checked := 0
	var violations []Violation
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == ".tmp" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		if len(scopes) > 0 && !scopeMatches(slashRel, scopes) {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if filepath.Ext(path) != ".go" {
				if info, statErr := os.Stat(path); statErr == nil && !info.IsDir() {
					return nil
				}
			}
			violations = append(violations, Violation{
				File:    slashRel,
				Rule:    "module-isolation",
				Symbol:  "symlink",
				Message: "standalone module source or directory must not redirect via symlink",
				FixHint: "Copy or generate shared contracts via contracts/; never symlink Core files or directories into standalone modules.",
			})
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		checked++
		fset := token.NewFileSet()
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		for _, spec := range file.Imports {
			imp, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				return unquoteErr
			}
			if imp == "github.com/opensoha/soha/internal" || strings.HasPrefix(imp, "github.com/opensoha/soha/internal/") {
				violations = append(violations, Violation{
					File:    slashRel,
					Line:    fset.Position(spec.Pos()).Line,
					Rule:    "module-isolation",
					Symbol:  imp,
					Message: "standalone module imports Core internal package",
					FixHint: "Expose shared wire types or SDK helpers through contracts/ instead of importing github.com/opensoha/soha/internal/**.",
				})
			}
		}
		return nil
	})
	return checked, violations, err
}

func (s *ruleState) checkInternalFile(absRoot, rel string, src any) ([]Violation, error) {
	fullPath := filepath.Join(absRoot, filepath.FromSlash(rel))
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, fullPath, src, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rel, err)
	}
	var violations []Violation
	imports, aliases, impErr := extractImports(fset, file)
	if impErr != nil {
		return nil, impErr
	}
	switch {
	case strings.HasPrefix(rel, "internal/domain/"):
		violations = append(violations, checkDomainLayer(rel, imports)...)
	case strings.HasPrefix(rel, "internal/application/"):
		violations = append(violations, s.checkApplicationLayer(fset, file, rel, imports, aliases)...)
	case strings.HasPrefix(rel, "internal/api/"):
		violations = append(violations, s.checkAPILayer(rel, imports)...)
	}
	violations = append(violations, s.checkUnboundedHTTP(fset, file, rel, aliases)...)
	violations = append(violations, s.checkExecCalls(fset, file, rel, aliases)...)
	if strings.HasPrefix(rel, "internal/repository/") {
		violations = append(violations, s.checkRepositoryDynamicSQL(fset, file, rel, aliases)...)
	}
	return violations, nil
}

type parsedImport struct {
	path string
	line int
}

type importAliases struct {
	http []string
	exec []string
	fmt  []string
	dots map[string]int
}

func extractImports(fset *token.FileSet, file *ast.File) ([]parsedImport, importAliases, error) {
	aliases := importAliases{dots: make(map[string]int)}
	imports := make([]parsedImport, 0, len(file.Imports))
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, aliases, err
		}
		line := fset.Position(spec.Pos()).Line
		imports = append(imports, parsedImport{path: imp, line: line})
		alias := filepath.Base(imp)
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		if alias == "_" {
			continue
		}
		if alias == "." {
			aliases.dots[imp] = line
			continue
		}
		switch imp {
		case "net/http":
			aliases.http = append(aliases.http, alias)
		case "os/exec":
			aliases.exec = append(aliases.exec, alias)
		case "fmt":
			aliases.fmt = append(aliases.fmt, alias)
		}
	}
	return imports, aliases, nil
}

func checkDomainLayer(rel string, imports []parsedImport) []Violation {
	var out []Violation
	for _, imp := range imports {
		if !domainImportAllowed(imp.path) {
			out = append(out, Violation{
				File:    rel,
				Line:    imp.line,
				Rule:    "domain-layer-boundary",
				Symbol:  imp.path,
				Message: "domain package imports non-domain transport, persistence, or vendor dependency",
				FixHint: "Keep internal/domain pure business types and invariants; move HTTP/TLS/SQL/GORM/K8s/Helm adapters to internal/application ports or internal/infrastructure.",
			})
		}
	}
	return out
}

func domainImportAllowed(path string) bool {
	for _, tech := range []string{"net/http", "crypto/tls", "database/sql", "os/exec", "C"} {
		if path == tech || strings.HasPrefix(path, tech+"/") {
			return false
		}
	}
	root, _, _ := strings.Cut(path, "/")
	if !strings.Contains(root, ".") {
		return true
	}
	return strings.HasPrefix(path, "github.com/opensoha/soha/internal/domain/") ||
		strings.HasPrefix(path, "github.com/opensoha/soha/contracts/") ||
		path == "github.com/opensoha/soha/internal/networkprotocol" ||
		path == "github.com/opensoha/soha/internal/platform/apperrors" ||
		path == "go.yaml.in/yaml/v3" ||
		path == "github.com/google/uuid" ||
		path == "github.com/santhosh-tekuri/jsonschema/v6"
}

func (s *ruleState) checkApplicationLayer(fset *token.FileSet, file *ast.File, rel string, imports []parsedImport, aliases importAliases) []Violation {
	var out []Violation
	appSubpath := strings.TrimPrefix(rel, "internal/application/")
	checkTransport := strings.HasPrefix(appSubpath, "aigateway/") || strings.HasPrefix(appSubpath, "virtualization/consoleport/")
	seen := make(map[string]int)
	for _, imp := range imports {
		if forbiddenApplicationImport(imp.path) || (checkTransport && forbiddenPortImport(imp.path)) {
			seen[imp.path] = imp.line
		}
	}
	if checkTransport {
		if line, ok := aliases.dots["net/http"]; ok {
			seen["net/http dot import"] = line
		}
		for sym, line := range collectSelectorSymbols(fset, file, aliases.http, outboundHTTPSymbols) {
			seen["net/http."+sym] = line
		}
	}
	keys := slices.Sorted(maps.Keys(seen))
	for _, dep := range keys {
		if _, ok := s.appLegacy[rel][dep]; ok {
			delete(s.appLegacy[rel], dep)
			continue
		}
		out = append(out, Violation{
			File:    rel,
			Line:    seen[dep],
			Rule:    "application-layer-boundary",
			Symbol:  dep,
			Message: "application service imports concrete adapter, persistence, or vendor SDK",
			FixHint: "Define a narrow consumer-owned port in internal/application/<module>, implement the adapter in internal/infrastructure or internal/repository, and wire it in internal/bootstrap.",
		})
	}
	return out
}

func forbiddenApplicationImport(path string) bool {
	for _, adapter := range []string{"infrastructure", "repository", "api", "bootstrap"} {
		root := "github.com/opensoha/soha/internal/" + adapter
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return path == "database/sql" || strings.HasPrefix(path, "database/sql/") ||
		path == "os/exec" || strings.HasPrefix(path, "os/exec/") ||
		path == "github.com/gin-gonic/gin" || strings.HasPrefix(path, "github.com/gin-gonic/gin/") ||
		strings.HasPrefix(path, "gorm.io/") || strings.HasPrefix(path, "k8s.io/") ||
		strings.HasPrefix(path, "helm.sh/") || strings.HasPrefix(path, "sigs.k8s.io/kustomize/") ||
		path == "sigs.k8s.io/controller-runtime" || strings.HasPrefix(path, "sigs.k8s.io/controller-runtime/")
}

func forbiddenPortImport(path string) bool {
	switch path {
	case "crypto/tls", "github.com/gin-gonic/gin", "github.com/gorilla/websocket", "golang.org/x/net/websocket":
		return true
	}
	return false
}

func (s *ruleState) checkAPILayer(rel string, imports []parsedImport) []Violation {
	var out []Violation
	apiSubpath := strings.TrimPrefix(rel, "internal/api/")
	for _, imp := range imports {
		if !forbiddenAPIImport(apiSubpath, imp.path) {
			continue
		}
		if _, ok := s.apiLegacy[rel][imp.path]; ok {
			delete(s.apiLegacy[rel], imp.path)
			continue
		}
		out = append(out, Violation{
			File:    rel,
			Line:    imp.line,
			Rule:    "api-layer-boundary",
			Symbol:  imp.path,
			Message: "API transport package imports persistence, subprocess, vendor SDK, or concrete infrastructure adapter",
			FixHint: "Keep internal/api handlers limited to request parsing, principal extraction, application port invocation, and DTO mapping; move persistence/SDK/exec work behind application services.",
		})
	}
	return out
}

func forbiddenAPIImport(apiSubpath, imp string) bool {
	switch {
	case imp == "database/sql" || strings.HasPrefix(imp, "database/sql/"),
		imp == "os/exec" || strings.HasPrefix(imp, "os/exec/"),
		strings.HasPrefix(imp, "gorm.io/"),
		strings.HasPrefix(imp, "k8s.io/"),
		strings.HasPrefix(imp, "helm.sh/"),
		strings.HasPrefix(imp, "sigs.k8s.io/kustomize/"),
		imp == "sigs.k8s.io/controller-runtime" || strings.HasPrefix(imp, "sigs.k8s.io/controller-runtime/"),
		imp == "github.com/opensoha/soha/internal/repository" || strings.HasPrefix(imp, "github.com/opensoha/soha/internal/repository/"),
		imp == "github.com/opensoha/soha/internal/bootstrap" || strings.HasPrefix(imp, "github.com/opensoha/soha/internal/bootstrap/"):
		return true
	case imp == "github.com/opensoha/soha/internal/infrastructure" || strings.HasPrefix(imp, "github.com/opensoha/soha/internal/infrastructure/"):
		if imp == "github.com/opensoha/soha/internal/infrastructure/config" {
			return false
		}
		if apiSubpath == "routes/router.go" && imp == "github.com/opensoha/soha/internal/infrastructure/swagger" {
			return false
		}
		return true
	}
	return false
}

var (
	outboundHTTPSymbols  = []string{"Client", "DefaultClient", "DefaultTransport", "Transport", "RoundTripper", "NewRequest", "NewRequestWithContext", "Get", "Head", "Post", "PostForm"}
	unboundedHTTPSymbols = []string{"DefaultClient", "Get", "Head", "Post", "PostForm", "NewRequest"}
)

func (s *ruleState) checkUnboundedHTTP(fset *token.FileSet, file *ast.File, rel string, aliases importAliases) []Violation {
	var out []Violation
	if line, ok := aliases.dots["net/http"]; ok {
		out = append(out, Violation{
			File:    rel,
			Line:    line,
			Rule:    "no-unbounded-http-client",
			Symbol:  "net/http dot import",
			Message: "dot-importing net/http obscures unbounded client calls",
			FixHint: "Import net/http with a standard package qualifier and use a timeout-bounded *http.Client with http.NewRequestWithContext(ctx, ...).",
		})
	}
	found := collectSelectorSymbols(fset, file, aliases.http, unboundedHTTPSymbols)
	for _, sym := range slices.Sorted(maps.Keys(found)) {
		fullSym := "net/http." + sym
		if _, ok := s.httpLegacy[rel][fullSym]; ok {
			delete(s.httpLegacy[rel], fullSym)
			continue
		}
		out = append(out, Violation{
			File:    rel,
			Line:    found[sym],
			Rule:    "no-unbounded-http-client",
			Symbol:  fullSym,
			Message: "production code uses unbounded global HTTP client or contextless NewRequest",
			FixHint: "Use an explicit &http.Client{Timeout: ...} (or injected infrastructure transport port) and construct requests via http.NewRequestWithContext(ctx, ...).",
		})
	}
	return out
}

func (s *ruleState) checkExecCalls(fset *token.FileSet, file *ast.File, rel string, aliases importAliases) []Violation {
	var out []Violation
	if line, ok := aliases.dots["os/exec"]; ok {
		out = append(out, Violation{
			File:    rel,
			Line:    line,
			Rule:    "no-contextless-exec",
			Symbol:  "os/exec dot import",
			Message: "dot-importing os/exec obscures subprocess lifecycle",
			FixHint: "Import os/exec explicitly in internal/infrastructure and invoke exec.CommandContext(ctx, ...).",
		})
	}
	found := collectSelectorSymbols(fset, file, aliases.exec, []string{"Command"})
	line, hasCmd := found["Command"]
	if !hasCmd {
		return out
	}
	if _, ok := s.execSupervisor[rel]; ok {
		delete(s.execSupervisor, rel)
		return out
	}
	out = append(out, Violation{
		File:    rel,
		Line:    line,
		Rule:    "no-contextless-exec",
		Symbol:  "os/exec.Command",
		Message: "production subprocess uses contextless exec.Command",
		FixHint: "Use exec.CommandContext(ctx, ...) so subprocesses terminate when the parent context cancels; process-group supervisors must use ownedProcessFence.",
	})
	return out
}

func (s *ruleState) checkRepositoryDynamicSQL(fset *token.FileSet, file *ast.File, rel string, aliases importAliases) []Violation {
	if len(aliases.fmt) == 0 && aliases.dots["fmt"] == 0 {
		s.seenRepoSQLVisited[rel] = 0
		return nil
	}
	var lines []int
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 || !isFmtSprintfCall(call.Fun, aliases) {
			return true
		}
		if formatText, ok := extractStringExpr(call.Args[0]); ok && dynamicSQLVerbPattern.MatchString(formatText) {
			lines = append(lines, fset.Position(call.Pos()).Line)
		}
		return true
	})
	count := len(lines)
	s.seenRepoSQLVisited[rel] = count
	budget := s.repoSQLBudget[rel]
	if count <= budget {
		return nil
	}
	var out []Violation
	for _, line := range lines[budget:] {
		out = append(out, Violation{
			File:    rel,
			Line:    line,
			Rule:    "repository-dynamic-sql-ratchet",
			Symbol:  fmt.Sprintf("fmt.Sprintf SQL (%d > budget %d)", count, budget),
			Message: "repository interpolates raw SQL statement with fmt.Sprintf above frozen budget",
			FixHint: "Pass filter/entity values via ? placeholders (.Raw(sql, args...) / .Where(...)) and select table/column names through a closed switch returning static SQL strings.",
		})
	}
	return out
}

func isFmtSprintfCall(expr ast.Expr, aliases importAliases) bool {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		ident, ok := sel.X.(*ast.Ident)
		return ok && ident.Obj == nil && slices.Contains(aliases.fmt, ident.Name) && sel.Sel.Name == "Sprintf"
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Obj == nil && aliases.dots["fmt"] > 0 && ident.Name == "Sprintf"
	}
	return false
}

func extractStringExpr(expr ast.Expr) (string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(v.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		left, lok := extractStringExpr(v.X)
		right, rok := extractStringExpr(v.Y)
		if !lok && !rok {
			return "", false
		}
		return left + " " + right, true
	}
	return "", false
}

func collectSelectorSymbols(fset *token.FileSet, file *ast.File, aliases []string, targets []string) map[string]int {
	found := make(map[string]int)
	if len(aliases) == 0 {
		return found
	}
	ast.Inspect(file, func(node ast.Node) bool {
		sel, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if !ok || ident.Obj != nil || !slices.Contains(aliases, ident.Name) {
			return true
		}
		if slices.Contains(targets, sel.Sel.Name) {
			if _, exists := found[sel.Sel.Name]; !exists {
				found[sel.Sel.Name] = fset.Position(sel.Pos()).Line
			}
		}
		return true
	})
	return found
}

func (s *ruleState) staleRatchetViolations() []Violation {
	if !s.fullMode {
		return nil
	}
	var out []Violation
	appendNestedStale := func(table map[string]map[string]string, label string) {
		for _, file := range slices.Sorted(maps.Keys(table)) {
			for _, sym := range slices.Sorted(maps.Keys(table[file])) {
				out = append(out, Violation{
					File:    file,
					Rule:    "stale-ratchet",
					Symbol:  sym,
					Message: fmt.Sprintf("stale %s exception remains in scripts/check-go-boundaries/rules.go", label),
					FixHint: "Remove the obsolete legacy entry from scripts/check-go-boundaries/rules.go (and matching dependency_boundary_test.go) to lock in the cleanup.",
				})
			}
		}
	}
	appendNestedStale(s.appLegacy, "application-layer")
	appendNestedStale(s.apiLegacy, "api-layer")
	appendNestedStale(s.httpLegacy, "unbounded-http")
	for _, file := range slices.Sorted(maps.Keys(s.execSupervisor)) {
		out = append(out, Violation{
			File:    file,
			Rule:    "stale-ratchet",
			Symbol:  "os/exec.Command",
			Message: "stale exec supervisor allowlist entry remains in scripts/check-go-boundaries/rules.go",
			FixHint: "Remove the obsolete allowlist entry from defaultExecSupervisorAllowlist() in scripts/check-go-boundaries/rules.go.",
		})
	}
	for _, file := range slices.Sorted(maps.Keys(s.repoSQLBudget)) {
		want := s.repoSQLBudget[file]
		got := s.seenRepoSQLVisited[file]
		if got < want {
			out = append(out, Violation{
				File:    file,
				Rule:    "stale-ratchet",
				Symbol:  fmt.Sprintf("fmt.Sprintf SQL (%d < budget %d)", got, want),
				Message: "repository fmt.Sprintf SQL count decreased below frozen budget",
				FixHint: "Tighten or remove the file's budget in defaultRepositoryDynamicSQLBudget() in scripts/check-go-boundaries/rules.go.",
			})
		}
	}
	return out
}

func sortViolations(violations []Violation) {
	slices.SortFunc(violations, func(a, b Violation) int {
		if c := cmp.Compare(a.File, b.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Rule, b.Rule); c != 0 {
			return c
		}
		return cmp.Compare(a.Symbol, b.Symbol)
	})
}
