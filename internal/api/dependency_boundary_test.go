package api

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAPIPackagesDoNotImportPersistenceOrVendorAdapters(t *testing.T) {
	t.Parallel()

	legacy := map[string]map[string]string{
		"handlers/directorysync/connectors.go": {
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/dingtalk": "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu":   "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/ldap":     "Directory sync connector registry factory",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/wecom":    "Directory sync connector registry factory",
		},
		"handlers/directorysync/handler.go": {
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/dingtalk": "Directory sync webhook verification",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/feishu":   "Directory sync webhook verification",
			"github.com/opensoha/soha/internal/infrastructure/directoryconnector/wecom":    "Directory sync webhook verification",
		},
	}

	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		violations, err := forbiddenAPIImports(rel, nil)
		if err != nil {
			return err
		}
		for _, dep := range violations {
			if _, ok := legacy[rel][dep]; ok {
				delete(legacy[rel], dep)
			} else {
				t.Errorf("%s imports forbidden API-layer dependency %q", rel, dep)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk api packages: %v", err)
	}
	for path, entries := range legacy {
		for dep, reason := range entries {
			t.Errorf("remove stale API boundary exception %s: %q (%s)", path, dep, reason)
		}
	}
}

func forbiddenAPIImports(relPath string, source any) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), relPath, source, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	var violations []string
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, err
		}
		if isForbiddenAPIImport(relPath, imp) && !slices.Contains(violations, imp) {
			violations = append(violations, imp)
		}
	}
	return violations, nil
}

func isForbiddenAPIImport(relPath, imp string) bool {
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
		if relPath == "routes/router.go" && imp == "github.com/opensoha/soha/internal/infrastructure/swagger" {
			return false
		}
		return true
	}
	return false
}
