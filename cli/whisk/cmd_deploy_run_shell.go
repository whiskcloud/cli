//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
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
	committed, err := s.gitRun(nil, commitArgs(s.identityArgs(), plan.Message)...)
	if err != nil {
		return err
	}
	return gitCheck("git commit", committed)
}

func (s *session) prepareRepo(opts deployOptions) (repoState, error) {
	fresh, err := s.ensureRepo()
	if err != nil {
		return repoState{}, err
	}
	dirty, err := s.dirtyFiles()
	if err != nil {
		return repoState{}, err
	}
	plan := planCommit(fresh, opts.Message, opts.CommitSet, opts.Commit, dirty)
	if err := s.carryOutCommit(plan); err != nil {
		return repoState{}, err
	}
	return s.headState(fresh, plan, dirty)
}

func (s *session) ensureRepo() (bool, error) {
	top, err := s.gitRun(nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return false, err
	}
	fresh := notARepo(top)
	return fresh, s.initRepo(fresh)
}

func (s *session) dirtyFiles() ([]string, error) {
	status, err := s.gitRun(nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	if err := gitCheck("git status", status); err != nil {
		return nil, err
	}
	dirty, local := splitLocal(gitcmd.ParseStatus(status.Stdout))
	for _, note := range localNotes(local) {
		s.printer.Progress("%s", note)
	}
	return dirty, nil
}

func (s *session) carryOutCommit(plan commitPlan) error {
	if plan.Block != nil {
		return plan.Block
	}
	if err := s.stage(plan.Commit, plan); err != nil {
		return err
	}
	for _, note := range plan.Notes {
		s.printer.Progress("%s", note)
	}
	return nil
}

func (s *session) headState(fresh bool, plan commitPlan, dirty []string) (repoState, error) {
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

type deploying struct {
	org, app string
	client   *api.Client
	cred     config.Credential
	gitURL   string
}

type pushSource struct {
	repo repoState
	plan pushPlan
	sha  string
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
	followed, data := s.followed(client, org, app, ev.DeployID)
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
	report, text := failureReport(e, settled.Data, dataLines(localZone(), settled.Data), settled.Hold, holdLines(localZone(), settled.Hold), excerpt, s.json)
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

func runDeployBuild(s *session, opts deployOptions) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := api.Send(s.ctx, client, endpoints.CreateDeploy, api.CreateDeployRequest{Environment: opts.Env, BuildID: opts.Build}, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Progress("Deploying build %s (%s) as deploy %s.", opts.Build, short(d.CommitSHA), d.ID)
	if opts.NoWait {
		s.printer.Result(createdDeploy(d), func(w io.Writer) {
			fmt.Fprintf(w, "Deploy %s queued. Follow it with: whisk deploys info %s\n", d.ID, d.ID)
		})
		return nil
	}
	return s.waitForDeploy(client, org, app, d)
}

func (s *session) doctorUnlessForced(force bool, org, app string, client *api.Client) error {
	if force {
		return nil
	}
	return s.doctorGate(org, app, client)
}

func (s *session) pushSHA(src string, repo repoState) (string, error) {
	if src == "HEAD" || src == repo.Branch {
		return repo.SHA, nil
	}
	res, err := s.gitRun(nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+src)
	if err != nil {
		return "", err
	}
	found := res.OK()
	if !found {
		return "", noLocalBranch(src)
	}
	return res.Out(), nil
}

func (s *session) deployOfPush(client *api.Client, org, app string, plan pushPlan, p pushedDeploy) (api.Deploy, error) {
	preview := strings.HasPrefix(plan.Environment, "preview:")
	if preview {
		started, err := api.Send(s.ctx, client, endpoints.StartPreview, apitypes.StartPreviewRequest{Branch: plan.Dst}, org, app)
		if err != nil {
			return api.Deploy{}, wrap(err)
		}
		return started.Deploy, nil
	}
	return s.locateDeploy(client, org, app, p.sb, p.outcome, p.sha, plan.Environment)
}

func runDeploy(s *session, opts deployOptions) error {
	t, err := s.deployingApp(opts.Force)
	if err != nil {
		return err
	}
	src, err := s.sourceToPush(opts)
	if err != nil {
		return err
	}
	pushed, d, err := s.pushForDeploy(t, src, opts)
	if err != nil {
		return err
	}
	return s.afterPush(t, src.plan, pushed, d, opts.NoWait)
}

func (s *session) deployingApp(force bool) (deploying, error) {
	org, app, err := s.target()
	if err != nil {
		return deploying{}, err
	}
	client, cred, err := s.client()
	if err != nil {
		return deploying{}, err
	}
	if err := s.doctorUnlessForced(force, org, app, client); err != nil {
		return deploying{}, err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return deploying{}, wrap(err)
	}
	if missing := noRepository(a.GitURL, org, app); missing != nil {
		return deploying{}, missing
	}
	if err := s.checkBoundRemote(org, app, a.GitURL); err != nil {
		return deploying{}, err
	}
	return deploying{org: org, app: app, client: client, cred: cred, gitURL: a.GitURL}, nil
}

func (s *session) sourceToPush(opts deployOptions) (pushSource, error) {
	repo, err := s.prepareRepo(opts)
	if err != nil {
		return pushSource{}, err
	}
	plan, err := planPush(opts.Env, opts.Branch, repo.Branch)
	if err != nil {
		return pushSource{}, err
	}
	sha, err := s.pushSHA(plan.Src, repo)
	if err != nil {
		return pushSource{}, err
	}
	return pushSource{repo: repo, plan: plan, sha: sha}, nil
}

func (s *session) pushForDeploy(t deploying, src pushSource, opts deployOptions) (pushedDeploy, api.Deploy, error) {
	if err := s.ensureRemote(t.gitURL); err != nil {
		return pushedDeploy{}, api.Deploy{}, err
	}
	s.setupGitHelper(t.gitURL)
	pushed, err := s.deployPush(t.client, t.cred, src.plan, src.sha, t.gitURL, src.repo, opts, t.org, t.app)
	if err != nil {
		return pushedDeploy{}, api.Deploy{}, err
	}
	if pushed.err != nil {
		return pushedDeploy{}, api.Deploy{}, s.pushFailed(t.client, t.org, t.app, src.plan.Environment, pushed.err)
	}
	d, err := s.deployOfPush(t.client, t.org, t.app, src.plan, pushed)
	if err != nil {
		return pushedDeploy{}, api.Deploy{}, err
	}
	return pushed, d, nil
}

func (s *session) afterPush(t deploying, plan pushPlan, pushed pushedDeploy, d api.Deploy, noWait bool) error {
	if noWait {
		result, text := queuedDeploy(d, pushed.sha, plan, s.caughtUp)
		s.printer.Result(result, func(w io.Writer) {
			_, _ = io.WriteString(w, text)
		})
		return nil
	}
	return s.waitForDeploy(t.client, t.org, t.app, d)
}
