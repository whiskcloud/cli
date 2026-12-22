package whisk

import (
	"errors"
	"testing"

	"github.com/whisk-run/cli/internal/config"
)

func TestDashboardAPI(t *testing.T) {
	stored := config.Credential{API: "https://api.stored.example", Org: "acme"}
	failed := errors.New("store")
	cases := []struct {
		name   string
		cred   config.Credential
		found  bool
		err    error
		envAPI string
		api    string
		org    string
		scoped bool
	}{
		{"signed in", stored, true, nil, "", stored.API, "acme", true},
		{"WHISK_API wins over the sign-in", stored, true, nil, "https://api.env.example", "https://api.cfg.example", "acme", true},
		{"not found", stored, false, nil, "", "https://api.cfg.example", "acme", false},
		{"unreadable store", stored, true, failed, "", "https://api.cfg.example", "acme", false},
		{"token with no API or business", config.Credential{}, true, nil, "", "https://api.cfg.example", "", false},
	}
	for _, c := range cases {
		if got := dashboardAPI(c.cred, c.found, c.err, c.envAPI, "https://api.cfg.example"); got != c.api {
			t.Errorf("%s: api %q, want %q", c.name, got, c.api)
		}
		if org, scoped := credentialOrg(c.cred, c.found, c.err); org != c.org || scoped != c.scoped {
			t.Errorf("%s: org %q %v, want %q %v", c.name, org, scoped, c.org, c.scoped)
		}
	}
}

func TestNamedDashboard(t *testing.T) {
	cases := []struct {
		env, configured, want string
		ok                    bool
	}{
		{"https://env.example/", "https://cfg.example", "https://env.example", true},
		{"", "https://cfg.example//", "https://cfg.example", true},
		{"/", "https://cfg.example", "", true},
		{"", "", "", false},
	}
	for _, c := range cases {
		if got, ok := namedDashboard(c.env, c.configured); got != c.want || ok != c.ok {
			t.Errorf("namedDashboard(%q, %q) = %q %v", c.env, c.configured, got, ok)
		}
	}
}

func TestOutputModes(t *testing.T) {
	cases := []struct {
		json, quiet, terminal bool
		noColor               string
		wantQuiet, wantColor  bool
	}{
		{false, false, true, "", false, true},
		{false, true, true, "", true, true},
		{true, false, true, "", true, false},
		{false, false, false, "", false, false},
		{false, false, true, "1", false, false},
	}
	for _, c := range cases {
		if quiet, color := outputModes(c.json, c.quiet, c.terminal, c.noColor); quiet != c.wantQuiet || color != c.wantColor {
			t.Errorf("%+v: quiet %v color %v", c, quiet, color)
		}
	}
}
