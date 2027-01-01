package whisk

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func plain(s string) string { return s }

func TestStatusReport(t *testing.T) {
	created := time.Date(2026, 9, 8, 10, 0, 0, 0, time.UTC)
	current := &api.Deploy{ID: "d-live", Status: "live", CommitSHA: "abc1234abc", Branch: "main", CreatedAt: created, TriggeredByLabel: "Claude Code for Ana"}
	app := api.App{Slug: "crm", URL: "https://crm--acme.whisk.page", State: "running", UnsetSecrets: []string{"XERO_CLIENT_SECRET"}}
	scan := &apitypes.PackageScan{Counts: apitypes.PackageCounts{High: 1, Attention: 1}}
	pk := api.Packages{Included: true, Scan: scan}
	view := statusReport(statusInputs{Org: "acme", App: app, Current: current, Packages: pk, Page: "https://whisk.run/o/acme/apps/crm/secrets"}, plain, plain, time.UTC)
	r := view.Result
	if r["state"] != apitypes.AppState("running") || r["url"] != app.URL || r["deploy"] != current || r["needs_human"] == nil || view.Block == nil {
		t.Errorf("result %v", r)
	}
	if got := r["packages"].(map[string]any); got["counts"] == nil || got["pending"] != false {
		t.Errorf("packages %v", got)
	}
	if len(view.Lines) != 3 || view.Lines[0] != "acme/crm  running  https://crm--acme.whisk.page" ||
		view.Lines[1] != "  deploy d-live  live  abc1234 (main)  2026-09-08 10:00  by Claude Code for Ana" || !strings.HasPrefix(view.Lines[2], "  packages: 1 known vulnerability to fix now; run whisk scan") {
		t.Errorf("lines %q", view.Lines)
	}

	app.Memory = &api.AppMemory{LimitBytes: 1 << 30, UsedBytes: 108 << 20, PeakBytes: 900 << 20}
	full := statusReport(statusInputs{Org: "acme", App: app, Current: current, Now: created}, plain, plain, time.UTC).Lines
	if len(full) != 4 || full[2] != "  memory 108 MiB now, peak 900 MiB of 1024 MiB (87%); /tmp counts" || !strings.HasPrefix(full[3], "  near the memory limit") {
		t.Errorf("memory %q", full)
	}

	empty := statusReport(statusInputs{Org: "acme", App: api.App{Slug: "crm", State: "running"}}, plain, plain, time.UTC)
	if empty.Result["deploy"] != (*api.Deploy)(nil) || empty.Result["needs_human"] != nil || empty.Result["packages"] != nil || empty.Block != nil ||
		len(empty.Lines) != 2 || empty.Lines[1] != "  no deploy yet; run whisk deploy" {
		t.Errorf("empty %+v", empty)
	}
	if _, has := empty.Result["packages"]; has {
		t.Error("packages that are not included are left out")
	}
}

func TestStatusLinesFailures(t *testing.T) {
	bad := func(s string) string { return "!" + s + "!" }
	failed := &api.Deploy{ID: "d1", Status: "failed", CommitSHA: "abc", Message: "Add invoices", Error: &werrors.Detail{Code: "BUILD_FAILED", Message: "The build failed."}}
	app := api.App{Slug: "crm", Problem: &api.AppProblem{Code: "HEALTH_CHECK_FAILED", Message: "It stopped answering.", Log: []string{"boom", "bang"}}}
	got := statusLines("acme", app, failed, "", plain, bad, time.UTC)
	want := []string{
		"acme/crm  -  ",
		"  deploy d1  failed  abc  -  by -",
		"  Add invoices",
		"  !BUILD_FAILED!: The build failed.",
		"  !HEALTH_CHECK_FAILED:! It stopped answering. (-)",
		"    boom",
		"    bang",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s", strings.Join(got, "\n"))
	}
}

func TestPackagesIfIncluded(t *testing.T) {
	pk := api.Packages{Included: true}
	if packagesIfIncluded(pk, nil) != pk || packagesIfIncluded(pk, errors.New("x")).Included || packagesIfIncluded(api.Packages{}, nil).Included {
		t.Error("only a read that worked and is included counts")
	}
	if !hasDeployID(api.App{CurrentDeployID: "d1"}) || hasDeployID(api.App{}) {
		t.Error("hasDeployID")
	}
}

func TestOpenTarget(t *testing.T) {
	for _, c := range []struct {
		args         []string
		target, page string
		code         string
	}{
		{nil, "dashboard", "", ""},
		{[]string{"app"}, "app", "", ""},
		{[]string{"Deploys"}, "deploys", "/deploys", ""},
		{[]string{"nope"}, "", "", "INVALID_REQUEST"},
	} {
		plan, refused := openTarget(c.args)
		code := ""
		if refused != nil {
			code = refused.Code
		}
		if plan.Target != c.target || plan.Page != c.page || plan.App != (c.target == "app") || code != c.code {
			t.Errorf("openTarget(%v) = %+v %v", c.args, plan, refused)
		}
	}
	_, refused := openTarget([]string{"Nope"})
	if refused.Message != `"Nope" is not something whisk open knows.` || !strings.Contains(refused.Fix, "analytics, app, dashboard, deploys") || output.ExitCode(refused) != 1 {
		t.Errorf("%+v", refused)
	}
	if openURL(openPlan{Target: "app", App: true}, "https://crm--acme.whisk.page", "https://whisk.run/o/acme/apps/crm") != "https://crm--acme.whisk.page" ||
		openURL(openPlan{Target: "dashboard"}, "", "https://whisk.run/o/acme/apps/crm") != "https://whisk.run/o/acme/apps/crm" {
		t.Error("openURL")
	}
}
