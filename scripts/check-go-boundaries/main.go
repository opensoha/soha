// Enforce Go module, 4-layer architecture, and high-risk runtime API boundaries
// with fast single-file inner-loop support and root-cause remediation hints.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type Violation struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Rule    string `json:"rule"`
	Symbol  string `json:"symbol"`
	Message string `json:"message"`
	FixHint string `json:"fixHint"`
}

func (v Violation) String() string {
	loc := v.File
	if v.Line > 0 {
		loc = fmt.Sprintf("%s:%d", v.File, v.Line)
	}
	return fmt.Sprintf("[%s] %s (%s): %s\n  Fix: %s", v.Rule, loc, v.Symbol, v.Message, v.FixHint)
}

type Report struct {
	OK           bool        `json:"ok"`
	Mode         string      `json:"mode"`
	CheckedFiles int         `json:"checkedFiles"`
	Violations   []Violation `json:"violations"`
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }
func (m *multiFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			*m = append(*m, filepath.ToSlash(filepath.Clean(trimmed)))
		}
	}
	return nil
}

func main() {
	root := flag.String("root", ".", "Repository root directory")
	gitChanged := flag.Bool("git-changed", false, "Check only dirty/untracked Go files from git status")
	jsonOut := flag.Bool("json", false, "Emit structured JSON report")
	var changed multiFlag
	flag.Var(&changed, "changed", "Comma-separated relative file or directory paths to check")
	flag.Parse()

	report, err := runBoundaryCheck(*root, changed, *gitChanged)
	if err != nil {
		fmt.Fprintf(os.Stderr, "check-go-boundaries error: %v\n", err)
		os.Exit(2)
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else if !report.OK {
		for _, v := range report.Violations {
			fmt.Fprintln(os.Stderr, v.String())
		}
		fmt.Fprintf(os.Stderr, "check-go-boundaries failed: %d violation(s) across %d checked Go file(s) (%s mode)\n", len(report.Violations), report.CheckedFiles, report.Mode)
	} else {
		fmt.Printf("check-go-boundaries ok: %d Go file(s) verified (%s mode)\n", report.CheckedFiles, report.Mode)
	}
	if !report.OK {
		os.Exit(1)
	}
}

func runBoundaryCheck(root string, changed []string, gitChanged bool) (Report, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Report{}, err
	}
	scopes, err := normalizeChangedScopes(absRoot, changed)
	if err != nil {
		return Report{}, err
	}
	if gitChanged {
		dirty, err := gitChangedGoFiles(absRoot)
		if err != nil {
			return Report{}, err
		}
		if len(dirty) == 0 && len(scopes) == 0 {
			return Report{OK: true, Mode: "scoped", CheckedFiles: 0, Violations: []Violation{}}, nil
		}
		scopes = append(scopes, dirty...)
	}
	if len(scopes) > 0 {
		return runScopedCheck(absRoot, scopes)
	}
	return runFullCheck(absRoot)
}

func normalizeChangedScopes(absRoot string, raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	normalized := make([]string, 0, len(raw))
	for _, entry := range raw {
		var candidate string
		if filepath.IsAbs(entry) {
			rel, err := filepath.Rel(absRoot, entry)
			if err != nil {
				return nil, err
			}
			candidate = rel
		} else {
			absCandidate := filepath.Join(absRoot, filepath.FromSlash(entry))
			rel, err := filepath.Rel(absRoot, absCandidate)
			if err != nil {
				return nil, err
			}
			candidate = rel
		}
		slashRel := filepath.ToSlash(filepath.Clean(candidate))
		if slashRel == ".." || strings.HasPrefix(slashRel, "../") {
			return nil, fmt.Errorf("changed path %q escapes repository root %s", entry, absRoot)
		}
		if !slices.Contains(normalized, slashRel) {
			normalized = append(normalized, slashRel)
		}
	}
	return normalized, nil
}

func gitChangedGoFiles(absRoot string) ([]string, error) {
	cmd := exec.Command("git", "-C", absRoot, "status", "--porcelain", "-z", "--untracked-files=all") // #nosec G204 -- fixed git status argv against local checkout root.
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git status: %w", err)
	}
	return parseGitPorcelainZ(absRoot, out), nil
}

func parseGitPorcelainZ(absRoot string, out []byte) []string {
	entries := bytes.Split(out, []byte{0})
	var paths []string
	for i := 0; i < len(entries); i++ {
		entry := string(entries[i])
		if len(entry) < 4 {
			continue
		}
		status := entry[:2]
		rel := filepath.ToSlash(filepath.Clean(entry[3:]))
		if strings.Contains(status, "R") || strings.Contains(status, "C") {
			i++
		}
		if slices.Contains(paths, rel) {
			continue
		}
		info, lstatErr := os.Lstat(filepath.Join(absRoot, filepath.FromSlash(rel)))
		if lstatErr != nil {
			continue
		}
		if strings.HasSuffix(rel, ".go") || (info.Mode()&os.ModeSymlink != 0 && isStandaloneModulePath(rel)) {
			paths = append(paths, rel)
		}
	}
	return paths
}

func isStandaloneModulePath(rel string) bool {
	for _, mod := range []string{"contracts", "cli", "agent"} {
		if rel == mod || strings.HasPrefix(rel, mod+"/") {
			return true
		}
	}
	return false
}

func runFullCheck(absRoot string) (Report, error) {
	state := newRuleState(true)
	checked, violations, err := checkStandaloneModules(absRoot, nil)
	if err != nil {
		return Report{}, err
	}
	internalDir := filepath.Join(absRoot, "internal")
	if info, statErr := os.Stat(internalDir); statErr != nil || !info.IsDir() {
		return Report{}, errors.New("missing internal/ directory under repository root")
	}
	err = filepath.WalkDir(internalDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == ".tmp" || entry.Name() == "dist" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(absRoot, path)
		if relErr != nil {
			return relErr
		}
		checked++
		fileViolations, checkErr := state.checkInternalFile(absRoot, filepath.ToSlash(rel), nil)
		if checkErr != nil {
			return checkErr
		}
		violations = append(violations, fileViolations...)
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	violations = append(violations, state.staleRatchetViolations()...)
	sortViolations(violations)
	return Report{OK: len(violations) == 0, Mode: "full", CheckedFiles: checked, Violations: violations}, nil
}

func runScopedCheck(absRoot string, scopes []string) (Report, error) {
	state := newRuleState(false)
	checked, violations, err := checkStandaloneModules(absRoot, scopes)
	if err != nil {
		return Report{}, err
	}
	internalFiles, err := collectScopedInternalFiles(absRoot, scopes)
	if err != nil {
		return Report{}, err
	}
	for _, rel := range internalFiles {
		checked++
		fileViolations, checkErr := state.checkInternalFile(absRoot, rel, nil)
		if checkErr != nil {
			return Report{}, checkErr
		}
		violations = append(violations, fileViolations...)
	}
	sortViolations(violations)
	return Report{OK: len(violations) == 0, Mode: "scoped", CheckedFiles: checked, Violations: violations}, nil
}

func collectScopedInternalFiles(absRoot string, scopes []string) ([]string, error) {
	var files []string
	seen := make(map[string]struct{})
	for _, scope := range scopes {
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(scope)), "./")
		if clean != "internal" && !strings.HasPrefix(clean, "internal/") {
			continue
		}
		target := filepath.Join(absRoot, filepath.FromSlash(clean))
		info, err := os.Stat(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		if !info.IsDir() {
			if strings.HasSuffix(clean, ".go") && !strings.HasSuffix(clean, "_test.go") {
				if _, ok := seen[clean]; !ok {
					seen[clean] = struct{}{}
					files = append(files, clean)
				}
			}
			continue
		}
		err = filepath.WalkDir(target, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return walkErr
			}
			rel, relErr := filepath.Rel(absRoot, path)
			if relErr != nil {
				return relErr
			}
			slashRel := filepath.ToSlash(rel)
			if _, ok := seen[slashRel]; !ok {
				seen[slashRel] = struct{}{}
				files = append(files, slashRel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(files)
	return files, nil
}
