package whisk

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/status"
)

func TestStalled(t *testing.T) {
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	phases := func(status string) []api.Phase {
		return []api.Phase{{Phase: "queued", At: at.Add(-time.Minute)}, {Phase: status, At: at}}
	}
	cases := []struct {
		name   string
		d      api.Deploy
		now    time.Time
		waited time.Duration
		want   bool
	}{
		{"building past the limit", api.Deploy{Status: "building", Phases: phases("building")}, at.Add(47 * time.Minute), 47 * time.Minute, true},
		{"building at the limit", api.Deploy{Status: "building", Phases: phases("building")}, at.Add(deployStallLimit), deployStallLimit, true},
		{"building inside the limit", api.Deploy{Status: "building", Phases: phases("building")}, at.Add(3 * time.Minute), 0, false},
		{"queued with no phases reads its creation", api.Deploy{Status: "queued", CreatedAt: at}, at.Add(time.Hour), time.Hour, true},
		{"starting is past the build, never this", api.Deploy{Status: "starting", Phases: phases("starting")}, at.Add(time.Hour), 0, false},
		{"live", api.Deploy{Status: "live", Phases: phases("live")}, at.Add(time.Hour), 0, false},
		{"no time at all", api.Deploy{Status: "building"}, at, 0, false},
	}
	for _, c := range cases {
		waited, got := stalled(c.d, c.now)
		if got != c.want || (got && waited != c.waited) {
			t.Errorf("%s: stalled = %v after %s, want %v after %s", c.name, got, waited, c.want, c.waited)
		}
	}
}

func TestStuckDeploy(t *testing.T) {
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	d := func(id, env string, status status.Deploy, since time.Duration) api.Deploy {
		return api.Deploy{ID: id, Environment: env, Status: status, Phases: []api.Phase{{Phase: string(status), At: at.Add(-since)}}}
	}
	cases := []struct {
		name    string
		deploys []api.Deploy
		env     string
		want    string
	}{
		{"none", nil, "production", ""},
		{"a fresh build is not stuck", []api.Deploy{d("d1", "production", "building", time.Minute)}, "production", ""},
		{"the stuck one", []api.Deploy{d("d2", "production", "queued", time.Minute), d("d1", "production", "building", time.Hour)}, "production", "d1"},
		{"the longest of two", []api.Deploy{d("d2", "production", "building", 30*time.Minute), d("d1", "production", "building", 2*time.Hour)}, "production", "d1"},
		{"another environment's does not count", []api.Deploy{d("d1", "preview:x", "building", time.Hour)}, "production", ""},
		{"finished ones do not count", []api.Deploy{d("d1", "production", "failed", time.Hour), d("d0", "production", "live", time.Hour)}, "production", ""},
	}
	for _, c := range cases {
		got, _, ok := stuckDeploy(c.deploys, c.env, at)
		if (c.want == "") == ok || (ok && got.ID != c.want) {
			t.Errorf("%s: got %q (%v), want %q", c.name, got.ID, ok, c.want)
		}
	}
}

func TestDeployInProgressError(t *testing.T) {
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	d := api.Deploy{ID: "01J9", Status: "building", Environment: "production", CommitSHA: "abc1234abc", Phases: []api.Phase{{Phase: "building", At: at}}}
	cases := []struct {
		name    string
		lead    string
		extra   map[string]any
		message string
	}{
		{"alone", "", nil, "Deploy 01J9 has been building for 47 minutes without finishing."},
		{"after a push", "git push lost its connection to the platform", map[string]any{"git": []string{"fatal: the remote end hung up unexpectedly"}},
			"git push lost its connection to the platform, and deploy 01J9 has been building for 47 minutes without finishing."},
	}
	for _, c := range cases {
		e := deployInProgress(d, 47*time.Minute, c.lead, c.extra)
		if e.Code != "DEPLOY_IN_PROGRESS" || e.Message != c.message {
			t.Errorf("%s: %s %q", c.name, e.Code, e.Message)
		}
		if !strings.Contains(e.Fix, "whisk deploys cancel 01J9") || !strings.Contains(e.Fix, "whisk deploys info 01J9") {
			t.Errorf("%s: fix %q", c.name, e.Fix)
		}
		if e.Details["deploy_id"] != "01J9" || e.Details["waited_seconds"] != 47*60 || e.Details["since"] != "2026-09-08T10:00:00Z" || e.Details["commit_sha"] != "abc1234abc" {
			t.Errorf("%s: details %v", c.name, e.Details)
		}
		if _, has := e.Details["git"]; has != (c.extra != nil) {
			t.Errorf("%s: git in details = %v", c.name, has)
		}
		if e.Docs != "https://skill.whisk.run/errors/DEPLOY_IN_PROGRESS" {
			t.Errorf("%s: docs %q", c.name, e.Docs)
		}
	}
}

func TestSpanWordsCLI(t *testing.T) {
	cases := map[time.Duration]string{
		45 * time.Second: "45 seconds",
		time.Minute:      "1 minute",
		47 * time.Minute: "47 minutes",
		3 * time.Hour:    "3 hours",
		72 * time.Hour:   "3 days",
	}
	for d, want := range cases {
		if got := spanWords(d); got != want {
			t.Errorf("spanWords(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestUpToDatePlan(t *testing.T) {
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	deploy := func(st status.Deploy) api.Deploy {
		return api.Deploy{ID: "d-rb", Status: st, Phases: []api.Phase{{Phase: string(st), At: at}}}
	}
	for _, c := range []struct {
		name   string
		d      api.Deploy
		found  bool
		now    time.Time
		action upToDateAction
		waited time.Duration
		note   string
	}{
		{"live", deploy("live"), true, at.Add(time.Hour), useLive, 0, "Nothing new to push; abc1234 is deploy d-rb (live)."},
		{"building too long", deploy("building"), true, at.Add(47 * time.Minute), failStuck, 47 * time.Minute, ""},
		{"queued too long", deploy("queued"), true, at.Add(deployStallLimit), failStuck, deployStallLimit, ""},
		{"building a moment", deploy("building"), true, at.Add(3 * time.Minute), followBuilding, 3 * time.Minute, "Nothing new to push; abc1234 is deploy d-rb (building for 3 minutes); following it."},
		{"starting is followed however long", deploy("starting"), true, at.Add(time.Hour), followBuilding, time.Hour, "Nothing new to push; abc1234 is deploy d-rb (starting for 60 minutes); following it."},
		{"failed is deployed again", deploy("failed"), true, at.Add(time.Minute), redeploy, 0, "Nothing new to push; deploying abc1234 again."},
		{"none for the commit", api.Deploy{}, false, at, redeploy, 0, "Nothing new to push; deploying abc1234 again."},
	} {
		v := upToDatePlan(c.d, c.found, c.now)
		if v.Action != c.action || v.Waited != c.waited {
			t.Errorf("%s: %+v", c.name, v)
			continue
		}
		if c.note != "" && upToDateNote(v, "abc1234abc", c.d) != c.note {
			t.Errorf("%s: note %q", c.name, upToDateNote(v, "abc1234abc", c.d))
		}
	}
	if got := upToDateNote(upToDateVerdict{Action: redeploy}, "abc1234abc", api.Deploy{}); got != "Nothing new to push; deploying abc1234 again." {
		t.Errorf("%q", got)
	}
}

func TestExplainPushFailure(t *testing.T) {
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	stuck := api.Deploy{ID: "d-stuck", Environment: "production", Status: "building", Phases: []api.Phase{{Phase: "building", At: at.Add(-47 * time.Minute)}}}
	fresh := api.Deploy{ID: "d-fresh", Environment: "production", Status: "building", Phases: []api.Phase{{Phase: "building", At: at.Add(-time.Minute)}}}
	hungUp := output.New("PLATFORM_UNAVAILABLE", "git push failed", "retry", map[string]any{"git": []string{"fatal: the remote end hung up unexpectedly"}, "summary": "s"})
	noGit := output.New("PLATFORM_UNAVAILABLE", "unreachable", "retry", nil)
	other := output.New("INVALID_REQUEST", "rejected", "fix", map[string]any{"git": []string{"x"}})
	for _, c := range []struct {
		name    string
		err     error
		deploys []api.Deploy
		listErr error
		env     string
		want    string
	}{
		{"a hung-up push and a stuck deploy", hungUp, []api.Deploy{fresh, stuck}, nil, "production", "DEPLOY_IN_PROGRESS"},
		{"a stuck deploy in another environment", hungUp, []api.Deploy{stuck}, nil, "preview:x", ""},
		{"only a fresh deploy", hungUp, []api.Deploy{fresh}, nil, "production", ""},
		{"no deploys", hungUp, nil, nil, "production", ""},
		{"the list could not be read", hungUp, []api.Deploy{stuck}, errors.New("timeout"), "production", ""},
		{"no git details", noGit, []api.Deploy{stuck}, nil, "production", ""},
		{"another failure", other, []api.Deploy{stuck}, nil, "production", ""},
		{"not an output error", errors.New("boom"), []api.Deploy{stuck}, nil, "production", ""},
	} {
		got := explainPushFailure(c.err, c.deploys, c.listErr, c.env, at)
		if c.want == "" {
			if !errors.Is(got, c.err) {
				t.Errorf("%s: the original error was replaced: %v", c.name, got)
			}
			continue
		}
		var e *output.Error
		if !errors.As(got, &e) || e.Code != c.want || e.Message != "git push lost its connection to the platform, and deploy d-stuck has been building for 47 minutes without finishing." ||
			e.Details["deploy_id"] != "d-stuck" || e.Details["git"] == nil || e.Details["summary"] != "s" || !strings.Contains(e.Fix, "whisk deploys cancel d-stuck") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if !hungUpPush(hungUp) || hungUpPush(noGit) || hungUpPush(other) || hungUpPush(nil) {
		t.Error("hungUpPush")
	}
}

func TestLocateDecisions(t *testing.T) {
	for _, c := range []struct {
		name    string
		id      string
		hook    bool
		outcome gitcmd.PushOutcome
		want    locateKind
	}{
		{"the hook named the deploy", "d1", false, gitcmd.PushUpToDate, locateByID},
		{"the hook named it and failed", "d1", true, 0, locateByID},
		{"the hook refused", "", true, gitcmd.PushUpToDate, locateHookError},
		{"nothing new to push", "", false, gitcmd.PushUpToDate, locateUpToDate},
		{"a new push waits for its deploy", "", false, 0, locatePoll},
	} {
		if got := locateKindOf(c.id, c.hook, c.outcome); got != c.want {
			t.Errorf("%s: %d", c.name, got)
		}
	}
	if idLookupOf(nil) != idFound || idLookupOf(&api.Error{Code: "NOT_FOUND"}) != idUnlisted || idLookupOf(&api.Error{Code: "PLATFORM_UNAVAILABLE"}) != idFailed || idLookupOf(errors.New("x")) != idFailed {
		t.Error("idLookupOf")
	}
	if d := unlistedDeploy("d1", "abc", "production"); d.ID != "d1" || d.CommitSHA != "abc" || d.Environment != "production" {
		t.Errorf("%+v", d)
	}
	at := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		found bool
		now   time.Time
		want  pollKind
	}{{true, at.Add(time.Hour), pollFound}, {false, at.Add(-time.Second), pollWait}, {false, at, pollWait}, {false, at.Add(time.Second), pollTimeout}} {
		if got := pollAction(c.found, c.now, at); got != c.want {
			t.Errorf("pollAction(%v, %s) = %d", c.found, c.now, got)
		}
	}
	e := deployNeverAppeared("abc1234abc", "production")
	if e.Code != "PLATFORM_UNAVAILABLE" || e.Message != "The push succeeded but no deploy for abc1234 appeared within 30 seconds." || e.Details["environment"] != "production" {
		t.Errorf("%+v", e)
	}
}
