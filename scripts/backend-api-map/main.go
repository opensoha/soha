// Build, verify, query, and runtime-probe Soha Core's Backend API & Permission Map.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/opensoha/soha/internal/api/routes"
)

const baselineRelativePath = "scripts/baselines/backend-api-map.json"

type multiPathFlag []string

func (m *multiPathFlag) String() string { return strings.Join(*m, ",") }
func (m *multiPathFlag) Set(value string) error {
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			*m = append(*m, filepath.ToSlash(filepath.Clean(trimmed)))
		}
	}
	return nil
}

func main() {
	root := flag.String("root", ".", "Repository root directory")
	writeBaseline := flag.Bool("write", false, "Write scripts/baselines/backend-api-map.json")
	checkBaseline := flag.Bool("check", false, "Verify live routes, permission keys, OpenAPI coverage, and baseline parity")
	query := flag.String("query", "", "Query routes by path, domain, permission key, operationId, or handler")
	gitChanged := flag.Bool("git-changed", false, "Select impacted routes from dirty git status files")
	runProbe := flag.Bool("probe", false, "Run in-memory Gin router + RBAC security smoke probe")
	probeOut := flag.String("probe-out", "", "Optional Markdown path to write the probe receipt")
	jsonOut := flag.Bool("json", false, "Emit structured JSON output")
	var changed multiPathFlag
	flag.Var(&changed, "changed", "Comma-separated relative file paths for impact lookup")
	flag.Parse()

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		fatalf(2, "resolve root: %v", err)
	}
	if *runProbe {
		os.Exit(executeProbeMode(*probeOut, *jsonOut))
	}
	apiMap, issues, err := BuildBackendAPIMap(absRoot)
	if err != nil {
		fatalf(2, "build backend API map: %v", err)
	}
	switch {
	case *writeBaseline:
		os.Exit(executeWriteMode(absRoot, apiMap, issues, *jsonOut))
	case *query != "":
		executeQueryMode(apiMap, *query, *jsonOut)
	case len(changed) > 0 || *gitChanged:
		os.Exit(executeChangedMode(absRoot, apiMap, changed, *gitChanged, *jsonOut))
	default:
		os.Exit(executeCheckMode(absRoot, apiMap, issues, *checkBaseline || !*jsonOut, *jsonOut))
	}
}

func fatalf(code int, format string, args ...any) {
	fmt.Fprintf(os.Stderr, "backend-api-map: "+format+"\n", args...)
	os.Exit(code)
}

func executeWriteMode(absRoot string, apiMap BackendAPIMap, issues []string, jsonOut bool) int {
	if len(issues) > 0 {
		for _, issue := range issues {
			fmt.Fprintln(os.Stderr, "integrity error:", issue)
		}
		return 1
	}
	target := filepath.Join(absRoot, filepath.FromSlash(baselineRelativePath))
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir baseline dir: %v\n", err)
		return 2
	}
	encoded, err := json.MarshalIndent(apiMap, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal baseline: %v\n", err)
		return 2
	}
	if err := os.WriteFile(target, append(encoded, '\n'), 0o644); err != nil { // #nosec G306 -- tracked repository baseline JSON.
		fmt.Fprintf(os.Stderr, "write baseline: %v\n", err)
		return 2
	}
	if jsonOut {
		printJSON(apiMap.Summary)
	} else {
		fmt.Printf("wrote %s (%d routes, digest=%s)\n", baselineRelativePath, apiMap.Summary.TotalRoutes, apiMap.RoutesDigest[:12])
	}
	return 0
}

func executeCheckMode(absRoot string, current BackendAPIMap, issues []string, verifyFile, jsonOut bool) int {
	allIssues := slices.Clone(issues)
	if verifyFile {
		target := filepath.Join(absRoot, filepath.FromSlash(baselineRelativePath))
		raw, err := os.ReadFile(filepath.Clean(target))
		if err != nil {
			allIssues = append(allIssues, fmt.Sprintf("missing baseline %s; Fix: run `go run ./scripts/backend-api-map --root . --write`", baselineRelativePath))
		} else {
			expected, encErr := json.MarshalIndent(current, "", "  ")
			if encErr != nil {
				fmt.Fprintf(os.Stderr, "encode current map: %v\n", encErr)
				return 2
			}
			if !bytes.Equal(bytes.TrimSpace(raw), bytes.TrimSpace(expected)) {
				allIssues = append(allIssues, fmt.Sprintf("%s is out of sync with live Gin routes/permissions/OpenAPI; Fix: review changes and run `go run ./scripts/backend-api-map --root . --write`", baselineRelativePath))
			}
		}
	}
	if jsonOut {
		printJSON(map[string]any{"ok": len(allIssues) == 0, "summary": current.Summary, "issues": allIssues})
	} else if len(allIssues) > 0 {
		for _, issue := range allIssues {
			fmt.Fprintln(os.Stderr, "[backend-api-map]", issue)
		}
	} else {
		fmt.Printf("backend-api-map ok: %d routes (%d protected mutations, %d OpenAPI-linked, %d Web-consumed)\n",
			current.Summary.TotalRoutes, current.Summary.MutatingProtectedRoutes, current.Summary.OpenAPIMatchedRoutes, current.Summary.WebConsumedRoutes)
	}
	if len(allIssues) > 0 {
		return 1
	}
	return 0
}

func executeQueryMode(apiMap BackendAPIMap, query string, jsonOut bool) {
	matched := queryAPIMap(apiMap, query)
	if jsonOut {
		printJSON(matched)
		return
	}
	fmt.Printf("Query %q matched %d route(s) across domain(s) %v:\n", query, len(matched.Routes), matched.Domains)
	for _, r := range matched.Routes {
		fmt.Printf("  - %-6s %-52s [tier=%s mod=%s perm=%s openapi=%s]\n",
			r.Method, r.Path, r.AuthTier, dashIfEmpty(r.ModuleGate), dashIfEmpty(r.PermissionKey), dashIfEmpty(r.OpenAPIOperationID))
	}
	if len(matched.RecommendedTests) > 0 {
		fmt.Printf("Recommended checks: %s\n", strings.Join(matched.RecommendedTests, " && "))
	}
}

func executeChangedMode(absRoot string, apiMap BackendAPIMap, changed []string, gitChanged, jsonOut bool) int {
	paths := slices.Clone(changed)
	if gitChanged {
		dirty, err := readGitChangedFiles(absRoot)
		if err != nil {
			fmt.Fprintf(os.Stderr, "git status: %v\n", err)
			return 2
		}
		paths = append(paths, dirty...)
	}
	impact := selectImpactForChangedPaths(absRoot, apiMap, paths)
	if jsonOut {
		printJSON(impact)
	} else {
		fmt.Printf("Changed files (%d) -> %d impacted route(s), domains=%v:\n", len(impact.ChangedPaths), len(impact.Routes), impact.Domains)
		fmt.Printf("Recommended checks: %s\n", strings.Join(impact.RecommendedTests, " && "))
	}
	return 0
}

func executeProbeMode(probeOut string, jsonOut bool) int {
	report, err := routes.RunRouteSecurityProbe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe execution failed: %v\n", err)
		return 2
	}
	markdown := renderProbeMarkdownReceipt(report)
	if strings.TrimSpace(probeOut) != "" {
		cleanOut := filepath.Clean(probeOut)
		if mkErr := os.MkdirAll(filepath.Dir(cleanOut), 0o750); mkErr != nil {
			fmt.Fprintf(os.Stderr, "mkdir probe-out: %v\n", mkErr)
			return 2
		}
		if wrErr := os.WriteFile(cleanOut, []byte(markdown), 0o600); wrErr != nil {
			fmt.Fprintf(os.Stderr, "write probe-out: %v\n", wrErr)
			return 2
		}
	}
	if jsonOut {
		printJSON(report)
	} else {
		fmt.Printf("backend-route-probe: %d/%d checks passed in %d ms\n", report.PassedSteps, report.TotalSteps, report.DurationMs)
	}
	if !report.OK {
		return 1
	}
	return 0
}

func readGitChangedFiles(absRoot string) ([]string, error) {
	cmd := exec.Command("git", "-C", absRoot, "status", "--porcelain", "-z", "--untracked-files=all") // #nosec G204 -- fixed git status argv.
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var files []string
	parts := bytes.Split(out, []byte{0})
	for i := 0; i < len(parts); i++ {
		item := string(parts[i])
		if len(item) < 4 {
			continue
		}
		if strings.Contains(item[:2], "R") || strings.Contains(item[:2], "C") {
			i++
		}
		rel := filepath.ToSlash(filepath.Clean(item[3:]))
		if !slices.Contains(files, rel) {
			files = append(files, rel)
		}
	}
	return files, nil
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func dashIfEmpty(v string) string {
	if v == "" {
		return "-"
	}
	return v
}
