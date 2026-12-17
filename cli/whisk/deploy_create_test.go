package whisk

import (
	"errors"
	"strings"
	"testing"
)

func TestDeployCreates(t *testing.T) {
	for _, c := range []struct {
		name    string
		appFlag string
		bound   bool
		loadErr error
		want    bool
	}{
		{"a folder init wrote", "", false, nil, true},
		{"a bound folder", "", true, nil, false},
		{"an app named by flag", "crm", false, nil, false},
		{"an unreadable binding", "", false, errors.New("bad json"), false},
	} {
		if got := deployCreates(c.appFlag, c.bound, c.loadErr); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestAppTakenError(t *testing.T) {
	e := appTakenError("acme", "crm")
	if e.Code != "CONFLICT" || !strings.Contains(e.Fix, "whisk use acme/crm") || e.Details["app"] != "crm" {
		t.Errorf("%+v", e)
	}
	app := createdApp{OrgSlug: "acme"}
	app.Slug, app.Hostname = "crm", "crm--acme.whisk.page"
	if got := createdLine(app); got != "Created app acme/crm: https://crm--acme.whisk.page" {
		t.Error(got)
	}
	if b := deployBinding(app, "https://api"); b.Org != "acme" || b.App != "crm" || b.API != "https://api" {
		t.Errorf("%+v", b)
	}
}
