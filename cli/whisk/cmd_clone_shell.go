//purity:shell

package whisk

import (
	"bufio"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/contract/over"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
)

func cloneCmd(s *session) *cobra.Command {
	return cloneCommand(func(_ *cobra.Command, args []string) error {
		org, app, dir, refused := cloneRef(args)
		if refused != nil {
			return refused
		}
		return runClone(s, org, app, dir)
	})
}

type cloneJob struct {
	client         *api.Client
	cred           config.Credential
	app            api.App
	org, slug, dir string
	target, exe    string
}

func runClone(s *session, org, app, dir string) error {
	job, err := s.planClone(org, app, dir)
	if err != nil {
		return err
	}
	schannel, err := s.cloneInto(job)
	if err != nil {
		return err
	}
	if err := s.configureClone(job.target, job.app.GitURL, job.exe, schannel); err != nil {
		return err
	}
	return s.finishClone(job)
}

func (s *session) planClone(org, app, dir string) (cloneJob, error) {
	client, cred, err := s.client()
	if err != nil {
		return cloneJob{}, err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return cloneJob{}, wrap(err)
	}
	if refused := repoMissing(a.GitURL, org, app); refused != nil {
		return cloneJob{}, refused
	}
	target := cloneTarget(s.env.Dir, dir)
	if refused := dirInUse(emptyOrMissing(target), dir, org, app); refused != nil {
		return cloneJob{}, refused
	}
	exe, err := s.executable()
	if err != nil {
		return cloneJob{}, err
	}
	return cloneJob{client: client, cred: cred, app: a, org: org, slug: app, dir: dir, target: target, exe: exe}, nil
}

func (s *session) cloneInto(job cloneJob) (bool, error) {
	gitURL := job.app.GitURL
	s.printer.Progress("Cloning %s/%s into %s.", job.org, job.slug, job.dir)
	secret, err := s.gitSecret(job.client, job.cred)
	if err != nil {
		return false, err
	}
	env, cargs, err := gitcmd.Credential(secret, gitURL)
	if err != nil {
		return false, credentialsRefused(err, gitURL)
	}
	args := gitcmd.Networked(cargs, "clone", "--quiet", "--origin", "whisk", "--", gitURL, job.target)
	res, schannel, err := s.cloneTried(env, args, job.target, gitURL)
	if err != nil {
		return false, err
	}
	cloned := res.OK()
	if !cloned {
		_ = os.RemoveAll(job.target)
		return false, cloneFailed(res, gitHost(gitURL), s.goos(), schannel)
	}
	return schannel, nil
}

func (s *session) configureClone(target, gitURL, exe string, schannel bool) error {
	for _, c := range cloneConfig(gitOrigin(gitURL), exe, schannel) {
		r, err := s.git.Run(s.ctx, target, nil, localConfigArgs(c)...)
		if err != nil {
			return fmt.Errorf("git config: %v", err)
		}
		set := r.OK()
		if !set {
			return gitFailed("git config", r)
		}
	}
	return nil
}

func (s *session) finishClone(job cloneJob) error {
	gitURL := job.app.GitURL
	s.setupGitHelper(gitURL)
	if err := s.bindClone(job.target, job.org, job.slug, job.app.Fork != nil); err != nil {
		return err
	}
	head, headErr := s.git.Run(s.ctx, job.target, nil, "rev-parse", "--verify", "--quiet", "HEAD")
	sha := headSha(head, headErr)
	s.printer.Result(map[string]any{"org": job.org, "app": job.slug, "dir": job.target, "git_url": gitURL, "commit_sha": sha}, func(w io.Writer) {
		fmt.Fprintln(w, cloneSummary(job.org, job.slug, job.dir, sha))
	})
	return nil
}

type cloning struct {
	res  gitcmd.Result
	st   cloneState
	err  error
	done bool
}

func (s *session) cloneTried(env, args []string, target, gitURL string) (gitcmd.Result, bool, error) {
	first, err := s.gitRun(env, args...)
	more := func(c cloning) bool { return !c.done }
	end := over.While(cloning{res: first, err: err}, more, func(c cloning) cloning {
		if c.err != nil {
			return cloning{res: c.res, st: c.st, err: c.err, done: true}
		}
		next, act := nextCloneStep(c.res, s.goos(), gitHost(gitURL), c.st)
		if !act.Again {
			return cloning{res: c.res, st: c.st, done: true}
		}
		s.printer.Progress("%s", act.Say)
		_ = os.RemoveAll(target)
		res, err := s.gitRun(env, cloneArgs(next, act, args)...)
		return cloning{res: res, st: next, err: err}
	})
	return end.res, end.st.Schannel, end.err
}

func (s *session) bindClone(target, org, app string, fork bool) error {
	_, bound, _ := config.LoadBinding(target)
	save, exclude := bindClonePlan(bound, fork)
	if !save {
		return nil
	}
	if err := config.SaveBinding(target, config.Binding{Org: org, App: app, API: s.cfg.API}); err != nil {
		return err
	}
	if !exclude {
		return nil
	}
	return excludeBinding(target)
}

func gitCredentialCmd(s *session) *cobra.Command {
	return gitCredentialCommand(func(_ *cobra.Command, args []string) error { return s.gitCredential(args[0] == "get") })
}

func (s *session) gitCredential(get bool) error {
	if !get {
		_, _ = io.Copy(io.Discard, s.env.Stdin)
		return nil
	}
	req := parseCredentialRequest(s.env.Stdin)
	ours := credentialForUs(req)
	if !ours {
		return nil
	}
	secret, err := s.signedInSecret()
	if err != nil {
		fmt.Fprint(s.env.Stderr, credentialRefusal(err))
		_, unwritten := io.WriteString(s.env.Stdout, "quit=1\n")
		return unwritten
	}
	_, unwritten := io.WriteString(s.env.Stdout, credentialAnswer(req, secret))
	return unwritten
}

func excludeBinding(target string) error {
	existing, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(excludePath)))
	absent := os.IsNotExist(err)
	if err != nil && !absent {
		return err
	}
	merged, changed := withExcluded(string(existing), "/"+config.BindingPath)
	if !changed {
		return nil
	}
	return safefile.Write(target, excludePath, []byte(merged), 0o644)
}

func emptyOrMissing(dir string) bool {
	entries, err := os.ReadDir(dir)
	return os.IsNotExist(err) || (err == nil && len(entries) == 0)
}

func (s *session) signedInSecret() (string, error) {
	client, cred, err := s.client()
	if err != nil {
		return "", err
	}
	return s.gitSecret(client, cred)
}

func (s *session) gitSecret(client *api.Client, cred config.Credential) (string, error) {
	if client.Key == nil {
		return cred.Token, nil
	}
	pw, err := api.Call(s.ctx, client, endpoints.GitPassword)
	if err != nil {
		return "", wrap(err)
	}
	return pw.Password, nil
}

func parseCredentialRequest(r io.Reader) map[string]string {
	return credentialFields(over.Unfold(bufio.NewScanner(r), func(sc *bufio.Scanner) (string, *bufio.Scanner, bool) {
		more := sc.Scan()
		line := strings.TrimRight(sc.Text(), "\r")
		return line, sc, more && line != ""
	}))
}

func gitOrigin(raw string) string {
	u, err := url.Parse(raw)
	return originAt(raw, u, err)
}
