package whisk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

type helperGit struct {
	values []string
	fail   bool
	calls  [][]string
}

func (g *helperGit) Run(ctx context.Context, dir string, env []string, args ...string) (gitcmd.Result, error) {
	g.calls = append(g.calls, args)
	switch {
	case len(args) == 4 && args[2] == "--get-all":
		if g.values == nil {
			return gitcmd.Result{ExitCode: 1}, nil
		}
		return gitcmd.Result{Stdout: strings.Join(g.values, "\n") + "\n"}, nil
	case g.fail:
		return gitcmd.Result{ExitCode: 255, Stderr: "error: could not lock config file"}, nil
	case args[2] == "--unset-all":
		g.values = []string{}
	case args[2] == "--add":
		g.values = append(g.values, args[4])
	}
	return gitcmd.Result{}, nil
}

func helperSession(git gitcmd.Runner, setup bool, errb *bytes.Buffer) *session {
	return &session{ctx: context.Background(), git: git,
		env:     Env{SetupGit: setup, Executable: "/usr/local/bin/whisk", Dir: "/"},
		printer: output.Printer{Out: &bytes.Buffer{}, Err: errb}}
}

func TestSetupGitHelperMakesWhiskTheOnlyHelperForTheGitHost(t *testing.T) {
	want := []string{"", `!"/usr/local/bin/whisk" git-credential`}
	for _, start := range [][]string{nil, {"manager"}, {"", `!"/old/whisk" git-credential`}} {
		git := &helperGit{values: start}
		var errb bytes.Buffer
		helperSession(git, true, &errb).setupGitHelper("https://git.whisk.run/01J/a1.git")
		if !reflect.DeepEqual(git.values, want) {
			t.Fatalf("from %q: %q", start, git.values)
		}
		for _, c := range git.calls {
			if c[0] != "config" || c[1] != "--global" || c[len(c)-1] == "" && c[2] != "--add" {
				t.Fatalf("call %q", c)
			}
			if strings.Contains(strings.Join(c, " "), "git.whisk.run/01J") {
				t.Fatalf("scoped to the path, not the host: %q", c)
			}
		}
		if !strings.Contains(errb.String(), "never ask for a password") {
			t.Fatalf("said %q", errb.String())
		}
	}

	git := &helperGit{values: want}
	var errb bytes.Buffer
	helperSession(git, true, &errb).setupGitHelper("https://git.whisk.run/01J/a1.git")
	if len(git.calls) != 1 || errb.Len() != 0 {
		t.Fatalf("rewrote a config that was right: %q %q", git.calls, errb.String())
	}
}

func TestSetupGitHelperLeavesConfigAlone(t *testing.T) {
	for _, tc := range []struct {
		setup bool
		url   string
	}{{false, "https://git.whisk.run/01J/a1.git"}, {true, "http://127.0.0.1:8081/01J/a1.git"}, {true, ""}, {true, "ftp://git.whisk.run/x"}} {
		git := &helperGit{}
		helperSession(git, tc.setup, &bytes.Buffer{}).setupGitHelper(tc.url)
		if len(git.calls) != 0 {
			t.Fatalf("%v %q: %q", tc.setup, tc.url, git.calls)
		}
	}
	git := &helperGit{fail: true}
	var errb bytes.Buffer
	helperSession(git, true, &errb).setupGitHelper("https://git.whisk.run/01J/a1.git")
	if !strings.Contains(errb.String(), "could not lock config file") || !strings.Contains(errb.String(), "git config --global --add credential.https://git.whisk.run.helper") {
		t.Fatalf("said %q", errb.String())
	}
}

func TestGitURLOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.whisk.run":         "https://git.whisk.run",
		"https://api.whisk.run/":        "https://git.whisk.run",
		"https://api.staging.whisk.run": "https://git.staging.whisk.run",
		"http://api.whisk.run":          "",
		"https://whisk.run":             "",
		"http://127.0.0.1:8080":         "",
		"https://api.whisk.run:8443":    "",
		"":                              "",
	} {
		if got := gitURLOf(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestCredentialRefusal(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"no sign-in", errors.New("not signed in"), "whisk: AUTH_REQUIRED: not signed in\nwhisk: fix: Run whisk login, then run the git command again.\n"},
		{"an expired token", &output.Error{Code: "TOKEN_EXPIRED", Message: "This token has expired.", Fix: "Run whisk login again."}, "whisk: TOKEN_EXPIRED: This token has expired.\nwhisk: fix: Run whisk login again.\n"},
		{"newlines are collapsed onto one line", &output.Error{Code: "X", Message: "line one\n  line two\n", Fix: "fix one\nfix two"}, "whisk: X: line one line two\nwhisk: fix: fix one fix two\n"},
		{"no fix", &output.Error{Code: "X", Message: "m"}, "whisk: X: m\n"},
		{"a wrapped error", fmt.Errorf("wrapped: %w", &output.Error{Code: "X", Message: "m", Fix: "f"}), "whisk: X: m\nwhisk: fix: f\n"},
	} {
		got := credentialRefusal(c.err)
		if got != c.want || strings.Contains(got, "whsk_old") {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if gitLine("  a \n b\t c ") != "a b c" {
		t.Error("gitLine")
	}
}

func TestCredentialAnswer(t *testing.T) {
	for _, c := range []struct {
		name string
		req  map[string]string
		want string
	}{
		{"https", map[string]string{"protocol": "https", "host": "git.whisk.run"}, "username=whisk\npassword=tok\n"},
		{"no protocol named", map[string]string{"host": "git.whisk.run"}, "username=whisk\npassword=tok\n"},
		{"ssh is not ours", map[string]string{"protocol": "ssh"}, ""},
	} {
		if got := credentialAnswer(c.req, "tok"); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	req := parseCredentialRequest(strings.NewReader("protocol=https\r\nhost=git.whisk.run\n\nignored=1\n"))
	if !reflect.DeepEqual(req, map[string]string{"protocol": "https", "host": "git.whisk.run"}) {
		t.Errorf("%v", req)
	}
}

func TestGitFault(t *testing.T) {
	down := errors.New("git is not installed")
	for _, c := range []struct {
		name string
		res  gitcmd.Result
		err  error
		want string
	}{
		{"it worked", gitcmd.Result{}, nil, ""},
		{"it did not run", gitcmd.Result{}, down, "git is not installed"},
		{"it refused", gitcmd.Result{ExitCode: 128, Stderr: "fatal: no\n"}, nil, "git status failed (exit 128): fatal: no"},
	} {
		got := ""
		if fault := gitFault("git status", c.res, c.err); fault != nil {
			got = fault.Error()
		}
		if got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
}

func TestHelperSteps(t *testing.T) {
	for _, c := range []struct {
		failed    bool
		at, steps int
		want      bool
	}{{false, 0, 2, true}, {false, 1, 2, true}, {false, 2, 2, false}, {true, 0, 2, false}} {
		if got := helperGoesOn(c.failed, c.at, c.steps); got != c.want {
			t.Errorf("helperGoesOn(%v, %d, %d) = %v", c.failed, c.at, c.steps, got)
		}
	}
	for _, c := range []struct {
		verified bool
		gitURL   string
		want     bool
	}{{true, "https://git.whisk.run/a/b.git", true}, {true, "", false}, {false, "https://git.whisk.run/a/b.git", false}} {
		if got := repoints(c.verified, c.gitURL); got != c.want {
			t.Errorf("repoints(%v, %q) = %v", c.verified, c.gitURL, got)
		}
	}
}

func TestHelperOrigin(t *testing.T) {
	for _, c := range []struct {
		gitURL, origin string
		ok             bool
	}{{"https://git.whisk.run/a/b.git", "https://git.whisk.run", true}, {"http://localhost:8080/a/b.git", "http://localhost:8080", false}, {"", "", false}} {
		if origin, ok := helperOrigin(c.gitURL); ok != c.ok || (ok && origin != c.origin) {
			t.Errorf("helperOrigin(%q) = %q %v", c.gitURL, origin, ok)
		}
	}
}
