package whisk

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	cwords "github.com/whisk-run/contract/words"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/custom"
)

type unreadable struct {
	File     string           `json:"file"`
	Problems []custom.Problem `json:"problems"`
}

func changesResult(ch doctor.Changes) map[string]any {
	changes := ch.Changes
	if changes == nil {
		changes = []custom.Change{}
	}
	bad := []unreadable{}
	for _, p := range slices.Sorted(maps.Keys(ch.Problems)) {
		bad = append(bad, unreadable{p, ch.Problems[p]})
	}
	return map[string]any{"release": ch.Fork.Release, "base": ch.Fork.Base, "changes": changes, "unreadable": bad, "uncovered": nonNilStrings(ch.Uncovered)}
}

func sentence(items []string, n int) string {
	switch {
	case len(items) > n:
		return strings.Join(items[:n], ", ") + fmt.Sprintf(" and %d more", len(items)-n)
	case len(items) < 2:
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func count(n int, one, many string) string {
	return cwords.Count(n, one, many)
}

func them(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

func drafted(c custom.Change, uncovered []string, asked string, checks []string) custom.Change {
	out := custom.Change{Name: c.Name, Asked: c.Asked, Touches: appendNew(slices.Clone(c.Touches), uncovered), Checks: appendNew(slices.Clone(c.Checks), checks)}
	if asked != "" {
		out.Asked = asked
	}
	if len(out.Checks) == 0 {
		out.Checks = appendNew(nil, slices.DeleteFunc(slices.Clone(uncovered), func(p string) bool { return !stack.IsTest(p) }))
	}
	return out
}

func appendNew(list, more []string) []string {
	for _, m := range more {
		if !slices.Contains(list, m) {
			list = append(list, m)
		}
	}
	return list
}

func recordYAML(c custom.Change) ([]byte, error) {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	err := enc.Encode(struct {
		Asked   string   `yaml:"asked"`
		Touches []string `yaml:"touches"`
		Checks  []string `yaml:"checks"`
	}{c.Asked, nonNilStrings(c.Touches), nonNilStrings(c.Checks)})
	if err == nil {
		err = enc.Close()
	}
	return b.Bytes(), err
}

func changesCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "changes",
		Short: "List a fork's changes of its own, each with its record, and the files no record names",
		Long: `In a checkout of a fork, lists each change the business made to its product's release, from its
record in custom/changes: what the business asked for, the files the change adds, changes or
deletes, and the tests that prove it works. Then the files that differ from the release the code
holds that no record names, which whisk deploy refuses until one does (doctor W170); whisk changes
draft writes the record.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func changesDraftCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "draft <name> [--asked <text>] [--check <test>]...",
		Short: "Write the record of a change, naming every file that differs from the release and no record names",
		Long: `Writes custom/changes/<name>.yaml, the record of one change of the business's own, naming in
touches every file that differs from the release the code holds and no record names yet. --asked is
what the business asked for, in its own words, and --check a test that proves the change works,
once for each; without --check, the tests among those files are its checks. A record already there
keeps what it says and gains the files; --asked replaces what it says was asked.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func forkVerdict(ch doctor.Changes, command string) *output.Error {
	switch {
	case ch.Fork == nil:
		return output.New("INVALID_REQUEST", "This checkout does not follow one of Whisk's products: its remote whisk has no branch upstream with the product's releases.",
			"Run "+command+" in a checkout of a fork, which whisk clone <org>/<app> makes; in one made before its first release, run git fetch whisk first.", nil)
	case ch.Fork.Base == "":
		return output.New("INVALID_REQUEST", "This branch holds none of its product's releases yet.",
			"Run git fetch whisk and git merge whisk/upstream to bring the newest release, then try again.", nil)
	}
	return nil
}

func checkIssue(p string, isFile bool) string {
	switch {
	case custom.PathProblem(p, false) != "":
		return custom.PathProblem(p, false)
	case !isFile:
		return "is not a file in this checkout"
	case !stack.IsTest(p):
		return "is not a test: a check is a test the app's tests run, such as a *.test.ts file"
	}
	return ""
}

func draftRequest(name, rawAsked string, checks, issues []string) (string, *output.Error) {
	asked := strings.TrimSpace(rawAsked)
	bad, found := lo.Find(lo.Zip2(checks, issues), func(p lo.Tuple2[string, string]) bool { return p.B != "" })
	switch {
	case !custom.ChangeName(name):
		return asked, output.New("INVALID_REQUEST", fmt.Sprintf("%q is not a name for a change.", name),
			"Name it in lower-case letters, digits and dashes for what it does, such as tell-the-warehouse.", map[string]any{"name": name})
	case utf8.RuneCountInString(asked) > custom.AskedMax:
		return asked, output.New("INVALID_REQUEST", fmt.Sprintf("--asked is over %d characters.", custom.AskedMax), "Say what the business asked for in a few sentences.", nil)
	case found:
		return asked, output.New("INVALID_REQUEST", fmt.Sprintf("--check %s %s.", bad.A, bad.B),
			"Pass a test that proves the change works, from the code's root, once it is written: such as --check custom/server/test/warehouse.test.ts.", map[string]any{"check": bad.A})
	}
	return asked, nil
}

func findChange(changes []custom.Change, name string) *custom.Change {
	c, found := lo.Find(changes, func(c custom.Change) bool { return c.Name == name })
	return lo.Ternary(found, &c, nil)
}

func planDraft(name, asked string, checks []string, existing *custom.Change, uncovered []string, recordProblems []custom.Problem, release string) (custom.Change, *output.Error) {
	file := custom.RecordPath(name)
	base := custom.Change{Name: name}
	if existing != nil {
		base = *existing
	}
	c := drafted(base, uncovered, asked, checks)
	switch {
	case len(recordProblems) > 0:
		return c, output.New("INVALID_REQUEST", fmt.Sprintf("%s is there and cannot be read: it %s.", file, recordProblems[0].Message),
			"Put the record right by hand (whisk doctor says where, under W171), or delete it and draft it again.", map[string]any{"file": file, "problems": recordProblems})
	case existing == nil && len(uncovered) == 0:
		return c, output.New("INVALID_REQUEST", fmt.Sprintf("Nothing differs from %s that no record names, so a record of %s would name nothing.", release, name),
			"Make the change first, then draft its record; whisk changes lists the records there are.", map[string]any{"name": name})
	case c.Asked == "":
		return c, output.New("INVALID_REQUEST", "A record says what the business asked for, and --asked is not there.",
			"Pass --asked \"<what the business asked for, in its own plain words>\".", map[string]any{"name": name})
	case len(c.Checks) == 0:
		return c, output.New("INVALID_REQUEST", "None of the files is a test, and a record names the tests that prove its change works.",
			"Write the test, then pass it with --check <test>, such as --check custom/server/test/warehouse.test.ts.", map[string]any{"name": name, "files": nonNilStrings(c.Touches)})
	}
	return c, nil
}

func whiskSQLOf(uncovered []string) []string {
	return lo.Filter(uncovered, func(p string, _ int) bool { return custom.WhiskSQL(p) })
}

func draftResult(file string, c custom.Change, uncovered, sql []string) map[string]any {
	return map[string]any{"file": file, "change": c, "named": nonNilStrings(uncovered), "whisk_sql": nonNilStrings(sql)}
}

func draftSummary(file string, c custom.Change, sql []string) []string {
	head := fmt.Sprintf("Wrote %s: %s, naming %s and checked by %s.", file, c.Name, count(len(c.Touches), "file", "files"), sentence(c.Checks, 10))
	if len(sql) == 0 {
		return []string{head}
	}
	verb := lo.Ternary(len(sql) == 1, "is", "are")
	return []string{head, fmt.Sprintf("%s %s Whisk's SQL, which whisk deploy refuses changed (doctor W172): tables of your own go in custom/migrations, and views, functions and triggers in custom/views.", sentence(sql, 10), verb)}
}

func changesLines(ch doctor.Changes, paint output.Printer) []string {
	if len(ch.Changes) == 0 && len(ch.Problems) == 0 && len(ch.Uncovered) == 0 {
		return []string{fmt.Sprintf("This copy is %s as Whisk made it, with no changes of its own.", ch.Fork.Release)}
	}
	head := lo.Ternary(len(ch.Changes) > 0,
		fmt.Sprintf("%s, with %s of the business's own:", ch.Fork.Release, count(len(ch.Changes), "change", "changes")),
		fmt.Sprintf("%s, with no record of a change of the business's own yet.", ch.Fork.Release))
	records := lo.Map(ch.Changes, func(c custom.Change, _ int) string {
		return fmt.Sprintf("\n%s\n  %s\n  %s\n  %s", paint.Bold(c.Name), c.Asked, paint.Dim("touches "+strings.Join(c.Touches, ", ")), paint.Dim("checked by "+strings.Join(c.Checks, ", ")))
	})
	unreadable := lo.Map(slices.Sorted(maps.Keys(ch.Problems)), func(f string, _ int) string {
		return fmt.Sprintf("\n%s %s %s", paint.Bad(f), "cannot be read:", ch.Problems[f][0].Message)
	})
	uncovered := lo.Ternary(len(ch.Uncovered) > 0, []string{
		fmt.Sprintf("\n%s from %s and no change names %s: %s.", count(len(ch.Uncovered), "file differs", "files differ"), ch.Fork.Release, them(len(ch.Uncovered)), sentence(ch.Uncovered, 10)),
		paint.Dim("whisk changes draft <name> --asked \"<what the business asked for>\" writes a record naming them; whisk deploy refuses the code until one does."),
	}, nil)
	return slices.Concat([]string{head}, records, unreadable, uncovered)
}
