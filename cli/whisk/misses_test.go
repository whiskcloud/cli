package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/apitypes"
)

var errStopHere = stringError("stopped before the command ran")

type stringError string

func (e stringError) Error() string { return string(e) }

func missFor(t *testing.T, args ...string) (apitypes.CLIMiss, bool) {
	t.Helper()
	s := &session{ctx: context.Background(), env: Env{Getenv: func(string) string { return "" }, Stdout: io.Discard, Stderr: io.Discard, Stdin: strings.NewReader("")}}
	root := newRoot(s)
	markUsage(root)
	root.SetArgs(args)
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)
	root.PersistentPreRunE = func(*cobra.Command, []string) error { return errStopHere }
	var helped []string
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, a []string) { helped = a; help(c, a) })
	err := root.ExecuteContext(context.Background())
	if err == nil {
		return helpMiss(root, helped)
	}
	return missOf(err, root, args)
}

func TestMissOf(t *testing.T) {
	via := func(args ...string) func(*testing.T) (apitypes.CLIMiss, bool) {
		return func(t *testing.T) (apitypes.CLIMiss, bool) { return missFor(t, args...) }
	}
	help := func(args ...string) func(*testing.T) (apitypes.CLIMiss, bool) {
		return func(*testing.T) (apitypes.CLIMiss, bool) { return helpMiss(newRoot(&session{}), args) }
	}
	cases := []struct {
		name string
		run  func(*testing.T) (apitypes.CLIMiss, bool)
		miss bool
		want apitypes.CLIMiss
	}{
		{"unknown top-level command", via("logs-tail", "--json"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownCommand, Command: "", Word: "logs-tail", Flags: []string{"--json"}}},
		{"unknown subcommand", via("deploys", "lst"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownCommand, Command: "deploys", Word: "lst", Flags: []string{}}},
		{"a letter no flag can have", via("deploys", "lst", "-é"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownFlag, Command: "deploys", Flags: []string{}, Args: 1}},
		{"a word that is not shaped like a command is not sent", via("sk_live_abc123", "x"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownCommand, Command: "", Word: "", Flags: []string{}, Args: 1}},
		{"unknown long flag, its value never read", via("deploy", "--branchx=secret-value", "--json"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownFlag, Command: "deploy", Word: "--branchx", Flags: []string{"--branchx", "--json"}}},
		{"unknown shorthand flag", via("status", "-Z"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownFlag, Command: "status", Word: "-z", Flags: []string{"-z"}}},
		{"unknown word after a command that groups others", via("secrets", "ls", "--json"), true,
			apitypes.CLIMiss{Kind: apitypes.MissUnknownCommand, Command: "secrets", Word: "ls", Flags: []string{"--json"}}},
		{"flag without its value", via("status", "--org"), true,
			apitypes.CLIMiss{Kind: apitypes.MissFlagValue, Command: "status", Word: "--org", Flags: []string{"--org"}}},
		{"wrong arguments", func(*testing.T) (apitypes.CLIMiss, bool) {
			root := newRoot(&session{ctx: context.Background()})
			markUsage(root)
			status, _, _ := root.Find([]string{"status"})
			return missOf(&usageFault{cmd: status, kind: apitypes.MissArgs, err: errStopHere}, root, []string{"status", "my-app", "--org", "acme", "other"})
		}, true, apitypes.CLIMiss{Kind: apitypes.MissArgs, Command: "status", Word: "", Flags: []string{"--org"}, Args: 2}},
		{"a command's own error is not a miss", func(*testing.T) (apitypes.CLIMiss, bool) {
			return missOf(errStopHere, newRoot(&session{}), []string{"status"})
		}, false, apitypes.CLIMiss{}},
		{"help with no words", help(), false, apitypes.CLIMiss{}},
		{"help for a group", help("secrets"), false, apitypes.CLIMiss{}},
		{"help by long flag", help("secrets", "--help"), false, apitypes.CLIMiss{}},
		{"help by short flag", help("secrets", "-h"), false, apitypes.CLIMiss{}},
		{"help with a flag and its value", help("secrets", "--org", "acme"), false, apitypes.CLIMiss{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := c.run(t)
			if ok != c.miss {
				t.Fatalf("miss = %v (%+v), want %v", ok, got, c.miss)
			}
			if !ok {
				return
			}
			if got.Kind != c.want.Kind || got.Command != c.want.Command || got.Word != c.want.Word || !slices.Equal(got.Flags, c.want.Flags) || got.Args != c.want.Args {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
			if b, _ := json.Marshal(got); bytes.Contains(b, []byte("secret-value")) || bytes.Contains(b, []byte("sk_live")) {
				t.Errorf("a value reached the report: %s", b)
			}
		})
	}
}

func TestMissMessages(t *testing.T) {
	cases := []struct {
		msg  string
		kind apitypes.CLIMissKind
		word string
	}{
		{`required flag(s) "app", "org" not set`, apitypes.MissMissingFlag, "--app --org"},
		{`if any flags in the group [at data] are set none of the others can be; [at data] were all set`, apitypes.MissFlagGroup, "--at --data"},
		{`unknown command "Logs" for "whisk"`, apitypes.MissUnknownCommand, "logs"},
		{`unknown command "a/b" for "whisk"`, apitypes.MissUnknownCommand, ""},
		{`something a command said`, "", ""},
	}
	for _, c := range cases {
		kind, word, _ := classify(stringError(c.msg))
		if kind != c.kind || word != c.word {
			t.Errorf("%q: got %q %q, want %q %q", c.msg, kind, word, c.kind, c.word)
		}
	}
}

func TestAgentOf(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{nil, ""},
		{map[string]string{"CLAUDECODE": "1"}, "claude-code"},
		{map[string]string{"CURSOR_AGENT": "1"}, "cursor"},
		{map[string]string{"CLAUDECODE": "0"}, ""},
		{map[string]string{"WHISK_AGENT": "My Agent v2!", "CLAUDECODE": "1"}, "my-agent-v2"},
		{map[string]string{"WHISK_AGENT": strings.Repeat("a", 50)}, strings.Repeat("a", 32)},
	}
	for _, c := range cases {
		if got := agentOf(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}

func TestReportsOff(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{nil, false},
		{map[string]string{"WHISK_NO_TELEMETRY": "1"}, true},
		{map[string]string{"DO_NOT_TRACK": "1"}, true},
		{map[string]string{"DO_NOT_TRACK": "true"}, true},
		{map[string]string{"DO_NOT_TRACK": "0"}, false},
		{map[string]string{"WHISK_NO_TELEMETRY": "false"}, false},
	}
	for _, c := range cases {
		if got := reportsOff(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: got %v, want %v", c.env, got, c.want)
		}
	}
}

func TestMissesSubcommand(t *testing.T) {
	for _, c := range []struct {
		runnable, groups bool
		word             string
		want             bool
	}{{false, true, "lst", true}, {true, true, "lst", false}, {false, false, "lst", false}, {false, true, "", false}} {
		if got := missesSubcommand(c.runnable, c.groups, c.word); got != c.want {
			t.Errorf("missesSubcommand(%v, %v, %q) = %v", c.runnable, c.groups, c.word, got)
		}
	}
}

func TestMissFlagOf(t *testing.T) {
	for _, c := range []struct {
		name string
		f    *pflag.Flag
		want missFlag
	}{
		{"no such flag", nil, missFlag{}},
		{"a flag with a value", &pflag.Flag{Name: "org"}, missFlag{name: "org", known: true, takesValue: true}},
		{"a switch", &pflag.Flag{Name: "json", NoOptDefVal: "true"}, missFlag{name: "json", known: true}},
	} {
		if got := missFlagOf(c.f); got != c.want {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}
