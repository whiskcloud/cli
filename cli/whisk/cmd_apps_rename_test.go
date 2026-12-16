package whisk

import (
	"slices"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
)

func TestRenameManifest(t *testing.T) {
	cases := []struct {
		name, src, want string
		changed         bool
	}{
		{"a plain name", "name: crm\nruntime: go\n", "name: sales\nruntime: go\n", true},
		{"a quoted name", "name: \"crm\"\n", "name: sales\n", true},
		{"a comment after it stays", "# the app\nname: crm   # its address\nruntime: go\n", "# the app\nname: sales   # its address\nruntime: go\n", true},
		{"a name that needs quoting", "name: crm\n", "name: \"123\"\n", true},
		{"another app's name is left alone", "name: billing\n", "name: billing\n", false},
		{"a nested name is not the app's", "functions:\n  - name: crm\n", "functions:\n  - name: crm\n", false},
		{"no name", "runtime: go\n", "runtime: go\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next := "sales"
			if strings.Contains(c.want, "123") {
				next = "123"
			}
			got, changed := renameManifest([]byte(c.src), "crm", next)
			if string(got) != c.want || changed != c.changed {
				t.Fatalf("got %q (%v), want %q (%v)", got, changed, c.want, c.changed)
			}
		})
	}
}

func TestSlugVerdict(t *testing.T) {
	cases := []struct {
		raw, want string
		ok        bool
	}{
		{"sales", "sales", true},
		{"  Sales  ", "sales", true},
		{"Not A Slug", "not a slug", false},
		{"ab", "ab", false},
		{"double--hyphen", "double--hyphen", false},
	}
	for _, c := range cases {
		got, e := slugVerdict(c.raw)
		if got != c.want || c.ok != (e == nil) || e != nil && e.Code != "INVALID_REQUEST" {
			t.Errorf("slugVerdict(%q) = %q, %+v", c.raw, got, e)
		}
	}
}

func TestRebindPlan(t *testing.T) {
	mine := config.Binding{Org: "acme", App: "crm", API: "https://api"}
	cases := []struct {
		name  string
		b     config.Binding
		bound bool
		want  bool
	}{
		{"the app's slug", mine, true, true},
		{"the app's id", config.Binding{Org: "acme", App: "app_1", API: "https://api"}, true, true},
		{"another app", config.Binding{Org: "acme", App: "billing", API: "https://api"}, true, false},
		{"another org", config.Binding{Org: "other", App: "crm"}, true, false},
		{"no binding", config.Binding{}, false, false},
		{"a binding that was not read", mine, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			next, rebind := rebindPlan(c.b, c.bound, "acme", "crm", "app_1", "sales")
			if rebind != c.want {
				t.Fatalf("rebind = %v, want %v", rebind, c.want)
			}
			if rebind && next != (config.Binding{Org: c.b.Org, App: "sales", API: c.b.API}) || !rebind && next != c.b {
				t.Errorf("next binding %+v", next)
			}
		})
	}
}

func TestRenameSummaryAndResult(t *testing.T) {
	before := api.App{ID: "app_1", Slug: "crm", Hostname: "crm.acme.whisk.page"}
	after := api.App{ID: "app_1", Slug: "sales", Hostname: "sales.acme.whisk.page"}
	renamed := "Renamed acme/crm to acme/sales: https://sales.acme.whisk.page"
	sends := "https://crm.acme.whisk.page now sends visitors there, and crm still finds the app until another app takes the name."
	cases := []struct {
		name          string
		after         api.App
		rebound, made bool
		want          []string
	}{
		{"already named", before, true, true, []string{"acme/crm already has that name: https://crm.acme.whisk.page"}},
		{"renamed, nothing here", after, false, false, []string{renamed, sends}},
		{"binding only", after, true, false, []string{renamed, sends, "Updated .whisk/app.json here; commit them."}},
		{"manifest only", after, false, true, []string{renamed, sends, "Updated whisk.yaml here; commit them."}},
		{"both", after, true, true, []string{renamed, sends, "Updated .whisk/app.json and whisk.yaml here; commit them."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := renameSummary("acme", before, c.after, c.rebound, c.made); !slices.Equal(got, c.want) {
				t.Errorf("summary %q, want %q", got, c.want)
			}
		})
	}
	got := renameResult("acme", before, after, true, false)
	if got["renamed"] != true || got["binding_updated"] != true || got["manifest_updated"] != false || got["old_url"] != "https://crm.acme.whisk.page" || got["from"] != "crm" || got["org"] != "acme" {
		t.Errorf("result %v", got)
	}
	if got := renameResult("acme", before, before, false, false); got["renamed"] != false {
		t.Errorf("result for an unchanged name: %v", got)
	}
}
