package apisurface

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// Package is one package's parsed files, keyed by file path.
type Package struct {
	Files map[string]*ast.File
}

// ParseDir parses the .go files in dir that keep accepts (all, when nil),
// grouped by package name. It is go/parser's ParseDir, deprecated in Go 1.25.
// Build tags are not consulted, as they were not there: the surface is read
// from every file.
func ParseDir(fset *token.FileSet, dir string, keep func(os.FileInfo) bool, mode parser.Mode) (map[string]*Package, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	pkgs := map[string]*Package{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		if keep != nil {
			info, err := e.Info()
			if err != nil {
				return nil, err
			}
			if !keep(info) {
				continue
			}
		}
		path := filepath.Join(dir, e.Name())
		f, err := parser.ParseFile(fset, path, nil, mode)
		if err != nil {
			return nil, err
		}
		p := pkgs[f.Name.Name]
		if p == nil {
			p = &Package{Files: map[string]*ast.File{}}
			pkgs[f.Name.Name] = p
		}
		p.Files[path] = f
	}
	return pkgs, nil
}
