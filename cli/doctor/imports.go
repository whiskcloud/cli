package doctor

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/over"
)

var (
	reJSImport    = regexp.MustCompile(`(?:\bimport\s*(?:type\s+)?(?:[\w*{}\s,$]+?\s*from\s*)?|\bexport\s*(?:type\s+)?[\w*{}\s,$]+?\s*from\s*|\brequire\s*\(\s*|\bimport\s*\(\s*)["']([^"'\n]+)["']`)
	reOwnPyFrom   = regexp.MustCompile(`(?m)^\s*from\s+(\.*[\w.]*)\s+import\s+\(?\s*([\w,\s]+)`)
	reOwnPyImport = regexp.MustCompile(`(?m)^\s*import\s+([\w.]+(?:\s*,\s*[\w.]+)*)`)
)

var jsExts = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}

func fileSet(files []File) map[string]bool {
	return over.Set(pathsOf(files))
}

func importedPaths(f File, set map[string]bool) []string {
	found := importTargets(f.Path, blankComments(stack.LangOf(f.Path), f.Content), set)
	return over.Unique(over.Keep(found, func(p string) bool { return p != "" && p != f.Path }))
}

func importTargets(from string, src []byte, set map[string]bool) []string {
	switch stack.LangOf(from) {
	case stack.JS:
		return lo.Map(reJSImport.FindAllSubmatch(src, -1), func(m [][]byte, _ int) string { return resolveJS(from, string(m[1]), set) })
	case stack.PY:
		return slices.Concat(pyFromTargets(from, src, set), pyImportTargets(from, src, set))
	default:
		return nil
	}
}

func pyFromTargets(from string, src []byte, set map[string]bool) []string {
	return slices.Concat(lo.Map(reOwnPyFrom.FindAllSubmatch(src, -1), func(m [][]byte, _ int) []string {
		mod := string(m[1])
		subs := lo.FilterMap(strings.Split(string(m[2]), ","), func(name string, _ int) (string, bool) {
			trimmed := strings.TrimSpace(name)
			return resolvePy(from, submodule(mod, trimmed), set), trimmed != ""
		})
		return slices.Concat([]string{resolvePy(from, mod, set)}, subs)
	})...)
}

func submodule(mod, name string) string {
	if strings.HasSuffix(mod, ".") {
		return mod + name
	}
	return mod + "." + name
}

func pyImportTargets(from string, src []byte, set map[string]bool) []string {
	return slices.Concat(lo.Map(reOwnPyImport.FindAllSubmatch(src, -1), func(m [][]byte, _ int) []string {
		return lo.Map(strings.Split(string(m[1]), ","), func(mod string, _ int) string { return resolvePy(from, strings.TrimSpace(mod), set) })
	})...)
}

func resolveJS(from, spec string, set map[string]bool) string {
	base := jsBase(from, spec)
	if strings.HasPrefix(base, "../") || base == ".." {
		return ""
	}
	stem := jsStem(base)
	candidates := slices.Concat(
		[]string{base},
		lo.Map(jsExts, func(ext string, _ int) string { return stem + ext }),
		lo.Map(jsExts, func(ext string, _ int) string { return base + "/index" + ext }),
	)
	found, _ := lo.Find(candidates, func(c string) bool { return set[c] })
	return found
}

func jsBase(from, spec string) string {
	switch {
	case strings.HasPrefix(spec, "./"), strings.HasPrefix(spec, "../"), spec == ".", spec == "..":
		return path.Join(path.Dir(from), spec)
	case strings.HasPrefix(spec, "@/"), strings.HasPrefix(spec, "~/"):
		return path.Join("src", spec[2:])
	case strings.HasPrefix(spec, "/"):
		return strings.TrimPrefix(path.Clean(spec), "/")
	}
	return path.Clean(spec)
}

func jsStem(base string) string {
	for _, ext := range []string{".js", ".jsx", ".mjs", ".cjs"} {
		if strings.HasSuffix(base, ext) {
			return strings.TrimSuffix(base, ext)
		}
	}
	return base
}

func resolvePy(from, mod string, set map[string]bool) string {
	if mod == "" {
		return ""
	}
	roots, rest := pyRoots(from, mod)
	rel := strings.ReplaceAll(rest, ".", "/")
	candidates := lo.FlatMap(roots, func(root string, _ int) []string {
		p := lo.Ternary(rel == "", root, path.Join(root, rel))
		return []string{p + ".py", p + "/__init__.py"}
	})
	found, _ := lo.Find(candidates, func(c string) bool { return set[c] })
	return found
}

func pyRoots(from, mod string) ([]string, string) {
	dots := len(mod) - len(strings.TrimLeft(mod, "."))
	if dots == 0 {
		return []string{".", "src"}, mod
	}
	dir := over.Fold(lo.Range(dots-1), path.Dir(from), func(dir string, _ int) string { return path.Dir(dir) })
	return []string{dir}, mod[dots:]
}

type importWalk struct {
	layers []map[string]bool
	next   []string
}

func (w importWalk) seen(p string) bool {
	return slices.ContainsFunc(w.layers, func(layer map[string]bool) bool { return layer[p] })
}

func withLayer(layers []map[string]bool, layer map[string]bool) []map[string]bool {
	n := len(layers)
	if n == 0 || len(layers[n-1]) > len(layer) {
		return slices.Concat(layers, []map[string]bool{layer})
	}
	return withLayer(layers[:n-1], lo.Assign(layers[n-1], layer))
}

func importClosure(files []File, start []string) map[string]bool {
	byPath := lo.SliceToMap(files, func(f File) (string, File) { return f.Path, f })
	set := fileSet(files)
	walked := over.While(importWalk{next: start}, func(w importWalk) bool { return len(w.next) > 0 }, func(w importWalk) importWalk {
		fresh := lo.Uniq(over.Keep(w.next, func(p string) bool { return !w.seen(p) }))
		return importWalk{
			layers: withLayer(w.layers, over.Set(fresh)),
			next:   slices.Concat(lo.Map(fresh, func(p string, _ int) []string { return importsOf(byPath[p], set) })...),
		}
	})
	return lo.Assign(walked.layers...)
}

func importsOf(f File, set map[string]bool) []string {
	if f.Content == nil {
		return nil
	}
	return importedPaths(f, set)
}
