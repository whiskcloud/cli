package whisk

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/output"
)

type behind struct {
	Branch    string
	Src       string
	Reason    string
	Remote    string
	Behind    int
	Ahead     int
	Conflicts []string
	Git       []string
}

const neverForce = " Never force-push: it deletes the other person's work."

func pushBehind(b behind) *output.Error {
	msg, fix := pushBehindWords(b)
	details := lo.Assign(
		map[string]any{"branch": b.Branch, "reason": b.Reason, "behind": b.Behind, "ahead": b.Ahead},
		entry("remote_commit", b.Remote != "", b.Remote),
		entry("conflicts", len(b.Conflicts) > 0, b.Conflicts),
		entry("git", len(b.Git) > 0, b.Git),
	)
	return output.New("PUSH_BEHIND", msg, fix+neverForce, details)
}

func behindLead(b behind) string {
	msg := fmt.Sprintf("Someone else pushed to %s on Whisk since this copy last pulled", b.Branch)
	if b.Remote == "" {
		return msg + "."
	}
	return msg + fmt.Sprintf(": it is at %s, with %d commit(s) this copy does not have.", short(b.Remote), b.Behind)
}

func pushBehindWords(b behind) (string, string) {
	msg := behindLead(b)
	tracking := "whisk/" + b.Branch
	switch b.Reason {
	case "conflict":
		files := listPreview(b.Conflicts, 5)
		return msg + fmt.Sprintf(" Rebasing this copy's %d commit(s) onto them conflicts in %s, so nothing here was changed.", b.Ahead, files),
			fmt.Sprintf("Run git rebase %s, resolve the conflicts in %s so both changes still do what they were meant to, git add them and run git rebase --continue, run the tests, then run whisk deploy again.", tracking, files)
	case "shared":
		return msg + " This copy's commits are already on another remote, so whisk deploy did not rebase them.",
			fmt.Sprintf("Run git merge %s, resolve any conflicts so both changes still do what they were meant to, run the tests, then run whisk deploy again.", tracking)
	case "not_checked_out":
		want := lo.Ternary(b.Src == "HEAD", "main", b.Src)
		return msg + fmt.Sprintf(" whisk deploy brings only the checked-out branch up to date, and %s is not checked out.", want),
			fmt.Sprintf("Run git switch %s, then whisk deploy again; it brings the branch up to date itself.", want)
	case "raced":
		return msg + " It moved again while whisk deploy was catching up.", "Run whisk deploy again; it brings this copy up to date itself."
	case "fetch_failed":
		return msg, fmt.Sprintf("Run git pull --rebase whisk %s, resolve any conflicts so both changes still do what they were meant to, run the tests, then run whisk deploy again.", b.Branch)
	}
	return msg + " Rebasing onto them stopped before it finished, so nothing here was changed.",
		fmt.Sprintf("Run git rebase %s and follow what git says, run the tests, then run whisk deploy again.", tracking)
}

func isBehind(err error) *output.Error {
	var e *output.Error
	if errors.As(err, &e) && e.Code == "PUSH_BEHIND" {
		return e
	}
	return nil
}

func parseLeftRight(out string) (left, right int, ok bool) {
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	l, err1 := strconv.Atoi(f[0])
	r, err2 := strconv.Atoi(f[1])
	return l, r, err1 == nil && err2 == nil
}

type catchUpFacts struct {
	Current, Src string
	Ahead        int
	Unshared     int
	UnsharedOK   bool
}

func catchUpBlock(f catchUpFacts) (string, bool) {
	switch {
	case !checkedOut(f.Current, f.Src):
		return "not_checked_out", true
	case !f.UnsharedOK || f.Unshared < f.Ahead:
		return "shared", true
	}
	return "", false
}

func catchUpRefusal(b behind, f catchUpFacts) error {
	reason, blocked := catchUpBlock(f)
	if !blocked {
		return nil
	}
	return pushBehind(withReason(b, reason))
}

func checkedOut(current, src string) bool {
	return current != "" && src == current
}

func refusedGit(refused *output.Error) []string {
	lines, _ := refused.Details["git"].([]string)
	return lines
}

func withReason(b behind, reason string) behind {
	return behind{Branch: b.Branch, Src: b.Src, Reason: reason, Remote: b.Remote, Behind: b.Behind, Ahead: b.Ahead, Conflicts: b.Conflicts, Git: b.Git}
}

func withGit(b behind, git []string) behind {
	return behind{Branch: b.Branch, Src: b.Src, Reason: b.Reason, Remote: b.Remote, Behind: b.Behind, Ahead: b.Ahead, Conflicts: b.Conflicts, Git: git}
}

func withCounts(b behind, remoteOK bool, remote, counts string) behind {
	l, r, ok := parseLeftRight(counts)
	return behind{Branch: b.Branch, Src: b.Src, Reason: b.Reason, Conflicts: b.Conflicts, Git: b.Git,
		Remote: lo.Ternary(remoteOK, remote, ""), Behind: lo.Ternary(ok, l, 0), Ahead: lo.Ternary(ok, r, 0)}
}

func unsharedCount(out string, ok bool) (int, bool) {
	n, err := strconv.Atoi(out)
	return n, ok && err == nil
}

func rebaseFailure(b behind, diffOK bool, conflicted string, rebaseOut []string) behind {
	if diffOK && conflicted != "" {
		return behind{Branch: b.Branch, Src: b.Src, Reason: "conflict", Remote: b.Remote, Behind: b.Behind, Ahead: b.Ahead, Conflicts: strings.Split(conflicted, "\n"), Git: b.Git}
	}
	return behind{Branch: b.Branch, Src: b.Src, Reason: "rebase_failed", Remote: b.Remote, Behind: b.Behind, Ahead: b.Ahead, Git: rebaseOut}
}

func rebaseArgs(identity []string, tracking string) []string {
	return slices.Concat(identity, []string{"rebase", "--quiet", tracking})
}

func caughtUpOf(branch string, b behind, head string) map[string]any {
	return map[string]any{"branch": branch, "remote_commit": b.Remote, "behind": b.Behind, "rebased": b.Ahead, "commit_sha": head}
}

func caughtUpNote(branch string, b behind, head string) string {
	if b.Ahead == 0 {
		return fmt.Sprintf("%s on Whisk had %d new commit(s) from someone else; this copy had none of its own and now matches it, at %s.", branch, b.Behind, short(head))
	}
	return fmt.Sprintf("%s on Whisk had %d new commit(s) from someone else; rebased this copy's %d commit(s) onto them, now %s.", branch, b.Behind, b.Ahead, short(head))
}
