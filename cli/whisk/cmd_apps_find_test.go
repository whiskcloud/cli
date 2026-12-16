package whisk

import (
	"errors"
	"reflect"
	"testing"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func TestListsEverywhere(t *testing.T) {
	several := output.New("INVALID_REQUEST", "several", "pick", map[string]any{"orgs": []string{"acme", "sober"}})
	cases := []struct {
		name string
		all  bool
		err  error
		want bool
	}{
		{"--all", true, nil, true},
		{"--all with an org error", true, errors.New("x"), true},
		{"one org", false, nil, false},
		{"several orgs", false, several, true},
		{"several orgs wrapped", false, errors.Join(errors.New("ctx"), several), true},
		{"invalid request without orgs", false, output.New("INVALID_REQUEST", "m", "f", nil), false},
		{"other code naming orgs", false, output.New("FORBIDDEN_ROLE", "m", "f", map[string]any{"orgs": []string{"a"}}), false},
		{"plain error", false, errors.New("boom"), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := listsEverywhere(c.all, c.err); got != c.want {
				t.Errorf("listsEverywhere = %v, want %v", got, c.want)
			}
		})
	}
}

func appOf(slug, name string) apitypes.App {
	return apitypes.App{Slug: slug, Name: name, Hostname: slug + ".whisk.page"}
}

func TestBusinessOf(t *testing.T) {
	apps := []apitypes.App{appOf("crm", "CRM")}
	typed := output.New("FORBIDDEN_ROLE", "no", "ask", nil)
	cases := []struct {
		name     string
		apps     []apitypes.App
		err      error
		wantApps int
		wantCode string
	}{
		{"listed", apps, nil, 1, ""},
		{"output error kept", nil, typed, 0, "FORBIDDEN_ROLE"},
		{"other error becomes unavailable", nil, errors.New("down"), 0, "PLATFORM_UNAVAILABLE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := businessOf("acme", c.apps, c.err)
			code := ""
			if got.Error != nil {
				code = got.Error.Code
			}
			if got.Org != "acme" || len(got.Apps) != c.wantApps || got.Apps == nil && c.err != nil || code != c.wantCode {
				t.Errorf("businessOf = %+v", got)
			}
		})
	}
}

func TestEverywhereRows(t *testing.T) {
	got := everywhereRows([]businessApps{
		{Org: "acme", Apps: []apitypes.App{appOf("acme-crm", "CRM"), appOf("booking", "Booking")}},
		{Org: "beta", Apps: []apitypes.App{}, Error: output.New("PLATFORM_UNAVAILABLE", "down", "retry", nil)},
		{Org: "gamma", Apps: []apitypes.App{appOf("shop", "Shop")}},
	})
	if len(got) != 4 || got[0][0] != "acme" || got[0][1] != "acme-crm" || got[0][3] != "https://acme-crm.whisk.page" ||
		!reflect.DeepEqual(got[2], []string{"beta", "-", "down", ""}) || got[3][1] != "shop" {
		t.Errorf("rows %v", got)
	}
	if got := everywhereRows(nil); len(got) != 0 {
		t.Errorf("no businesses: %v", got)
	}
}

func TestFoundApps(t *testing.T) {
	businesses := []businessApps{
		{Org: "acme", Apps: []apitypes.App{appOf("acme-crm", "CRM"), appOf("booking", "Booking")}},
		{Org: "beta", Apps: []apitypes.App{appOf("booking", "Booking")}},
	}
	cases := []struct {
		name  string
		query string
		want  []string
	}{
		{"words around the name", "the booking app", []string{"acme/booking", "beta/booking"}},
		{"misspelt", "bokking", []string{"acme/booking", "beta/booking"}},
		{"no match", "payroll", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var refs []string
			for _, f := range foundApps(c.query, businesses) {
				refs = append(refs, f.Org+"/"+f.App)
			}
			if !reflect.DeepEqual(refs, c.want) {
				t.Errorf("found %v, want %v", refs, c.want)
			}
		})
	}
	f := foundApps("booking", businesses)[1]
	if f.URL != "https://booking.whisk.page" || f.Code != "whisk clone beta/booking" || f.Logs != "whisk logs --org beta --app booking" {
		t.Errorf("found app %+v", f)
	}
}

func TestNoneFound(t *testing.T) {
	if err := noneFound("crm", []foundApp{{App: "crm"}}, 2); err != nil {
		t.Errorf("found: %v", err)
	}
	err := noneFound("payroll", nil, 2)
	var e *output.Error
	if !errors.As(err, &e) || e.Code != "NOT_FOUND" || e.Message != `No app matches "payroll" in 2 businesses.` || e.Details["query"] != "payroll" {
		t.Errorf("none found: %v", err)
	}
}
