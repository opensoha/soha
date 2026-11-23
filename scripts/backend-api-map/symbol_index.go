package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type handlerSymbolKey struct {
	pkgDir   string
	recvType string
	name     string
}

type apiSymbolIndex struct {
	exact     map[handlerSymbolKey]string
	pkgMethod map[string]string
}

func buildAPISymbolFileIndex(absRoot string) (apiSymbolIndex, error) {
	idx := apiSymbolIndex{
		exact:     make(map[handlerSymbolKey]string),
		pkgMethod: make(map[string]string),
	}
	apiDir := filepath.Join(absRoot, "internal", "api")
	info, err := os.Stat(apiDir)
	if err != nil || !info.IsDir() {
		return idx, nil
	}
	root, err := os.OpenRoot(apiDir)
	if err != nil {
		return idx, err
	}
	defer func() { _ = root.Close() }()

	fset := token.NewFileSet()
	walkErr := fs.WalkDir(root.FS(), ".", func(relPath string, entry fs.DirEntry, wErr error) error {
		if wErr != nil || entry.IsDir() {
			return wErr
		}
		if !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		src, readErr := root.ReadFile(relPath)
		if readErr != nil {
			return readErr
		}
		astFile, parseErr := parser.ParseFile(fset, relPath, src, parser.SkipObjectResolution)
		if parseErr != nil {
			return parseErr
		}
		pkgDir := filepath.ToSlash(filepath.Join("internal", "api", filepath.Dir(relPath)))
		fileRel := filepath.ToSlash(filepath.Join("internal", "api", relPath))
		indexASTDeclarations(&idx, astFile, pkgDir, fileRel)
		return nil
	})
	return idx, walkErr
}

func indexASTDeclarations(idx *apiSymbolIndex, astFile *ast.File, pkgDir, fileRel string) {
	for _, decl := range astFile.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name == nil {
			continue
		}
		recv := extractReceiverTypeName(fn.Recv)
		idx.exact[handlerSymbolKey{pkgDir: pkgDir, recvType: recv, name: fn.Name.Name}] = fileRel
		fallbackKey := pkgDir + "." + fn.Name.Name
		if prev, exists := idx.pkgMethod[fallbackKey]; !exists {
			idx.pkgMethod[fallbackKey] = fileRel
		} else if prev != fileRel {
			idx.pkgMethod[fallbackKey] = ""
		}
	}
}

func extractReceiverTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.IndexListExpr:
		if id, ok := t.X.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func (idx apiSymbolIndex) resolve(symbol string) string {
	key, ok := parseHandlerSymbol(symbol)
	if !ok {
		return ""
	}
	if file := idx.exact[key]; file != "" {
		return file
	}
	return idx.pkgMethod[key.pkgDir+"."+key.name]
}

func parseHandlerSymbol(symbol string) (handlerSymbolKey, bool) {
	sym := strings.TrimSpace(strings.TrimSuffix(symbol, "-fm"))
	sym = strings.TrimPrefix(sym, "github.com/opensoha/soha/")
	if sym == "" {
		return handlerSymbolKey{}, false
	}
	if paren := strings.IndexByte(sym, '('); paren > 1 && sym[paren-1] == '.' {
		pkgDir := sym[:paren-1]
		rest := sym[paren:]
		closeParen := strings.LastIndexByte(rest, ')')
		if closeParen <= 1 || closeParen+2 >= len(rest) || rest[closeParen+1] != '.' {
			return handlerSymbolKey{}, false
		}
		recv := strings.TrimPrefix(rest[1:closeParen], "*")
		if br := strings.IndexByte(recv, '['); br >= 0 {
			recv = recv[:br]
		}
		method, _, _ := strings.Cut(rest[closeParen+2:], ".")
		return handlerSymbolKey{pkgDir: pkgDir, recvType: recv, name: method}, method != ""
	}
	slash := strings.LastIndexByte(sym, '/')
	dotRel := strings.IndexByte(sym[slash+1:], '.')
	if dotRel <= 0 {
		return handlerSymbolKey{}, false
	}
	dot := slash + 1 + dotRel
	pkgDir := sym[:dot]
	fnName, _, _ := strings.Cut(sym[dot+1:], ".")
	return handlerSymbolKey{pkgDir: pkgDir, name: fnName}, fnName != ""
}

func normalizeChangedPaths(absRoot string, rawPaths []string) []string {
	var out []string
	cleanRoot := filepath.Clean(absRoot)
	for _, raw := range rawPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		native := filepath.Clean(filepath.FromSlash(trimmed))
		if filepath.IsAbs(native) {
			rel, err := filepath.Rel(cleanRoot, native)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			native = rel
		} else if native == ".." || strings.HasPrefix(native, ".."+string(filepath.Separator)) {
			continue
		}
		slash := filepath.ToSlash(native)
		if slash != "." && !slices.Contains(out, slash) {
			out = append(out, slash)
		}
	}
	return out
}

func collectUnmatchedHandlerSubpkgPrefixes(entries []RouteMapEntry, paths []string) []string {
	var prefixes []string
	for _, p := range paths {
		if !strings.HasPrefix(p, "internal/api/handlers/") {
			continue
		}
		dir := path.Dir(p)
		if dir == "internal/api/handlers" {
			continue
		}
		hasDirect := slices.ContainsFunc(entries, func(r RouteMapEntry) bool {
			return r.HandlerFile == p
		})
		prefix := dir + "/"
		if !hasDirect && !slices.Contains(prefixes, prefix) {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}
