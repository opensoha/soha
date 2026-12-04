// Check independent module imports without relying on Go's shared parent prefix.
package main

import (
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func check(root string) error {
	for _, module := range []string{"contracts", "cli", "agent"} {
		directory := filepath.Join(root, module)
		if info, err := os.Lstat(directory); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("independent module directory required: %s", directory)
		}
		err := filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case ".git", ".tmp":
					return filepath.SkipDir
				}
				return nil
			}
			return checkFile(root, path, entry)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func checkFile(root, path string, entry fs.DirEntry) error {
	if entry.Type()&os.ModeSymlink != 0 {
		if filepath.Ext(path) != ".go" {
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() {
				return nil
			}
			if isConfinedPnpmPackageSymlink(root, path) {
				return nil
			}
		}
		return fmt.Errorf("module source must not redirect: %s", path)
	}
	if filepath.Ext(path) != ".go" {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
	if err != nil {
		return fmt.Errorf("parse module imports: %w", err)
	}
	for _, spec := range file.Imports {
		name, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		if name == "github.com/opensoha/soha/internal" || strings.HasPrefix(name, "github.com/opensoha/soha/internal/") {
			return fmt.Errorf("%s must not import Core internal package %s", path, name)
		}
	}
	return nil
}

func isConfinedPnpmPackageSymlink(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	inNodeModules := false
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == "node_modules" {
			inNodeModules = true
			break
		}
	}
	if !inNodeModules {
		return false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	pnpmStore := filepath.Join(realRoot, "node_modules", ".pnpm")
	relTarget, err := filepath.Rel(pnpmStore, resolved)
	if err != nil || relTarget == "." || relTarget == ".." || strings.HasPrefix(relTarget, ".."+string(filepath.Separator)) {
		return false
	}
	hasGo := false
	walkErr := filepath.WalkDir(resolved, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if filepath.Ext(p) == ".go" {
			hasGo = true
			return fs.SkipAll
		}
		return nil
	})
	return walkErr == nil && !hasGo
}

func main() {
	root := flag.String("root", ".", "Root source checkout")
	flag.Parse()
	if err := check(*root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
