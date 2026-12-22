package whisk

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/status"
)

const deployStallLimit = 25 * time.Minute

func phaseSince(d api.Deploy) time.Time {
	if n := len(d.Phases); n > 0 && !d.Phases[n-1].At.IsZero() {
		return d.Phases[n-1].At
	}
	return d.CreatedAt
}

func stalled(d api.Deploy, now time.Time) (time.Duration, bool) {
	if d.Status != status.DeployQueued && d.Status != status.DeployBuilding {
		return 0, false
	}
	since := phaseSince(d)
	if since.IsZero() {
		return 0, false
	}
	waited := now.Sub(since)
	return waited, waited >= deployStallLimit
}

func stuckDeploy(deploys []api.Deploy, environment string, now time.Time) (api.Deploy, time.Duration, bool) {
	stuck := lo.FilterMap(deploys, func(d api.Deploy, _ int) (waiting, bool) {
		if environment != "" && d.Environment != environment {
			return waiting{}, false
		}
		waited, is := stalled(d, now)
		return waiting{d: d, waited: waited}, is && waited > 0
	})
	if len(stuck) == 0 {
		return api.Deploy{}, 0, false
	}
	longest := slices.MaxFunc(stuck, func(a, b waiting) int { return cmp.Compare(a.waited, b.waited) })
	return longest.d, longest.waited, true
}

type waiting struct {
	d      api.Deploy
	waited time.Duration
}

func spanWords(d time.Duration) string {
	unit := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	switch {
	case d < time.Minute:
		return unit(int(d.Seconds()), "second")
	case d < 2*time.Hour:
		return unit(int(d.Minutes()), "minute")
	case d < 48*time.Hour:
		return unit(int(d.Hours()), "hour")
	}
	return unit(int(d.Hours()/24), "day")
}

func deployInProgress(d api.Deploy, waited time.Duration, lead string, extra map[string]any) *output.Error {
	details := lo.Assign(
		map[string]any{"deploy_id": d.ID, "status": d.Status, "environment": d.Environment, "since": phaseSince(d).UTC().Format(time.RFC3339), "waited_seconds": int(waited.Seconds())},
		entry("commit_sha", d.CommitSHA != "", d.CommitSHA),
		extra,
	)
	what := fmt.Sprintf("deploy %s has been %s for %s without finishing", d.ID, d.Status, spanWords(waited))
	fix := fmt.Sprintf("Wait for it with whisk deploys info %s, or cancel it with whisk deploys cancel %s and run whisk deploy again.", d.ID, d.ID)
	return output.New("DEPLOY_IN_PROGRESS", inProgressMessage(lead, what), fix, details)
}

func inProgressMessage(lead, what string) string {
	if lead != "" {
		return lead + ", and " + what + "."
	}
	return "D" + what[1:] + "."
}

func hungUpPush(err error) bool {
	var e *output.Error
	return errors.As(err, &e) && e.Code == "PLATFORM_UNAVAILABLE" && e.Details["git"] != nil
}

func explainPushFailure(err error, deploys []api.Deploy, listErr error, environment string, now time.Time) error {
	var e *output.Error
	if !hungUpPush(err) || listErr != nil || !errors.As(err, &e) {
		return err
	}
	d, waited, ok := stuckDeploy(deploys, environment, now)
	if !ok {
		return err
	}
	return deployInProgress(d, waited, "git push lost its connection to the platform", map[string]any{"git": e.Details["git"], "summary": e.Details["summary"]})
}

const deployAppearWait = 30 * time.Second

type locateKind int

const (
	locateByID locateKind = iota
	locateHookError
	locateUpToDate
	locatePoll
)

func locateKindOf(deployID string, hookError bool, outcome gitcmd.PushOutcome) locateKind {
	switch {
	case deployID != "":
		return locateByID
	case hookError:
		return locateHookError
	case outcome == gitcmd.PushUpToDate:
		return locateUpToDate
	}
	return locatePoll
}

type idLookup int

const (
	idFound idLookup = iota
	idUnlisted
	idFailed
)

func idLookupOf(err error) idLookup {
	switch {
	case err == nil:
		return idFound
	case api.IsCode(err, "NOT_FOUND"):
		return idUnlisted
	}
	return idFailed
}

type upToDateAction int

const (
	useLive upToDateAction = iota
	failStuck
	followBuilding
	redeploy
)

type upToDateVerdict struct {
	Action upToDateAction
	Waited time.Duration
}

func upToDatePlan(d api.Deploy, found bool, now time.Time) upToDateVerdict {
	if found && d.Status == status.DeployLive {
		return upToDateVerdict{Action: useLive}
	}
	if found && !api.Terminal(d.Status) {
		if waited, stuck := stalled(d, now); stuck {
			return upToDateVerdict{Action: failStuck, Waited: waited}
		}
		return upToDateVerdict{Action: followBuilding, Waited: now.Sub(phaseSince(d))}
	}
	return upToDateVerdict{Action: redeploy}
}

func upToDateNote(v upToDateVerdict, sha string, d api.Deploy) string {
	switch v.Action {
	case useLive:
		return fmt.Sprintf("Nothing new to push; %s is deploy %s (%s).", short(sha), d.ID, d.Status)
	case followBuilding:
		return fmt.Sprintf("Nothing new to push; %s is deploy %s (%s for %s); following it.", short(sha), d.ID, d.Status, spanWords(v.Waited))
	case failStuck, redeploy:
	}
	return fmt.Sprintf("Nothing new to push; deploying %s again.", short(sha))
}

type pollKind int

const (
	pollFound pollKind = iota
	pollTimeout
	pollWait
)

func pollAction(found bool, now, deadline time.Time) pollKind {
	switch {
	case found:
		return pollFound
	case now.After(deadline):
		return pollTimeout
	}
	return pollWait
}

func deployNeverAppeared(sha, environment string) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", fmt.Sprintf("The push succeeded but no deploy for %s appeared within 30 seconds.", short(sha)), "Run whisk deploys list to see whether it started; if it did not, run whisk deploy again.", map[string]any{"commit_sha": sha, "environment": environment})
}

func unlistedDeploy(id, sha, environment string) api.Deploy {
	return api.Deploy{ID: id, CommitSHA: sha, Environment: environment}
}

func locateKindFrom(sb gitcmd.Sideband, outcome gitcmd.PushOutcome) locateKind {
	return locateKindOf(sb.DeployID, sb.Error != nil, outcome)
}
