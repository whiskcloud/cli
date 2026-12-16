package whisk

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	werrors "github.com/whisk-run/contract/errors"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func errCode(r result) string {
	e, _ := r.JSON["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func TestDbUrlGate(t *testing.T) {
	expires := time.Date(2026, 9, 7, 14, 28, 0, 0, time.UTC)
	public := api.DBURL{URL: "postgres://x", Environment: "production", Reachable: "public", ExpiresAt: expires}
	inside := api.DBURL{URL: "postgres://y", Environment: "preview:inside", Reachable: "platform", ExpiresAt: expires}
	cases := []struct {
		name    string
		private bool
		u       api.DBURL
		refused bool
	}{
		{"public", false, public, false},
		{"inside the platform", false, inside, true},
		{"inside with --private", true, inside, false},
		{"public with --private", true, public, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := dbUrlGate(c.private, c.u)
			if c.refused != (e != nil) || e != nil && (e.Code != "DB_URL_PRIVATE" || e.Details["environment"] != "preview:inside" || !strings.Contains(e.Fix, "whisk db query")) {
				t.Errorf("dbUrlGate = %+v", e)
			}
		})
	}
	if got := dbUrlResult("acme", "crm", inside); got["reachable"] != "platform" || got["expires_at"] != "2026-09-07T14:28:00Z" || got["url"] != "postgres://y" {
		t.Errorf("result %v", got)
	}
	if got := dbUrlValidLine(public, time.UTC); got != "valid until 2026-09-07 14:28; every use of this string is audited" {
		t.Errorf("valid line %q", got)
	}
}

func TestSnapshotLines(t *testing.T) {
	made := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	got := snapshotLines(api.Snapshot{ID: "snap1", CreatedAt: made, Environment: "production", Restorable: true})
	if len(got) != 2 || got[0] != "Restore point snap1 recorded at 2026-09-16T10:00:00Z (production)." || got[1] != "Return to it with: whisk restore --at 2026-09-16T10:00:00Z" {
		t.Errorf("restorable %q", got)
	}
	if got := snapshotLines(api.Snapshot{ID: "snap2", CreatedAt: made}); !strings.Contains(got[1], "no self-service restore") {
		t.Errorf("not restorable %q", got)
	}
}

func TestQuerySource(t *testing.T) {
	cases := []struct {
		name string
		args []string
		file string
		want querySource
	}{
		{"an argument", []string{"select 1"}, "", querySource{Arg: "select 1"}},
		{"stdin", []string{"-"}, "", querySource{FromStdin: true}},
		{"a file", nil, "look.sql", querySource{FromFile: true}},
		{"nothing", nil, "", querySource{}},
		{"both", []string{"select 1"}, "look.sql", querySource{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := querySourceOf(c.args, c.file)
			if c.name == "both" {
				if got.Refused == nil || got.Refused.Code != "INVALID_REQUEST" {
					t.Errorf("both: %+v", got)
				}
				return
			}
			if got != c.want {
				t.Errorf("querySourceOf = %+v, want %+v", got, c.want)
			}
		})
	}
	for _, c := range []struct {
		name         string
		confirm, sql string
		refused      bool
	}{
		{"sql alone", "", "select 1", false},
		{"confirm alone", "wq_abc", "", false},
		{"confirm with sql", "wq_abc", "select 1", true},
		{"neither", "", "", true},
	} {
		if e := queryRefusal(c.confirm, c.sql); c.refused != (e != nil) || e != nil && e.Code != "INVALID_REQUEST" {
			t.Errorf("%s: queryRefusal = %+v", c.name, e)
		}
	}
	if queryFilePath("/work", "look.sql") != filepath.Join("/work", "look.sql") || queryFilePath("/work", "/abs/look.sql") != "/abs/look.sql" {
		t.Error("queryFilePath")
	}
	if e := queryFileError("look.sql", os.ErrNotExist); e.Code != "INVALID_REQUEST" || e.Details["file"] != "look.sql" {
		t.Errorf("queryFileError %+v", e)
	}
}

func TestShellStatements(t *testing.T) {
	lines := []string{"select id,", " body from notes;", "delete from notes;", "  select 1  ; ", "select 2"}
	var ran []string
	buf := ""
	for _, l := range lines {
		var sql string
		buf, sql = shellStep(buf, l)
		if sql != "" {
			ran = append(ran, sql)
		}
	}
	want := []string{"select id,\n body from notes;\n", "delete from notes;\n", "  select 1  ; \n"}
	if !slices.Equal(ran, want) || buf != "select 2\n" {
		t.Errorf("ran %q, pending %q", ran, buf)
	}
	if shellPrompt("production", "") != "production=> " || shellPrompt("production", "select\n") != "production-> " {
		t.Error("prompts")
	}
	if shellEnvName("") != "production" || shellEnvName("preview:x") != "preview:x" {
		t.Error("shellEnvName")
	}
	for _, c := range []struct {
		answered bool
		text     string
		want     bool
	}{{true, "yes", true}, {true, " YES ", true}, {true, "no", false}, {true, "", false}, {false, "yes", false}} {
		if got := confirmAnswer(c.answered, c.text); got != c.want {
			t.Errorf("confirmAnswer(%v, %q) = %v", c.answered, c.text, got)
		}
	}
	code, message, ok := confirmCodeOf(&api.Error{Code: "CONFIRM_REQUIRED", Message: "This deletes 2 rows.", Details: map[string]any{"code": "wq_abc"}})
	if !ok || code != "wq_abc" || message != "This deletes 2 rows." {
		t.Errorf("confirmCodeOf = %q %q %v", code, message, ok)
	}
	if _, _, ok := confirmCodeOf(&api.Error{Code: "INVALID_REQUEST"}); ok {
		t.Error("another error code asks for no confirmation")
	}
	if _, _, ok := confirmCodeOf(nil); ok {
		t.Error("no error asks for no confirmation")
	}
}

func TestRestoreText(t *testing.T) {
	at := time.Date(2026, 9, 7, 14, 13, 0, 0, time.UTC)
	cases := []struct {
		name    string
		atFlag  string
		before  string
		want    time.Time
		wantErr bool
	}{
		{"neither", "", "", time.Time{}, true},
		{"both", "2026-09-07T14:13:00Z", "d1", time.Time{}, true},
		{"a bad time", "yesterday-ish", "", time.Time{}, true},
		{"a time", "2026-09-07T14:13:00Z", "", at, false},
		{"before a deploy", "", "d1", time.Time{}, false},
		{"a duration ago", "2h", "", at.Add(-2 * time.Hour), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := restoreTo(c.atFlag, c.before, at)
			var e *output.Error
			if c.wantErr != (err != nil) || err != nil && (!errors.As(err, &e) || e.Code != "INVALID_REQUEST") || !got.Equal(c.want) {
				t.Errorf("restoreTo = %v, %v", got, err)
			}
		})
	}
	kept := time.Date(2026, 10, 7, 14, 13, 0, 0, time.UTC)
	discarded := time.Date(2026, 9, 8, 0, 0, 0, 0, time.UTC)
	lines := []struct {
		name string
		r    api.Restore
		src  string
		text string
	}{
		{"at a time", api.Restore{ID: "r1", Status: "done", Environment: "production", At: &at, TargetDatabase: "app_a1_restore_20260907141300", KeptUntil: &kept},
			"to 2026-09-07T14:13:00Z", "Restore r1 done: production to 2026-09-07T14:13:00Z into app_a1_restore_20260907141300.\nThe live database is untouched. Inspect the restored one with whisk db query --database <name>, then run again with --swap to switch to it, or drop it with whisk restore discard r1.\nThe copy is dropped on its own at 2026-10-07T14:13:00Z.\n"},
		{"before a deploy, swapped", api.Restore{ID: "r2", Status: "done", Environment: "production", At: &at, Before: "d1", Swap: true},
			"to before deploy d1 (2026-09-07T14:13:00Z)", "Restore r2 done: production to before deploy d1 (2026-09-07T14:13:00Z).\nThe restored database is the live one; the previous one is kept for 7 days.\n"},
		{"swap pending", api.Restore{ID: "r3", Status: "running", Environment: "production", At: &at, Swap: true},
			"to 2026-09-07T14:13:00Z", "Restore r3 running: production to 2026-09-07T14:13:00Z.\nThe restored database becomes the live one when the restore finishes; the previous one is kept for 7 days.\n"},
		{"discarded", api.Restore{ID: "r4", Status: "done", Environment: "production", At: &at, DiscardedAt: &discarded},
			"to 2026-09-07T14:13:00Z", "Restore r4 done: production to 2026-09-07T14:13:00Z.\nIts copy was discarded at 2026-09-08T00:00:00Z.\n"},
		{"an import", api.Restore{ID: "r5", Status: "done", Environment: "production", Import: "imp1", Swap: true},
			"from import imp1", "Restore r5 done: production from import imp1.\nThe restored database is the live one; the previous one is kept for 7 days.\n"},
		{"no point named", api.Restore{ID: "r6", Status: "queued", Environment: "production", Swap: true},
			"to a point it does not name", "Restore r6 queued: production to a point it does not name.\nThe restored database becomes the live one when the restore finishes; the previous one is kept for 7 days.\n"},
	}
	for _, c := range lines {
		t.Run(c.name, func(t *testing.T) {
			var b strings.Builder
			printRestore(&b, c.r)
			if restoreSource(c.r) != c.src || b.String() != c.text {
				t.Errorf("source %q, text %q", restoreSource(c.r), b.String())
			}
		})
	}
	if row := restoreRow(lines[4].r); row != "r5  done     production from import imp1" {
		t.Errorf("row %q", row)
	}
}

func TestFindCustomer(t *testing.T) {
	list := []api.Customer{{ID: "c1", Email: "pat@customer.example"}, {ID: "c2", Email: "sam@customer.example"}}
	cases := []struct {
		email string
		want  string
	}{
		{"pat@customer.example", "c1"},
		{"PAT@customer.example", "c1"},
		{"  sam@customer.example ", "c2"},
		{"nobody@customer.example", ""},
		{"", ""},
	}
	for _, c := range cases {
		got, found := findCustomer(list, c.email)
		if got.ID != c.want || found != (c.want != "") {
			t.Errorf("findCustomer(%q) = %+v, %v", c.email, got, found)
		}
	}
}

func TestRunsFilterAndText(t *testing.T) {
	cases := []struct {
		name string
		args []string
		flag string
		want string
		bad  bool
	}{
		{"argument only", []string{"nightly"}, "", "nightly", false},
		{"flag only", nil, "nightly", "nightly", false},
		{"the same twice", []string{"nightly"}, "nightly", "nightly", false},
		{"two different", []string{"nightly"}, "other", "", true},
		{"neither", nil, "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, e := runsFilter(c.args, c.flag)
			if got != c.want || c.bad != (e != nil) || e != nil && e.Code != "INVALID_REQUEST" {
				t.Errorf("runsFilter = %q, %+v", got, e)
			}
		})
	}
	since := time.Date(2026, 9, 7, 8, 0, 0, 0, time.UTC)
	f, err := runFilterOf("nightly", "parked", "6h", since, nil)
	if err != nil || f.Function != "nightly" || f.Status != "parked" || !f.Since.Equal(since) {
		t.Errorf("filter %+v, %v", f, err)
	}
	if f, err := runFilterOf("", "", "", time.Time{}, errors.New("empty")); err != nil || !f.Since.IsZero() {
		t.Errorf("no --since: %+v, %v", f, err)
	}
	if _, err := runFilterOf("", "", "soon", time.Time{}, errors.New("bad")); err == nil {
		t.Error("a bad --since is refused")
	}
	runs := []api.Run{{ID: "a", Function: "nightly"}, {ID: "b", Function: "other"}}
	if got := runsOfFunction(runs, "nightly"); len(got) != 1 || got[0].ID != "a" {
		t.Errorf("runsOfFunction %v", got)
	}
	if got := runsOfFunction(runs, ""); len(got) != 2 {
		t.Errorf("all runs %v", got)
	}
	if got := runsResult("acme", "crm", "evt1", runs); got["event"] != "evt1" || got["org"] != "acme" {
		t.Errorf("result %v", got)
	}
	if _, has := runsResult("acme", "crm", "", runs)["event"]; has {
		t.Error("no event key without an event")
	}
	started := time.Date(2026, 9, 7, 9, 5, 0, 0, time.UTC)
	blocks := runsBlocks([]api.Run{{ID: "run1", Function: "nightly", Status: "parked", StartedAt: &started, Steps: []string{"a", "b"}, Manual: true}, {ID: "run2"}}, "", time.UTC)
	if len(blocks) != 1 || blocks[0].Rows[0][3] != "2026-09-07 09:05" || blocks[0].Rows[0][4] != "a → b" || blocks[0].Rows[0][5] != "started by hand" || blocks[0].Rows[1][3] != "-" {
		t.Errorf("rows %+v", blocks)
	}
	if got := runsBlocks(nil, "evt1", time.UTC); got[0].Text != "No run started for that event. A function triggers on the event name it declares." {
		t.Errorf("empty by event %q", got[0].Text)
	}
	if got := runsBlocks(nil, "", time.UTC); got[0].Text != "No runs match. A function runs when its event is sent or its cron fires." {
		t.Errorf("empty %q", got[0].Text)
	}
	if replayLine("run1", api.Run{ID: "run2", Status: "queued"}) != "Replayed run1 as run2 (queued). Follow it with whisk runs show run2." || cancelLine(api.Run{ID: "run1", Status: "cancelled"}) != "Cancelled run1 (cancelled)." {
		t.Error("replay and cancel lines")
	}
}

func TestRunShowLines(t *testing.T) {
	start := time.Date(2026, 9, 7, 9, 0, 0, 0, time.UTC)
	end := start.Add(1500 * time.Millisecond)
	cases := []struct {
		name string
		r    api.Run
		want []string
	}{
		{"completed", api.Run{ID: "run1", Function: "nightly", Status: "completed", Trigger: "cron", Steps: []string{"a"}, StartedAt: &start, EndedAt: &end, Output: map[string]any{"ok": true}},
			[]string{"run1 nightly (completed)", "started: on its schedule", "steps: a", "took: 1.5s", `output: {"ok":true}`}},
		{"failed on the app's side", api.Run{ID: "run2", Function: "nightly", Status: "failed", Error: &werrors.Detail{Code: "FUNCTION_ERROR", Message: "boom", Fix: "Fix it."}, Output: "ignored", RerunOf: "run1"},
			[]string{"run2 nightly (failed)", "steps: none", "failed: FUNCTION_ERROR (the app's side): boom", "fix: Fix it.", "Whisk started this run again after it interrupted run1."}},
		{"failed on Whisk's side, re-run", api.Run{ID: "run3", Function: "nightly", Status: "failed", RerunRunID: "run4", Error: &werrors.Detail{Code: "PLATFORM_UNAVAILABLE", Message: "down", Fix: "Wait.", Details: map[string]any{"fault": "platform"}}},
			[]string{"run3 nightly (failed)", "steps: none", "failed: PLATFORM_UNAVAILABLE (Whisk's side, not your code): down", "fix: Wait.", "Whisk ran it again as run4. Follow it with whisk runs show run4."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := runShowLines(c.r); !slices.Equal(got, c.want) {
				t.Errorf("lines\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestTokenLabelAndCronRun(t *testing.T) {
	for _, c := range []struct {
		label string
		ok    bool
	}{{"github actions", true}, {"", false}, {"   ", false}} {
		if e := tokenLabelProblem(c.label); c.ok != (e == nil) || e != nil && e.Code != "INVALID_REQUEST" {
			t.Errorf("tokenLabelProblem(%q) = %+v", c.label, e)
		}
	}
	got := agentTokenLines("t2", "github actions", "whsk_agent_ONCE", []string{"deploy", "secrets:declare"})
	if len(got) != 2 || got[0] != "Agent token t2 (github actions), shown once:\nwhsk_agent_ONCE" || got[1] != "Scopes: deploy, secrets:declare. Set it as WHISK_TOKEN where the agent runs; revoke it with whisk tokens revoke t2." {
		t.Errorf("token lines %q", got)
	}
	if got := cronRunStarted("nightly", api.Run{ID: "run3", Status: "queued"}); got != "Started nightly as run3 (queued), as its schedule would. Follow it with whisk runs show run3, or whisk runs list nightly." {
		t.Errorf("with an id: %q", got)
	}
	if got := cronRunStarted("slow", api.Run{EventID: "evt9"}); got != "Started slow by its event evt9, as its schedule would; the engine has not listed the run yet. Find it with whisk runs list --event evt9." {
		t.Errorf("only an event: %q", got)
	}
}

func TestRunTriggerAndWhy(t *testing.T) {
	for _, tc := range []struct {
		run     api.Run
		trigger string
		why     string
	}{
		{api.Run{Trigger: "cron", Manual: true}, "by hand (whisk cron run), as its schedule would", "started by hand"},
		{api.Run{Trigger: "cron"}, "on its schedule", ""},
		{api.Run{Trigger: "po.created"}, "on the event po.created", ""},
		{api.Run{Trigger: "replay"}, "by a replay", ""},
		{api.Run{Trigger: "cron", Manual: true, RerunOf: "run1"}, "by hand (whisk cron run), as its schedule would", "re-run of run1"},
		{api.Run{}, "", ""},
	} {
		if got := runTrigger(tc.run); got != tc.trigger {
			t.Errorf("runTrigger(%+v) = %q, want %q", tc.run, got, tc.trigger)
		}
		if got := runWhy(tc.run); got != tc.why {
			t.Errorf("runWhy(%+v) = %q, want %q", tc.run, got, tc.why)
		}
	}
}
