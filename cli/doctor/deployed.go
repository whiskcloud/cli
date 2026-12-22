package doctor

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	gitignore "github.com/sabhiram/go-gitignore"
	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
)

var devFolders = map[string]bool{
	"dev": true, "devtools": true, "tools": true, "scripts": true, "bin": true, "examples": true,
	"example": true, "docs": true, "bench": true, "benchmarks": true, "playground": true,
	"sandbox": true, "scratch": true, "experiments": true, "inactive": true, "archive": true,
	"archived": true, "attic": true, "old": true, "unused": true, "deprecated": true,
	"disabled": true, "legacy": true,
}

var deployScripts = []string{
	"preinstall", "install", "postinstall", "prepare", "prebuild", "build", "postbuild",
	"prestart", "start", "poststart", "migrate",
}

var reNpmRun = regexp.MustCompile(`\b(?:npm\s+run|yarn(?:\s+run)?|pnpm(?:\s+run)?|bun\s+run)\s+([\w:.-]+)`)

func deployTexts(r Repo) []string {
	texts := slices.Concat(
		[]string{string(r.ManifestSrc), r.Manifest.Migrate},
		lo.Map(r.Manifest.Workers, func(w manifest.Worker, _ int) string { return w.Command }),
		lo.Map(dockerfiles(r), func(name string, _ int) string { return string(r.Read(name)) }),
		[]string{string(r.Read("Procfile"))},
	)
	var pkg struct {
		Main    string            `json:"main"`
		Scripts map[string]string `json:"scripts"`
	}
	src := r.Read("package.json")
	if src == nil || json.Unmarshal(src, &pkg) != nil {
		return texts
	}
	named := slices.Concat(texts, []string{pkg.Main})
	return slices.Concat(named, scriptsRun(pkg.Scripts, slices.Concat(deployScripts, npmRuns(named))))
}

func npmRuns(texts []string) []string {
	return lo.FlatMap(texts, func(t string, _ int) []string {
		return lo.Map(reNpmRun.FindAllStringSubmatch(t, -1), func(m []string, _ int) string { return m[1] })
	})
}

type scriptWalk struct{ next, ran []string }

func scriptsRun(scripts map[string]string, names []string) []string {
	done := over.While(scriptWalk{next: names}, func(w scriptWalk) bool { return len(w.next) > 0 }, func(w scriptWalk) scriptWalk {
		fresh := lo.Uniq(lo.Filter(w.next, func(n string, _ int) bool {
			_, ok := scripts[n]
			return ok && !slices.Contains(w.ran, n)
		}))
		return scriptWalk{next: npmRuns(textsOf(scripts, fresh)), ran: slices.Concat(w.ran, fresh)}
	})
	return textsOf(scripts, done.ran)
}

func textsOf(scripts map[string]string, names []string) []string {
	return lo.Map(names, func(n string, _ int) string { return scripts[n] })
}

func topFolders(files []File) []string {
	tops := lo.FilterMap(files, func(f File, _ int) (string, bool) {
		i := strings.IndexByte(f.Path, '/')
		if i <= 0 {
			return "", false
		}
		return f.Path[:i], true
	})
	return slices.Sorted(slices.Values(lo.Uniq(tops)))
}

func shippedByDockerfile(written bool, dockerfile []instruction, dockerignore []byte, dir string) bool {
	if dockerignore != nil && ignoredFolder(dockerignore, dir) {
		return false
	}
	if !written {
		return true
	}
	return anyShips(copiedSources(dockerfile), dir)
}

func ignoredFolder(dockerignore []byte, dir string) bool {
	ign := gitignore.CompileIgnoreLines(strings.Split(string(dockerignore), "\n")...)
	return ign.MatchesPath(dir+"/") || ign.MatchesPath(dir)
}

func copiedSources(ins []instruction) []string {
	return lo.FlatMap(ins, func(in instruction, _ int) []string {
		if in.Keyword != "COPY" && in.Keyword != "ADD" || slices.ContainsFunc(in.Flags, func(f string) bool { return strings.HasPrefix(f, "--from") }) {
			return nil
		}
		words := copyWords(in)
		if len(words) < 2 {
			return nil
		}
		return words[:len(words)-1]
	})
}

func copyWords(in instruction) []string {
	if !in.Exec && len(in.Args) == 1 {
		return strings.Fields(in.Args[0])
	}
	return in.Args
}

func anyShips(sources []string, dir string) bool {
	return len(sources) == 0 || slices.ContainsFunc(sources, func(s string) bool { return ships(s, dir) })
}

func ships(source, dir string) bool {
	s := strings.TrimPrefix(path.Clean(strings.TrimPrefix(source, "/")), "./")
	first, _, _ := strings.Cut(s, "/")
	if s == "." || s == "" || first == dir {
		return true
	}
	ok, _ := path.Match(first, dir)
	return ok
}

func namedIn(text, dir string) bool {
	re := regexp.MustCompile(`(?:^|[\s"'=:(,\[{])(?:\./)?` + regexp.QuoteMeta(dir) + `(?:/|[\s"',)\]}]|$)`)
	return re.MatchString(text)
}

func reachedFrom(files []File, set map[string]bool, dir string) bool {
	prefix := dir + "/"
	lit := regexp.MustCompile("[\"'`](?:\\./|\\.\\./)*" + regexp.QuoteMeta(dir) + `/`)
	goImport := regexp.MustCompile(`"[\w.\-/]+/` + regexp.QuoteMeta(dir) + `(?:/[\w.\-/]*)?"`)
	pyModule := regexp.MustCompile(`(?m)^\s*(?:from|import)\s+` + regexp.QuoteMeta(dir) + `\b|["']` + regexp.QuoteMeta(dir) + `\.\w`)
	for _, f := range files {
		lang := stack.LangOf(f.Path)
		if strings.HasPrefix(f.Path, prefix) || f.Content == nil || lang == "" || stack.IsTest(f.Path) || stack.IsVendored(f.Path) {
			continue
		}
		for _, p := range importedPaths(f, set) {
			if strings.HasPrefix(p, prefix) {
				return true
			}
		}
		src := blankComments(lang, f.Content)
		switch {
		case lit.Match(src):
			return true
		case lang == stack.GO && goImport.Match(src):
			return true
		case lang == stack.PY && pyModule.Match(src):
			return true
		}
	}
	return false
}

func undeployedFolders(r Repo) []string {
	written, dockerignore := buildFiles(r)
	texts := deployTexts(r)
	set := fileSet(r.Files)
	return slices.Concat(lo.Filter(topFolders(r.Files), func(d string, _ int) bool {
		if !shippedByDockerfile(written, r.parsed.dockerfile, dockerignore, d) {
			return true
		}
		if !devFolders[strings.ToLower(d)] {
			return false
		}
		named := slices.ContainsFunc(texts, func(t string) bool { return namedIn(t, d) })
		return !named && !reachedFrom(r.Files, set, d)
	}))
}

func buildFiles(r Repo) (written bool, dockerignore []byte) {
	names := dockerfiles(r)
	if len(names) == 0 || r.Read(names[0]) == nil {
		return false, nil
	}
	return true, r.Read(".dockerignore")
}

func undeployed(p string, folders []string) bool {
	first, _, ok := strings.Cut(p, "/")
	return ok && slices.Contains(folders, first)
}

var (
	reViteRoot   = regexp.MustCompile(`\broot\s*:\s*(?:(?:path\.)?(?:resolve|join)\([^)]*?)?["'](?:\./)?([\w\-./]+?)/?["']`)
	reModuleHTML = regexp.MustCompile(`(?i)<script[^>]+(?:type\s*=\s*["']module["']|src\s*=)`)
	reBrowserJS  = regexp.MustCompile(`(?m)^\s*["']use client["']|\bdocument\.\w|\bwindow\.\w|\blocalStorage\.|\buse(?:Effect|LayoutEffect|State)\s*\(`)
)

func bundlerConfig(p string) bool {
	base := path.Base(p)
	for _, name := range []string{"vite.config.", "webpack.config.", "rollup.config.", "parcel.config.", "svelte.config."} {
		if strings.HasPrefix(base, name) {
			return true
		}
	}
	return false
}

func browserFolders(files []File) []string {
	roots := lo.FilterMap(files, func(f File, _ int) (string, bool) {
		root, ok := browserRoot(f)
		cleaned := strings.Trim(path.Clean(root), "/")
		return cleaned, ok && cleaned != "" && cleaned != "."
	})
	return slices.Concat(lo.Uniq(roots))
}

func browserRoot(f File) (string, bool) {
	dir := path.Dir(f.Path)
	switch {
	case bundlerConfig(f.Path) && dir != ".":
		return dir, true
	case bundlerConfig(f.Path) && f.Content != nil:
		m := reViteRoot.FindSubmatch(f.Content)
		if m == nil {
			return "", false
		}
		return string(m[1]), true
	case path.Base(f.Path) == "index.html" && dir != "." && f.Content != nil && reModuleHTML.Match(f.Content):
		return dir, true
	}
	return "", false
}

func browserFile(f File) bool {
	return stack.LangOf(f.Path) == stack.JS && reBrowserJS.Match(blankComments(stack.JS, f.Content))
}
