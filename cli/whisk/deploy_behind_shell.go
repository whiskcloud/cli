//purity:shell

package whisk

import (
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

func (s *session) noteCaughtUp(m map[string]any) {
	s.caughtUp = m
}

func (s *session) countedBehind(b behind, tracking, src string) (behind, error) {
	remote, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", tracking)
	if err != nil {
		return b, err
	}
	counts, err := s.gitRun(nil, "rev-list", "--left-right", "--count", tracking+"..."+src)
	if err != nil {
		return b, err
	}
	return withCounts(b, remote.OK(), remote.Out(), counts.Out()), nil
}

func (s *session) unsharedOf(src string, checked bool) (int, bool, error) {
	if checked {
		res, err := s.gitRun(nil, "rev-list", "--count", src, "--not", "--remotes")
		if err != nil {
			return 0, false, err
		}
		n, ok := unsharedCount(res.Out(), res.OK())
		return n, ok, nil
	}
	return 0, true, nil
}

func (s *session) abandonRebase(b behind, rebased gitcmd.Result) error {
	quiet := []string{"GIT_EDITOR=true"}
	conflicted, derr := s.gitRun(nil, "diff", "--name-only", "--diff-filter=U")
	diffOK := derr == nil && conflicted.OK()
	failed := rebaseFailure(b, diffOK, conflicted.Out(), gitcmd.LastLines(rebased.Stderr+rebased.Stdout, 10))
	if _, err := s.gitRun(quiet, "rebase", "--abort"); err != nil {
		return err
	}
	return pushBehind(failed)
}

func (s *session) rebasedOnto(b behind, tracking, branch string) (string, error) {
	quiet := []string{"GIT_EDITOR=true"}
	rebased, err := s.gitRun(quiet, rebaseArgs(s.identityArgs(), tracking)...)
	if err != nil {
		return "", err
	}
	rebasedOK := rebased.OK()
	if !rebasedOK {
		return "", s.abandonRebase(b, rebased)
	}
	head, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return "", err
	}
	headOK := head.OK()
	if !headOK {
		return "", gitFailed("git rev-parse HEAD", head)
	}
	s.noteCaughtUp(caughtUpOf(branch, b, head.Out()))
	s.printer.Progress("%s", caughtUpNote(branch, b, head.Out()))
	return head.Out(), nil
}

func (s *session) catchUp(secret, gitURL string, plan pushPlan, current string, refused *output.Error) (string, error) {
	b := behind{Branch: plan.Dst, Src: plan.Src, Reason: "fetch_failed", Git: refusedGit(refused)}
	env, cargs, err := gitcmd.Credential(secret, gitURL)
	if err != nil {
		return "", pushBehind(b)
	}
	tracking := "refs/remotes/whisk/" + plan.Dst
	s.printer.Progress("%s on Whisk has commits this copy does not have; fetching them.", plan.Dst)
	fetched, err := s.gitRun(env, gitcmd.Networked(cargs, "fetch", "--quiet", "whisk", "+refs/heads/"+plan.Dst+":"+tracking)...)
	if err != nil {
		return "", err
	}
	fetchedOK := fetched.OK()
	if !fetchedOK {
		return "", pushBehind(withGit(b, gitcmd.LastLines(fetched.Stderr, 10)))
	}
	counted, err := s.countedBehind(b, tracking, plan.Src)
	if err != nil {
		return "", err
	}
	unshared, unsharedOK, err := s.unsharedOf(plan.Src, checkedOut(current, plan.Src))
	if err != nil {
		return "", err
	}
	reason, blocked := catchUpBlock(catchUpFacts{Current: current, Src: plan.Src, Ahead: counted.Ahead, Unshared: unshared, UnsharedOK: unsharedOK})
	if blocked {
		return "", pushBehind(withReason(counted, reason))
	}
	return s.rebasedOnto(counted, tracking, plan.Dst)
}
