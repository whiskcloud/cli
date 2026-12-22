package doctor

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	rules "github.com/whisk-run/contract/doctor"
	"github.com/whisk-run/contract/over"
)

type Options struct {
	Dir            string
	Fix            bool
	Validate       func(ctx context.Context, manifestYAML []byte) (api.Validation, error)
	Packages       func(ctx context.Context) (api.Packages, error)
	CheckLockfiles func(ctx context.Context, files []api.Lockfile) (api.PackageCheck, error)
	BoundGitURL    func(ctx context.Context) (string, error)
	OtherApps      func(ctx context.Context) ([]OtherApp, error)
	Org, App       string
}

type Report struct {
	Findings  []Finding  `json:"findings"`
	Fixed     []string   `json:"fixed,omitempty"`
	Skipped   []string   `json:"skipped,omitempty"`
	Errors    int        `json:"errors"`
	Warnings  int        `json:"warnings"`
	Plan      string     `json:"plan,omitempty"`
	OtherApps *OtherApps `json:"other_apps,omitempty"`
}

func (r Report) OK() bool { return r.Errors == 0 }

func withAnswers(r Report, skipped []string, others *OtherApps) Report {
	return Report{Findings: r.Findings, Fixed: r.Fixed, Skipped: slices.Concat(skipped, r.Skipped), Errors: r.Errors, Warnings: r.Warnings, Plan: r.Plan, OtherApps: others}
}

func withFixed(r Report, fixed []string) Report {
	return Report{Findings: r.Findings, Fixed: fixed, Skipped: r.Skipped, Errors: r.Errors, Warnings: r.Warnings, Plan: r.Plan, OtherApps: r.OtherApps}
}

func appendNew(list []string, more []string) []string {
	return lo.Uniq(slices.Concat(list, more))
}

func reportOf(ran []outcome, c Context) Report {
	findings := slices.SortedStableFunc(slices.Values(slices.Concat(lo.Map(ran, func(o outcome, _ int) []Finding { return o.findings })...)), byPlace)
	errorCount := lo.CountBy(findings, func(f Finding) bool { return f.Level == rules.Error })
	return Report{
		Findings: findings,
		Skipped:  slices.Concat(lo.Map(ran, func(o outcome, _ int) []string { return o.skipped })...),
		Errors:   errorCount,
		Warnings: len(findings) - errorCount,
		Plan:     planOf(c),
	}
}

func (rl rule) blockedBy(manifestOK bool) bool { return rl.needsManifest && !manifestOK }

func withoutAllowed(r Repo, o outcome) outcome {
	allowed := func(f Finding) bool {
		return f.Level == rules.Warning && f.Line > 0 && allowedAt(r.Read(f.File), f.Line, f.Rule)
	}
	return outcome{
		findings: over.Keep(o.findings, func(f Finding) bool { return !allowed(f) }),
		skipped: slices.Concat(lo.FilterMap(o.findings, func(f Finding, _ int) (string, bool) {
			if !allowed(f) {
				return "", false
			}
			return fmt.Sprintf("%s: allowed at %s:%d by a doctor: allow comment", f.Rule, f.File, f.Line), true
		}), o.skipped),
	}
}

func byPlace(a, b Finding) int {
	return cmp.Or(strings.Compare(a.Rule, b.Rule), strings.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
}

func planOf(c Context) string {
	if c.Validation == nil {
		return ""
	}
	return c.Validation.Plan
}

func lockfileCandidates(files []File) []File {
	return over.Keep(files, func(f File) bool { return isLockfile(f.Path) && !f.Binary && f.Size <= maxLockfile })
}

func withLockfile(out []api.Lockfile, p string, content []byte) []api.Lockfile {
	return slices.Concat(out, []api.Lockfile{{Path: p, Content: string(content)}})
}

func otherAppsNotes(err error) []string {
	if err == nil {
		return nil
	}
	return []string{"other apps: the platform could not be asked about every business (" + err.Error() + "); their package findings may be incomplete"}
}

func allowedAt(content []byte, line int, rule string) bool {
	lines := strings.Split(string(content), "\n")
	for _, n := range []int{line, line - 1} {
		if n >= 1 && n <= len(lines) && allowsRule(lines[n-1], rule) {
			return true
		}
	}
	return false
}

var reAllow = regexp.MustCompile(`doctor: allow((?:[ ,]+W\d{3}\b)+)`)

func allowsRule(line, rule string) bool {
	for _, m := range reAllow.FindAllStringSubmatch(line, -1) {
		for _, id := range strings.FieldsFunc(m[1], func(r rune) bool { return r == ' ' || r == ',' }) {
			if id == rule {
				return true
			}
		}
	}
	return false
}

var LockfileNames = []string{
	"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock",
	"requirements.txt", "poetry.lock", "Pipfile.lock", "uv.lock", "pdm.lock",
	"go.mod", "Cargo.lock", "Gemfile.lock", "composer.lock", "gradle.lockfile",
	"packages.lock.json", "mix.lock", "pubspec.lock",
}

const (
	maxLockfile  = 8 << 20
	maxLockfiles = 50
)

func isLockfile(p string) bool {
	for _, seg := range strings.Split(path.Dir(p), "/") {
		switch seg {
		case "node_modules", "vendor", ".venv", "venv", ".git":
			return false
		}
	}
	for _, n := range LockfileNames {
		if path.Base(p) == n {
			return true
		}
	}
	return false
}
