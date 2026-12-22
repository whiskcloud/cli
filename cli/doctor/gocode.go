package doctor

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strconv"

	"github.com/samber/lo"
)

type goFacts struct {
	imports   []hit
	constants []string
	sql       []sqlSite
}

type sqlSite struct {
	line    int
	certain bool
	names   []string
}

func goImports(r Repo, f File, re *regexp.Regexp) []hit {
	return lo.Filter(r.parsed.goFiles[f.Path].imports, func(h hit, _ int) bool { return re.MatchString(h.Name) })
}

func goText(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func goJoined(e ast.Expr) []ast.Expr {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.ADD {
		return slices.Concat(goJoined(b.X), []ast.Expr{b.Y})
	}
	return []ast.Expr{e}
}

var (
	statementStart = regexp.MustCompile(`(?is)^\s*` + sqlShape)
	valueVerb      = regexp.MustCompile(`%[svdq]`)
)

func goConstants(r Repo, files []File) map[string]bool {
	return lo.SliceToMap(lo.FlatMap(files, func(f File, _ int) []string { return r.parsed.goFiles[f.Path].constants }), func(name string) (string, bool) { return name, true })
}

func constantsIn(n ast.Node) []string {
	d, ok := n.(*ast.GenDecl)
	if !ok || d.Tok != token.CONST {
		return nil
	}
	return lo.FlatMap(d.Specs, func(spec ast.Spec, _ int) []string { return identNames(spec.(*ast.ValueSpec).Names) })
}

func identNames(idents []*ast.Ident) []string {
	return lo.Map(idents, func(name *ast.Ident, _ int) string { return name.Name })
}

func sqlBuiltAt(n ast.Node) (e ast.Expr, certain bool, names []string, found bool) {
	expr, ok := n.(ast.Expr)
	if !ok {
		return nil, false, nil, false
	}
	sure, built := builtFrom(expr)
	return expr, sure, built, sure || len(built) > 0
}

func builtFrom(e ast.Expr) (certain bool, names []string) {
	switch n := e.(type) {
	case *ast.CallExpr:
		return sprintfBuildsSQL(n), nil
	case *ast.BinaryExpr:
		return joinedFrom(goJoined(n))
	}
	return false, nil
}

func sprintfBuildsSQL(n *ast.CallExpr) bool {
	fn, ok := n.Fun.(*ast.SelectorExpr)
	if !ok || fn.Sel.Name != "Sprintf" || len(n.Args) < 2 || !namesPackage(fn.X, "fmt") {
		return false
	}
	format, isText := goText(n.Args[0])
	return isText && statementStart.MatchString(format) && valueVerb.MatchString(format)
}

func namesPackage(e ast.Expr, name string) bool {
	pkg, ok := e.(*ast.Ident)
	return ok && pkg.Name == name
}

func joinedFrom(parts []ast.Expr) (certain bool, names []string) {
	first, ok := goText(parts[0])
	if !ok || !statementStart.MatchString(first) {
		return false, nil
	}
	values := lo.Filter(parts[1:], func(p ast.Expr, _ int) bool {
		_, literal := goText(p)
		return !literal
	})
	named := lo.FilterMap(values, func(p ast.Expr, _ int) (string, bool) {
		name, ok := p.(*ast.Ident)
		if !ok {
			return "", false
		}
		return name.Name, true
	})
	return len(named) < len(values), named
}

func goSQLFromStrings(r Repo, f File, constants map[string]bool) []hit {
	built := lo.Filter(r.parsed.goFiles[f.Path].sql, func(s sqlSite, _ int) bool {
		return s.certain || slices.ContainsFunc(s.names, func(n string) bool { return !constants[n] })
	})
	return lo.Map(built, func(s sqlSite, _ int) hit { return hit{File: f.Path, Line: s.line} })
}
