package whisk

import (
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func TestDeployedCrons(t *testing.T) {
	next := time.Date(2026, 10, 10, 19, 0, 0, 0, time.UTC)
	fns := []api.Function{
		{Name: "reminders", Triggers: []apitypes.Trigger{{Cron: "0 8 * * *", TZ: "Pacific/Auckland", NextRun: &next}}},
		{Name: "demo-reset", Triggers: []apitypes.Trigger{{Cron: "0 * * * *", RunsAs: "7 * * * *"}}},
		{Name: "on-signup", Triggers: []apitypes.Trigger{{Event: "user.created"}}},
		{Name: "both", Triggers: []apitypes.Trigger{{Event: "user.created"}, {Cron: "5 4 * * *", TZ: "UTC"}, {Cron: "6 4 * * *"}}},
	}
	want := []cronEntry{
		{Name: "reminders", Cron: "0 8 * * *", TZ: "Pacific/Auckland", Next: []string{"2026-10-10T19:00:00Z"}},
		{Name: "demo-reset", Cron: "0 * * * *", TZ: "UTC", RunsAs: "7 * * * *", Next: []string{}},
		{Name: "both", Cron: "5 4 * * *", TZ: "UTC", Next: []string{}},
		{Name: "both", Cron: "6 4 * * *", TZ: "UTC", Next: []string{}},
	}
	got := deployedCrons(fns)
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.Name != w.Name || g.Cron != w.Cron || g.TZ != w.TZ || g.RunsAs != w.RunsAs || len(g.Next) != len(w.Next) || (len(w.Next) > 0 && g.Next[0] != w.Next[0]) || g.Next == nil {
			t.Errorf("entry %d = %+v, want %+v", i, g, w)
		}
	}
	if len(deployedCrons(nil)) != 0 || len(deployedCrons([]api.Function{{Name: "x"}})) != 0 {
		t.Error("a function with no schedule was listed")
	}
}

func TestCronRows(t *testing.T) {
	next := time.Date(2026, 10, 10, 19, 0, 0, 0, time.UTC)
	rows := cronRows(time.Local, []cronEntry{
		{Name: "reminders", Cron: "0 8 * * *", TZ: "Pacific/Auckland", Next: []string{next.Format(time.RFC3339)}},
		{Name: "demo-reset", Cron: "0 * * * *", TZ: "UTC", RunsAs: "7 * * * *", Next: []string{}},
		{Name: "same", Cron: "0 * * * *", TZ: "UTC", RunsAs: "0 * * * *", Next: []string{}},
	})
	want := [][]string{
		{"reminders", "0 8 * * *", "Pacific/Auckland", next.Local().Format("2006-01-02 15:04 MST")},
		{"demo-reset", "0 * * * * (runs as 7 * * * *)", "UTC", "never"},
		{"same", "0 * * * *", "UTC", "never"},
	}
	for i := range want {
		for j := range want[i] {
			if rows[i][j] != want[i][j] {
				t.Errorf("row %d column %d = %q, want %q", i, j, rows[i][j], want[i][j])
			}
		}
	}
}
