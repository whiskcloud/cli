package whisk

import (
	"errors"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func TestPlanTarget(t *testing.T) {
	bound := config.Binding{Org: "acme", App: "crm"}
	broken := errors.New("unreadable")
	for _, c := range []struct {
		name          string
		org, app      string
		b             config.Binding
		isBound       bool
		loadErr       error
		wantOrg       string
		wantApp       string
		askOrg        bool
		code          string
		loadErrIsPlan bool
	}{
		{"both flags need no binding", "beta", "shop", config.Binding{}, false, nil, "beta", "shop", false, "", false},
		{"both flags ignore an unreadable binding", "beta", "shop", config.Binding{}, false, broken, "beta", "shop", false, "", false},
		{"a binding", "", "", bound, true, nil, "acme", "crm", false, "", false},
		{"the binding with another app", "", "shop", bound, true, nil, "acme", "shop", false, "", false},
		{"the binding with another org", "beta", "", bound, true, nil, "beta", "crm", false, "", false},
		{"no binding and no app", "", "", config.Binding{}, false, nil, "", "", false, "INVALID_REQUEST", false},
		{"no binding and only an org", "acme", "", config.Binding{}, false, nil, "", "", false, "INVALID_REQUEST", false},
		{"an app flag alone asks for the org", "", "shop", config.Binding{}, false, nil, "", "shop", true, "", false},
		{"an unreadable binding", "", "", config.Binding{}, false, broken, "", "", false, "", true},
	} {
		got := planTarget(c.org, c.app, c.b, c.isBound, c.loadErr)
		code := ""
		var oe *output.Error
		if errors.As(got.Err, &oe) {
			code = oe.Code
		}
		if got.Org != c.wantOrg || got.App != c.wantApp || got.AskOrg != c.askOrg || code != c.code || errors.Is(got.Err, broken) != c.loadErrIsPlan {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	got := planTarget("", "", config.Binding{}, false, nil)
	var e *output.Error
	if !errors.As(got.Err, &e) || e.Message != "This directory is not bound to an app." || !strings.Contains(e.Fix, "whisk use <org>/<app>") {
		t.Errorf("%+v", got.Err)
	}
}

func TestInputFault(t *testing.T) {
	clone := usageFacts{Has: true, Kind: apitypes.MissArgs, Path: "whisk clone", Line: "whisk clone <org>/<app> [directory]"}
	flagOn := func(path string) usageFacts { return usageFacts{Has: true, Path: path} }
	for _, c := range []struct {
		name    string
		err     error
		facts   usageFacts
		code    string
		message string
		fix     string
	}{
		{"refused arguments show the usage", errors.New("accepts between 1 and 2 arg(s), received 0"), clone, "CLI_ERROR",
			"whisk clone accepts between 1 and 2 arg(s), received 0.", "Run it as whisk clone <org>/<app> [directory]; whisk clone --help says more."},
		{"a flag without its value shows the usage", errors.New("flag needs an argument: --confirm"), usageFacts{Has: true, Path: "whisk db query", Line: "whisk db query [--confirm <code>]"}, "CLI_ERROR",
			"whisk db query: flag needs an argument: --confirm.", "Run it as whisk db query [--confirm <code>]; whisk db query --help says more."},
		{"an unknown command points at update", errors.New(`unknown command "nosuch" for "whisk"`), usageFacts{}, "UNKNOWN_COMMAND",
			`This whisk (v9) has no such command or flag: unknown command "nosuch" for "whisk".`, "Run whisk update to install the platform's current CLI"},
		{"an unknown flag points at update", errors.New("unknown flag: --no-such-flag"), flagOn("whisk"), "UNKNOWN_COMMAND",
			"This whisk (v9) has no such command or flag: unknown flag: --no-such-flag.", "Run whisk update"},
		{"--output is answered with --json", errors.New("unknown flag: --output"), flagOn("whisk connections list"), "UNKNOWN_COMMAND",
			"This whisk (v9) has no such command or flag: unknown flag: --output.", "Run whisk connections list --json."},
		{"--env on status is answered with envs", errors.New("unknown flag: --env"), flagOn("whisk status"), "UNKNOWN_COMMAND",
			"This whisk (v9) has no such command or flag: unknown flag: --env.", "whisk envs list"},
		{"a flag with no hint gets the update advice", errors.New("unknown flag: --env"), flagOn("whisk apps list"), "UNKNOWN_COMMAND",
			"This whisk (v9) has no such command or flag: unknown flag: --env.", "Run whisk update"},
		{"only the first line is quoted", errors.New("unknown flag: --x\nUsage: whisk"), flagOn("whisk"), "UNKNOWN_COMMAND",
			"This whisk (v9) has no such command or flag: unknown flag: --x.", "Run whisk update"},
	} {
		got := inputFault(c.err, "v9", c.facts)
		var e *output.Error
		if !errors.As(got, &e) || e.Code != c.code || e.Message != c.message || !strings.Contains(e.Fix, c.fix) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	other := errors.New("boom")
	if got := inputFault(other, "v9", usageFacts{}); !errors.Is(got, other) {
		t.Errorf("any other error is left as it is: %v", got)
	}
	var fault *output.Error
	if !errors.As(inputFault(errors.New("unknown flag: --x"), "v9", usageFacts{}), &fault) || fault.Details["whisk_cli"] != "v9" || output.ExitCode(fault) != 1 {
		t.Errorf("%+v", fault)
	}
}

func TestUseLineOfACommand(t *testing.T) {
	root := &cobra.Command{Use: "whisk"}
	root.AddCommand(&cobra.Command{Use: "clone <org>/<app> [directory]"})
	if got := useLine(root.Commands()[0]); got != "whisk clone <org>/<app> [directory]" {
		t.Errorf("%q", got)
	}
}

func TestNoticeLines(t *testing.T) {
	const sentence = "whisk pilot-new is available (this is pilot-old). Run whisk update."
	for _, c := range []struct {
		name        string
		json, quiet bool
		update      []string
		security    []string
	}{
		{"a person at a terminal", false, false, []string{sentence}, []string{"\nURGENT"}},
		{"--quiet keeps only the security notice", false, true, nil, []string{"\nURGENT"}},
		{"--json carries both in the JSON, not on stderr", true, true, nil, nil},
	} {
		if got := updateLines(sentence, c.json, c.quiet); strings.Join(got, "|") != strings.Join(c.update, "|") {
			t.Errorf("%s: update %q", c.name, got)
		}
		if got := securityLines([]string{"URGENT"}, c.json); strings.Join(got, "|") != strings.Join(c.security, "|") {
			t.Errorf("%s: security %q", c.name, got)
		}
	}
	if len(updateLines("", false, false)) != 0 || len(securityLines(nil, false)) != 0 {
		t.Error("nothing to say says nothing")
	}
}

func TestExitCodesOfTheCommands(t *testing.T) {
	for code, want := range map[string]int{
		"NEEDS_HUMAN": 2, "PLAN_LIMIT_PREVIEWS": 3, "PRODUCTION_NEEDS_MAIN": 3, "SECRET_IN_COMMIT": 3, "AUTH_REQUIRED": 4,
		"PLATFORM_UNAVAILABLE": 5, "BUILD_FAILED": 6, "NOT_FOUND": 1, "REQUEST_CLOSED": 1, "UNKNOWN_COMMAND": 1,
	} {
		if got := output.ExitCode(output.New(code, "m", "f", nil)); got != want {
			t.Errorf("%s exits %d, want %d", code, got, want)
		}
	}
}
