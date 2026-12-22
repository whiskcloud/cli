//purity:shell

package whisk

import (
	"context"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) stuckCandidates(client *api.Client, org, app string, err error) ([]api.Deploy, error) {
	hungUp := hungUpPush(err)
	if hungUp {
		ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		defer cancel()
		return client.ListDeploys(ctx, org, app, 20)
	}
	return nil, nil
}

func (s *session) pushFailed(client *api.Client, org, app, environment string, err error) error {
	deploys, lerr := s.stuckCandidates(client, org, app, err)
	return explainPushFailure(err, deploys, lerr, environment, s.now())
}

func (s *session) findDeploy(client *api.Client, org, app, sha, environment string) (api.Deploy, bool, error) {
	deploys, err := client.ListDeploys(s.ctx, org, app, 20)
	if err != nil {
		return api.Deploy{}, false, wrap(err)
	}
	d, ok := latestForCommit(deploys, sha, environment)
	return d, ok, nil
}

func (s *session) locateByID(client *api.Client, org, app, id, sha, environment string) (api.Deploy, error) {
	d, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id)
	lookup := idLookupOf(err)
	switch lookup {
	case idFound:
		return d, nil
	case idUnlisted:
		return unlistedDeploy(id, sha, environment), nil
	case idFailed:
	}
	return d, wrap(err)
}

func (s *session) locateUpToDate(client *api.Client, org, app, sha, environment string) (api.Deploy, error) {
	d, ok, err := s.findDeploy(client, org, app, sha, environment)
	if err != nil {
		return d, err
	}
	verdict := upToDatePlan(d, ok, s.now())
	switch verdict.Action {
	case failStuck:
		return d, deployInProgress(d, verdict.Waited, "", nil)
	case redeploy:
		s.printer.Progress("%s", upToDateNote(verdict, sha, d))
		again, err := api.Send(s.ctx, client, endpoints.CreateDeploy, api.CreateDeployRequest{CommitSHA: sha, Environment: environment}, org, app)
		return again, wrap(err)
	case useLive, followBuilding:
	}
	s.printer.Progress("%s", upToDateNote(verdict, sha, d))
	return d, nil
}

func (s *session) pollForDeploy(client *api.Client, org, app, sha, environment string, deadline time.Time) (api.Deploy, error) {
	d, ok, err := s.findDeploy(client, org, app, sha, environment)
	if err != nil {
		return d, err
	}
	action := pollAction(ok, time.Now(), deadline)
	switch action {
	case pollFound:
		return d, nil
	case pollTimeout:
		return api.Deploy{}, deployNeverAppeared(sha, environment)
	case pollWait:
	}
	if err := s.sleep(time.Second); err != nil {
		return api.Deploy{}, err
	}
	return s.pollForDeploy(client, org, app, sha, environment, deadline)
}

func (s *session) locateDeploy(client *api.Client, org, app string, sb gitcmd.Sideband, outcome gitcmd.PushOutcome, sha, environment string) (api.Deploy, error) {
	kind := locateKindFrom(sb, outcome)
	if err := hookRefusal(kind, sb.Error); err != nil {
		return api.Deploy{}, err
	}
	switch kind {
	case locateByID:
		return s.locateByID(client, org, app, sb.DeployID, sha, environment)
	case locateUpToDate:
		return s.locateUpToDate(client, org, app, sha, environment)
	case locatePoll, locateHookError:
	}
	return s.pollForDeploy(client, org, app, sha, environment, time.Now().Add(deployAppearWait))
}
