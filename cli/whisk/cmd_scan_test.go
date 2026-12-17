package whisk

import (
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func TestScanFlagsRefusal(t *testing.T) {
	cases := []struct {
		f    scanFlags
		code string
		fix  string
	}{
		{scanFlags{}, "", ""},
		{scanFlags{now: true, fix: true}, "", ""},
		{scanFlags{all: true}, "", ""},
		{scanFlags{all: true, now: true}, "INVALID_REQUEST", "Run whisk scan --now in one app's directory, or whisk scan --all to list every app's findings."},
		{scanFlags{all: true, fix: true}, "INVALID_REQUEST", "Run whisk scan --fix in one app's directory, the repository its code comes from."},
		{scanFlags{all: true, now: true, fix: true}, "INVALID_REQUEST", "Run whisk scan --now in one app's directory, or whisk scan --all to list every app's findings."},
	}
	for _, c := range cases {
		got := scanFlagsRefusal(c.f)
		if (got == nil) != (c.code == "") || (got != nil && (got.Code != c.code || got.Fix != c.fix)) {
			t.Errorf("%+v: got %+v", c.f, got)
		}
	}
}

func TestScanTerminal(t *testing.T) {
	for status, want := range map[apitypes.ScanStatus]bool{"done": true, "failed": true, "skipped": true, "queued": false, "running": false} {
		if got := scanTerminal(status); got != want {
			t.Errorf("%s: got %v", status, got)
		}
	}
}

func TestScanOutcome(t *testing.T) {
	cases := []struct {
		name string
		scan api.PackageScan
		want *output.Error
	}{
		{"done", api.PackageScan{ID: "s1", Status: "done"}, nil},
		{"failed with a reason", api.PackageScan{ID: "s1", Status: "failed", Error: "image not found"}, output.New("PLATFORM_UNAVAILABLE", "The package check s1 ended failed: image not found",
			"Run whisk scan --now again later; whisk scan shows the newest check that finished.", map[string]any{"id": "s1", "status": apitypes.ScanStatus("failed")})},
		{"skipped without one", api.PackageScan{ID: "s2", Status: "skipped"}, output.New("PLATFORM_UNAVAILABLE", "The package check s2 ended skipped: -",
			"Run whisk scan --now again later; whisk scan shows the newest check that finished.", map[string]any{"id": "s2", "status": apitypes.ScanStatus("skipped")})},
	}
	for _, c := range cases {
		if got := scanOutcome(c.scan); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	if got := scanTimeout("s1", "running"); got.Code != "PLATFORM_UNAVAILABLE" || got.Message != "The package check s1 has not finished." || got.Details["status"] != apitypes.ScanStatus("running") {
		t.Errorf("timeout = %+v", got)
	}
}

func TestScanResult(t *testing.T) {
	scan := &api.PackageScan{ID: "s1"}
	got := scanResult("acme", "crm", api.Packages{Included: true, Scan: scan})
	if want := map[string]any{"org": "acme", "app": "crm", "included": true, "scan": scan, "pending": (*api.PackageScan)(nil)}; !reflect.DeepEqual(got, want) {
		t.Errorf("included = %v", got)
	}
	got = scanResult("acme", "crm", api.Packages{})
	if want := map[string]any{"org": "acme", "app": "crm", "included": false, "scan": (*api.PackageScan)(nil), "pending": (*api.PackageScan)(nil), "note": scanNotIncluded}; !reflect.DeepEqual(got, want) {
		t.Errorf("not included = %v", got)
	}
}

func TestRenderPackages(t *testing.T) {
	done := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	lodash := api.PackageFinding{ID: "CVE-2020-8203", Package: "lodash", Version: "4.17.19", Fixed: "4.17.21", Severity: "high", Where: "lockfile", Path: "package-lock.json", Reach: "called"}
	busybox := api.PackageFinding{ID: "CVE-2022-1", Package: "busybox", Version: "1.0", Severity: "low", Where: "image", Reach: "unknown"}
	text := api.PackageFinding{ID: "GO-2021-1", Package: "golang.org/x/text", Version: "0.3.0", Fixed: "0.3.7", Severity: "high", Where: "lockfile", Path: "go.sum", Reach: "not_called"}
	header := []string{"SEVERITY", "PACKAGE", "INSTALLED", "FIXED IN", "ID", "FOUND IN"}
	lodashRow := []string{"high", "lodash", "4.17.19", "4.17.21", "CVE-2020-8203", "package-lock.json"}
	busyRow := []string{"low", "busybox", "1.0", "-", "CVE-2022-1", "image"}
	textRow := []string{"high", "golang.org/x/text", "0.3.0", "0.3.7", "GO-2021-1", "go.sum"}
	update := "Update each package to its FIXED IN version or newer (a base image package by moving to a newer base image), deploy, then run whisk scan --now.\n"
	apart := "\nNot called by your code: call analysis found no call to the vulnerable part, so these need no action now. Update them when convenient.\n"
	scan := func(counts api.PackageCounts, fs ...api.PackageFinding) api.Packages {
		return api.Packages{Included: true, Scan: &api.PackageScan{ID: "s1", Status: "done", CommitSHA: "abc1234abc", FinishedAt: done, Counts: counts, Findings: fs}}
	}
	cases := []struct {
		name string
		pk   api.Packages
		want []tabledText
	}{
		{"not on the plan", api.Packages{}, []tabledText{{Before: "The business's plan does not include package scanning.\n"}}},
		{"no check yet", api.Packages{Included: true}, []tabledText{{Before: "No check of crm has finished yet. It runs after each production deploy and daily.\n"}}},
		{"no check yet, one pending", api.Packages{Included: true, Pending: &api.PackageScan{ID: "s9", Status: "running"}},
			[]tabledText{{Before: "A check is running (s9).\nNo check of crm has finished yet. It runs after each production deploy and daily.\n"}}},
		{"clean", scan(api.PackageCounts{}), []tabledText{{Before: "crm: no known vulnerabilities. Checked 2026-10-01 09:00 on abc1234.\n"}}},
		{"called findings, some not shown", scan(api.PackageCounts{High: 2, Low: 1, Attention: 1}, lodash, busybox),
			[]tabledText{{Before: "crm: 1 to fix now, 3 in all (2 high, 1 low). Checked 2026-10-01 09:00 on abc1234.\n", Header: header, Rows: [][]string{lodashRow, busyRow},
				After: "The 2 most serious of 3 are shown.\n" + update}}},
		{"called and not called, pending", func() api.Packages {
			pk := scan(api.PackageCounts{High: 2, Attention: 1, NotCalled: 1}, lodash, text)
			pk.Pending = &api.PackageScan{ID: "s9", Status: "queued"}
			return pk
		}(), []tabledText{
			{Before: "A check is queued (s9).\ncrm: 1 to fix now, 2 in all (2 high); 1 not called by your code. Checked 2026-10-01 09:00 on abc1234.\n", Header: header, Rows: [][]string{lodashRow}, After: "The 1 most serious of 2 are shown.\n" + update},
			{Before: apart, Header: header, Rows: [][]string{textRow}}}},
		{"only not called, some not shown", scan(api.PackageCounts{NotCalled: 3}, text),
			[]tabledText{{Before: "crm: no known vulnerabilities your code calls; 3 not called by your code. Checked 2026-10-01 09:00 on abc1234.\n"},
				{Before: apart, Header: header, Rows: [][]string{textRow}, After: "1 of 3 are shown.\n"}}},
	}
	for _, c := range cases {
		if got := renderPackages(time.UTC, "crm", c.pk); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestScanWords(t *testing.T) {
	if got := scanSummary(api.PackageCounts{}); got != "no known vulnerabilities" {
		t.Errorf("empty = %q", got)
	}
	for _, c := range []struct {
		counts api.PackageCounts
		want   string
	}{
		{api.PackageCounts{Critical: 2, Medium: 3, Attention: 2}, "2 to fix now, 5 in all (2 critical, 3 medium)"},
		{api.PackageCounts{High: 1, Attention: 1, NotCalled: 4}, "1 to fix now, 1 in all (1 high); 4 not called by your code"},
		{api.PackageCounts{NotCalled: 2}, "no known vulnerabilities your code calls; 2 not called by your code"},
	} {
		if got := scanSummary(c.counts); got != c.want {
			t.Errorf("summary = %q, want %q", got, c.want)
		}
	}
	called, notCalled := splitByReach([]api.PackageFinding{{ID: "a", Reach: "called"}, {ID: "b", Reach: "not_called"}, {ID: "c", Reach: "unknown"}, {ID: "d"}, {ID: "e", Reach: "not_called"}})
	ids := func(fs []api.PackageFinding) (out string) {
		for _, f := range fs {
			out += f.ID
		}
		return out
	}
	if ids(called) != "acd" || ids(notCalled) != "be" {
		t.Errorf("splitByReach = %q, %q", ids(called), ids(notCalled))
	}
	for _, c := range []struct {
		p    api.Packages
		want string
	}{
		{api.Packages{}, ""},
		{api.Packages{Included: true}, ""},
		{api.Packages{Included: true, Scan: &api.PackageScan{Counts: api.PackageCounts{Low: 4}}}, "packages: nothing to fix now (whisk scan lists all)"},
		{api.Packages{Included: true, Scan: &api.PackageScan{Counts: api.PackageCounts{High: 3, Attention: 3}}}, "packages: 3 known vulnerabilities to fix now; run whisk scan"},
		{api.Packages{Included: true, Scan: &api.PackageScan{Counts: api.PackageCounts{NotCalled: 5}}}, "packages: nothing to fix now (whisk scan lists all)"},
	} {
		if got := packagesLine(c.p); got != c.want {
			t.Errorf("packagesLine = %q, want %q", got, c.want)
		}
	}
}
