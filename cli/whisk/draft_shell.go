//purity:shell

package whisk

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) draftsFirst(opts deployOptions) bool {
	_, bound, loadErr := config.LoadBinding(s.env.Dir)
	cred, found, credErr := s.credential()
	return deployDrafts(opts, s.orgFlag, s.appFlag, bound, found && cred.Token != "", errors.Join(loadErr, credErr))
}

func (s *session) askDraft(tool string, args map[string]any) (draftState, error) {
	var reply draftReply
	if err := s.anonymousClient().Do(s.ctx, "POST", api.MCP, draftCall(tool, args), &reply); err != nil {
		return draftState{}, wrap(err)
	}
	return draftAnswered(reply)
}

func (s *session) draftFiles() ([]draftFile, error) {
	tree, err := s.gitRun(nil, "ls-tree", "-r", "-z", "HEAD")
	if err != nil {
		return nil, err
	}
	if err := gitCheck("git ls-tree", tree); err != nil {
		return nil, err
	}
	var files []draftFile
	for _, path := range draftPaths(tree.Stdout) {
		content, err := os.ReadFile(filepath.Join(s.env.Dir, filepath.FromSlash(path)))
		if err != nil {
			return nil, err
		}
		files = append(files, draftFileOf(path, content))
	}
	return files, draftFits(files)
}

func (s *session) savedDraft() (savedDraft, error) {
	key, err := s.gitRun(nil, "config", "--local", "--get", "whisk.draftkey")
	if err != nil {
		return savedDraft{}, err
	}
	commit, err := s.gitRun(nil, "config", "--local", "--get", "whisk.draftcommit")
	return savedDraft{Key: key.Out(), Commit: commit.Out()}, err
}

func (s *session) saveDraft(d draftState) error {
	for name, value := range draftSaved(d) {
		res, err := s.gitRun(nil, "config", "--local", name, value)
		if err != nil {
			return err
		}
		if err := gitCheck("git config", res); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) dropDraft() error {
	for _, name := range []string{"whisk.draftkey", "whisk.draftcommit"} {
		if _, err := s.gitRun(nil, "config", "--local", "--unset-all", name); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) deployDraft(opts deployOptions) error {
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return err
	}
	if _, err := s.prepareRepo(opts); err != nil {
		return err
	}
	files, err := s.draftFiles()
	if err != nil {
		return err
	}
	saved, err := s.savedDraft()
	if err != nil {
		return err
	}
	s.printer.Progress("Building %s as a private draft, with no account.", m.Name)
	built, err := s.buildDraft(saved, func(key string) map[string]any { return draftBuildArgs(m.Name, key, opts.Message, files) })
	if err := errors.Join(s.saveDraft(built), draftRefused(err)); err != nil {
		return err
	}
	done, err := s.followDraft(built)
	if err != nil {
		return err
	}
	live := done.live()
	if !live {
		return draftFailure(done)
	}
	s.printer.Result(draftOutcome(done), func(w io.Writer) { fmt.Fprintln(w, draftText(done, time.Local)) })
	return nil
}

func (s *session) followDraft(built draftState) (draftState, error) {
	state := built
	for range draftPolls {
		pending := draftPending(state)
		if !pending {
			return state, nil
		}
		s.printer.Progress("%s", draftProgress(state))
		next, err := s.askDraft("get_draft", draftKeyArgs(built.Key))
		if err != nil {
			return state, draftRefused(err)
		}
		state = state.onto(next)
	}
	return state, nil
}

func (s *session) adoptDraft() (bool, error) {
	saved, err := s.savedDraft()
	if err != nil {
		return false, err
	}
	return ifSaved(saved, func() (bool, error) { return s.adoptSaved(saved) })
}

func (s *session) buildDraft(saved savedDraft, args func(key string) map[string]any) (draftState, error) {
	built, err := s.askDraft("build_draft", args(saved.Key))
	again := draftLost(saved, err)
	if again {
		return s.askDraft("build_draft", args(""))
	}
	return built, err
}

func (s *session) adoptSaved(saved savedDraft) (bool, error) {
	waiting, err := s.askDraft("get_draft", draftKeyArgs(saved.Key))
	if err := draftHolds(waiting, err); err != nil {
		return false, err
	}
	m, err := loadManifest(s.env.Dir)
	if err != nil {
		return false, err
	}
	org, err := s.org()
	if err != nil {
		return false, err
	}
	client, cred, err := s.client()
	if err != nil {
		return false, err
	}
	app, err := api.Call(s.ctx, client, endpoints.GetApp, org, m.Name)
	kept, err := draftKept(err)
	if err != nil {
		return false, wrap(err)
	}
	if !kept {
		return false, s.dropDraft()
	}
	if err := s.joinDraft(saved, client, cred, org, app); err != nil {
		return false, err
	}
	if err := config.SaveBinding(s.env.Dir, config.Binding{Org: org, App: app.Slug, API: s.cfg.API}); err != nil {
		return false, err
	}
	return true, s.dropDraft()
}

func (s *session) joinDraft(saved savedDraft, client *api.Client, cred config.Credential, org string, app api.App) error {
	if err := s.ensureRemote(app.GitURL); err != nil {
		return err
	}
	secret, err := s.gitSecret(client, cred)
	if err != nil {
		return err
	}
	env, args, err := gitcmd.Credential(secret, app.GitURL)
	if err != nil {
		return err
	}
	fetched, err := s.gitRun(env, gitcmd.Networked(args, "fetch", "--quiet", "whisk", "+refs/heads/main:refs/remotes/whisk/main")...)
	if err != nil {
		return err
	}
	if err := gitCheck("git fetch", fetched); err != nil {
		return err
	}
	head, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "refs/remotes/whisk/main")
	if err != nil {
		return err
	}
	if err := draftMoved(saved, head.Out(), org, app.Slug); err != nil {
		return err
	}
	joined, err := s.gitRun(nil, draftJoinArgs(s.identityArgs(), head.Out())...)
	if err != nil {
		return err
	}
	return gitCheck("git merge", joined)
}

func draftRefused(err error) error {
	var e *output.Error
	if errors.As(err, &e) {
		return draftFixed(e)
	}
	return err
}
