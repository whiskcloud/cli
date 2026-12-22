package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/over"
)

func forkOf(r Repo, id string) (*Fork, outcome) {
	switch {
	case r.ForkErr != "":
		return nil, skip(id, "git could not read the checkout against its release line ("+r.ForkErr+")")
	case r.Fork == nil:
		return nil, outcome{}
	case r.Fork.Base == "":
		return nil, skip(id, "the branch holds none of its product's releases yet; git merge whisk/upstream brings the newest")
	}
	return r.Fork, outcome{}
}

func w170(r Repo, _ Context) outcome {
	f, out := forkOf(r, "W170")
	if f == nil {
		return out
	}
	changes := r.parsed.changes
	missing := custom.Uncovered(f.Changed, changes)
	switch len(missing) {
	case 0:
		return outcome{}
	case 1:
		return one("W170", missing[0], 0, fmt.Sprintf("%s differs from %s and no change in %s names it.", missing[0], f.Release, custom.ChangesDir))
	}
	return one("W170", "", 0, fmt.Sprintf("%d files differ from %s and no change in %s names them: %s.", len(missing), f.Release, custom.ChangesDir, few(missing, 10)))
}

func w171(r Repo, _ Context) outcome {
	if f, out := forkOf(r, "W171"); f == nil {
		return out
	}
	changes, problems := r.parsed.changes, r.parsed.changeProblems
	wrong := lo.Map(slices.Sorted(maps.Keys(problems)), func(p string, _ int) outcome { return problemsAt("W171", p, problems[p]) })
	unchecked := lo.Map(changes, func(c custom.Change, _ int) outcome {
		return gathered(lo.Map(c.Checks, func(check string, _ int) outcome { return badCheck(r, c.Name, check) }))
	})
	return gathered(slices.Concat(wrong, unchecked))
}

func problemsAt(id, p string, problems []custom.Problem) outcome {
	return gathered(lo.Map(problems, func(pr custom.Problem, _ int) outcome { return one(id, p, pr.Line, p+" "+pr.Message+".") }))
}

func badCheck(r Repo, name, check string) outcome {
	switch {
	case !r.Has(check):
		return one("W171", custom.RecordPath(name), 0, fmt.Sprintf("%s names the check %s, which is not in the repository.", custom.RecordPath(name), check))
	case !stack.IsTest(check):
		return one("W171", custom.RecordPath(name), 0, fmt.Sprintf("%s names the check %s, which doctor does not read as a test: a check is a test the app's tests run.", custom.RecordPath(name), check))
	}
	return outcome{}
}

func w172(r Repo, _ Context) outcome {
	f, out := forkOf(r, "W172")
	if f == nil {
		return out
	}
	return gathered(lo.Map(over.Keep(sortedUnique(f.Changed), custom.WhiskSQL), func(p string, _ int) outcome { return changedSQL(r, f, p) }))
}

func changedSQL(r Repo, f *Fork, p string) outcome {
	switch {
	case !r.Has(p):
		return one("W172", p, 0, fmt.Sprintf("%s is Whisk's SQL and is gone from this copy; git checkout %s -- %s gives it back as %s has it.", p, short(f.Base), p, f.Release))
	case slices.Contains(f.Added, p):
		return one("W172", p, 0, fmt.Sprintf("%s is SQL of the business's own outside custom/, which %s does not have; git rm %s takes it out once what it does is in custom/migrations or custom/views.", p, f.Release, p))
	}
	return one("W172", p, 0, fmt.Sprintf("%s is Whisk's SQL and differs from %s; git checkout %s -- %s gives it back as the release has it.", p, f.Release, short(f.Base), p))
}

func w173(r Repo, _ Context) outcome {
	f, out := forkOf(r, "W173")
	if f == nil {
		return out
	}
	changes := r.parsed.changes
	return gathered(lo.Map(changes, func(c custom.Change, _ int) outcome { return keptAlready(f, c) }))
}

func keptAlready(f *Fork, c custom.Change) outcome {
	same := custom.Unchanged(f.Changed, c)
	switch {
	case len(same) == 0:
		return outcome{}
	case len(same) == len(c.Touches):
		return one("W173", custom.RecordPath(c.Name), 0, fmt.Sprintf("Everything %s names is as %s has it, so the release holds the change now or it was undone.", custom.RecordPath(c.Name), f.Release))
	}
	return one("W173", custom.RecordPath(c.Name), 0, fmt.Sprintf("%s names %s, %s.", custom.RecordPath(c.Name), few(same, 10), asReleased(f.Release, len(same))))
}

func asReleased(release string, n int) string {
	if n > 1 {
		return "which are as " + release + " has them"
	}
	return "which is as " + release + " has it"
}

func few(paths []string, n int) string {
	if len(paths) <= n {
		return and(paths)
	}
	return strings.Join(paths[:n], ", ") + fmt.Sprintf(" and %d more", len(paths)-n)
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func sortedUnique(ps []string) []string {
	return over.Unique(slices.Sorted(slices.Values(ps)))
}
