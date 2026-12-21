package whisk

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func TestPlanCommit(t *testing.T) {
	dirty := []string{"src/app.ts"}
	for _, c := range []struct {
		name      string
		fresh     bool
		given     string
		set, flag bool
		dirty     []string
		commit    bool
		message   string
		block     string
		notes     []string
	}{
		{"a fresh repository commits everything", true, "", false, false, dirty, true, "whisk deploy", "", []string{`Committed 1 file(s) as "whisk deploy".`}},
		{"a message commits", false, "  Add a CSV export to the jobs page ", false, false, dirty, true, "Add a CSV export to the jobs page", "", []string{`Committed 1 file(s) as "Add a CSV export to the jobs page".`}},
		{"uncommitted changes without a reason to commit", false, "", false, false, dirty, false, "whisk deploy", "INVALID_REQUEST", nil},
		{"--commit commits", false, "", true, true, dirty, true, "whisk deploy", "", []string{`Committed 1 file(s) as "whisk deploy".`}},
		{"--commit=false refuses even for a fresh repository", true, "", true, false, dirty, false, "whisk deploy", "INVALID_REQUEST", nil},
		{"--commit=false refuses even with a message", false, "msg", true, false, dirty, false, "msg", "INVALID_REQUEST", nil},
		{"a clean repository only pushes", false, "", false, false, nil, false, "whisk deploy", "", nil},
		{"a message with nothing to commit is said to be ignored", false, "Ignored", false, false, nil, false, "Ignored", "", []string{"Nothing to commit, so the deploy shows the last commit's message, not --message."}},
	} {
		got := planCommit(c.fresh, c.given, c.set, c.flag, c.dirty)
		code := ""
		if got.Block != nil {
			code = got.Block.Code
		}
		if got.Commit != c.commit || got.Message != c.message || code != c.block || !reflect.DeepEqual(got.Notes, c.notes) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	e := planCommit(false, "", false, false, []string{"a", "b", "c", "d", "e", "f", "g"}).Block
	if e.Message != "7 file(s) have uncommitted changes: a, b, c, d, e and 2 more." || !strings.Contains(e.Fix, "whisk deploy -m") || len(e.Details["uncommitted"].([]string)) != 7 {
		t.Errorf("%+v", e)
	}
}

func TestGitSteps(t *testing.T) {
	if got := identityFlags(false); strings.Join(got, " ") != "-c user.name=whisk -c user.email=whisk@localhost" {
		t.Errorf("identity %v", got)
	}
	if identityFlags(true) != nil {
		t.Error("a known email needs no identity")
	}
	have, none := gitcmd.Result{Stdout: "ana@acme.example\n"}, gitcmd.Result{ExitCode: 1}
	for _, c := range []struct {
		res  gitcmd.Result
		err  error
		want bool
	}{{have, nil, true}, {none, nil, false}, {gitcmd.Result{}, nil, false}, {have, errors.New("x"), false}} {
		if emailKnown(c.res, c.err) != c.want {
			t.Errorf("emailKnown(%+v, %v)", c.res, c.err)
		}
	}
	if got := commitArgs(identityFlags(false), "msg"); strings.Join(got, " ") != "-c user.name=whisk -c user.email=whisk@localhost commit --quiet -m msg" {
		t.Errorf("commit %v", got)
	}
	if got := commitArgs(nil, "msg"); strings.Join(got, " ") != "commit --quiet -m msg" {
		t.Errorf("commit %v", got)
	}
	if got := stageArgs(); strings.Join(got, " ") != "add --all -- :(top) :(top,exclude,glob)**/.whisk/dev/**" {
		t.Errorf("stage %v", got)
	}
	if committedCount(commitPlan{Commit: true}, []string{"a", "b"}) != 2 || committedCount(commitPlan{}, []string{"a"}) != 0 {
		t.Error("committedCount")
	}
	if !notARepo(gitcmd.Result{ExitCode: 128}) || notARepo(gitcmd.Result{}) {
		t.Error("notARepo")
	}
	if headCheck(gitcmd.Result{}) != nil {
		t.Error("a commit exists")
	}
	if e := headCheck(gitcmd.Result{ExitCode: 1}); e == nil || !strings.Contains(e.Error(), "no commits") {
		t.Errorf("no commits: %v", e)
	}
	if gitCheck("git add", gitcmd.Result{}) != nil || gitCheck("git add", gitcmd.Result{ExitCode: 1, Stderr: "boom\n"}).Error() != "git add failed (exit 1): boom" {
		t.Error("gitCheck")
	}
	if branchOf(gitcmd.Result{Stdout: "main\n"}, nil) != "main" || branchOf(gitcmd.Result{ExitCode: 1}, nil) != "" || branchOf(gitcmd.Result{Stdout: "main"}, errors.New("x")) != "" {
		t.Error("branchOf")
	}
	if got := localNotes(nil); got != nil {
		t.Errorf("no local files: %v", got)
	}
	if got := localNotes([]string{".whisk/dev/secrets.env"}); len(got) != 1 || !strings.HasPrefix(got[0], "Leaving 1 file(s) under .whisk/dev/ out of the commit: .whisk/dev/secrets.env.") {
		t.Errorf("local files: %v", got)
	}
}

func TestRemoteCommands(t *testing.T) {
	url := "https://git.whisk.run/01J/a1.git"
	for _, c := range []struct {
		name    string
		exists  bool
		current string
		want    [][]string
	}{
		{"no remote yet", false, "", [][]string{{"remote", "add", "whisk", url}}},
		{"a remote that points elsewhere", true, "https://git.whisk.run/other.git", [][]string{{"remote", "set-url", "whisk", url}}},
		{"a remote that is right", true, url, nil},
	} {
		if got := remoteCommands(c.exists, c.current, url); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestGateDoctorLeavesUnknownKeysToThePlatform(t *testing.T) {
	unknown := doctor.Finding{Rule: "W002", Level: "error", Message: "/propose_secrets: unknown key propose_secrets; did you mean secrets"}
	other := doctor.Finding{Rule: "W002", Level: "error", Message: "/name: must match pattern"}
	got := gateDoctor(doctor.Report{Errors: 1, Findings: []doctor.Finding{unknown}})
	if got.Block != nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "propose_secrets in whisk.yaml") || !strings.Contains(got.Notes[0], "whisk update") {
		t.Errorf("unknown key alone: %+v", got)
	}
	if got := gateDoctor(doctor.Report{Errors: 2, Findings: []doctor.Finding{unknown, other}}); got.Block == nil {
		t.Errorf("another error still blocks: %+v", got)
	}
}

func TestGateDoctor(t *testing.T) {
	observe := doctor.Finding{Rule: "W140"}
	staff := doctor.Finding{Rule: "W180", File: "src/admin.ts"}
	got := gateDoctor(doctor.Report{Warnings: 2, Findings: []doctor.Finding{observe, staff}})
	if got.Block != nil || len(got.Notes) != 3 || got.Notes[0] != "Doctor: 2 warning(s); whisk doctor lists them." || !strings.HasPrefix(got.Notes[1], "Not set up: errors.") || !strings.Contains(got.Notes[2], "src/admin.ts") {
		t.Errorf("warnings: %+v", got)
	}
	if got := gateDoctor(doctor.Report{}); got.Block != nil || len(got.Notes) != 0 {
		t.Errorf("clean: %+v", got)
	}
	got = gateDoctor(doctor.Report{Errors: 1, Warnings: 3})
	e := got.Block
	if e == nil || e.Code != "DOCTOR_FAILED" || output.ExitCode(e) != 3 || e.Message != "1 error(s) must be fixed before deploying." || !strings.Contains(e.Fix, "--force") ||
		e.Details["errors"] != 1 || e.Details["warnings"] != 3 || e.Details["findings"] == nil || len(got.Notes) != 0 {
		t.Errorf("errors: %+v", got)
	}
}

func TestLiveReport(t *testing.T) {
	ms := int64(7312)
	ev := api.DeployEvent{DeployID: "d-new", URL: "https://crm--acme.whisk.page", Unset: []string{"STRIPE_SECRET_KEY", "SLACK_WEBHOOK_URL"}, StartMS: &ms}
	view := liveReport(liveInputs{Ev: ev, Environment: "production", Page: "https://whisk.run/o/acme/apps/crm/secrets"})
	r := view.Result
	if r["deploy_id"] != "d-new" || r["status"] != "live" || r["url"] != ev.URL || r["environment"] != "production" || r["start_ms"] != int64(7312) || r["note"] != nil {
		t.Errorf("result %v", r)
	}
	nh := r["needs_human"].(map[string]any)
	if nh["code"] != "NEEDS_HUMAN" || nh["details"].(map[string]any)["url"] != "https://whisk.run/o/acme/apps/crm/secrets?set=STRIPE_SECRET_KEY,SLACK_WEBHOOK_URL" || len(nh["details"].(map[string]any)["names"].([]string)) != 2 {
		t.Errorf("needs_human %v", nh)
	}
	if view.Label != "Live:" || view.Started != "Started in 7.3 s" || view.Note != "" || view.Block == nil || len(view.Warnings) != 0 || r["warnings"] == nil {
		t.Errorf("view %+v", view)
	}
	for _, key := range []string{"caught_up", "webhooks", "setup", "data", "hold"} {
		if _, has := r[key]; has {
			t.Errorf("%s present without a reason", key)
		}
	}

	preview := liveReport(liveInputs{Ev: api.DeployEvent{DeployID: "d-preview", URL: "https://crm--acme--feature-x.whisk.page"}, Environment: "preview:feature-x"})
	if preview.Label != "Preview live:" || preview.Started != "" || preview.Block != nil || preview.Result["note"] != previewNote("preview:feature-x") || preview.Result["needs_human"] != nil || preview.Result["start_ms"] != nil {
		t.Errorf("preview %+v", preview)
	}

	hooks := []map[string]string{{"name": "stripe", "url": "https://x"}}
	full := liveReport(liveInputs{Ev: api.DeployEvent{Warnings: []api.Warning{{Code: "W1"}}}, CaughtUp: map[string]any{"commits": 2}, Fork: map[string]any{"fork": "yes", "status": "ignored"}, Followed: map[string]any{"data": "kept"}, Hooks: hooks, Setup: map[string]any{"ready": false}})
	if full.Result["caught_up"].(map[string]any)["commits"] != 2 || full.Result["fork"] != "yes" || full.Result["data"] != "kept" || full.Result["webhooks"] == nil || full.Result["setup"] == nil || len(full.Warnings) != 1 {
		t.Errorf("full %v", full.Result)
	}
	if full.Result["status"] != "ignored" {
		t.Errorf("the fork update is merged over the base: %v", full.Result["status"])
	}
	if _, has := full.Result["environment"]; has {
		t.Error("no environment named")
	}
}

func TestSupersededResult(t *testing.T) {
	got := supersededResult(api.DeployEvent{DeployID: "d-old", Status: "superseded"}, "production")
	if got["deploy_id"] != "d-old" || fmt.Sprint(got["status"]) != "superseded" || got["environment"] != "production" || got["note"] != "A newer deploy of this environment replaced this one. Follow it with whisk deploys." {
		t.Errorf("%v", got)
	}
	if _, has := supersededResult(api.DeployEvent{}, "")["environment"]; has {
		t.Error("environment without a name")
	}
}

func TestFailureError(t *testing.T) {
	build := &werrors.Detail{Code: "BUILD_FAILED", Message: "The build failed at step 5 of 9 (npm ci).", Fix: "Read the log excerpt.", Docs: "https://skill.whisk.run/errors/BUILD_FAILED", Details: map[string]any{"build_id": "b1", "step": "npm ci"}}
	platform := &werrors.Detail{Code: "PLATFORM_UNAVAILABLE", Message: "m", Fix: "f"}
	for _, c := range []struct {
		name         string
		ev, deployed *werrors.Detail
		code         string
		exit         int
		detail       string
	}{
		{"the stream's error wins", build, platform, "BUILD_FAILED", 6, "b1"},
		{"the deploy's error when the stream has none", nil, build, "BUILD_FAILED", 6, "b1"},
		{"a platform fault exits as unavailable", platform, nil, "PLATFORM_UNAVAILABLE", 5, ""},
		{"none recorded", nil, nil, "DEPLOY_FAILED", 6, ""},
	} {
		e := failureError(c.ev, c.deployed, "d-fail", "failed")
		if e.Code != c.code || e.Exit != c.exit || e.Details["deploy_id"] != "d-fail" || e.Details["status"] == nil || (c.detail != "" && e.Details["build_id"] != c.detail) {
			t.Errorf("%s: %+v", c.name, e)
		}
	}
	none := failureError(nil, nil, "d-fail", "failed")
	if none.Message != "Deploy d-fail ended with status failed and no error was recorded." || none.Fix != "Run whisk deploys info d-fail for the phases, fix the cause, and run whisk deploy again." {
		t.Errorf("%+v", none)
	}
	if build.Details["deploy_id"] != nil {
		t.Error("the detail the platform sent was changed")
	}
}

func TestFailureReport(t *testing.T) {
	base := failureError(nil, &werrors.Detail{Code: "BUILD_FAILED", Message: "m", Fix: "f"}, "d1", "failed")
	data := &apitypes.DataRollback{State: apitypes.DataRollbackUnchanged}
	hold := &apitypes.UpdateHold{}
	excerpt := []string{"line 49", "line 50"}
	e, text := failureReport(base, data, []string{"data: x"}, hold, []string{"hold: y"}, excerpt, false)
	want := []string{"data: x", "hold: y", "--- last 2 line(s) of the log ---", "line 49", "line 50", "---"}
	if !reflect.DeepEqual(text, want) || e.Details["data"] != data || e.Details["hold"] != hold || !reflect.DeepEqual(e.Details["log"], excerpt) || e.Code != "BUILD_FAILED" {
		t.Errorf("%v %+v", text, e)
	}
	e, text = failureReport(base, data, []string{"data: x"}, nil, nil, excerpt, true)
	if len(text) != 0 || e.Details["data"] != data || e.Details["log"] == nil {
		t.Errorf("json prints nothing but keeps the details: %v %+v", text, e)
	}
	e, text = failureReport(base, nil, nil, nil, nil, nil, false)
	if len(text) != 0 || len(e.Details) != len(base.Details) {
		t.Errorf("nothing to add: %v %+v", text, e)
	}
	if _, has := base.Details["log"]; has {
		t.Error("the error it was given was changed")
	}
}

func TestExcerptFrom(t *testing.T) {
	var numbered []string
	for i := 1; i <= 50; i++ {
		numbered = append(numbered, "line "+string(rune('a'+i%26)))
	}
	buildLog := strings.Join(numbered, "\n") + "\n"
	for _, c := range []struct {
		name, code, build, log string
		details                map[string]any
		want                   int
		first                  string
	}{
		{"a build failure reads the build log's last 40 lines", "BUILD_FAILED", "b1", buildLog, nil, 40, numbered[10]},
		{"a build timeout does too", "BUILD_TIMEOUT", "b1", buildLog, nil, 40, numbered[10]},
		{"without a build the error's own lines", "BUILD_FAILED", "", buildLog, map[string]any{"log": []any{"x", "y"}}, 2, "x"},
		{"a blank build log falls back", "BUILD_FAILED", "b1", "  \n", map[string]any{"log": []any{"x"}}, 1, "x"},
		{"another code never reads it", "HEALTH_CHECK_FAILED", "b1", buildLog, map[string]any{"log_tail": []any{"z"}}, 1, "z"},
		{"nothing at all", "HEALTH_CHECK_FAILED", "", "", nil, 0, ""},
	} {
		got := excerptFrom(c.code, c.build, c.log, c.details)
		if len(got) != c.want || (c.want > 0 && got[0] != c.first) {
			t.Errorf("%s: %d lines %v", c.name, len(got), got)
		}
	}
	long := make([]any, 60)
	for i := range long {
		long[i] = "l"
	}
	if got := excerptFrom("X", "", "", map[string]any{"log": long}); len(got) != 40 {
		t.Errorf("the error's lines are cut to 40: %d", len(got))
	}
	for _, c := range []struct {
		code, build string
		want        bool
	}{{"BUILD_FAILED", "b1", true}, {"BUILD_TIMEOUT", "b1", true}, {"BUILD_FAILED", "", false}, {"OTHER", "b1", false}} {
		if wantsBuildLog(c.code, c.build) != c.want {
			t.Errorf("wantsBuildLog(%s, %s)", c.code, c.build)
		}
	}
}

func TestRollbackDecisions(t *testing.T) {
	if rollbackRefusal(false, []string{"d-live"}) != nil || rollbackRefusal(true, nil) != nil {
		t.Error("only --data with a deploy named is refused")
	}
	err := rollbackRefusal(true, []string{"d-live"})
	var e *output.Error
	if !errors.As(err, &e) || e.Code != "INVALID_REQUEST" || output.ExitCode(e) != 3 || !strings.Contains(e.Message, "takes no deploy id (d-live)") || !strings.Contains(e.Fix, "whisk rollback d-live without --data") {
		t.Errorf("%v", err)
	}
	if got := rollbackRequest("", nil); got != (api.CreateDeployRequest{}) {
		t.Errorf("the default posts an empty request: %+v", got)
	}
	if got := rollbackRequest("preview:feature-x", []string{"d-live"}); got.DeployID != "d-live" || got.Environment != "preview:feature-x" {
		t.Errorf("%+v", got)
	}
	if got := rollbackProgress(api.Deploy{ID: "d-rb", CommitSHA: "abc1234abc"}, time.UTC); got != "Rolling back to abc1234 (deploy d-rb)." {
		t.Errorf("%q", got)
	}
	point := time.Date(2026, 9, 8, 9, 0, 0, 0, time.UTC)
	withData := api.Deploy{ID: "d-rbd", CommitSHA: "abc1234abc", Data: &api.DataRollback{FromDeploy: "d-mig", PointAt: point}}
	if got := rollbackProgress(withData, time.UTC); got != "Rolling back to abc1234 (deploy d-rbd) with the data as it was at 2026-09-08 09:00, just before deploy d-mig's migration." {
		t.Errorf("%q", got)
	}
}

func TestHookError(t *testing.T) {
	secret := hookError(&werrors.Detail{Code: "SECRET_IN_COMMIT", Message: "A value that looks like a Stripe secret key is in src/config.ts line 12.", Fix: "Remove the value, declare STRIPE_SECRET_KEY under secrets in whisk.yaml, rewrite the commit."})
	if secret.Code != "SECRET_IN_COMMIT" || output.ExitCode(secret) != 3 || secret.Docs != "https://skill.whisk.run/errors/SECRET_IN_COMMIT" || !strings.HasPrefix(secret.Fix, "Remove the value") {
		t.Errorf("%+v", secret)
	}
	taken := hookError(&werrors.Detail{Code: "FREE_APP_TAKEN", Message: "m", Fix: "Choose a paid plan for Acme Labs on its billing page.", Docs: "https://example.test/docs"})
	if taken.Docs != "https://example.test/docs" || !strings.HasPrefix(taken.Fix, "Choose a paid plan") || output.ExitCode(taken) != 3 {
		t.Errorf("%+v", taken)
	}
	platform := hookError(&werrors.Detail{Code: "PLATFORM_UNAVAILABLE", Message: "m", Fix: "f"})
	if output.ExitCode(platform) != 5 {
		t.Errorf("a code with its own exit keeps it: %d", output.ExitCode(platform))
	}
}
