//purity:shell

package whisk

import (
	"context"
	"errors"
	"time"

	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/status"

	"github.com/whisk-run/cli/internal/api"
)

func (s *session) sleep(d time.Duration) error {
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (s *session) waitForDeploy(client *api.Client, org, app string, d api.Deploy) error {
	finished := api.Terminal(d.Status)
	if finished {
		ev, err := s.eventFromDeploy(client, org, app, d)
		if err != nil {
			return err
		}
		printEvent(s, ev)
		return s.finishDeploy(client, org, app, ev, d.Environment)
	}
	ev, err := s.followDeploy(client, org, app, d.ID)
	if err != nil {
		return err
	}
	return s.finishDeploy(client, org, app, ev, d.Environment)
}

type deployStream struct {
	s    *session
	seen map[string]bool
	last api.DeployEvent
	got  bool
}

func (w *deployStream) show(ev api.DeployEvent) {
	key := phaseKey(ev)
	shown := w.seen[key]
	if shown {
		return
	}
	w.seen[key] = true
	printEvent(w.s, ev)
}

func (w *deployStream) take(ev api.DeployEvent) error {
	w.last, w.got = ev, true
	w.show(ev)
	return nil
}

func (s *session) followDeploy(client *api.Client, org, app, id string) (api.DeployEvent, error) {
	seen := map[string]bool{}
	end := over.While(following{}, following.going, func(f following) following {
		return s.followOnce(client, org, app, id, seen, f)
	})
	return end.last, end.err
}

func (s *session) followOnce(client *api.Client, org, app, id string, seen map[string]bool, before following) following {
	stream := &deployStream{s: s, seen: seen}
	done, err := client.DeployEvents(s.ctx, org, app, id, stream.take)
	f := before.seeing(stream.last, stream.got)
	if done {
		return f.stop(nil)
	}
	if err != nil {
		var u *api.Unavailable
		away := errors.As(err, &u)
		dropped := f.dropped(away, stream.got, wrap(err))
		if dropped.stopped {
			return dropped
		}
		return s.pollDeploy(client, org, app, id, stream, dropped)
	}
	return s.pollDeploy(client, org, app, id, stream, f)
}

func (s *session) pollDeploy(client *api.Client, org, app, id string, stream *deployStream, f following) following {
	d, derr := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id)
	finished := derr == nil && api.Terminal(d.Status)
	if finished {
		ev, err := s.eventFromDeploy(client, org, app, d)
		if err != nil {
			return f.stop(err)
		}
		stream.show(ev)
		return f.ending(ev)
	}
	if err := s.sleep(time.Second); err != nil {
		return f.stop(err)
	}
	return f
}

func (s *session) eventFromDeploy(client *api.Client, org, app string, d api.Deploy) (api.DeployEvent, error) {
	ev := eventOf(d, time.Now())
	live := d.Status == status.DeployLive
	if !live {
		return ev, nil
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return ev, wrap(err)
	}
	envs, err := s.environmentsIf(namedEnvironment(d.Environment), client, org, app)
	if err != nil {
		return liveEvent(ev, a, d, nil), wrap(err)
	}
	return liveEvent(ev, a, d, envs), nil
}

func (s *session) environmentsIf(wanted bool, client *api.Client, org, app string) ([]api.Environment, error) {
	if !wanted {
		return nil, nil
	}
	return api.All(s.ctx, client, endpoints.ListEnvironments, org, app)
}

func (s *session) finishDeploy(client *api.Client, org, app string, ev api.DeployEvent, environment string) error {
	switch ev.Status {
	case status.DeployLive:
		return s.deployLive(client, org, app, ev, environment)
	case status.DeployBlocked:
		return s.deployBlocked(client, org, app, ev)
	case status.DeploySuperseded, status.DeployFailed, status.DeployRolledBack, status.DeployCancelled,
		status.DeployQueued, status.DeployBuilding, status.DeployRehearsing, status.DeployRestoring, status.DeploySnapshotting, status.DeployMigrating,
		status.DeployStarting, status.DeployHealthChecking, status.DeploySwitching, status.DeployDraining:
	}
	return s.deployNotLive(client, org, app, ev, environment)
}

func (s *session) deployNotLive(client *api.Client, org, app string, ev api.DeployEvent, environment string) error {
	superseded := ev.Status == status.DeploySuperseded
	if superseded {
		return s.deploySuperseded(ev, environment)
	}
	return s.deployFailure(client, org, app, ev)
}

func (s *session) webhookURLs(client *api.Client, org, app string) []map[string]string {
	m, err := loadManifest(s.env.Dir)
	expected := hooksExpected(m, err)
	if !expected {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	sources, err := client.ListWebhooks(ctx, org, app)
	if err != nil {
		return nil
	}
	return hookRows(sources)
}

const dataSettleWait = 3 * time.Minute

type settling struct {
	d    api.Deploy
	done bool
}

func (s *session) dataSettled(client *api.Client, org, app string, d api.Deploy) api.Deploy {
	deadline := time.Now().Add(dataSettleWait)
	more := func(st settling) bool { return !st.done && unsettled(st.d) && time.Now().Before(deadline) }
	return over.While(settling{d: d}, more, func(st settling) settling {
		select {
		case <-s.ctx.Done():
			return settling{d: st.d, done: true}
		case <-time.After(2 * time.Second):
		}
		next, err := api.Call(s.ctx, client, endpoints.GetDeploy, org, app, st.d.ID)
		if err != nil {
			return settling{d: st.d, done: true}
		}
		return settling{d: next}
	}).d
}
