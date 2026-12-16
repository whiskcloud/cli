package whisk

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
)

type cloneGit struct {
	clone         gitcmd.Result
	cloneSchannel *gitcmd.Result
	later         []gitcmd.Result
	clones        int
	sha           string
	calls         [][]string
	dirs          []string
	envs          [][]string
}

func (g *cloneGit) Run(ctx context.Context, dir string, env []string, args ...string) (gitcmd.Result, error) {
	g.calls, g.dirs, g.envs = append(g.calls, args), append(g.dirs, dir), append(g.envs, env)
	sub := args
	for len(sub) >= 2 && sub[0] == "-c" {
		sub = sub[2:]
	}
	switch {
	case len(sub) > 0 && sub[0] == "clone":
		res := g.clone
		if g.clones > 0 && g.clones <= len(g.later) {
			res = g.later[g.clones-1]
		}
		g.clones++
		if g.cloneSchannel != nil && strings.Contains(strings.Join(args, " "), "http.sslBackend=schannel") {
			res = *g.cloneSchannel
		}
		if res.OK() {
			if err := os.MkdirAll(filepath.Join(sub[len(sub)-1], ".git"), 0o755); err != nil {
				return gitcmd.Result{}, err
			}
		}
		return res, nil
	case len(sub) > 0 && sub[0] == "config":
		return gitcmd.Result{}, nil
	case strings.Join(sub, " ") == "rev-parse --verify --quiet HEAD":
		if g.sha == "" {
			return gitcmd.Result{ExitCode: 1}, nil
		}
		return gitcmd.Result{Stdout: g.sha + "\n"}, nil
	}
	return gitcmd.Result{ExitCode: 1, Stderr: "clone git: unexpected " + strings.Join(args, " ")}, nil
}

func (g *cloneGit) configs() [][]string {
	var out [][]string
	for _, c := range g.calls {
		if len(c) > 0 && c[0] == "config" {
			out = append(out, c)
		}
	}
	return out
}

func runCloneCLI(t *testing.T, goos, dir, api string, git gitcmd.Runner, args ...string) result {
	t.Helper()
	return runRemoteWith(t, goos, "", dir, api, git, args...)
}

func TestCloneOfAForkLeavesTheBindingOutOfGit(t *testing.T) {
	fork := map[string]any{"product": "crm", "name": "CRM", "branch": "upstream", "release": 1, "newest": 1}
	exclude := func(dir string) string {
		raw, err := os.ReadFile(filepath.Join(dir, "crm", ".git", "info", "exclude"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(raw)
	}
	clone := func(st *remoteState, git gitcmd.Runner) string {
		t.Helper()
		srv := remoteAPI(t, st)
		defer srv.Close()
		dir := t.TempDir()
		if r := runCloneCLI(t, "", dir, srv.URL, git, "clone", "acme/crm", "--json"); r.Code != 0 {
			t.Fatalf("clone: %d %s %s", r.Code, r.Stdout, r.Stderr)
		}
		if b, ok, err := config.LoadBinding(filepath.Join(dir, "crm")); err != nil || !ok || b.Org != "acme" || b.App != "crm" {
			t.Fatalf("binding: %v %v %v", b, ok, err)
		}
		return dir
	}

	if got := exclude(clone(&remoteState{fork: fork}, &cloneGit{sha: "abc1234abc"})); got != "/.whisk/app.json\n" {
		t.Errorf("a fork's checkout excludes %q, want the binding", got)
	}
	if got := exclude(clone(&remoteState{}, &cloneGit{sha: "abc1234abc"})); got != "" {
		t.Errorf("an app that is no fork excludes %q, want nothing", got)
	}
	bound := &bindingGit{cloneGit: cloneGit{sha: "abc1234abc"}}
	if got := exclude(clone(&remoteState{fork: fork}, bound)); got != "" {
		t.Errorf("a fork whose code carries a binding excludes %q, want nothing", got)
	}
}

type bindingGit struct{ cloneGit }

func (g *bindingGit) Run(ctx context.Context, dir string, env []string, args ...string) (gitcmd.Result, error) {
	res, err := g.cloneGit.Run(ctx, dir, env, args...)
	if err == nil && res.OK() && slices.Contains(args, "clone") {
		err = config.SaveBinding(args[len(args)-1], config.Binding{Org: "acme", App: "crm"})
	}
	return res, err
}

func TestWithExcluded(t *testing.T) {
	for _, c := range []struct {
		name, existing, want string
		changed              bool
	}{
		{"an empty list", "", "/.whisk/app.json\n", true},
		{"git's own comments", "# git ls-files --others --exclude-from=.git/info/exclude\n", "# git ls-files --others --exclude-from=.git/info/exclude\n/.whisk/app.json\n", true},
		{"a list with no last newline", "*.log", "*.log\n/.whisk/app.json\n", true},
		{"already there", "*.log\n/.whisk/app.json\n", "*.log\n/.whisk/app.json\n", false},
		{"already there with a carriage return", "/.whisk/app.json\r\n", "/.whisk/app.json\r\n", false},
	} {
		got, changed := withExcluded(c.existing, "/.whisk/app.json")
		if got != c.want || changed != c.changed {
			t.Errorf("%s: %q, %v; want %q, %v", c.name, got, changed, c.want, c.changed)
		}
	}
}

func TestCloneRefusesADirectoryInUse(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, "here"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "here", "notes.txt"), []byte("mine"), 0o644))
	git := &cloneGit{}
	r := runCloneCLI(t, "", dir, srv.URL, git, "clone", "acme/crm", "here", "--json")
	if r.Code == 0 || !strings.Contains(r.Stdout, "INVALID_REQUEST") || len(git.calls) != 0 {
		t.Fatalf("clone into a used directory: %d %s %v", r.Code, r.Stdout, git.calls)
	}
}

func TestCloneOfAnEmptyApp(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	r := runCloneCLI(t, "", t.TempDir(), srv.URL, &cloneGit{}, "clone", "acme/crm")
	if r.Code != 0 || !strings.Contains(r.Stdout, "no code yet") {
		t.Fatalf("empty clone: %d %s %s", r.Code, r.Stdout, r.Stderr)
	}
}

func TestCloneFailures(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	auth := &cloneGit{clone: gitcmd.Result{ExitCode: 128, Stderr: "fatal: Authentication failed for 'https://git.whisk.run/01J/a1.git/'"}}
	if r := runCloneCLI(t, "", t.TempDir(), srv.URL, auth, "clone", "acme/crm", "--json"); !strings.Contains(r.Stdout, "AUTH_REQUIRED") {
		t.Fatalf("auth: %s", r.Stdout)
	}
	tls := gitcmd.Result{ExitCode: 128, Stderr: "fatal: unable to access 'https://git.whisk.run/01J/a1.git/': SSL certificate problem: unable to get local issuer certificate"}
	win := &cloneGit{clone: tls, cloneSchannel: &gitcmd.Result{}, sha: "abc1234abc"}
	if r := runCloneCLI(t, "windows", t.TempDir(), srv.URL, win, "clone", "acme/crm", "--json"); r.Code != 0 {
		t.Fatalf("windows schannel: %d %s", r.Code, r.Stdout)
	}
	if cfgs := win.configs(); len(cfgs) != 3 || !reflect.DeepEqual(cfgs[2], []string{"config", "--local", "http.sslBackend", "schannel"}) {
		t.Fatalf("schannel config: %v", cfgs)
	}
	linux := &cloneGit{clone: tls}
	if r := runCloneCLI(t, "linux", t.TempDir(), srv.URL, linux, "clone", "acme/crm", "--json"); !strings.Contains(r.Stdout, "GIT_TLS_UNTRUSTED") || !strings.Contains(r.Stdout, "whisk clone again") {
		t.Fatalf("linux tls: %s", r.Stdout)
	}
}

func TestGitCredential(t *testing.T) {
	r := runRemoteIn(t, "protocol=https\nhost=git.whisk.run\npath=acme/crm.git\n\n", t.TempDir(), "http://unused", "git-credential", "get")
	if r.Code != 0 || r.Stdout != "username=whisk\npassword=whsk_agent_test\n" {
		t.Fatalf("get: %d %q %s", r.Code, r.Stdout, r.Stderr)
	}
	r = runRemoteIn(t, "protocol=http\nhost=git.whisk.run\n\n", t.TempDir(), "http://unused", "git-credential", "get")
	if r.Code != 0 || r.Stdout != "" {
		t.Fatalf("http must not get the token: %q", r.Stdout)
	}
	r = runRemoteIn(t, "protocol=https\nhost=git.whisk.run\nusername=whisk\npassword=x\n\n", t.TempDir(), "http://unused", "git-credential", "store")
	if r.Code != 0 || r.Stdout != "" {
		t.Fatalf("store: %d %q", r.Code, r.Stdout)
	}
}

func TestCloneConfigQuotesThePath(t *testing.T) {
	got := cloneConfig("https://git.whisk.run", `C:\Program Files\whisk\whisk.exe`, false)
	want := [][]string{
		{"--add", "credential.https://git.whisk.run.helper", ""},
		{"--add", "credential.https://git.whisk.run.helper", `!"C:/Program Files/whisk/whisk.exe" git-credential`},
	}
	if filepath.Separator != '\\' {
		want[1][2] = `!"C:\Program Files\whisk\whisk.exe" git-credential`
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("cloneConfig: %v", got)
	}
}

func TestCloneRetriesOnceAndSaysWhichSideFailed(t *testing.T) {
	srv := remoteAPI(t, &remoteState{})
	defer srv.Close()
	unpack := gitcmd.Result{ExitCode: 128, Stderr: "fatal: fetch-pack: invalid index-pack output"}
	dropped := gitcmd.Result{ExitCode: 128, Stderr: "error: RPC failed; curl 18 transfer closed\nfatal: early EOF\nfatal: fetch-pack: invalid index-pack output"}
	for _, tc := range []struct {
		name   string
		first  gitcmd.Result
		second gitcmd.Result
		code   string
		retry  string
	}{
		{"unpack then works", unpack, gitcmd.Result{}, "", "pack.threads=1"},
		{"unpack twice is this computer's", unpack, unpack, "GIT_UNPACK_FAILED", "pack.threads=1"},
		{"dropped twice is the network's", dropped, dropped, "PLATFORM_UNAVAILABLE", "clone"},
		{"unknown is not retried", gitcmd.Result{ExitCode: 128, Stderr: "fatal: something new"}, gitcmd.Result{}, "GIT_CLONE_FAILED", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &cloneGit{clone: tc.first, later: []gitcmd.Result{tc.second}, sha: "abc1234abc"}
			r := runCloneCLI(t, "windows", t.TempDir(), srv.URL, g, "clone", "acme/crm", "--json")
			if tc.code == "" && r.Code != 0 {
				t.Fatalf("want success: %d %s", r.Code, r.Stdout)
			}
			if tc.code != "" && !strings.Contains(r.Stdout, `"code":"`+tc.code+`"`) {
				t.Fatalf("want %s: %s", tc.code, r.Stdout)
			}
			wantClones := 2
			if tc.retry == "" {
				wantClones = 1
			}
			if g.clones != wantClones {
				t.Fatalf("clones = %d, want %d", g.clones, wantClones)
			}
			if tc.retry != "" && !slices.Contains(g.cloneCalls()[1], tc.retry) {
				t.Fatalf("retry args %v lack %s", g.cloneCalls()[1], tc.retry)
			}
		})
	}
}

func (g *cloneGit) cloneCalls() [][]string {
	var out [][]string
	for _, c := range g.calls {
		if slices.Contains(c, "clone") {
			out = append(out, c)
		}
	}
	return out
}

func TestUnpackFailed(t *testing.T) {
	for _, tc := range []struct {
		stderr string
		want   bool
	}{
		{"fatal: fetch-pack: invalid index-pack output", true},
		{"error: index-pack died of signal 9\nfatal: index-pack failed", true},
		{"fatal: unable to write file .git/objects/pack/tmp_pack_x: No space left on device", true},
		{"fatal: early EOF\nfatal: fetch-pack: invalid index-pack output", false},
		{"fatal: the remote end hung up unexpectedly", false},
		{"fatal: Authentication failed", false},
		{"fatal: something new", false},
	} {
		if got := unpackFailed(tc.stderr); got != tc.want {
			t.Errorf("unpackFailed(%q) = %v, want %v", tc.stderr, got, tc.want)
		}
	}
}
