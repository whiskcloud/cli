package whisk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

type twoCopies struct {
	bare, other, mine string
}

const behindGitURL = "https://git.whisk.run/01J/a1.git"

func newTwoCopies(t *testing.T, api string) twoCopies {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	c := twoCopies{bare: filepath.Join(root, "app.git"), other: filepath.Join(root, "other"), mine: filepath.Join(root, "mine")}
	gitIn(t, root, "init", "--quiet", "--bare", "--initial-branch=main", c.bare)
	hook := filepath.Join(c.bare, "hooks", "post-receive")
	must(t, os.WriteFile(hook, []byte("#!/bin/sh\necho 'whisk: deploy d-new'\n"), 0o755))
	for _, dir := range []string{c.other, c.mine} {
		gitIn(t, root, "init", "--quiet", "--initial-branch=main", dir)
		gitIn(t, dir, "config", "user.name", "Pat Smith")
		gitIn(t, dir, "config", "user.email", "pat@example.com")
		gitIn(t, dir, "config", "url."+c.bare+".insteadOf", behindGitURL)
		gitIn(t, dir, "remote", "add", "whisk", behindGitURL)
	}
	writeCommit(t, c.other, "app.txt", "jobs\n", "First version")
	gitIn(t, c.other, "push", "--quiet", "whisk", "main")
	gitIn(t, c.mine, "pull", "--quiet", "whisk", "main")
	must(t, config.SaveBinding(c.mine, config.Binding{Org: "acme", App: "crm", API: api}))
	must(t, os.WriteFile(filepath.Join(c.mine, ".git", "info", "exclude"), []byte(".whisk/\n"), 0o644))
	return c
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	res, err := gitcmd.Exec{}.Run(context.Background(), dir, nil, args...)
	if err != nil || !res.OK() {
		t.Fatalf("git %s in %s: %v %s", strings.Join(args, " "), dir, err, res.Stderr)
	}
	return res.Out()
}

func writeCommit(t *testing.T, dir, file, content, message string) string {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644))
	gitIn(t, dir, "add", file)
	gitIn(t, dir, "commit", "--quiet", "-m", message)
	return gitIn(t, dir, "rev-parse", "HEAD")
}

// slow: real git repositories, a push and a rebase
func TestDeployCatchesUpWithATeammatesPush(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	c := newTwoCopies(t, srv.URL)
	theirs := writeCommit(t, c.other, "export.txt", "csv\n", "Add a CSV export")
	gitIn(t, c.other, "push", "--quiet", "whisk", "main")
	writeCommit(t, c.mine, "app.txt", "jobs and invoices\n", "Show invoices beside jobs")

	r := runRemote(t, c.mine, srv.URL, gitcmd.Exec{}, "deploy", "--org", "acme", "--app", "crm", "--force", "--no-wait", "--json")
	if r.Code != 0 {
		t.Fatalf("deploy should catch up and go through: %+v", r)
	}
	head := gitIn(t, c.mine, "rev-parse", "HEAD")
	if cu, _ := r.JSON["caught_up"].(map[string]any); cu["remote_commit"] != theirs || cu["behind"] != 1.0 || cu["rebased"] != 1.0 || cu["commit_sha"] != head {
		t.Errorf("the summary should say what was rebased onto %s: %v", theirs, r.JSON["caught_up"])
	}
	if got := gitIn(t, c.bare, "rev-parse", "main"); got != head {
		t.Errorf("Whisk's main is %s, want this copy's rebased HEAD %s", got, head)
	}
	if r.JSON["commit_sha"] != head {
		t.Errorf("the summary should name the rebased commit %s: %v", head, r.JSON)
	}
	gitIn(t, c.bare, "merge-base", "--is-ancestor", theirs, "main")
	if files := gitIn(t, c.bare, "ls-tree", "--name-only", "main"); !strings.Contains(files, "export.txt") || !strings.Contains(files, "app.txt") {
		t.Errorf("Whisk's main should have both changes: %s", files)
	}

	gitIn(t, c.other, "pull", "--quiet", "--rebase", "whisk", "main")
	writeCommit(t, c.other, "export.txt", "csv and pdf\n", "Add a PDF export")
	gitIn(t, c.other, "push", "--quiet", "whisk", "main")
	writeCommit(t, c.mine, "app.txt", "jobs, invoices and quotes\n", "Show quotes too")
	human := runRemote(t, c.mine, srv.URL, gitcmd.Exec{}, "deploy", "--org", "acme", "--app", "crm", "--force", "--no-wait")
	if human.Code != 0 || !strings.Contains(human.Stderr, "main on Whisk had 1 new commit(s) from someone else; rebased this copy's 1 commit(s) onto them, now ") {
		t.Errorf("a person should be told what was rebased: %+v", human)
	}
}

// slow: real git repositories and pushes
func TestDeployBehindWithAConflictLeavesTheCopyAlone(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	c := newTwoCopies(t, srv.URL)
	writeCommit(t, c.other, "app.txt", "jobs by date\n", "Sort jobs by date")
	gitIn(t, c.other, "push", "--quiet", "whisk", "main")
	theirs := gitIn(t, c.other, "rev-parse", "HEAD")
	mine := writeCommit(t, c.mine, "app.txt", "jobs by customer\n", "Group jobs by customer")

	r := runRemote(t, c.mine, srv.URL, gitcmd.Exec{}, "deploy", "--org", "acme", "--app", "crm", "--force", "--no-wait", "--json")
	e, _ := r.JSON["error"].(map[string]any)
	if r.Code != 3 || e == nil || e["code"] != "PUSH_BEHIND" {
		t.Fatalf("a conflicting catch-up should be PUSH_BEHIND, exit 3: %+v", r)
	}
	d := e["details"].(map[string]any)
	if d["reason"] != "conflict" || d["remote_commit"] != theirs || d["behind"] != 1.0 || d["ahead"] != 1.0 {
		t.Errorf("details: %v", d)
	}
	if cs, _ := d["conflicts"].([]any); len(cs) != 1 || cs[0] != "app.txt" {
		t.Errorf("details.conflicts = %v, want [app.txt]", d["conflicts"])
	}
	if fix := e["fix"].(string); !strings.Contains(fix, "git rebase whisk/main") || !strings.Contains(fix, "Never force-push") {
		t.Errorf("fix: %s", fix)
	}
	if got := gitIn(t, c.mine, "rev-parse", "HEAD"); got != mine {
		t.Errorf("this copy's HEAD moved to %s", got)
	}
	if _, err := os.Stat(filepath.Join(c.mine, ".git", "rebase-merge")); err == nil {
		t.Error("the rebase was left in progress")
	}
	if got := gitIn(t, c.bare, "rev-parse", "main"); got != theirs {
		t.Errorf("Whisk's main moved to %s", got)
	}
}

func TestPushBehindWords(t *testing.T) {
	for _, tc := range []struct {
		b       behind
		message string
		fix     string
	}{
		{behind{Branch: "main", Reason: "raced", Remote: "3f9c2a1b7d0e4c55", Behind: 2},
			"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1, with 2 commit(s) this copy does not have. It moved again while whisk deploy was catching up.",
			"Run whisk deploy again; it brings this copy up to date itself. Never force-push: it deletes the other person's work."},
		{behind{Branch: "main", Reason: "fetch_failed"},
			"Someone else pushed to main on Whisk since this copy last pulled.",
			"Run git pull --rebase whisk main, resolve any conflicts so both changes still do what they were meant to, run the tests, then run whisk deploy again. Never force-push: it deletes the other person's work."},
		{behind{Branch: "main", Src: "HEAD", Reason: "not_checked_out", Remote: "3f9c2a1b7d0e", Behind: 1},
			"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1, with 1 commit(s) this copy does not have. whisk deploy brings only the checked-out branch up to date, and main is not checked out.",
			"Run git switch main, then whisk deploy again; it brings the branch up to date itself. Never force-push: it deletes the other person's work."},
		{behind{Branch: "try-colours", Reason: "rebase_failed", Remote: "3f9c2a1b7d0e", Behind: 1},
			"Someone else pushed to try-colours on Whisk since this copy last pulled: it is at 3f9c2a1, with 1 commit(s) this copy does not have. Rebasing onto them stopped before it finished, so nothing here was changed.",
			"Run git rebase whisk/try-colours and follow what git says, run the tests, then run whisk deploy again. Never force-push: it deletes the other person's work."},
		{behind{Branch: "main", Reason: "shared", Remote: "3f9c2a1b7d0e", Behind: 1, Ahead: 1},
			"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1, with 1 commit(s) this copy does not have. This copy's commits are already on another remote, so whisk deploy did not rebase them.",
			"Run git merge whisk/main, resolve any conflicts so both changes still do what they were meant to, run the tests, then run whisk deploy again. Never force-push: it deletes the other person's work."},
		{behind{Branch: "main", Src: "main", Reason: "not_checked_out", Remote: "3f9c2a1b7d0e", Behind: 1},
			"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1, with 1 commit(s) this copy does not have. whisk deploy brings only the checked-out branch up to date, and main is not checked out.",
			"Run git switch main, then whisk deploy again; it brings the branch up to date itself. Never force-push: it deletes the other person's work."},
		{behind{Branch: "main", Reason: "conflict", Remote: "3f9c2a1b7d0e", Behind: 1, Ahead: 1, Conflicts: []string{"app.txt"}},
			"Someone else pushed to main on Whisk since this copy last pulled: it is at 3f9c2a1, with 1 commit(s) this copy does not have. Rebasing this copy's 1 commit(s) onto them conflicts in app.txt, so nothing here was changed.",
			"Run git rebase whisk/main, resolve the conflicts in app.txt so both changes still do what they were meant to, git add them and run git rebase --continue, run the tests, then run whisk deploy again. Never force-push: it deletes the other person's work."},
	} {
		e := pushBehind(tc.b)
		if e.Code != "PUSH_BEHIND" || e.Message != tc.message || e.Fix != tc.fix {
			t.Errorf("%s:\n got %q\n     %q\nwant %q\n     %q", tc.b.Reason, e.Message, e.Fix, tc.message, tc.fix)
		}
	}
}

func TestBehind(t *testing.T) {
	for summary, want := range map[string]bool{
		"[rejected] (fetch first)":                      true,
		"[rejected] (non-fast-forward)":                 true,
		"[remote rejected] (pre-receive hook declined)": false,
		"[rejected] (stale info)":                       false,
		"[new branch]":                                  false,
	} {
		if got := gitcmd.Behind(summary); got != want {
			t.Errorf("Behind(%q) = %v, want %v", summary, got, want)
		}
	}
}

func TestParseLeftRight(t *testing.T) {
	if l, r, ok := parseLeftRight("2\t1\n"); !ok || l != 2 || r != 1 {
		t.Errorf("parseLeftRight = %d %d %v", l, r, ok)
	}
	if _, _, ok := parseLeftRight("fatal: bad revision"); ok {
		t.Error("parseLeftRight accepted git's error")
	}
}

func TestCatchUpBlock(t *testing.T) {
	for _, c := range []struct {
		name   string
		f      catchUpFacts
		reason string
		stop   bool
	}{
		{"unshared commits cover every commit ahead", catchUpFacts{Current: "main", Src: "main", Ahead: 1, Unshared: 1, UnsharedOK: true}, "", false},
		{"nothing of its own to rebase", catchUpFacts{Current: "main", Src: "main", Ahead: 0, Unshared: 0, UnsharedOK: true}, "", false},
		{"a commit already on another remote", catchUpFacts{Current: "main", Src: "main", Ahead: 2, Unshared: 1, UnsharedOK: true}, "shared", true},
		{"git could not say what is shared", catchUpFacts{Current: "main", Src: "main", Ahead: 1, Unshared: 1}, "shared", true},
		{"a branch that is not checked out", catchUpFacts{Current: "try-colours", Src: "main", Ahead: 1, Unshared: 1, UnsharedOK: true}, "not_checked_out", true},
		{"a detached head", catchUpFacts{Current: "", Src: "main", Ahead: 1, Unshared: 1, UnsharedOK: true}, "not_checked_out", true},
		{"not checked out beats shared", catchUpFacts{Current: "other", Src: "main", Ahead: 2, Unshared: 0}, "not_checked_out", true},
	} {
		reason, stop := catchUpBlock(c.f)
		if reason != c.reason || stop != c.stop {
			t.Errorf("%s: %q %v", c.name, reason, stop)
		}
	}
	for _, c := range []struct {
		current, src string
		want         bool
	}{{"main", "main", true}, {"main", "HEAD", false}, {"", "HEAD", false}, {"", "", false}} {
		if got := checkedOut(c.current, c.src); got != c.want {
			t.Errorf("checkedOut(%q, %q) = %v", c.current, c.src, got)
		}
	}
}

func TestBehindFacts(t *testing.T) {
	base := behind{Branch: "main", Src: "main", Reason: "fetch_failed", Git: []string{"x"}}
	got := withCounts(base, true, "3f9c2a1b7d0e", "2\t1\n")
	if got.Remote != "3f9c2a1b7d0e" || got.Behind != 2 || got.Ahead != 1 || got.Reason != "fetch_failed" || got.Git[0] != "x" {
		t.Errorf("%+v", got)
	}
	if got := withCounts(base, false, "ignored", "fatal: bad revision"); got.Remote != "" || got.Behind != 0 || got.Ahead != 0 {
		t.Errorf("%+v", got)
	}
	if got := withReason(got, "shared"); got.Reason != "shared" || got.Branch != "main" {
		t.Errorf("%+v", got)
	}
	if got := withGit(base, []string{"a", "b"}); len(got.Git) != 2 || got.Reason != "fetch_failed" {
		t.Errorf("%+v", got)
	}
	if n, ok := unsharedCount("3", true); n != 3 || !ok {
		t.Error("unsharedCount")
	}
	if _, ok := unsharedCount("3", false); ok {
		t.Error("a failed git command was believed")
	}
	if _, ok := unsharedCount("fatal", true); ok {
		t.Error("git's error text was believed")
	}
	refused := output.New("PUSH_BEHIND", "m", "f", map[string]any{"git": []string{"rejected"}})
	if got := refusedGit(refused); len(got) != 1 || got[0] != "rejected" || refusedGit(output.New("PUSH_BEHIND", "m", "f", nil)) != nil {
		t.Errorf("refusedGit = %v", got)
	}
}

func TestRebaseFailure(t *testing.T) {
	base := behind{Branch: "main", Src: "main", Reason: "fetch_failed", Remote: "r", Behind: 1, Ahead: 2, Git: []string{"old"}}
	out := []string{"rebase stopped"}
	for _, c := range []struct {
		name       string
		diffOK     bool
		conflicted string
		reason     string
		conflicts  string
		git        string
	}{
		{"files in conflict", true, "app.txt\nb.txt", "conflict", "app.txt,b.txt", "old"},
		{"no files named", true, "", "rebase_failed", "", "rebase stopped"},
		{"git diff failed", false, "app.txt", "rebase_failed", "", "rebase stopped"},
	} {
		got := rebaseFailure(base, c.diffOK, c.conflicted, out)
		if got.Reason != c.reason || strings.Join(got.Conflicts, ",") != c.conflicts || got.Git[0] != c.git || got.Remote != "r" || got.Behind != 1 || got.Ahead != 2 {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if got := rebaseArgs([]string{"-c", "user.name=whisk"}, "refs/remotes/whisk/main"); strings.Join(got, " ") != "-c user.name=whisk rebase --quiet refs/remotes/whisk/main" {
		t.Errorf("%v", got)
	}
	if got := rebaseArgs(nil, "t"); strings.Join(got, " ") != "rebase --quiet t" {
		t.Errorf("%v", got)
	}
}

func TestCaughtUp(t *testing.T) {
	b := behind{Remote: "3f9c2a1b7d0e", Behind: 2, Ahead: 1}
	m := caughtUpOf("main", b, "abc")
	if m["branch"] != "main" || m["remote_commit"] != "3f9c2a1b7d0e" || m["behind"] != 2 || m["rebased"] != 1 || m["commit_sha"] != "abc" {
		t.Errorf("%v", m)
	}
	if got := caughtUpNote("main", b, "0123456789"); got != "main on Whisk had 2 new commit(s) from someone else; rebased this copy's 1 commit(s) onto them, now 0123456." {
		t.Errorf("%q", got)
	}
	if got := caughtUpNote("main", behind{Behind: 3}, "0123456789"); got != "main on Whisk had 3 new commit(s) from someone else; this copy had none of its own and now matches it, at 0123456." {
		t.Errorf("%q", got)
	}
}

func TestCatchUpRefusal(t *testing.T) {
	b := behind{Branch: "main", Src: "main", Behind: 2, Ahead: 1}
	if err := catchUpRefusal(b, catchUpFacts{Current: "main", Src: "main", Ahead: 1, Unshared: 1, UnsharedOK: true}); err != nil {
		t.Errorf("commits nobody else has: %v", err)
	}
	var e *output.Error
	if err := catchUpRefusal(b, catchUpFacts{Current: "main", Src: "main", Ahead: 1}); !errors.As(err, &e) || e.Code != "PUSH_BEHIND" || e.Details["reason"] != "shared" {
		t.Errorf("commits someone may have: %v", err)
	}
}
