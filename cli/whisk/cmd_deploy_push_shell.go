//purity:shell

package whisk

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

func (s *session) gitRun(env []string, args ...string) (gitcmd.Result, error) {
	res, err := s.git.Run(s.ctx, s.env.Dir, env, args...)
	if errors.Is(err, gitcmd.ErrNotInstalled) {
		return res, output.New("INVALID_REQUEST", "git is not installed or not on PATH.", "Install git (https://git-scm.com) and run whisk deploy again.", nil)
	}
	if err != nil {
		return res, fmt.Errorf("git %s: %v", strings.Join(args, " "), err)
	}
	return res, nil
}

func (s *session) now() time.Time {
	if s.env.Now != nil {
		return s.env.Now()
	}
	return time.Now()
}

func pushTrace() (string, func()) {
	f, err := os.CreateTemp("", "whisk-push-*.trace")
	if err != nil {
		return "", func() {}
	}
	path := f.Name()
	f.Close()
	return path, func() { os.Remove(path) }
}

func readTrace(path string) string {
	untraced := path == ""
	if untraced {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return gitcmd.RequestID(string(b))
}

func tracedEnv(env []string, trace string) []string {
	return slices.Concat(env, traceEnv(trace))
}

type pushRun struct {
	res     gitcmd.Result
	started time.Time
}

func (s *session) push(token string, plan pushPlan, gitURL string) (gitcmd.Sideband, gitcmd.PushOutcome, error) {
	env, cargs, err := gitcmd.Credential(token, gitURL)
	if err != nil {
		return gitcmd.Sideband{}, gitcmd.PushUnknown, credentialRefused(err, gitURL)
	}
	args := gitcmd.Networked(cargs, "push", "--porcelain", "whisk", plan.Src+":refs/heads/"+plan.Dst)
	trace, done := pushTrace()
	defer done()
	traced := tracedEnv(env, trace)
	started := s.now()
	res, err := s.gitRun(traced, args...)
	if err != nil {
		return gitcmd.Sideband{}, gitcmd.PushUnknown, err
	}
	reached, err := s.retryPush(pushRun{res: res, started: started}, 1, traced, args)
	if err != nil {
		return gitcmd.Sideband{}, gitcmd.PushUnknown, err
	}
	schannel := needsSchannel(reached.res, s.goos())
	last, retried, err := s.throughSchannel(reached.res, schannel, traced, args, gitURL)
	if err != nil {
		return gitcmd.Sideband{}, gitcmd.PushUnknown, err
	}
	sb := gitcmd.ParseSideband(last.Stderr)
	outcome, summary := gitcmd.ParsePush(last.Stdout)
	for _, line := range relayedLines(sb.Lines) {
		s.printer.Progress("whisk: %s", line)
	}
	settled, known := pushSettled(last, sb, outcome, summary, plan)
	if known {
		return sb, outcome, settled
	}
	tail := gitcmd.LastLines(last.Stderr, 10)
	details := map[string]any{"git": tail, "summary": summary}
	failed := pushFailed(last, outcome, summary, tail, details, gitHost(gitURL), s.goos(), retried, s.now().Sub(reached.started))
	return sb, outcome, withRequestID(failed, readTrace(trace))
}

func (s *session) retryPush(run pushRun, attempt int, env, args []string) (pushRun, error) {
	wait, ok := retryWait(run.res, s.now().Sub(run.started), attempt)
	if !ok {
		return run, nil
	}
	s.printer.Progress("git push could not reach the platform (%s); trying again in %s.", lastLine(gitcmd.LastLines(run.res.Stderr, 1)), wait)
	if err := s.waitToRetry(wait); err != nil {
		return run, err
	}
	started := s.now()
	res, err := s.gitRun(env, args...)
	if err != nil {
		return run, err
	}
	return s.retryPush(pushRun{res: res, started: started}, attempt+1, env, args)
}

func (s *session) waitToRetry(wait time.Duration) error {
	if s.env.RetryWait != nil {
		s.env.RetryWait(wait)
		return nil
	}
	return s.sleep(wait)
}

func (s *session) throughSchannel(res gitcmd.Result, needed bool, env, args []string, gitURL string) (gitcmd.Result, bool, error) {
	if !needed {
		return res, false, nil
	}
	s.printer.Progress("git's OpenSSL does not trust %s; retrying with the Windows certificate store.", gitHost(gitURL))
	again, err := s.pushThroughSchannel(env, args)
	return again, err == nil, err
}

func (s *session) pushThroughSchannel(env, args []string) (gitcmd.Result, error) {
	res, err := s.gitRun(env, slices.Concat(gitcmd.SchannelArgs, args)...)
	if err != nil {
		return res, err
	}
	if res.OK() {
		s.printer.Progress("Pushed through the Windows certificate store. Run git config http.sslBackend schannel in this repository to make git do that itself.")
	}
	return res, nil
}

func (s *session) deployPush(client *api.Client, cred config.Credential, plan pushPlan, sha, gitURL string, repo repoState, opts deployOptions, org, app string) (pushedDeploy, error) {
	s.printer.Progress("Pushing %s (%s) to %s/%s as %s.", plan.Src, short(sha), org, app, plan.Environment)
	for _, note := range lo.Compact([]string{previewNote(plan.Environment)}) {
		s.printer.Progress("%s", note)
	}
	secret, err := s.gitSecret(client, cred)
	if err != nil {
		return pushedDeploy{}, err
	}
	sb, outcome, err := s.push(secret, plan, gitURL)
	refused := isBehind(err)
	if refused == nil {
		return pushedDeploy{sha: sha, sb: sb, outcome: outcome, err: err}, nil
	}
	caught, err := s.catchUp(secret, gitURL, plan, repo.Branch, refused)
	if err != nil {
		return pushedDeploy{}, err
	}
	if err := s.doctorUnlessForced(opts.Force, org, app, client); err != nil {
		return pushedDeploy{}, err
	}
	s.printer.Progress("Pushing %s (%s) to %s/%s as %s.", plan.Src, short(caught), org, app, plan.Environment)
	again, reached, err := s.push(secret, plan, gitURL)
	return pushedDeploy{sha: caught, sb: again, outcome: reached, err: err}, nil
}

func gitHost(raw string) string {
	u, err := url.Parse(raw)
	return hostOf(raw, u, err)
}
