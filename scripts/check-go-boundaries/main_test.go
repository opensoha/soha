package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFullRepositoryBoundaryCheckPasses(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	report, err := runBoundaryCheck(repoRoot, nil, false)
	if err != nil {
		t.Fatalf("runBoundaryCheck full failed: %v", err)
	}
	if !report.OK {
		var details []string
		for _, v := range report.Violations {
			details = append(details, v.String())
		}
		t.Fatalf("expected 0 violations on repository, got %d:\n%s", len(report.Violations), strings.Join(details, "\n"))
	}
	if report.CheckedFiles < 1500 {
		t.Fatalf("expected full check to inspect >= 1500 Go files, got %d", report.CheckedFiles)
	}
	if len(defaultApplicationLegacy()) != 0 {
		t.Fatalf("expected zero application-layer exemptions, got %v", defaultApplicationLegacy())
	}
	if len(defaultUnboundedHTTPLegacy()) != 0 {
		t.Fatalf("expected zero unbounded-HTTP exemptions, got %v", defaultUnboundedHTTPLegacy())
	}
}

func TestScopedSingleSubpackageCheckDoesNotTripStaleRatchets(t *testing.T) {
	t.Parallel()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	report, err := runBoundaryCheck(repoRoot, []string{"internal/application/identity/service.go"}, false)
	if err != nil {
		t.Fatalf("runBoundaryCheck scoped failed: %v", err)
	}
	if !report.OK || report.Mode != "scoped" || report.CheckedFiles != 1 {
		t.Fatalf("unexpected scoped report: %+v", report)
	}
}

func TestRuleViolationsCarryRootCauseFixHints(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		relPath  string
		source   string
		wantRule string
	}{
		{
			name:     "domain imports gorm",
			relPath:  "internal/domain/example/model.go",
			source:   `package example; import "gorm.io/gorm"; type T struct{ _ *gorm.DB }`,
			wantRule: "domain-layer-boundary",
		},
		{
			name:     "application imports repository",
			relPath:  "internal/application/example/service.go",
			source:   `package example; import _ "github.com/opensoha/soha/internal/repository/user"`,
			wantRule: "application-layer-boundary",
		},
		{
			name:     "api handler imports gorm",
			relPath:  "internal/api/handlers/example.go",
			source:   `package handlers; import _ "gorm.io/gorm"`,
			wantRule: "api-layer-boundary",
		},
		{
			name:     "api handler imports concrete infrastructure adapter",
			relPath:  "internal/api/handlers/example.go",
			source:   `package handlers; import _ "github.com/opensoha/soha/internal/infrastructure/kubernetes"`,
			wantRule: "api-layer-boundary",
		},
		{
			name:     "unbounded http DefaultClient",
			relPath:  "internal/application/example/service.go",
			source:   `package example; import "net/http"; var _ = http.DefaultClient`,
			wantRule: "no-unbounded-http-client",
		},
		{
			name:     "contextless http NewRequest",
			relPath:  "internal/infrastructure/example/client.go",
			source:   `package example; import "net/http"; func f() { _, _ = http.NewRequest("GET", "https://example.com", nil) }`,
			wantRule: "no-unbounded-http-client",
		},
		{
			name:     "contextless exec Command",
			relPath:  "internal/infrastructure/example/runner.go",
			source:   `package example; import "os/exec"; func f() { _ = exec.Command("true") }`,
			wantRule: "no-contextless-exec",
		},
		{
			name:     "repository dynamic fmt.Sprintf SQL",
			relPath:  "internal/repository/example/repo.go",
			source:   `package example; import "fmt"; func q(t string) string { return fmt.Sprintf("SELECT * FROM %s", t) }`,
			wantRule: "repository-dynamic-sql-ratchet",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := newRuleState(false)
			violations, err := state.checkInternalFile(".", tc.relPath, tc.source)
			if err != nil {
				t.Fatalf("checkInternalFile failed: %v", err)
			}
			rules := make([]string, 0, len(violations))
			for _, v := range violations {
				rules = append(rules, v.Rule)
				if strings.TrimSpace(v.FixHint) == "" {
					t.Fatalf("violation %+v missing FixHint", v)
				}
			}
			if !slices.Contains(rules, tc.wantRule) {
				t.Fatalf("got rules %v, want %q (violations=%+v)", rules, tc.wantRule, violations)
			}
		})
	}
}

func TestStandaloneModuleIsolationRejectsInternalImports(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, dir := range []string{"contracts", "cli", "agent", "internal/domain"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	badCLI := filepath.Join(root, "cli", "bad.go")
	if err := os.WriteFile(badCLI, []byte(`package cli; import _ "github.com/opensoha/soha/internal/domain/user"`), 0o600); err != nil {
		t.Fatal(err)
	}
	report, err := runBoundaryCheck(root, []string{"cli/bad.go"}, false)
	if err != nil {
		t.Fatalf("runBoundaryCheck failed: %v", err)
	}
	if report.OK || len(report.Violations) != 1 || report.Violations[0].Rule != "module-isolation" {
		t.Fatalf("expected module-isolation violation, got %+v", report)
	}
}

func TestStandaloneModuleIsolationHandlesSymlinkDirectoriesAndNonGoAssets(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, dir := range []string{"contracts", "cli", "agent", "internal/domain"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	assetTarget := filepath.Join(root, "agent", "tool.js")
	if err := os.WriteFile(assetTarget, []byte("console.log('ok');\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(assetTarget, filepath.Join(root, "agent", "tool-link")); err != nil {
		t.Fatal(err)
	}
	cleanReport, err := runBoundaryCheck(root, []string{"contracts", "cli", "agent"}, false)
	if err != nil || !cleanReport.OK {
		t.Fatalf("expected non-Go file symlink to pass, got err=%v report=%+v", err, cleanReport)
	}

	emptyFull, err := runBoundaryCheck(root, nil, false)
	if err != nil || emptyFull.OK || len(emptyFull.Violations) == 0 || emptyFull.Violations[0].Rule != "stale-ratchet" {
		t.Fatalf("expected full mode on synthetic empty tree to detect stale ratchets, got err=%v report=%+v", err, emptyFull)
	}

	dirRedirect := filepath.Join(root, "cli", "redirect")
	if err := os.Symlink(filepath.Join(root, "internal", "domain"), dirRedirect); err != nil {
		t.Fatal(err)
	}
	badReport, err := runBoundaryCheck(root, []string{"contracts", "cli", "agent"}, false)
	if err != nil {
		t.Fatalf("runBoundaryCheck failed: %v", err)
	}
	if badReport.OK || len(badReport.Violations) != 1 || badReport.Violations[0].File != "cli/redirect" {
		t.Fatalf("expected cli/redirect directory symlink violation, got %+v", badReport)
	}
}

func TestPorcelainParserAndAbsoluteScopeNormalization(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, dir := range []string{"cli", "internal/api", "internal/domain"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	renamed := filepath.Join(root, "internal", "api", "new_handler.go")
	if err := os.WriteFile(renamed, []byte("package api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	modified := filepath.Join(root, "internal", "domain", "model.go")
	if err := os.WriteFile(modified, []byte("package domain\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "internal", "domain"), filepath.Join(root, "cli", "redirect")); err != nil {
		t.Fatal(err)
	}

	porcelain := strings.Join([]string{
		"R  internal/api/new_handler.go",
		"internal/api/old_handler.go",
		" M internal/domain/model.go",
		" D internal/domain/deleted.go",
		"?? cli/redirect",
		"",
	}, "\x00")
	got := parseGitPorcelainZ(root, []byte(porcelain))
	want := []string{"internal/api/new_handler.go", "internal/domain/model.go", "cli/redirect"}
	if !slices.Equal(got, want) {
		t.Fatalf("parseGitPorcelainZ = %v, want %v", got, want)
	}

	absScoped, err := runBoundaryCheck(root, []string{modified}, false)
	if err != nil || !absScoped.OK || absScoped.CheckedFiles != 1 {
		t.Fatalf("expected absolute --changed file to check 1 file cleanly, got err=%v report=%+v", err, absScoped)
	}
	if _, err := runBoundaryCheck(root, []string{filepath.Join(root, "..", "outside.go")}, false); err == nil {
		t.Fatal("expected escaping --changed path to fail")
	}
}
