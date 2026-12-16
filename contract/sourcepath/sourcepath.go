package sourcepath

import (
	"path"
	"slices"
	"strings"
)

var langs = map[string]string{
	".ts": "js", ".tsx": "js", ".js": "js", ".jsx": "js", ".mjs": "js", ".cjs": "js", ".mts": "js", ".cts": "js",
	".py": "py",
	".go": "go",
}

var markup = map[string]bool{
	".html": true, ".htm": true, ".jinja": true, ".jinja2": true, ".j2": true, ".ejs": true,
	".hbs": true, ".handlebars": true, ".njk": true, ".svelte": true, ".vue": true, ".astro": true,
	".tmpl": true, ".gohtml": true, ".templ": true, ".erb": true, ".mustache": true,
}

func Lang(p string) string { return langs[strings.ToLower(path.Ext(p))] }

func Markup(p string) bool { return markup[strings.ToLower(path.Ext(p))] }

func IsTest(p string) bool {
	base := path.Base(p)
	if strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") ||
		strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return anyDir(p, "test", "tests", "__tests__", "spec", "fuzz")
}

func IsVendored(p string) bool {
	return anyDir(p, "node_modules", ".venv", "venv", "vendor", "dist", "build", ".next", "__pycache__", ".whisk", ".git", "site-packages")
}

func Page(p string) bool {
	return (Lang(p) != "" || Markup(p)) && !IsTest(p) && !IsVendored(p)
}

func anyDir(p string, names ...string) bool {
	return slices.ContainsFunc(strings.Split(path.Dir(p), "/"), func(seg string) bool { return slices.Contains(names, seg) })
}
