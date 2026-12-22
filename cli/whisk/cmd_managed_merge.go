package whisk

import (
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/custom"
)

type metChange struct {
	Name   string    `json:"name"`
	Asked  string    `json:"asked"`
	Files  []string  `json:"files"`
	Moved  []metNote `json:"moved"`
	Checks []string  `json:"checks"`
}

type metNote struct {
	custom.Moved
	Uses []custom.Use `json:"uses"`
}

type mergeJoin struct {
	Met        []metChange `json:"met"`
	Carried    []string    `json:"carried"`
	Checks     []string    `json:"checks"`
	Unrecorded []string    `json:"unrecorded"`
}

type judgedChange struct {
	change custom.Change
	files  []string
	moved  []metNote
}

func (j judgedChange) met() bool { return len(j.files) > 0 || len(j.moved) > 0 }

func mergePlan(changes []custom.Change, uncovered, released []string, notes []custom.Moved, lines map[string][]custom.Line) mergeJoin {
	judged := lo.Map(changes, func(c custom.Change, _ int) judgedChange {
		return judgedChange{change: c, files: custom.Meets(c, released), moved: notesMet(c, notes, lines)}
	})
	met := lo.FilterMap(judged, func(j judgedChange, _ int) (metChange, bool) {
		c := j.change
		return metChange{Name: c.Name, Asked: c.Asked, Files: nonEmpty(j.files), Moved: j.moved, Checks: c.Checks}, j.met()
	})
	carried := lo.FilterMap(judged, func(j judgedChange, _ int) (string, bool) { return j.change.Name, !j.met() })
	checks := lo.FlatMap(met, func(m metChange, _ int) []string { return m.Checks })
	unrecorded := lo.Filter(released, func(p string, _ int) bool { return slices.Contains(uncovered, p) })
	return mergeJoin{Met: met, Carried: carried, Checks: nonEmpty(slices.Sorted(slices.Values(lo.Uniq(checks)))), Unrecorded: unrecorded}
}

func notesMet(c custom.Change, notes []custom.Moved, lines map[string][]custom.Line) []metNote {
	own := lo.SliceToMap(custom.Meets(c, slices.Sorted(maps.Keys(lines))), func(p string) (string, []custom.Line) { return p, lines[p] })
	return lo.FilterMap(notes, func(n custom.Moved, _ int) (metNote, bool) {
		uses := custom.NoteUses(n, own)
		return metNote{n, uses}, len(uses) > 0
	})
}

type returnedChange struct {
	Name    string   `json:"name"`
	Asked   string   `json:"asked"`
	Release int      `json:"release"`
	Moves   string   `json:"moves"`
	Swapped bool     `json:"swapped"`
	Files   []string `json:"files"`
	Kept    []string `json:"kept"`
}

func returnedOf(changes []custom.Change, changed []string, suggestions []apitypes.ForkSuggestion, number int, sentAsIs func(apitypes.ForkSuggestion, []string) bool) []returnedChange {
	newest := lo.SliceToMap(lo.UniqBy(suggestions, suggestedChange), func(sg apitypes.ForkSuggestion) (string, apitypes.ForkSuggestion) {
		return sg.Change, sg
	})
	return lo.FilterMap(changes, func(c custom.Change, _ int) (returnedChange, bool) {
		sg, ok := newest[c.Name]
		if !ok || sg.Status != apitypes.SuggestionTaken || sg.TakenIn > number {
			return returnedChange{}, false
		}
		files := lo.Reject(custom.Meets(c, changed), func(p string, _ int) bool { return custom.Exempt(p) })
		shared := func(p string, _ int) bool { return namedByOther(changes, c.Name, p) }
		return returnedChange{Name: c.Name, Asked: c.Asked, Release: sg.TakenIn, Moves: sg.Moves, Swapped: sentAsIs(sg, files),
			Files: lo.Reject(files, shared), Kept: lo.Filter(files, shared)}, true
	})
}

func suggestedChange(sg apitypes.ForkSuggestion) string { return sg.Change }

func namedByOther(changes []custom.Change, name, p string) bool {
	return slices.ContainsFunc(changes, func(o custom.Change) bool {
		return o.Name != name && (len(custom.Meets(o, []string{p})) > 0 || slices.Contains(o.Checks, p))
	})
}

func swappedOut(changes []custom.Change, returned []returnedChange) []custom.Change {
	return lo.Reject(changes, func(c custom.Change, _ int) bool {
		return slices.ContainsFunc(returned, func(r returnedChange) bool { return r.Swapped && r.Name == c.Name })
	})
}

func nonEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type conflict struct {
	File    string      `json:"file"`
	Changes []metChange `json:"changes"`
}

func conflictsOf(files []string, changes []custom.Change, j mergeJoin) []conflict {
	return lo.Map(files, func(f string, _ int) conflict {
		naming := lo.Map(custom.Naming(changes, f), func(c custom.Change, _ int) metChange {
			return metChange{Name: c.Name, Asked: c.Asked, Files: []string{f}, Moved: movedFor(j, c.Name), Checks: c.Checks}
		})
		return conflict{File: f, Changes: naming}
	})
}

func movedFor(j mergeJoin, name string) []metNote {
	m, found := lo.Find(j.Met, func(m metChange) bool { return m.Name == name })
	if !found {
		return []metNote{}
	}
	return m.Moved
}

func mergeMessage(product string, number int) string {
	return fmt.Sprintf("Merge release %d of %s", number, product)
}

func detachedHead(branch string) *output.Error {
	if branch != "" {
		return nil
	}
	return output.New("INVALID_REQUEST", "This checkout is on no branch: its HEAD is detached.",
		"Check out the branch to bring the release into, such as git switch main, then run whisk managed merge again.", nil)
}

func notAFork(org, app string) *output.Error {
	return output.New("INVALID_REQUEST", fmt.Sprintf("%s/%s does not follow one of Whisk's products.", org, app),
		"Run whisk managed merge in a checkout of a fork, which whisk clone <org>/<app> makes.", map[string]any{"app": app})
}

func notARelease(org, app, branch, tip string) *output.Error {
	return output.New("INVALID_REQUEST", fmt.Sprintf("The newest commit of whisk/%s is not a release Whisk made.", branch),
		fmt.Sprintf("Point the remote whisk at %s/%s's repository (whisk use %s/%s does), then run whisk managed merge again; if it points there already, tell Whisk, which moves that branch only to its releases.", org, app, org, app),
		map[string]any{"commit": tip})
}

func mergeUnderWay() *output.Error {
	return output.New("INVALID_REQUEST", "A merge is under way in this checkout.",
		"Finish it (settle the files git status names, git add them and git commit) or put it back with git merge --abort, then run whisk managed merge again.", nil)
}

func uncommittedFiles(porcelain string) *output.Error {
	dirty := gitcmd.ParseStatus(porcelain)
	if len(dirty) == 0 {
		return nil
	}
	return output.New("INVALID_REQUEST", fmt.Sprintf("%d file(s) have uncommitted changes: %s.", len(dirty), listPreview(dirty, 5)),
		"Commit them (or git stash them), then run whisk managed merge again.", map[string]any{"uncommitted": dirty})
}

func sendable(sg apitypes.ForkSuggestion, files []string) bool {
	return sg.Commit != "" && len(sg.Files) > 0 && !slices.ContainsFunc(files, func(p string) bool { return !slices.Contains(sg.Files, p) })
}

func sentDiffArgs(sg apitypes.ForkSuggestion) []string {
	return slices.Concat([]string{"--literal-pathspecs", "diff", "--quiet", "--no-ext-diff", "--no-renames", sg.Commit, "HEAD", "--"}, sg.Files)
}

func swapsOf(returned []returnedChange) []returnedChange {
	return lo.Filter(returned, func(r returnedChange, _ int) bool { return r.Swapped })
}

func swappedPaths(swaps []returnedChange) []string {
	return lo.FlatMap(swaps, func(r returnedChange, _ int) []string {
		return slices.Concat(r.Files, []string{custom.RecordPath(r.Name)})
	})
}

func takeArgs(has bool, tip, p string) []string {
	if has {
		return []string{"--literal-pathspecs", "checkout", tip, "--", p}
	}
	return []string{"--literal-pathspecs", "rm", "--quiet", "--force", "--ignore-unmatch", "--", p}
}

type releasedNote struct {
	id   string
	path string
}

func releasedNotes(released []string) []releasedNote {
	return lo.FilterMap(released, func(p string, _ int) (releasedNote, bool) {
		id, ok := custom.MovedID(p)
		return releasedNote{id: id, path: p}, ok
	})
}

const ownLineMax = 1 << 20

func ownPaths(ch doctor.Changes) []string {
	return lo.Filter(ch.Fork.Changed, func(p string, _ int) bool {
		return slices.ContainsFunc(ch.Changes, func(c custom.Change) bool { return len(custom.Meets(c, []string{p})) > 0 })
	})
}

func patchedLines(res gitcmd.Result) []custom.Line {
	if !res.OK() || len(res.Stdout) > ownLineMax {
		return nil
	}
	added := custom.PatchAdded(res.Stdout)
	return lo.FlatMap(slices.Sorted(maps.Keys(added)), func(file string, _ int) []custom.Line { return added[file] })
}

type ownFile struct {
	path  string
	lines []custom.Line
	held  bool
}

func linesByPath(files []ownFile) map[string][]custom.Line {
	held := lo.Filter(files, func(f ownFile, _ int) bool { return f.held })
	return lo.SliceToMap(held, func(f ownFile) (string, []custom.Line) { return f.path, f.lines })
}

func smallRegularFile(mode fs.FileMode, size int64) bool {
	return mode.IsRegular() && size <= ownLineMax
}

func readableText(body []byte, err error) bool {
	return err == nil && utf8.Valid(body) && !slices.Contains(body, 0)
}

func nulNames(out string) []string {
	return strings.FieldsFunc(out, func(r rune) bool { return r == 0 })
}

func conflictedFiles(conflicts []conflict) []string {
	return lo.Map(conflicts, func(c conflict, _ int) string { return c.File })
}

func conflictProgress(conflicts []conflict) []string {
	return lo.FlatMap(conflicts, func(c conflict, _ int) []string {
		if len(c.Changes) == 0 {
			return []string{c.File + " was changed here, and no record in custom/changes names it."}
		}
		return lo.Map(c.Changes, func(ch metChange, _ int) string {
			return fmt.Sprintf("%s belongs to %s: %s Checked by %s.", c.File, ch.Name, ch.Asked, strings.Join(ch.Checks, ", "))
		})
	})
}

func conflictNotes(p output.Printer, release string, j mergeJoin, returned []returnedChange) string {
	moved := lo.Map(j.Met, func(c metChange, _ int) string {
		head := lo.Ternary(len(c.Moved) > 0, fmt.Sprintf("%s uses what %s moved:\n", c.Name, release), "")
		return head + renderNotes(p, c.Moved)
	})
	back := lo.Map(returned, func(r returnedChange, _ int) string { return renderReturned(p, r) })
	return strings.Join(moved, "") + strings.Join(back, "")
}

func conflictError(release, from string, conflicts []conflict, j mergeJoin, returned []returnedChange) *output.Error {
	files := conflictedFiles(conflicts)
	return output.New("MERGE_CONFLICT", fmt.Sprintf("Merging %s left %d file(s) to settle: %s.", release, len(files), listPreview(files, 5)),
		"Settle each file so the release and the change it belongs to both still do what they were for (details.conflicts names each change with what it asked for), git add the files and git commit, run the checks, then whisk deploy. git merge --abort puts the branch back as it was.",
		map[string]any{"release": release, "from": from, "conflicts": conflicts, "met": j.Met, "unrecorded": j.Unrecorded, "returned": returned})
}

func mergedHead(release, from string, j mergeJoin) string {
	total := len(j.Met) + len(j.Carried)
	switch {
	case total == 0:
		return fmt.Sprintf("Merged %s, after %s. The branch has no change of the business's own on record.\n", release, from)
	case len(j.Met) == 0:
		return fmt.Sprintf("Merged %s, after %s. The business's %s %s no file the release changed.\n", release, from, count(total, "change", "changes"), touchVerb(total))
	}
	return fmt.Sprintf("Merged %s, after %s. %d of the business's %s %s files the release changed too:\n", release, from, len(j.Met), count(total, "change", "changes"), touchVerb(len(j.Met)))
}

func renderMet(p output.Printer, c metChange) string {
	files := lo.Ternary(len(c.Files) > 0, "  "+p.Dim("the release changed "+strings.Join(c.Files, ", "))+"\n", "")
	return fmt.Sprintf("\n%s\n  %s\n", p.Bold(c.Name), c.Asked) + files + renderNotes(p, c.Moved) +
		fmt.Sprintf("  %s\n", p.Dim("checked by "+strings.Join(c.Checks, ", ")))
}

func renderMerged(p output.Printer, release, from string, j mergeJoin, returned []returnedChange) string {
	met := lo.Map(j.Met, func(c metChange, _ int) string { return renderMet(p, c) })
	took := lo.Ternary(len(returned) > 0, fmt.Sprintf("\nWhisk took %s of the business's into its releases:\n", count(len(returned), "change", "changes")), "")
	back := lo.Map(returned, func(r returnedChange, _ int) string { return renderReturned(p, r) })
	unrecorded := lo.Ternary(len(j.Unrecorded) > 0, fmt.Sprintf("\nNo record names %s, which the release and this branch both changed: whisk changes draft <name> writes one.\n", listPreview(j.Unrecorded, 10)), "")
	return mergedHead(release, from, j) + strings.Join(met, "") + took + strings.Join(back, "") + unrecorded + "\n" + mergedNext(j.Checks)
}

func mergedNext(checks []string) string {
	if len(checks) > 0 {
		return fmt.Sprintf("Next: run %s and the app's tests, then whisk deploy, which tries the release's migrations on a copy of the live data first.\n", sentence(checks, 10))
	}
	return "Next: run the app's tests, then whisk deploy, which tries the release's migrations on a copy of the live data first.\n"
}

const noteUsesShown = 10

func renderNotes(p output.Printer, notes []metNote) string {
	return strings.Join(lo.Map(notes, func(n metNote, _ int) string { return renderNote(p, n) }), "")
}

func renderNote(p output.Printer, n metNote) string {
	went := lo.Map(n.Moves, func(mv custom.Move, _ int) string {
		if mv.To == "" {
			return mv.From + " went away"
		}
		return mv.From + " went to " + mv.To
	})
	said := lo.Compact([]string{sentence(went, 10) + ".", n.Values, n.Fix})
	uses := lo.Map(n.Uses[:min(len(n.Uses), noteUsesShown)], func(u custom.Use, _ int) string {
		return fmt.Sprintf("    %s  %s\n", p.Dim(fmt.Sprintf("%s:%d", u.File, u.Line)), u.Text)
	})
	more := lo.Ternary(len(n.Uses) > noteUsesShown, fmt.Sprintf("    %s\n", p.Dim(fmt.Sprintf("and %d more", len(n.Uses)-noteUsesShown))), "")
	return fmt.Sprintf("  %s: %s\n", n.ID, strings.Join(said, " ")) + strings.Join(uses, "") + more
}

func renderReturned(p output.Printer, r returnedChange) string {
	head := fmt.Sprintf("\n%s %s\n  %s\n", p.Bold(r.Name), p.Dim(fmt.Sprintf("in release %d", r.Release)), r.Asked)
	kept := lo.Ternary(r.Swapped && len(r.Kept) > 0, fmt.Sprintf("  %s %s another change's too, so take %s's lines out of %s by hand.\n", sentence(r.Kept, 10), isVerb(len(r.Kept)), r.Name, them(len(r.Kept))), "")
	moves := lo.Ternary(r.Moves != "", fmt.Sprintf("  %s %s\n", p.Dim("its data:"), r.Moves), "")
	return head + returnedFate(r) + kept + moves
}

func returnedFate(r returnedChange) string {
	switch {
	case r.Swapped && len(r.Files) > 0:
		return fmt.Sprintf("  The branch no longer carries it: %s %s as release %d has %s, and its record is gone.\n", sentence(r.Files, 10), isVerb(len(r.Files)), r.Release, them(len(r.Files)))
	case r.Swapped:
		return "  The branch no longer carries it: its record is gone.\n"
	}
	return fmt.Sprintf("  It changed after it was suggested, so the branch still carries it: once release %d's version does what it is for, put its files as the release has them and delete %s.\n", r.Release, custom.RecordPath(r.Name))
}

func isVerb(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

func touchVerb(n int) string {
	if n == 1 {
		return "touches"
	}
	return "touch"
}
