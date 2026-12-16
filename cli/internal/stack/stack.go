package stack

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/whisk-run/contract/sourcepath"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

type Lang string

const (
	JS Lang = "js"
	PY Lang = "py"
	GO Lang = "go"
)

type Stack struct {
	Langs         []Lang
	Primary       Lang
	Manager       string
	Lockfile      string
	HasDockerfile bool
	Framework     string
	Migrate       string
}

type sources struct {
	packageJSON  []byte
	pyproject    pyproject
	requirements []byte
	requires     []*modfile.Require
	gomodErr     error
}

func detect(files []string, src sources) Stack {
	set := setOf(files)
	s := withGo(withPy(withJS(Stack{}, set, src), set, src), set, src)
	return Stack{Langs: s.Langs, Primary: primaryOf(s.Langs), Manager: s.Manager, Lockfile: s.Lockfile,
		HasDockerfile: set["Dockerfile"], Framework: s.Framework, Migrate: s.Migrate}
}

func setOf(files []string) map[string]bool {
	return maps.Collect(func(yield func(string, bool) bool) {
		for _, f := range files {
			if !yield(f, true) {
				return
			}
		}
	})
}

func primaryOf(langs []Lang) Lang {
	if len(langs) == 0 {
		return ""
	}
	return langs[0]
}

func withJS(s Stack, set map[string]bool, src sources) Stack {
	if !set["package.json"] {
		return s
	}
	manager, lockfile := firstOf(set, [][2]string{{"pnpm", "pnpm-lock.yaml"}, {"bun", "bun.lock"}, {"bun", "bun.lockb"}, {"yarn", "yarn.lock"}, {"npm", "package-lock.json"}}, "npm")
	framework, migrate := jsFramework(src.packageJSON)
	return Stack{Langs: slices.Concat(s.Langs, []Lang{JS}), Manager: manager, Lockfile: lockfile, Framework: framework, Migrate: migrate}
}

func withPy(s Stack, set map[string]bool, src sources) Stack {
	if !set["pyproject.toml"] && !set["requirements.txt"] {
		return s
	}
	manager, lockfile := firstOf(set, [][2]string{{"uv", "uv.lock"}, {"poetry", "poetry.lock"}, {"pdm", "pdm.lock"}, {"pip", "requirements.txt"}}, "uv")
	framework, migrate := pyFramework(set, src.pyproject, src.requirements)
	return Stack{Langs: slices.Concat(s.Langs, []Lang{PY}), Manager: pyManager(set, manager), Lockfile: lockfile, Framework: framework, Migrate: migrate}
}

func pyManager(set map[string]bool, manager string) string {
	if !set["pyproject.toml"] {
		return "pip"
	}
	return manager
}

func withGo(s Stack, set map[string]bool, src sources) Stack {
	if !set["go.mod"] {
		return s
	}
	return Stack{Langs: slices.Concat(s.Langs, []Lang{GO}), Manager: "gomod", Lockfile: goLockfile(set, s.Lockfile),
		Framework: goFramework(src.requires, src.gomodErr), Migrate: s.Migrate}
}

func goLockfile(set map[string]bool, previous string) string {
	if set["go.sum"] {
		return "go.sum"
	}
	return previous
}

func firstOf(set map[string]bool, pairs [][2]string, fallback string) (manager, lockfile string) {
	for _, p := range pairs {
		if set[p[1]] {
			return p[0], p[1]
		}
	}
	return fallback, ""
}

func jsFramework(pkg []byte) (framework, migrate string) {
	var p struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Scripts         map[string]string `json:"scripts"`
	}
	_ = json.Unmarshal(pkg, &p)
	has := func(name string) bool {
		_, a := p.Dependencies[name]
		_, b := p.DevDependencies[name]
		return a || b
	}
	return jsFrameworkName(has), jsMigrate(has, p.Scripts["migrate"] != "")
}

func jsFrameworkName(has func(string) bool) string {
	switch {
	case has("next"):
		return "next"
	case has("hono"):
		return "hono"
	case has("fastify"):
		return "fastify"
	case has("express"):
		return "express"
	}
	return ""
}

func jsMigrate(has func(string) bool, script bool) string {
	switch {
	case script:
		return "npm run migrate"
	case has("prisma") || has("@prisma/client"):
		return "npx prisma migrate deploy"
	case has("drizzle-kit"):
		return "npx drizzle-kit migrate"
	}
	return ""
}

func pyFramework(set map[string]bool, doc pyproject, requirements []byte) (framework, migrate string) {
	deps := pyDependencies(doc, requirements)
	return pyFrameworkName(deps), pyMigrate(set)
}

func pyFrameworkName(deps map[string]bool) string {
	switch {
	case deps["fastapi"]:
		return "fastapi"
	case deps["django"]:
		return "django"
	case deps["flask"]:
		return "flask"
	}
	return ""
}

func pyMigrate(set map[string]bool) string {
	switch {
	case set["alembic.ini"]:
		return "alembic upgrade head"
	case set["manage.py"]:
		return "python manage.py migrate"
	}
	return ""
}

func pyDependencies(doc pyproject, requirements []byte) map[string]bool {
	specs := slices.Concat(pyprojectSpecs(doc), requirementSpecs(requirements))
	return maps.Collect(func(yield func(string, bool) bool) {
		for _, spec := range specs {
			if name := pyName(spec); name != "" && !yield(name, true) {
				return
			}
		}
	})
}

func pyprojectSpecs(doc pyproject) []string {
	optional := slices.Concat(slices.Collect(func(yield func([]string) bool) {
		for _, name := range slices.Sorted(maps.Keys(doc.Project.OptionalDependencies)) {
			if !yield(doc.Project.OptionalDependencies[name]) {
				return
			}
		}
	})...)
	grouped := slices.Collect(func(yield func(string) bool) {
		for _, name := range slices.Sorted(maps.Keys(doc.DependencyGroups)) {
			for _, d := range doc.DependencyGroups[name] {
				if spec, ok := d.(string); ok && !yield(spec) {
					return
				}
			}
		}
	})
	return slices.Concat(doc.Project.Dependencies, optional, grouped, slices.Sorted(maps.Keys(doc.Tool.Poetry.Dependencies)))
}

func requirementSpecs(requirements []byte) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, line := range strings.Split(string(requirements), "\n") {
			if spec := requirementSpec(line); spec != "" && !yield(spec) {
				return
			}
		}
	})
}

func requirementSpec(line string) string {
	uncommented, _, _ := strings.Cut(line, "#")
	spec := strings.TrimSpace(uncommented)
	if strings.HasPrefix(spec, "-") {
		return ""
	}
	return spec
}

func pyName(spec string) string {
	trimmed := strings.TrimSpace(spec)
	end := strings.IndexFunc(trimmed, func(r rune) bool {
		return !(r == '-' || r == '_' || r == '.' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	})
	return strings.Join(strings.FieldsFunc(strings.ToLower(nameEnd(trimmed, end)), func(r rune) bool { return r == '-' || r == '_' || r == '.' }), "-")
}

func nameEnd(spec string, end int) string {
	if end < 0 {
		return spec
	}
	return spec[:end]
}

func goFramework(requires []*modfile.Require, err error) string {
	if err != nil {
		return "net/http"
	}
	direct := maps.Collect(func(yield func(string, bool) bool) {
		for _, r := range requires {
			if !r.Indirect {
				prefix, _, _ := module.SplitPathVersion(r.Mod.Path)
				if !yield(prefix, true) {
					return
				}
			}
		}
	})
	for _, known := range []struct{ path, name string }{
		{"github.com/go-chi/chi", "chi"},
		{"github.com/gin-gonic/gin", "gin"},
		{"github.com/labstack/echo", "echo"},
		{"github.com/gofiber/fiber", "fiber"},
	} {
		if direct[known.path] {
			return known.name
		}
	}
	return "net/http"
}

func LangOf(p string) Lang { return Lang(sourcepath.Lang(p)) }

func IsTest(p string) bool { return sourcepath.IsTest(p) }

func IsVendored(p string) bool { return sourcepath.IsVendored(p) }

func Names(langs []Lang) string {
	return strings.Join(slices.Sorted(func(yield func(string) bool) {
		for _, l := range langs {
			if !yield(string(l)) {
				return
			}
		}
	}), ", ")
}
