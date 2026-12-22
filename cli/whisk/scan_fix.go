package whisk

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/samber/lo"

	"golang.org/x/mod/semver"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/supply"
)

type fixStep struct {
	Dir       string       `json:"dir"`
	Ecosystem string       `json:"ecosystem"`
	Lockfile  string       `json:"lockfile"`
	Packages  []fixPackage `json:"packages"`
	Commands  [][]string   `json:"commands"`
}

type fixPackage struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	Fixed    string `json:"fixed"`
	ID       string `json:"id"`
	Severity string `json:"severity"`
}

type lockedFinding struct {
	finding          api.PackageFinding
	ecosystem, lock  string
	serious, fixable bool
}

func lockedOf(f api.PackageFinding) lockedFinding {
	ecosystem, lock, ok := fixableAt(f)
	return lockedFinding{finding: f, ecosystem: ecosystem, lock: lock, serious: f.Serious(), fixable: ok}
}

func planScanFix(fs []api.PackageFinding) ([]fixStep, []api.PackageFinding) {
	serious := lo.Filter(lo.Map(fs, func(f api.PackageFinding, _ int) lockedFinding { return lockedOf(f) }), func(l lockedFinding, _ int) bool { return l.serious })
	byLock := lo.GroupBy(lo.Filter(serious, func(l lockedFinding, _ int) bool { return l.fixable }), func(l lockedFinding) string { return l.lock })
	steps := slices.Concat(lo.Map(slices.Sorted(maps.Keys(byLock)), func(lock string, _ int) []fixStep { return []fixStep{lockStep(lock, byLock[lock])} })...)
	skipped := slices.Concat(lo.Map(serious, func(l lockedFinding, _ int) []api.PackageFinding {
		if l.fixable {
			return nil
		}
		return []api.PackageFinding{l.finding}
	})...)
	return steps, skipped
}

func lockStep(lock string, found []lockedFinding) fixStep {
	named := lo.GroupBy(found, func(l lockedFinding) string { return l.finding.Package })
	names := lo.Uniq(lo.Map(found, func(l lockedFinding, _ int) string { return l.finding.Package }))
	packages := lo.Map(names, func(name string, _ int) fixPackage { return packageFix(named[name]) })
	step := fixStep{Dir: path.Dir(lock), Ecosystem: found[0].ecosystem, Lockfile: lock, Packages: packages}
	return fixStep{Dir: step.Dir, Ecosystem: step.Ecosystem, Lockfile: step.Lockfile, Packages: step.Packages, Commands: fixCommands(step)}
}

func packageFix(found []lockedFinding) fixPackage {
	first := found[0].finding
	newest := lo.Reduce(found[1:], func(fixed string, l lockedFinding, _ int) string {
		return lo.Ternary(newerVersion(l.finding.Fixed, fixed), l.finding.Fixed, fixed)
	}, first.Fixed)
	ids := strings.Join(lo.Map(found, func(l lockedFinding, _ int) string { return l.finding.ID }), ", ")
	return fixPackage{Name: first.Package, From: first.Version, Fixed: newest, ID: ids, Severity: string(first.Severity)}
}

func fixableAt(f api.PackageFinding) (ecosystem, lockfile string, ok bool) {
	if f.Where != "source" || f.Path == "" || f.Fixed == "" {
		return "", "", false
	}
	p := path.Clean(strings.TrimPrefix(f.Path, "/"))
	if strings.HasPrefix(p, "../") {
		return "", "", false
	}
	switch path.Base(p) {
	case "package-lock.json":
		return supply.NPM, p, true
	case "go.mod", "go.sum":
		if f.Package == "stdlib" || f.Package == "toolchain" {
			return "", "", false
		}
		return supply.Go, path.Join(path.Dir(p), "go.mod"), true
	case "uv.lock":
		return supply.PyPI, p, true
	}
	return "", "", false
}

func fixCommands(s fixStep) [][]string {
	names := lo.Map(s.Packages, func(p fixPackage, _ int) string { return p.Name })
	switch s.Ecosystem {
	case supply.NPM:
		return [][]string{slices.Concat([]string{"npm", "update", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund"}, names)}
	case supply.Go:
		wanted := lo.Map(s.Packages, func(p fixPackage, _ int) string { return p.Name + "@" + goVersion(p.Fixed) })
		return [][]string{slices.Concat([]string{"go", "get"}, wanted), {"go", "mod", "tidy"}}
	case supply.PyPI:
		upgrades := lo.FlatMap(names, func(n string, _ int) []string { return []string{"--upgrade-package", n} })
		return [][]string{slices.Concat([]string{"uv", "lock"}, upgrades)}
	}
	return nil
}

func goVersion(v string) string {
	if strings.HasPrefix(v, "v") {
		return v
	}
	return "v" + v
}

func newerVersion(a, b string) bool {
	return semver.Compare(goVersion(a), goVersion(b)) > 0
}

func reachesFix(installed, fixed string) bool {
	return semver.Compare(goVersion(installed), goVersion(fixed)) >= 0
}

const allowFile = supply.AllowDir + "/security-fixes"

func allowLines(existing string, tooNew []supply.Package, why map[string]string) string {
	kept := lo.FilterMap(strings.Split(existing, "\n"), func(l string, _ int) (lo.Entry[string, string], bool) {
		f := strings.Fields(l)
		if len(f) < 2 || strings.HasPrefix(f[0], "#") {
			return lo.Entry[string, string]{}, false
		}
		return lo.Entry[string, string]{Key: packageOf(f[0]), Value: strings.TrimSpace(l)}, true
	})
	added := lo.Map(tooNew, func(p supply.Package, _ int) lo.Entry[string, string] {
		return lo.Entry[string, string]{Key: p.Name, Value: p.Key() + " fixes " + why[p.Name]}
	})
	lines := lo.FromEntries(slices.Concat(kept, added))
	listed := lo.Map(slices.Sorted(maps.Keys(lines)), func(n string, _ int) string { return lines[n] + "\n" })
	return "# Versions under a week old that fix a serious advisory, written by whisk scan --fix.\n" + strings.Join(listed, "")
}

func packageOf(key string) string {
	if i := strings.LastIndex(key, "@"); i > 0 {
		return key[:i]
	}
	return key
}

func ignoresWhisk(line string) bool {
	return slices.Contains([]string{".whisk", ".whisk/", "/.whisk", "/.whisk/"}, strings.TrimSpace(line))
}

func gitignoreKeepsAllow(gi string) (string, bool) {
	lines := strings.Split(gi, "\n")
	kept := lo.Map(lines, func(l string, _ int) string {
		if !ignoresWhisk(l) {
			return l
		}
		return strings.TrimSuffix(strings.TrimSpace(l), "/") + "/*\n!" + supply.AllowDir + "/"
	})
	return strings.Join(kept, "\n"), slices.ContainsFunc(lines, ignoresWhisk)
}

type scanFixResult struct {
	Fixed    []fixPackage         `json:"fixed"`
	NotFixed []fixPackage         `json:"not_fixed"`
	Allowed  []string             `json:"allowed"`
	Skipped  []api.PackageFinding `json:"skipped"`
	Problems []supply.Problem     `json:"problems"`
	Changed  bool                 `json:"changed"`
}

type fixed struct {
	step          fixStep
	done, notDone []fixPackage
}

func fixedResult(steps []fixed, skipped []api.PackageFinding, failed error) (scanFixResult, map[string]string) {
	done := lo.FlatMap(steps, func(f fixed, _ int) []fixPackage { return f.done })
	notDone := lo.FlatMap(steps, func(f fixed, _ int) []fixPackage { return f.notDone })
	why := lo.SliceToMap(done, func(p fixPackage) (string, string) { return p.Name, p.ID + " (" + p.Severity + ")" })
	return scanFixResult{Fixed: done, NotFixed: notDone, Allowed: []string{}, Skipped: skipped, Problems: []supply.Problem{}, Changed: failed == nil && len(done) > 0}, why
}

func (r scanFixResult) allowing(allowed []string, problems []supply.Problem) scanFixResult {
	return scanFixResult{Fixed: r.Fixed, NotFixed: r.NotFixed, Allowed: lo.Flatten([][]string{r.Allowed, allowed}), Skipped: r.Skipped,
		Problems: lo.Flatten([][]supply.Problem{r.Problems, problems}), Changed: r.Changed}
}

func splitByFix(installed []supply.Package, wanted []fixPackage) (done, notDone []fixPackage) {
	reached := func(p fixPackage, _ int) bool {
		got := oldestInstalled(installed, p.Name)
		return got != "" && reachesFix(got, p.Fixed)
	}
	return slices.Concat(lo.Map(wanted, func(p fixPackage, i int) []fixPackage { return lo.Ternary(reached(p, i), []fixPackage{p}, nil) })...),
		slices.Concat(lo.Map(wanted, func(p fixPackage, i int) []fixPackage { return lo.Ternary(reached(p, i), nil, []fixPackage{p}) })...)
}

func oldestInstalled(installed []supply.Package, name string) string {
	return lo.Reduce(installed, func(got string, q supply.Package, _ int) string {
		if q.Name == name && (got == "" || newerVersion(got, q.Version)) {
			return q.Version
		}
		return got
	}, "")
}

func tooNewFix(p supply.Problem, why map[string]string) bool {
	_, fixing := why[p.Package.Name]
	return fixing && p.Code == supply.CodeTooNew
}

func splitTooNew(problems []supply.Problem, why map[string]string) ([]supply.Package, []supply.Problem) {
	fresh := lo.FilterMap(problems, func(p supply.Problem, _ int) (supply.Package, bool) { return p.Package, tooNewFix(p, why) })
	rest := slices.Concat(lo.Map(problems, func(p supply.Problem, _ int) []supply.Problem {
		if tooNewFix(p, why) {
			return nil
		}
		return []supply.Problem{p}
	})...)
	return fresh, rest
}

func installedIn(s fixStep) string {
	if s.Ecosystem == supply.Go {
		return path.Join(s.Dir, "go.sum")
	}
	return s.Lockfile
}

func lastOutput(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return l
	}
	return err.Error()
}

func scanFixText(r scanFixResult) string {
	if len(r.Fixed)+len(r.NotFixed)+len(r.Skipped) == 0 {
		return "Nothing serious to fix in the app's own packages.\n"
	}
	done := lo.Map(r.Fixed, func(p fixPackage, _ int) string {
		return fmt.Sprintf("fixed: %s %s, needs %s or later (%s)\n", p.Name, p.From, p.Fixed, p.ID)
	})
	allowed := lo.Map(r.Allowed, func(a string, _ int) string {
		return fmt.Sprintf("let past the week's wait in %s: %s\n", allowFile, a)
	})
	notDone := lo.Map(r.NotFixed, func(p fixPackage, _ int) string {
		return fmt.Sprintf("not fixed: %s %s needs %s, which no dependent's range allows; raise the package that brings it in (%s)\n", p.Name, p.From, p.Fixed, p.ID)
	})
	skipped := lo.Map(r.Skipped, func(f api.PackageFinding, _ int) string {
		return fmt.Sprintf("for you: %s %s in %s needs %s (%s)\n", f.Package, f.Version, cmp.Or(f.Path, string(f.Where)), f.Fixed, f.ID)
	})
	refused := lo.Map(r.Problems, func(p supply.Problem, _ int) string {
		return fmt.Sprintf("deploy would refuse: %s %s: %s\n", p.Code, p.Package.Key(), p.Reason)
	})
	commit := lo.Ternary(r.Changed, []string{"Commit the changed files, deploy, then run whisk scan --now.\n"}, nil)
	return strings.Join(slices.Concat(done, allowed, notDone, skipped, refused, commit), "")
}

func packageKeys(packages []supply.Package) []string {
	return lo.Map(packages, func(p supply.Package, _ int) string { return p.Key() })
}
