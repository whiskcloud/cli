//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/over"
)

func managedMergeCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "merge",
		Short: "Bring a fork's newest release into this checkout, naming each of the business's changes it meets",
		Long: `In a checkout of an app that follows one of Whisk's products as the business's own code (whisk
clone makes one), on a branch with nothing uncommitted. It fetches the product's newest release
from the remote whisk and merges it into the branch. Before merging it joins the files the release
changed with the business's records in custom/changes: each change whose files the release changed
too is named with what it asked for and the checks that prove it, every other change carries over
as it is, and a file the release changed that differs here with no record naming it is named. A
change whose own lines use a name the release's notes in moved/ say it removed or renamed is named
too, with the note (where it went, what became of the values, the fix) and those lines. A change
Whisk took into the release, or an earlier one, as the business's newest suggestion of it says, is
swapped for Whisk's version when its files are the ones that suggestion sent, as they were sent:
each file only it names is put as the release has it and its record is taken away, so the branch
no longer carries it, and the merge says what Whisk said becomes of its data. A conflict leaves
the merge for you to settle and names the changes each conflicted file belongs to
(MERGE_CONFLICT); git merge --abort puts the branch back as it was.

Then run the checks it names and the app's tests, and whisk deploy, which tries the release's
migrations on a copy of the live data before they reach it.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return runManagedMerge(s) },
	}
}

type mergeTarget struct {
	org, app, branch string
	client           *api.Client
	cred             config.Credential
}

type releaseTip struct {
	tip, subject, product string
	number                int
}

func (s *session) mergeTarget() (mergeTarget, error) {
	branch, err := s.gitOut("branch", "--show-current")
	if err != nil {
		return mergeTarget{}, err
	}
	if detached := detachedHead(branch); detached != nil {
		return mergeTarget{}, detached
	}
	org, app, err := s.target()
	if err != nil {
		return mergeTarget{}, err
	}
	client, cred, err := s.client()
	if err != nil {
		return mergeTarget{}, err
	}
	return mergeTarget{org: org, app: app, branch: branch, client: client, cred: cred}, nil
}

func (s *session) fetchRelease(t mergeTarget) (releaseTip, error) {
	a, err := s.forkApp(t)
	if err != nil {
		return releaseTip{}, err
	}
	line, err := s.fetchLine(t, a)
	if err != nil {
		return releaseTip{}, err
	}
	return s.releaseAt(t, a.Fork.Branch, line)
}

func (s *session) forkApp(t mergeTarget) (api.App, error) {
	a, err := api.Call(s.ctx, t.client, endpoints.GetApp, t.org, t.app)
	if err != nil {
		return api.App{}, wrap(err)
	}
	if a.Fork == nil {
		return api.App{}, notAFork(t.org, t.app)
	}
	if err := s.checkBoundRemote(t.org, t.app, a.GitURL); err != nil {
		return api.App{}, err
	}
	return a, nil
}

func (s *session) fetchLine(t mergeTarget, a api.App) (string, error) {
	secret, err := s.gitSecret(t.client, t.cred)
	if err != nil {
		return "", err
	}
	env, cargs, err := gitcmd.Credential(secret, a.GitURL)
	if err != nil {
		return "", credentialRefused(err, a.GitURL)
	}
	line := "refs/remotes/whisk/" + a.Fork.Branch
	s.printer.Progress("Fetching %s's releases from %s/%s.", a.Fork.Name, t.org, t.app)
	res, err := s.gitRun(env, gitcmd.Networked(cargs, "fetch", "--quiet", "whisk", "+refs/heads/"+a.Fork.Branch+":"+line)...)
	if err != nil {
		return "", err
	}
	fetched := res.OK()
	if !fetched {
		return "", gitFailed("git fetch", res)
	}
	return line, nil
}

func (s *session) releaseAt(t mergeTarget, branch, line string) (releaseTip, error) {
	tip, err := s.gitOut("rev-parse", "--verify", "--quiet", line+"^{commit}")
	if err != nil {
		return releaseTip{}, err
	}
	subject, err := s.gitOut("log", "-1", "--format=%s", tip)
	if err != nil {
		return releaseTip{}, err
	}
	product, number, ok := custom.LineRelease(subject)
	if !ok {
		return releaseTip{}, notARelease(t.org, t.app, branch, tip)
	}
	return releaseTip{tip: tip, subject: subject, product: product, number: number}, nil
}

func runManagedMerge(s *session) error {
	before, err := s.forkChanges("whisk managed merge")
	if err != nil {
		return err
	}
	if err := s.cleanForMerge(); err != nil {
		return err
	}
	t, err := s.mergeTarget()
	if err != nil {
		return err
	}
	release, err := s.fetchRelease(t)
	if err != nil {
		return err
	}
	res, err := s.gitRun(nil, "merge-base", "--is-ancestor", release.tip, "HEAD")
	if err != nil {
		return err
	}
	held := res.OK()
	if held {
		s.printer.Result(map[string]any{"merged": false, "release": release.subject, "from": before.Fork.Release}, func(w io.Writer) {
			fmt.Fprintf(w, "This branch holds %s, the newest release: there is nothing to merge.\n", release.subject)
		})
		return nil
	}
	return s.mergeNewRelease(t, release, before)
}

func (s *session) mergeNewRelease(t mergeTarget, release releaseTip, before doctor.Changes) error {
	released, err := s.gitNames("diff", "--name-only", "--no-renames", "-z", before.Fork.Base, release.tip, "--")
	if err != nil {
		return err
	}
	notes, err := s.releaseNotes(release.tip, released)
	if err != nil {
		return err
	}
	lines, err := s.ownLines(before)
	if err != nil {
		return err
	}
	returned, err := s.returnedChanges(t, before, release.number)
	if err != nil {
		return err
	}
	carried := swappedOut(before.Changes, returned)
	join := mergePlan(carried, before.Uncovered, released, notes, lines)
	s.printer.Progress("Merging %s into %s, after %s.", release.subject, t.branch, before.Fork.Release)
	res, err := s.mergeRelease(release.tip, mergeMessage(release.product, release.number), returned)
	if err != nil {
		return err
	}
	merged := res.OK()
	if !merged {
		return s.mergeStopped(res, release.subject, before.Fork.Release, carried, join, returned)
	}
	head, err := s.gitOut("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"merged": true, "release": release.subject, "from": before.Fork.Release, "commit": head,
		"met": join.Met, "carried": join.Carried, "checks": join.Checks, "unrecorded": join.Unrecorded, "returned": returned},
		func(w io.Writer) { printMerged(s.printer, w, release.subject, before.Fork.Release, join, returned) })
	return nil
}

func (s *session) returnedChanges(t mergeTarget, before doctor.Changes, number int) ([]returnedChange, error) {
	none := len(before.Changes) == 0
	if none {
		return []returnedChange{}, nil
	}
	list, err := api.Call(s.ctx, t.client, endpoints.ForkSuggestions, t.org, t.app)
	if err != nil {
		return nil, wrap(err)
	}
	return returnedOf(before.Changes, before.Fork.Changed, list.Suggestions, number, s.sentAsIs), nil
}

func (s *session) mergeStopped(res gitcmd.Result, release, from string, carried []custom.Change, join mergeJoin, returned []returnedChange) error {
	unsettled, err := s.gitNames("diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return gitFailed("git merge", res)
	}
	if len(unsettled) == 0 {
		return gitFailed("git merge", res)
	}
	return s.mergeConflict(release, from, conflictsOf(unsettled, carried, join), join, returned)
}

func (s *session) sentAsIs(sg apitypes.ForkSuggestion, files []string) bool {
	whole := sendable(sg, files)
	if !whole {
		return false
	}
	res, err := s.gitRun(nil, sentDiffArgs(sg)...)
	return err == nil && res.OK()
}

func (s *session) identified(args ...string) (gitcmd.Result, error) {
	return s.gitRun(nil, slices.Concat(s.identityArgs(), args)...)
}

func (s *session) mergeRelease(tip, message string, returned []returnedChange) (gitcmd.Result, error) {
	swaps := swapsOf(returned)
	if len(swaps) == 0 {
		return s.identified("merge", "--no-edit", "-m", message, tip)
	}
	res, err := s.identified("merge", "--no-ff", "--no-commit", "-m", message, tip)
	if err != nil {
		return res, err
	}
	under, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if err != nil {
		return res, err
	}
	merging := under.OK()
	if !merging {
		return res, nil
	}
	for _, p := range swappedPaths(swaps) {
		if err := s.takeRelease(tip, p); err != nil {
			return res, err
		}
	}
	unsettled, err := s.gitNames("diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return gitcmd.Result{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: 1}, err
	}
	if len(unsettled) > 0 {
		return gitcmd.Result{Stdout: res.Stdout, Stderr: res.Stderr, ExitCode: 1}, nil
	}
	return s.identified("commit", "--quiet", "--no-edit")
}

func (s *session) takeRelease(tip, p string) error {
	has, err := s.gitRun(nil, "cat-file", "-e", tip+":"+p)
	if err != nil {
		return err
	}
	args := takeArgs(has.OK(), tip, p)
	res, err := s.gitRun(nil, args...)
	if err != nil {
		return err
	}
	taken := res.OK()
	if !taken {
		return gitFailed("git "+args[1], res)
	}
	return nil
}

func (s *session) cleanForMerge() error {
	head, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	if err != nil {
		return err
	}
	merging := head.OK()
	if merging {
		return mergeUnderWay()
	}
	res, err := s.gitRun(nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return err
	}
	listed := res.OK()
	if !listed {
		return gitFailed("git status", res)
	}
	if dirty := uncommittedFiles(res.Stdout); dirty != nil {
		return dirty
	}
	return nil
}

func (s *session) gitOut(args ...string) (string, error) {
	res, err := s.gitRun(nil, args...)
	if err != nil {
		return "", err
	}
	ran := res.OK()
	if !ran {
		return "", gitFailed("git "+args[0], res)
	}
	return strings.TrimSpace(res.Stdout), nil
}

type noteReading struct {
	at    int
	notes []custom.Moved
	err   error
}

func (s *session) releaseNotes(tip string, released []string) ([]custom.Moved, error) {
	paths := releasedNotes(released)
	more := func(r noteReading) bool { return r.err == nil && r.at < len(paths) }
	read := over.While(noteReading{}, more, func(r noteReading) noteReading {
		p := paths[r.at]
		res, err := s.gitRun(nil, "cat-file", "blob", tip+":"+p.path)
		if err != nil {
			return noteReading{err: err}
		}
		return noteReading{at: r.at + 1, notes: slices.Concat(r.notes, readNotes(p.id, res))}
	})
	return read.notes, read.err
}

type ownReading struct {
	at    int
	files []ownFile
	err   error
}

func (s *session) ownLines(ch doctor.Changes) (map[string][]custom.Line, error) {
	paths := ownPaths(ch)
	more := func(r ownReading) bool { return r.err == nil && r.at < len(paths) }
	read := over.While(ownReading{}, more, func(r ownReading) ownReading {
		file, err := s.ownFile(ch, paths[r.at])
		if err != nil {
			return ownReading{err: err}
		}
		return ownReading{at: r.at + 1, files: slices.Concat(r.files, []ownFile{file})}
	})
	if read.err != nil {
		return nil, read.err
	}
	return linesByPath(read.files), nil
}

func (s *session) ownFile(ch doctor.Changes, p string) (ownFile, error) {
	added := slices.Contains(ch.Fork.Added, p)
	if added {
		body, ok := smallText(filepath.Join(s.env.Dir, filepath.FromSlash(p)))
		if !ok {
			return ownFile{path: p}, nil
		}
		return ownFile{path: p, lines: custom.FileLines(body), held: true}, nil
	}
	res, err := s.gitRun(nil, "diff", "--no-color", "--no-ext-diff", "--no-renames", "-U0", ch.Fork.Base, "--", p)
	if err != nil {
		return ownFile{}, err
	}
	lines := patchedLines(res)
	return ownFile{path: p, lines: lines, held: len(lines) > 0}, nil
}

func smallText(path string) ([]byte, bool) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, false
	}
	small := smallRegularFile(info.Mode(), info.Size())
	if !small {
		return nil, false
	}
	body, err := os.ReadFile(path)
	return body, readableText(body, err)
}

func (s *session) gitNames(args ...string) ([]string, error) {
	res, err := s.gitRun(nil, args...)
	if err != nil {
		return nil, err
	}
	ran := res.OK()
	if !ran {
		return nil, gitFailed("git "+args[0], res)
	}
	return nulNames(res.Stdout), nil
}

func (s *session) mergeConflict(release, from string, conflicts []conflict, j mergeJoin, returned []returnedChange) error {
	for _, line := range conflictProgress(conflicts) {
		s.printer.Progress("%s", line)
	}
	quiet := s.printer.Quiet
	if !quiet {
		_, _ = io.WriteString(s.printer.Err, conflictNotes(s.printer, release, j, returned))
	}
	return conflictError(release, from, conflicts, j, returned)
}

func printMerged(p output.Printer, w io.Writer, release, from string, j mergeJoin, returned []returnedChange) {
	_, _ = io.WriteString(w, renderMerged(p, release, from, j, returned))
}

func printNote(p output.Printer, w io.Writer, n metNote) {
	_, _ = io.WriteString(w, renderNote(p, n))
}

func readNotes(id string, res gitcmd.Result) []custom.Moved {
	ran := res.OK()
	if !ran {
		return nil
	}
	n, problems := custom.ParseMoved(id, []byte(res.Stdout))
	unreadable := len(problems) > 0
	if unreadable {
		return nil
	}
	return []custom.Moved{n}
}
