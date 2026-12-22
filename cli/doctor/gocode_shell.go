//purity:shell

package doctor

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"

	"github.com/samber/lo"
)

func goFactsOf(fset *token.FileSet, f File) goFacts {
	tree, _ := parser.ParseFile(fset, f.Path, f.Content, parser.SkipObjectResolution)
	if tree == nil {
		return goFacts{}
	}
	return goFacts{imports: goImportsOf(fset, f.Path, tree), constants: constantNames(tree), sql: sqlSites(fset, tree)}
}

func goImportsOf(fset *token.FileSet, file string, tree *ast.File) []hit {
	return lo.FilterMap(tree.Imports, func(imp *ast.ImportSpec, _ int) (hit, bool) {
		p, err := strconv.Unquote(imp.Path.Value)
		return hit{Name: p, File: file, Line: fset.Position(imp.Pos()).Line}, err == nil
	})
}

func constantNames(tree *ast.File) []string {
	return lo.FlatMap(slices.Collect(ast.Preorder(tree)), func(n ast.Node, _ int) []string { return constantsIn(n) })
}

func sqlSites(fset *token.FileSet, tree *ast.File) []sqlSite {
	return lo.FilterMap(slices.Collect(ast.Preorder(tree)), func(n ast.Node, _ int) (sqlSite, bool) {
		e, certain, names, found := sqlBuiltAt(n)
		if !found {
			return sqlSite{}, false
		}
		return sqlSite{line: fset.Position(e.Pos()).Line, certain: certain, names: names}, true
	})
}
