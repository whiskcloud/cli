package whisk

import (
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func packageApp(slug string, attention int, findings ...api.PackageFinding) apitypes.AppPackages {
	return apitypes.AppPackages{App: slug, Name: strings.ToUpper(slug), Scan: apitypes.PackageScan{
		Counts: apitypes.PackageCounts{High: attention, Attention: attention}, Findings: findings,
		FinishedAt: time.Date(2026, 11, 16, 0, 5, 0, 0, time.UTC)}}
}

func packageFinding(pkg, version, fixed string, severity apitypes.PackageSeverity) api.PackageFinding {
	return api.PackageFinding{ID: "GHSA-" + pkg, Package: pkg, Version: version, Fixed: fixed, Severity: severity, Where: "source", Path: "package-lock.json", Tool: "osv-scanner", Reach: "unknown"}
}

func elsewhere() []orgPackages {
	return []orgPackages{
		{Org: "acme", Included: true, Apps: []apitypes.AppPackages{
			packageApp("crm", 1, packageFinding("lodash", "4.17.15", "4.17.21", "high")),
			packageApp("shop", 2, packageFinding("next", "14.0.0", "14.2.25", "critical"), packageFinding("axios", "1.6.0", "1.7.4", "high"))}},
		{Org: "beta", Included: true, Apps: []apitypes.AppPackages{packageApp("site", 0)}},
		{Org: "delta", Included: false, Apps: []apitypes.AppPackages{}},
	}
}

func TestScanAllView(t *testing.T) {
	view := scanAllView(elsewhere())
	if len(view.Apps) != 2 || view.Clean != 1 || len(view.NotIncluded) != 1 || view.NotIncluded[0] != "delta" {
		t.Fatalf("view %+v", view)
	}
	if first := view.Apps[0]; first.Org != "acme" || first.App != "crm" || first.Name != "CRM" || len(first.Findings) != 1 || first.Counts.Attention != 1 {
		t.Errorf("first %+v", first)
	}
	empty := scanAllView(nil)
	if empty.Apps == nil || empty.NotIncluded == nil || empty.Clean != 0 {
		t.Errorf("an empty answer still lists as empty: %+v", empty)
	}
}

func TestPrintScanAll(t *testing.T) {
	var out strings.Builder
	printScanAll(output.Printer{}, &out, scanAllView(elsewhere()), time.UTC)
	for _, want := range []string{"acme/crm", "acme/shop", "lodash", "4.17.21", "next", "14.2.25", "Upgrade each package to its FIXED IN version", "1 other app checked has nothing to fix now", "does not include package scanning: delta"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, out.String())
		}
	}
	for _, c := range []struct {
		name string
		view scanAllResult
		want string
		not  string
	}{
		{"only clean apps", scanAllResult{Clean: 3}, "Nothing to fix now in the 3 apps checked.", "other app"},
		{"one clean app", scanAllResult{Clean: 1}, "Nothing to fix now in the 1 app checked.", ""},
		{"nothing finished", scanAllResult{}, "No app you can deploy has a finished check yet.", "Not checked"},
		{"several clean beside findings", scanAllResult{Apps: scanAllView(elsewhere()).Apps, Clean: 2}, "2 other apps checked have nothing to fix now.", ""},
	} {
		var b strings.Builder
		printScanAll(output.Printer{}, &b, c.view, time.UTC)
		if !strings.Contains(b.String(), c.want) || (c.not != "" && strings.Contains(b.String(), c.not)) {
			t.Errorf("%s:\n%s", c.name, b.String())
		}
	}
}

func TestOtherApps(t *testing.T) {
	got := otherApps(elsewhere())
	if len(got) != 3 || got[0].Org != "acme" || got[0].App != "crm" || len(got[0].Findings) != 1 || got[1].App != "shop" || len(got[1].Findings) != 2 || got[2].Org != "beta" || len(got[2].Findings) != 0 {
		t.Errorf("%+v", got)
	}
	if got := otherApps(nil); got == nil || len(got) != 0 {
		t.Errorf("none: %v", got)
	}
}

func TestFixingOrgs(t *testing.T) {
	got := fixingOrgs([]apitypes.Org{
		{Slug: "a", Role: apitypes.RoleOwner, Status: "active"},
		{Slug: "b", Role: apitypes.RoleDeveloper, Status: "active"},
		{Slug: "c", Role: apitypes.RoleAdmin, Status: "active"},
		{Slug: "d", Role: apitypes.RoleBilling, Status: "active"},
		{Slug: "e", Role: apitypes.RoleMember, Status: "active"},
		{Slug: "f", Role: apitypes.RoleOwner, Status: "pending"},
	})
	if strings.Join(got, ",") != "a,b,c" {
		t.Errorf("fixingOrgs = %v", got)
	}
}
