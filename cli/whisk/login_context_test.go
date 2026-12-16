package whisk

import (
	"errors"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
)

func TestPickLoginContext(t *testing.T) {
	bound := config.Binding{Org: "acme", App: "crm"}
	for _, tc := range []struct {
		name             string
		orgFlag, appFlag string
		b                config.Binding
		ok               bool
		wantOrg, wantApp string
	}{
		{"nothing", "", "", config.Binding{}, false, "", ""},
		{"the binding", "", "", bound, true, "acme", "crm"},
		{"--org for another business drops the binding's app", "globex", "", bound, true, "globex", ""},
		{"--org and --app", "globex", "site", bound, true, "globex", "site"},
		{"--app in the bound business", "", "site", bound, true, "acme", "site"},
		{"--app with no business", "", "site", config.Binding{}, false, "", ""},
		{"--org alone, unbound", "acme", "", config.Binding{}, false, "acme", ""},
	} {
		org, app := pickLoginContext(tc.orgFlag, tc.appFlag, tc.b, tc.ok)
		if org != tc.wantOrg || app != tc.wantApp {
			t.Errorf("%s: %q/%q, want %q/%q", tc.name, org, app, tc.wantOrg, tc.wantApp)
		}
	}
}

func TestContextRefused(t *testing.T) {
	old := &api.Error{Code: "INVALID_REQUEST", Message: `The request body is not the expected JSON: json: unknown field "org"`}
	for _, tc := range []struct {
		name string
		req  api.DeviceCodeRequest
		err  error
		want bool
	}{
		{"an older platform refuses the field", api.DeviceCodeRequest{Org: "acme"}, old, true},
		{"no context was sent", api.DeviceCodeRequest{}, old, false},
		{"another refusal", api.DeviceCodeRequest{Org: "acme"}, &api.Error{Code: "INVALID_REQUEST", Message: "no key"}, false},
		{"rate limited", api.DeviceCodeRequest{Org: "acme"}, &api.Error{Code: "RATE_LIMITED", Message: "unknown field"}, false},
		{"unreachable", api.DeviceCodeRequest{Org: "acme"}, errors.New("unknown field"), false},
		{"no error", api.DeviceCodeRequest{Org: "acme"}, nil, false},
	} {
		if got := contextRefused(tc.req, tc.err); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestNeedsHumanLogin(t *testing.T) {
	link := "https://whisk.run/me/logins/t1?add=northwind"
	e := needsHumanLogin(&api.Error{Status: 403, Code: "BUSINESS_NOT_IN_LOGIN", Message: "This login does not cover Northwind Bakery.",
		Details: map[string]any{"url": link, "org": "northwind", "org_name": "Northwind Bakery", "login": "t1"}})
	if e == nil || e.Code != "NEEDS_HUMAN" || e.Details["url"] != link || e.Details["reason"] != "BUSINESS_NOT_IN_LOGIN" || !strings.Contains(e.Fix, "Add Northwind Bakery") {
		t.Fatalf("%+v", e)
	}
	if needsHumanLogin(&api.Error{Code: "BUSINESS_NOT_IN_LOGIN"}) != nil || needsHumanLogin(&api.Error{Code: "TOKEN_SCOPE", Details: map[string]any{"url": link}}) != nil {
		t.Fatal("converted an error without a link, or another code")
	}
}
