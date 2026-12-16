//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) deploySuperseded(ev api.DeployEvent, environment string) error {
	s.printer.Result(supersededResult(ev, environment), func(w io.Writer) {
		fmt.Fprintln(w, "Replaced by a newer deploy.")
		fmt.Fprintln(w, "Follow it with: whisk deploys")
	})
	return nil
}

func (s *session) doctorGate(org, app string, client *api.Client) error {
	rep, err := doctor.Run(s.ctx, doctor.Options{Dir: s.env.Dir, Validate: func(ctx context.Context, m []byte) (api.Validation, error) {
		return client.Validate(ctx, org, app, m)
	}})
	if err != nil {
		return err
	}
	gate := gateDoctor(rep)
	for _, note := range gate.Notes {
		s.printer.Progress("%s", note)
	}
	if gate.Block != nil && !s.json {
		printReport(s.printer, s.env.Stderr, rep)
	}
	if gate.Block != nil {
		return gate.Block
	}
	return nil
}

func (s *session) identityArgs() []string {
	email, err := s.gitRun(nil, "config", "user.email")
	return identityFlags(emailKnown(email, err))
}

func (s *session) initRepo(fresh bool) error {
	if !fresh {
		return nil
	}
	s.printer.Progress("Not a git repository yet; running git init.")
	res, err := s.gitRun(nil, "init", "--quiet")
	if err != nil {
		return err
	}
	return gitCheck("git init", res)
}

func (s *session) stage(commit bool, plan commitPlan) error {
	if !commit {
		return nil
	}
	res, err := s.gitRun(nil, stageArgs()...)
	if err != nil {
		return err
	}
	if err := gitCheck("git add", res); err != nil {
		return err
	}
	res, err = s.gitRun(nil, commitArgs(s.identityArgs(), plan.Message)...)
	if err != nil {
		return err
	}
	return gitCheck("git commit", res)
}

func (s *session) prepareRepo(opts deployOptions) (repoState, error) {
	top, err := s.gitRun(nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return repoState{}, err
	}
	fresh := notARepo(top)
	if err := s.initRepo(fresh); err != nil {
		return repoState{}, err
	}
	status, err := s.gitRun(nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return repoState{}, err
	}
	if err := gitCheck("git status", status); err != nil {
		return repoState{}, err
	}
	dirty, local := splitLocal(gitcmd.ParseStatus(status.Stdout))
	for _, note := range localNotes(local) {
		s.printer.Progress("%s", note)
	}
	plan := planCommit(fresh, opts.Message, opts.CommitSet, opts.Commit, dirty)
	if plan.Block != nil {
		return repoState{}, plan.Block
	}
	if err := s.stage(plan.Commit, plan); err != nil {
		return repoState{}, err
	}
	for _, note := range plan.Notes {
		s.printer.Progress("%s", note)
	}
	head, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		return repoState{}, err
	}
	if err := headCheck(head); err != nil {
		return repoState{}, err
	}
	br, brErr := s.gitRun(nil, "symbolic-ref", "--short", "--quiet", "HEAD")
	return repoState{Fresh: fresh, Committed: committedCount(plan, dirty), SHA: head.Out(), Branch: branchOf(br, brErr)}, nil
}

func (s *session) ensureRemote(gitURL string) error {
	cur, err := s.gitRun(nil, "remote", "get-url", "whisk")
	if err != nil {
		return err
	}
	for _, args := range remoteCommands(cur.OK(), cur.Out(), gitURL) {
		res, err := s.gitRun(nil, args...)
		if err != nil {
			return err
		}
		if err := gitCheck("git remote", res); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) deployLive(client *api.Client, org, app string, ev api.DeployEvent, environment string) error {
	followed := map[string]any{}
	data := s.followed(client, org, app, ev.DeployID, followed)
	hooks := s.webhookURLs(client, org, app)
	setup, setupText := s.setupOf(ev.URL)
	view := liveReport(liveInputs{Ev: ev, Environment: environment, Page: secretsURL(s.dashboard(), org, app),
		CaughtUp: s.caughtUp, Fork: s.forkUpdate, Followed: followed, Hooks: hooks, Setup: setup})
	s.printer.Result(view.Result, func(w io.Writer) {
		fmt.Fprintf(w, "%s %s\n", s.printer.Good(view.Label), ev.URL)
		for _, line := range lo.Compact([]string{view.Started}) {
			fmt.Fprintln(w, line)
		}
		for _, line := range data {
			fmt.Fprintln(w, line)
		}
		for _, h := range hooks {
			fmt.Fprintf(w, "Webhook %s: %s\n", h["name"], h["url"])
		}
		for _, wa := range view.Warnings {
			fmt.Fprintf(w, "%s %s\n  %s\n", s.printer.Warn(wa.Code+":"), wa.Message, wa.Fix)
		}
		printSetup(w, setupText)
		for _, line := range lo.Compact([]string{view.Note}) {
			fmt.Fprintln(w, line)
		}
		for _, block := range lo.Compact([]*output.Error{view.Block}) {
			s.printer.Block(w, block)
		}
	})
	return nil
}

func (s *session) buildLog(client *api.Client, org, app string, want bool, buildID string) string {
	if !want {
		return ""
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	text, err := client.BuildLog(ctx, org, app, buildID)
	if err != nil {
		return ""
	}
	return text
}

func (s *session) deployFailure(client *api.Client, org, app string, ev api.DeployEvent) error {
	d, _ := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, ev.DeployID)
	settled := s.dataSettled(client, org, app, d)
	e := failureError(ev.Error, settled.Error, ev.DeployID, ev.Status)
	buildLog := s.buildLog(client, org, app, wantsBuildLog(e.Code, settled.BuildID), settled.BuildID)
	excerpt := excerptFrom(e.Code, settled.BuildID, buildLog, e.Details)
	report, text := failureReport(e, settled.Data, dataLines(settled.Data), settled.Hold, holdLines(settled.Hold), excerpt, s.json)
	for _, line := range text {
		fmt.Fprintln(s.env.Stderr, line)
	}
	return report
}

func rollbackCmd(s *session) *cobra.Command {
	c := rollbackCommand(func(cmd *cobra.Command, args []string) error {
		envName, _ := cmd.Flags().GetString("env")
		noWait, _ := cmd.Flags().GetBool("no-wait")
		withData, _ := cmd.Flags().GetBool("data")
		return s.rollback(args, envName, noWait, withData)
	})
	c.Flags().String("env", "", "environment to roll back (default production)")
	c.Flags().Bool("no-wait", false, "print the deploy id and exit")
	c.Flags().Bool("data", false, "put production's data back to just before the live version's migration too")
	return c
}

func (s *session) rollbackDeploy(client *api.Client, org, app string, req api.CreateDeployRequest, withData bool) (api.Deploy, error) {
	if withData {
		return api.Send(s.ctx, client, endpoints.RollbackWithData, api.RollbackWithData{Environment: req.Environment}, org, app)
	}
	return api.Send(s.ctx, client, endpoints.CreateDeploy, req, org, app)
}

func (s *session) rollback(args []string, envName string, noWait, withData bool) error {
	if refused := rollbackRefusal(withData, args); refused != nil {
		return refused
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := s.rollbackDeploy(client, org, app, rollbackRequest(envName, args), withData)
	if err != nil {
		return wrap(err)
	}
	s.followsData = d.Data != nil
	s.printer.Progress("%s", rollbackProgress(d, time.Local))
	if noWait {
		s.printer.Result(map[string]any{"deploy_id": d.ID, "status": d.Status, "commit_sha": d.CommitSHA, "environment": d.Environment}, func(w io.Writer) {
			fmt.Fprintf(w, "Rollback queued as deploy %s. Follow it with: whisk deploys info %s\n", d.ID, d.ID)
		})
		return nil
	}
	return s.waitForDeploy(client, org, app, d)
}
