package whisk

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/supply"
)

type settleStep struct {
	Dir       string           `json:"dir"`
	Ecosystem string           `json:"ecosystem"`
	Lockfile  string           `json:"lockfile"`
	Packages  []supply.Package `json:"packages"`
	Commands  [][]string       `json:"commands"`
}

type settleFailure struct {
	Dir     string   `json:"dir"`
	Command []string `json:"command"`
	Output  string   `json:"output"`
}

type settleResult struct {
	Settled []string         `json:"settled"`
	Left    []supply.Problem `json:"left"`
	Failed  []settleFailure  `json:"failed"`
	Days    int              `json:"days"`
}

type npmEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type packageRefusal struct {
	Code, Message, Fix string
	Details            map[string]any
}

const settleRounds = 3

func cutoffFor(now time.Time, days int) time.Time {
	return now.Add(-time.Duration(days) * 24 * time.Hour)
}

func planSettle(problems []supply.Problem, cutoff time.Time) []settleStep {
	movable := lo.Filter(problems, func(p supply.Problem, _ int) bool { return settleable(p) })
	byLock := lo.GroupBy(movable, func(p supply.Problem) string { return p.Package.Lockfile })
	return lo.Map(slices.Sorted(maps.Keys(byLock)), func(lock string, _ int) settleStep {
		return stepFor(byLock[lock], cutoff)
	})
}

func stepFor(ps []supply.Problem, cutoff time.Time) settleStep {
	first := ps[0].Package
	return settleStep{
		Dir:       path.Dir(first.Lockfile),
		Ecosystem: first.Ecosystem,
		Lockfile:  first.Lockfile,
		Packages:  lo.Map(ps, func(p supply.Problem, _ int) supply.Package { return p.Package }),
		Commands:  commandsFor(first.Ecosystem, ps, cutoff),
	}
}

func settleable(p supply.Problem) bool {
	switch {
	case p.Code != supply.CodeTooNew:
		return false
	case p.Package.Ecosystem == supply.Crate:
		return p.Settle != ""
	}
	return p.Package.Ecosystem == supply.NPM || p.Package.Ecosystem == supply.PyPI
}

func commandsFor(ecosystem string, ps []supply.Problem, cutoff time.Time) [][]string {
	at := cutoff.UTC().Format(time.RFC3339)
	switch ecosystem {
	case supply.NPM:
		return [][]string{{"npm", "install", "--package-lock-only", "--ignore-scripts", "--no-audit", "--no-fund", "--before=" + at}}
	case supply.Crate:
		return lo.Map(ps, func(p supply.Problem, _ int) []string {
			return []string{"cargo", "update", "-p", p.Package.Key(), "--precise", p.Settle}
		})
	}
	return lo.Map(ps, func(p supply.Problem, _ int) []string {
		return []string{"uv", "lock", "--upgrade-package", p.Package.Name, "--exclude-newer-package", p.Package.Name + "=" + at}
	})
}

func editsLock(s settleStep) bool { return s.Ecosystem == supply.NPM }

func restoresLock(s settleStep, failed []settleFailure) bool { return editsLock(s) && len(failed) > 0 }

func npmKeysToDrop(entries map[string]npmEntry, drop []supply.Package) []string {
	gone := lo.SliceToMap(drop, func(p supply.Package) (string, bool) { return p.Key(), true })
	return lo.Filter(slices.Sorted(maps.Keys(entries)), func(key string, _ int) bool {
		return gone[npmEntryKey(key, entries[key])]
	})
}

func npmEntryKey(key string, e npmEntry) string {
	i := strings.LastIndex(key, "node_modules/")
	if i < 0 {
		return ""
	}
	return lo.Ternary(e.Name == "", key[i+len("node_modules/"):], e.Name) + "@" + e.Version
}

func withPackages(doc map[string]json.RawMessage, packages json.RawMessage) map[string]json.RawMessage {
	return lo.Assign(doc, map[string]json.RawMessage{"packages": packages})
}

func settledKeys(before, after []supply.Problem) []string {
	still := lo.SliceToMap(after, func(p supply.Problem) (string, bool) { return problemPlace(p), true })
	return lo.FilterMap(before, func(p supply.Problem, _ int) (string, bool) {
		return p.Package.Ecosystem + " " + p.Package.Key() + " in " + p.Package.Lockfile, p.Code == supply.CodeTooNew && !still[problemPlace(p)]
	})
}

func problemPlace(p supply.Problem) string {
	return supply.AgeKey(p.Package) + " " + p.Package.Lockfile
}

func settleStops(rounds int, steps []settleStep) bool { return rounds <= 0 || len(steps) == 0 }

func movedNothing(before, after []supply.Problem) bool { return len(settledKeys(before, after)) == 0 }

func uniqueFailures(fs []settleFailure) []settleFailure {
	return lo.UniqBy(fs, func(f settleFailure) string { return f.Dir + "\x00" + strings.Join(f.Command, "\x00") })
}

func firstError(out string, err error) string {
	lines := lo.Map(strings.Split(out, "\n"), func(l string, _ int) string { return strings.TrimSpace(l) })
	found, ok := lo.Find(lines, func(l string) bool {
		return strings.HasPrefix(strings.ToLower(l), "error") || strings.HasPrefix(l, "npm error")
	})
	return lo.Ternary(ok, found, lastOutput(out, err))
}

func settleOutcome(first supply.Result, left []supply.Problem, failed []settleFailure) settleResult {
	return settleResult{
		Settled: settledKeys(first.Problems, left),
		Left:    lo.Ternary(left == nil, []supply.Problem{}, left),
		Failed:  lo.Ternary(failed == nil, []settleFailure{}, failed),
		Days:    first.Days,
	}
}

func problemsRefusal(problems []supply.Problem, where, fix string, details map[string]any) (packageRefusal, bool) {
	if len(problems) == 0 {
		return packageRefusal{}, false
	}
	top := supply.Worst(problems)
	more := lo.Ternary(len(problems) > 1, fmt.Sprintf(" %d more in %s.", len(problems)-1, where), "")
	return packageRefusal{
		Code:    top.Code,
		Message: top.Package.Ecosystem + " " + top.Package.Key() + " in " + top.Package.Lockfile + ": " + top.Reason + "." + settleNote(top.Settle) + more,
		Fix:     fix,
		Details: details,
	}, true
}

func settleNote(v string) string { return lo.Ternary(v == "", "", " "+v+" is old enough.") }

func checkRefusal(r supply.Result) (packageRefusal, bool) {
	return problemsRefusal(r.Problems, "details.packages", "", map[string]any{"count": len(r.Problems), "packages": r.Problems})
}

func settleRefusal(r settleResult) (packageRefusal, bool) {
	return problemsRefusal(r.Left, "details.left", settleFix(r),
		map[string]any{"settled": r.Settled, "left": r.Left, "failed": r.Failed, "days": r.Days})
}

func settleFix(r settleResult) string {
	refused := lo.Ternary(len(r.Failed) > 0, "Where a package manager refused (details.failed), the manifest asks for the new version itself: "+
		"lower that requirement to the version details.left names under settle, or to its series (\"0.4\" in Cargo.toml), "+
		"and run whisk packages settle again. ", "")
	return refused + fmt.Sprintf("A package with no settle has no older version in its series published %d days ago or more: "+
		"move what depends on it to an older series, or wait until details.left names it ready. "+
		"Go modules move with go get MODULE@VERSION. Only when a newer version fixes a security hole that cannot wait, "+
		"add a file under %s/ with the line `NAME@VERSION why it cannot wait`.", r.Days, supply.AllowDir)
}

func settleSummary(r settleResult) map[string]any {
	return map[string]any{"settled": r.Settled, "days": r.Days}
}

func printSettle(w io.Writer, r settleResult) {
	lines := lo.Ternary(len(r.Settled) == 0,
		[]string{fmt.Sprintf("Every package version added was published %d days ago or more.", r.Days)},
		slices.Concat(lo.Map(r.Settled, func(k string, _ int) string { return "moved back: " + k }), []string{"Commit the lockfiles."}))
	fmt.Fprintln(w, strings.Join(lines, "\n"))
}

func printChecked(w io.Writer, r supply.Result) {
	fmt.Fprintf(w, "%d package versions added, each published %d days ago or more, from its registry.\n", len(r.Added), r.Days)
}

func ecosystemNamed(word string) (string, bool) {
	e, ok := map[string]string{
		"npm": supply.NPM, "pnpm": supply.NPM, "yarn": supply.NPM, "bun": supply.NPM,
		"cargo": supply.Crate, "crate": supply.Crate, "crates": supply.Crate, "crates.io": supply.Crate, "rust": supply.Crate,
		"pypi": supply.PyPI, "pip": supply.PyPI, "uv": supply.PyPI, "python": supply.PyPI,
	}[strings.ToLower(word)]
	return e, ok
}

func unknownEcosystem(word string) (packageRefusal, bool) {
	_, ok := ecosystemNamed(word)
	return packageRefusal{Code: "INVALID_REQUEST", Message: "whisk packages ready does not know the registry " + word + ".",
		Fix: "Name npm, cargo or pypi, then the package: whisk packages ready cargo chrono."}, !ok
}

type readyVersion struct {
	Version   string    `json:"version"`
	Published time.Time `json:"published"`
}

func readyVersions(rs []supply.Release, cutoff time.Time) []readyVersion {
	return lo.Map(supply.ReadyBySeries(rs, cutoff), func(r supply.Release, _ int) readyVersion {
		return readyVersion{Version: r.Version, Published: r.Published}
	})
}

func readyRefusal(ecosystem, name string, ready []readyVersion, days int) (packageRefusal, bool) {
	return packageRefusal{Code: supply.CodeTooNew,
		Message: fmt.Sprintf("%s %s has no release published %d days ago or more.", ecosystem, name, days),
		Fix:     "Wait until its first release is a week old, or pick another package.",
		Details: map[string]any{"ecosystem": ecosystem, "name": name, "days": days}}, len(ready) == 0
}

func readySummary(ecosystem, name string, ready []readyVersion, days int) map[string]any {
	return map[string]any{"ecosystem": ecosystem, "name": name, "days": days, "newest": ready[0], "series": ready}
}

func printReady(w io.Writer, ecosystem, name string, ready []readyVersion, days int) {
	lines := lo.Map(ready, func(r readyVersion, i int) string {
		return lo.Ternary(i == 0, "newest  ", "        ") + r.Version + "  published " + r.Published.UTC().Format("2006-01-02")
	})
	fmt.Fprintf(w, "%s %s: the newest of each series published %d days ago or more\n%s\n", ecosystem, name, days, strings.Join(lines, "\n"))
}

type cobraRun = func(*cobra.Command, []string) error

func packagesCheckCommand(run cobraRun) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "Refuse package versions under a week old, from outside their registry, or without a hash",
		Long: `Compares the lockfiles (package-lock.json, go.sum, uv.lock, Cargo.lock) at --base with the working
tree, or --head, and asks each registry when every added version was published. A deploy runs the
same check against what production runs. A line NAME@VERSION and why, in a file under
.whisk/new-packages/, lets that version past the week. whisk packages settle moves each too-new
version back for you.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func packagesSettleCommand(run cobraRun) *cobra.Command {
	return &cobra.Command{
		Use:   "settle",
		Short: "Move every package version under a week old back to the newest one published a week ago or more",
		Long: `Runs the same check as whisk packages check, then moves each version under a week old back to
the newest version of its series published at least a week ago, with the package manager itself:
cargo update --precise for Cargo.lock, npm install --before for package-lock.json, uv lock
--exclude-newer-package for uv.lock. It checks again until nothing moves, and changes only the
lockfiles; commit them. When the lockfiles are already committed, pass --base the commit
production runs. Go modules are named, not moved.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func packagesReadyCommand(run cobraRun) *cobra.Command {
	return &cobra.Command{
		Use:   "ready REGISTRY NAME",
		Short: "The newest versions of a package published a week ago or more, one per series",
		Long: `Asks the registry (npm, cargo or pypi) for every release of NAME and lists the newest version of
each series published at least a week ago, newest first: the versions a deploy takes. Put the
first in the manifest, for example chrono = "0.4.45" or "vite": "^8.3.2".`,
		Example: "  whisk packages ready cargo chrono\n  whisk packages ready npm vite\n  whisk packages ready pypi requests",
		Args:    cobra.ExactArgs(2),
		RunE:    run,
	}
}
