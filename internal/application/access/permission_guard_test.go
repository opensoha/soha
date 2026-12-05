package access_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	contractsauth "github.com/opensoha/soha/contracts/auth"
)

type legacyPermissionCatalog struct {
	Permissions []struct {
		Key        string `json:"key"`
		Status     string `json:"status"`
		Assignable bool   `json:"assignable"`
	} `json:"permissions"`
}

func loadLegacyPermissionSets(t *testing.T, repoRoot string) (map[string]bool, map[string]string) {
	t.Helper()
	var catalog legacyPermissionCatalog
	if err := json.Unmarshal(contractsauth.PermissionCatalogJSON(), &catalog); err != nil {
		t.Fatalf("decode permission catalog: %v", err)
	}
	activeKeys := make(map[string]bool, len(catalog.Permissions))
	for _, perm := range catalog.Permissions {
		if perm.Status != "active" {
			t.Fatalf("permission catalog must contain only active permissions, found %q with status %q", perm.Key, perm.Status)
		}
		activeKeys[perm.Key] = true
	}

	fset := token.NewFileSet()
	permFile, err := parser.ParseFile(fset, filepath.Join(repoRoot, "internal", "application", "access", "permissions.go"), nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parse permissions.go: %v", err)
	}
	legacyKeys := make(map[string]bool)
	legacyConsts := make(map[string]string)
	for _, decl := range permFile.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok || genDecl.Tok != token.CONST {
			continue
		}
		for _, spec := range genDecl.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Perm") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				val, err := strconv.Unquote(lit.Value)
				if err == nil && !activeKeys[val] {
					legacyKeys[val] = true
					legacyConsts[name.Name] = val
				}
			}
		}
	}
	return legacyKeys, legacyConsts
}

func scanGoSourceForLegacyPermissions(filename string, src any, legacyKeys map[string]bool, legacyConsts map[string]string) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.BasicLit:
			if node.Kind == token.STRING {
				if val, err := strconv.Unquote(node.Value); err == nil && legacyKeys[val] {
					pos := fset.Position(node.Pos())
					violations = append(violations, pos.String()+": direct legacy permission string literal "+strconv.Quote(val))
				}
			}
		case *ast.CallExpr:
			if isDirectAuthzCall(node.Fun) {
				for _, arg := range node.Args {
					if cname, cval, ok := directLegacyPermConst(arg, legacyConsts); ok {
						pos := fset.Position(arg.Pos())
						violations = append(violations, pos.String()+": direct legacy permission constant "+cname+" ("+cval+") in authorization call")
					}
				}
			}
		case *ast.KeyValueExpr:
			if ident, ok := node.Key.(*ast.Ident); ok && ident.Name == "PermissionKeys" {
				ast.Inspect(node.Value, func(sub ast.Node) bool {
					if call, ok := sub.(*ast.CallExpr); ok && isLegacyHelperCall(call.Fun) {
						return false
					}
					if expr, ok := sub.(ast.Expr); ok {
						if cname, cval, ok := directLegacyPermConst(expr, legacyConsts); ok {
							pos := fset.Position(sub.Pos())
							violations = append(violations, pos.String()+": direct legacy permission constant "+cname+" ("+cval+") in PermissionKeys")
						}
					}
					return true
				})
			}
		}
		return true
	})
	return violations, nil
}

func isDirectAuthzCall(fun ast.Expr) bool {
	name := selectorName(fun)
	switch name {
	case "Authorize", "authorize",
		"RequirePermission", "requirePermission",
		"HasPermission", "hasPermission",
		"HasAnyPermission", "hasAnyPermission",
		"CheckPermission", "checkPermission":
		return true
	default:
		return false
	}
}

func isLegacyHelperCall(fun ast.Expr) bool {
	name := selectorName(fun)
	return name == "ManagedActionPermission" || name == "CanonicalAssignablePermissionKeys"
}

func selectorName(expr ast.Expr) string {
	switch x := expr.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return x.Sel.Name
	default:
		return ""
	}
}

func directLegacyPermConst(expr ast.Expr, legacyConsts map[string]string) (string, string, bool) {
	name := selectorName(expr)
	if val, ok := legacyConsts[name]; ok {
		return name, val, true
	}
	return "", "", false
}

func TestProductionGoCodeNeverChecksLegacyPermissionsDirectly(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	legacyKeys, legacyConsts := loadLegacyPermissionSets(t, repoRoot)

	allowLiteralFiles := map[string]bool{
		filepath.ToSlash("internal/application/access/permissions.go"): true,
	}

	var allViolations []string
	err := filepath.WalkDir(filepath.Join(repoRoot, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if allowLiteralFiles[relSlash] {
			return nil
		}
		if strings.HasPrefix(relSlash, "internal/application/access/") {
			// The access package itself translates legacy keys to canonical active keys;
			// still forbid arbitrary legacy string literals outside permissions.go.
			violations, err := scanGoSourceForLegacyPermissions(path, nil, legacyKeys, nil)
			if err != nil {
				return err
			}
			allViolations = append(allViolations, violations...)
			return nil
		}
		violations, err := scanGoSourceForLegacyPermissions(path, nil, legacyKeys, legacyConsts)
		if err != nil {
			return err
		}
		allViolations = append(allViolations, violations...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal/: %v", err)
	}
	if len(allViolations) > 0 {
		t.Fatalf("found %d direct legacy permission references in production Go code:\n%s", len(allViolations), strings.Join(allViolations, "\n"))
	}
}

func TestLegacyPermissionScannerRejectsSyntheticViolations(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	legacyKeys, legacyConsts := loadLegacyPermissionSets(t, repoRoot)

	badLiteral := `package demo
func f() string { return "plugin.manage" }
`
	if got, err := scanGoSourceForLegacyPermissions("bad_literal.go", badLiteral, legacyKeys, legacyConsts); err != nil || len(got) == 0 {
		t.Fatalf("expected legacy literal violation, got=%v err=%v", got, err)
	}

	badConstAuth := `package demo
func f(s svc) error { return s.authorize(ctx, p, appaccess.PermPluginManage) }
`
	if got, err := scanGoSourceForLegacyPermissions("bad_const.go", badConstAuth, legacyKeys, legacyConsts); err != nil || len(got) == 0 {
		t.Fatalf("expected legacy constant authorization violation, got=%v err=%v", got, err)
	}

	badToolPerm := `package demo
var t = Tool{PermissionKeys: []string{appaccess.PermObserveAlertRulesManage}}
`
	if got, err := scanGoSourceForLegacyPermissions("bad_tool.go", badToolPerm, legacyKeys, legacyConsts); err != nil || len(got) == 0 {
		t.Fatalf("expected legacy constant in PermissionKeys violation, got=%v err=%v", got, err)
	}

	safeManagedAction := `package demo
func f(s svc) error {
	return s.authorize(ctx, p, appaccess.ManagedActionPermission(appaccess.PermDockerHostsManage, "create"))
}
`
	if got, err := scanGoSourceForLegacyPermissions("safe.go", safeManagedAction, legacyKeys, legacyConsts); err != nil || len(got) != 0 {
		t.Fatalf("ManagedActionPermission helper must be permitted, got=%v err=%v", got, err)
	}

	// Ensure reading real permissions.go stays valid and non-empty.
	if _, err := os.Stat(filepath.Join(repoRoot, "internal", "application", "access", "permissions.go")); err != nil {
		t.Fatalf("permissions.go missing: %v", err)
	}
}

func loadActivePermissionKeys(t *testing.T) map[string]bool {
	t.Helper()
	var catalog legacyPermissionCatalog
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

func scanRawPermissionLiterals(filename string, src any, activeKeys map[string]bool, scanAllStrings bool) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var violations []string
	recordLiteral := func(lit *ast.BasicLit, context string) {
		if lit.Kind != token.STRING {
			return
		}
		if val, err := strconv.Unquote(lit.Value); err == nil && activeKeys[val] {
			pos := fset.Position(lit.Pos())
			violations = append(violations, pos.String()+": raw permission literal "+strconv.Quote(val)+" in "+context)
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if scanAllStrings {
			if lit, ok := n.(*ast.BasicLit); ok {
				recordLiteral(lit, "menu visibility")
			}
			return true
		}
		scanPermissionNode(n, recordLiteral)
		return true
	})
	return violations, nil
}

func scanPermissionNode(n ast.Node, recordLiteral func(*ast.BasicLit, string)) {
	inspectLiterals := func(expr ast.Node, ctx string) {
		ast.Inspect(expr, func(sub ast.Node) bool {
			if lit, ok := sub.(*ast.BasicLit); ok {
				recordLiteral(lit, ctx)
			}
			return true
		})
	}
	switch node := n.(type) {
	case *ast.CallExpr:
		name := selectorName(node.Fun)
		if isDirectAuthzCall(node.Fun) || name == "AuthorizeRuntimePermission" || name == "AuthorizeAnyRuntimePermission" {
			for _, arg := range node.Args {
				if lit, ok := arg.(*ast.BasicLit); ok {
					recordLiteral(lit, name)
				}
			}
		}
	case *ast.KeyValueExpr:
		if ident, ok := node.Key.(*ast.Ident); ok && ident.Name == "PermissionKeys" {
			inspectLiterals(node.Value, "PermissionKeys")
		}
	case *ast.AssignStmt:
		for _, lhs := range node.Lhs {
			if selectorName(lhs) != "PermissionKeys" {
				continue
			}
			for _, rhs := range node.Rhs {
				inspectLiterals(rhs, "PermissionKeys")
			}
		}
	}
}

func TestMenuAndAIGatewayUsePermissionConstants(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot resolve test path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
	activeKeys := loadActivePermissionKeys(t)

	var allViolations []string
	menuPath := filepath.Join(repoRoot, "internal", "application", "menu", "visibility.go")
	if v, err := scanRawPermissionLiterals(menuPath, nil, activeKeys, true); err != nil {
		t.Fatalf("scan %s: %v", menuPath, err)
	} else {
		allViolations = append(allViolations, v...)
	}

	err := filepath.WalkDir(filepath.Join(repoRoot, "internal", "application", "aigateway"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		v, err := scanRawPermissionLiterals(path, nil, activeKeys, false)
		if err != nil {
			return err
		}
		allViolations = append(allViolations, v...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk aigateway/: %v", err)
	}
	if len(allViolations) > 0 {
		t.Fatalf("found %d raw permission string literals (use appaccess.Perm* constants):\n%s", len(allViolations), strings.Join(allViolations, "\n"))
	}
}
