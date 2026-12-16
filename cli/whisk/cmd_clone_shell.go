//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"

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

func runClone(s *session, org, app, dir string) error {
	client, cred, err := s.client()
	if err != nil {
		return err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return wrap(err)
	}
	if refused := repoMissing(a.GitURL, org, app); refused != nil {
		return refused
	}
	target := cloneTarget(s.env.Dir, dir)
	if refused := dirInUse(emptyOrMissing(target), dir, org, app); refused != nil {
		return refused
	}
	exe, err := s.executable()
	if err != nil {
		return err
	}
	s.printer.Progress("Cloning %s/%s into %s.", org, app, dir)
	secret, err := s.gitSecret(client, cred)
	if err != nil {
		return err
	}
	env, cargs, err := gitcmd.Credential(secret, a.GitURL)
	if err != nil {
		return credentialsRefused(err, a.GitURL)
	}
	args := gitcmd.Networked(cargs, "clone", "--quiet", "--origin", "whisk", "--", a.GitURL, target)
	res, schannel, err := s.cloneTried(env, args, target, a.GitURL)
	if err != nil {
		return err
	}
	cloned := res.OK()
	if !cloned {
		_ = os.RemoveAll(target)
		return cloneFailed(res, gitHost(a.GitURL), s.goos(), schannel)
	}
	for _, c := range cloneConfig(gitOrigin(a.GitURL), exe, schannel) {
		r, err := s.git.Run(s.ctx, target, nil, localConfigArgs(c)...)
		if err != nil {
			return fmt.Errorf("git config: %v", err)
		}
		configured := r.OK()
		if !configured {
			return gitFailed("git config", r)
		}
	}
	s.setupGitHelper(a.GitURL)
	if err := s.bindClone(target, org, app, a.Fork != nil); err != nil {
		return err
	}
	head, headErr := s.git.Run(s.ctx, target, nil, "rev-parse", "--verify", "--quiet", "HEAD")
	sha := headSha(head, headErr)
	s.printer.Result(map[string]any{"org": org, "app": app, "dir": target, "git_url": a.GitURL, "commit_sha": sha}, func(w io.Writer) {
		fmt.Fprintln(w, cloneSummary(org, app, dir, sha))
	})
	return nil
}

func (s *session) cloneTried(env, args []string, target, gitURL string) (gitcmd.Result, bool, error) {
	res, err := s.gitRun(env, args...)
	st := cloneState{}
	for {
		if err != nil {
			return res, st.Schannel, err
		}
		next, act := nextCloneStep(res, s.goos(), gitHost(gitURL), st)
		if !act.Again {
			return res, st.Schannel, nil
		}
		s.printer.Progress("%s", act.Say)
		_ = os.RemoveAll(target)
		res, err = s.gitRun(env, cloneArgs(next, act, args)...)
		st = next
	}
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
	client, cred, err := s.client()
	secret := ""
	if err == nil {
		secret, err = s.gitSecret(client, cred)
	}
	if err != nil {
		fmt.Fprint(s.env.Stderr, credentialRefusal(err))
		_, err = io.WriteString(s.env.Stdout, "quit=1\n")
		return err
	}
	_, err = io.WriteString(s.env.Stdout, credentialAnswer(req, secret))
	return err
}
