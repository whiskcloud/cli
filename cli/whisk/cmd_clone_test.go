package whisk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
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

func runCloneCLI(t *testing.T, goos, dir, api string, git gitcmd.Runner, args ...string) result {
	t.Helper()
	return runRemoteWith(t, goos, "", dir, api, git, args...)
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

func TestBindClonePlan(t *testing.T) {
	cases := []struct {
		name                            string
		bound, fork, wantSave, wantHide bool
	}{
		{"plain app", false, false, true, false},
		{"fork", false, true, true, true},
		{"fork whose code carries a binding", true, true, false, false},
		{"plain app with a binding", true, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := bindClonePlan(c.bound, c.fork); got != (clonePlan{Save: c.wantSave, Exclude: c.wantHide}) {
				t.Errorf("bindClonePlan = %+v", got)
			}
		})
	}
}

func TestCloneSummary(t *testing.T) {
	if got := cloneSummary("acme", "crm", "crm", ""); got != "Cloned acme/crm into crm. The app has no code yet; add some and run whisk deploy." {
		t.Errorf("no code yet: %q", got)
	}
	if got := cloneSummary("acme", "crm", "crm", "abc1234abcdef"); got != "Cloned acme/crm into crm at abc1234. git pull and git push work there; whisk deploy puts changes live." {
		t.Errorf("with code: %q", got)
	}
	ok, bad := gitcmd.Result{Stdout: "abc\n"}, gitcmd.Result{ExitCode: 1}
	if headSha(ok, nil) != "abc" || headSha(bad, nil) != "" || headSha(ok, os.ErrNotExist) != "" {
		t.Error("headSha")
	}
}

func TestCloneArgumentChecks(t *testing.T) {
	org, app, dir, e := cloneRef([]string{"acme/crm"})
	if e != nil || org != "acme" || app != "crm" || dir != "crm" {
		t.Errorf("cloneRef = %q %q %q %v", org, app, dir, e)
	}
	if _, _, dir, e := cloneRef([]string{"acme/crm", "here"}); e != nil || dir != "here" {
		t.Errorf("a named directory: %q %v", dir, e)
	}
	if _, _, _, e := cloneRef([]string{"crm"}); e == nil || e.Code != "INVALID_REQUEST" {
		t.Errorf("a bad reference: %v", e)
	}
	if repoMissing("https://git/x.git", "acme", "crm") != nil || repoMissing("", "acme", "crm").Code != "PLATFORM_UNAVAILABLE" {
		t.Error("repoMissing")
	}
	if dirInUse(true, "here", "acme", "crm") != nil || dirInUse(false, "here", "acme", "crm").Code != "INVALID_REQUEST" {
		t.Error("dirInUse")
	}
	if got := cloneTarget("/work", "crm"); got != filepath.Join("/work", "crm") {
		t.Errorf("relative target %q", got)
	}
	if got := cloneTarget("/work", "/abs/crm"); got != "/abs/crm" {
		t.Errorf("absolute target %q", got)
	}
}

func TestCloneRetry(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		extra  []string
		retry  bool
	}{
		{"unpack", "fatal: fetch-pack: invalid index-pack output", []string{"-c", "pack.threads=1"}, true},
		{"dropped connection", "error: RPC failed; curl 18 transfer closed\nfatal: early EOF\nfatal: fetch-pack: invalid index-pack output", []string{}, true},
		{"unknown", "fatal: something new", nil, false},
		{"authentication", "fatal: Authentication failed", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			extra, why := cloneRetry(c.stderr)
			if (extra != nil) != c.retry || !slices.Equal(extra, c.extra) || (why != "") != c.retry {
				t.Errorf("cloneRetry = %v, %q", extra, why)
			}
		})
	}
}

func cloneAttempts(results []gitcmd.Result, goos string) (int, gitcmd.Result) {
	st, runs := cloneState{}, 1
	for i, res := range results {
		next, act := nextCloneStep(res, goos, "git.whisk.run", st)
		if !act.Again || i+1 >= len(results) {
			return runs, res
		}
		st, runs = next, runs+1
	}
	return runs, gitcmd.Result{}
}

func TestNextCloneStep(t *testing.T) {
	unpack := gitcmd.Result{ExitCode: 128, Stderr: "fatal: fetch-pack: invalid index-pack output"}
	dropped := gitcmd.Result{ExitCode: 128, Stderr: "error: RPC failed; curl 18 transfer closed\nfatal: early EOF\nfatal: fetch-pack: invalid index-pack output"}
	tls := gitcmd.Result{ExitCode: 128, Stderr: "fatal: unable to access 'https://git.whisk.run/01J/a1.git/': SSL certificate problem: unable to get local issuer certificate"}
	other := gitcmd.Result{ExitCode: 128, Stderr: "fatal: something new"}
	ok := gitcmd.Result{}
	cases := []struct {
		name     string
		goos     string
		results  []gitcmd.Result
		attempts int
		class    string
	}{
		{"works first time", "linux", []gitcmd.Result{ok}, 1, ""},
		{"unpack then works", "windows", []gitcmd.Result{unpack, ok}, 2, ""},
		{"unpack twice is this computer's", "windows", []gitcmd.Result{unpack, unpack}, 2, "GIT_UNPACK_FAILED"},
		{"dropped twice is the network's", "windows", []gitcmd.Result{dropped, dropped}, 2, "PLATFORM_UNAVAILABLE"},
		{"unknown is not retried", "windows", []gitcmd.Result{other, ok}, 1, "GIT_CLONE_FAILED"},
		{"tls on windows then schannel works", "windows", []gitcmd.Result{tls, ok}, 2, ""},
		{"tls on windows, schannel fails too", "windows", []gitcmd.Result{tls, tls}, 2, "GIT_TLS_UNTRUSTED"},
		{"tls on windows, schannel then unpack, then works", "windows", []gitcmd.Result{tls, unpack, ok}, 3, ""},
		{"tls on linux is not retried", "linux", []gitcmd.Result{tls, ok}, 1, "GIT_TLS_UNTRUSTED"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			attempts, final := cloneAttempts(c.results, c.goos)
			if attempts != c.attempts {
				t.Fatalf("attempts = %d, want %d", attempts, c.attempts)
			}
			if c.class == "" {
				if !final.OK() {
					t.Errorf("final %+v", final)
				}
				return
			}
			var e *output.Error
			if !errors.As(cloneFailed(final, "git.whisk.run", c.goos, strings.Contains(c.name, "schannel")), &e) || e.Code != c.class {
				t.Errorf("class %v, want %s", e, c.class)
			}
		})
	}
	st, act := nextCloneStep(tls, "windows", "git.whisk.run", cloneState{})
	if !st.Schannel || !act.Again || act.Say != "git's OpenSSL does not trust git.whisk.run; retrying with the Windows certificate store." ||
		!slices.Equal(cloneArgs(st, act, []string{"clone"}), []string{"-c", "http.sslBackend=schannel", "clone"}) {
		t.Errorf("schannel step %+v %+v", st, act)
	}
	st, act = nextCloneStep(unpack, "linux", "h", cloneState{Schannel: true})
	if !st.Retried || !st.Schannel || act.Say != "git on this computer could not unpack the copy the platform sent. Retrying once." ||
		!slices.Equal(cloneArgs(st, act, []string{"clone"}), []string{"-c", "http.sslBackend=schannel", "-c", "pack.threads=1", "clone"}) {
		t.Errorf("retry step %+v %+v", st, act)
	}
}

func TestCloneFailed(t *testing.T) {
	cases := []struct {
		name     string
		stderr   string
		goos     string
		schannel bool
		code     string
		fixHas   string
	}{
		{"auth failed", "fatal: Authentication failed for 'https://git.whisk.run/01J/a1.git/'", "linux", false, "AUTH_REQUIRED", "whisk login again"},
		{"tls on linux", "fatal: unable to access: SSL certificate problem: unable to get local issuer certificate", "linux", false, "GIT_TLS_UNTRUSTED", "whisk clone again"},
		{"tls on windows before schannel", "fatal: unable to access: SSL certificate problem: unable to get local issuer certificate", "windows", false, "GIT_TLS_UNTRUSTED", "http.sslBackend schannel"},
		{"tls on windows after schannel", "fatal: unable to access: SSL certificate problem: unable to get local issuer certificate", "windows", true, "GIT_TLS_UNTRUSTED", "HTTPS-inspecting proxy"},
		{"network", "fatal: unable to access: Could not resolve host: git.whisk.run", "linux", false, "PLATFORM_UNAVAILABLE", "Retry with backoff"},
		{"unpack on linux", "fatal: fetch-pack: invalid index-pack output", "linux", false, "GIT_UNPACK_FAILED", "synced folder"},
		{"unpack on windows", "fatal: fetch-pack: invalid index-pack output", "windows", false, "GIT_UNPACK_FAILED", "OneDrive"},
		{"unknown", "fatal: something new", "linux", false, "GIT_CLONE_FAILED", "git version is 2.30"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var e *output.Error
			err := cloneFailed(gitcmd.Result{ExitCode: 128, Stderr: c.stderr}, "git.whisk.run", c.goos, c.schannel)
			if !errors.As(err, &e) || e.Code != c.code || !strings.Contains(e.Fix, c.fixHas) || strings.Contains(e.Fix, "deploy again") {
				t.Errorf("cloneFailed = %+v", e)
			}
		})
	}
}

func TestCredentialHelper(t *testing.T) {
	cases := []struct {
		name  string
		input string
		req   map[string]string
		ours  bool
		reply string
	}{
		{"https", "protocol=https\nhost=git.whisk.run\npath=acme/crm.git\n\n", map[string]string{"protocol": "https", "host": "git.whisk.run", "path": "acme/crm.git"}, true, "username=whisk\npassword=tok\n"},
		{"http gets nothing", "protocol=http\nhost=git.whisk.run\n\n", map[string]string{"protocol": "http", "host": "git.whisk.run"}, false, ""},
		{"no protocol", "host=git.whisk.run\n\n", map[string]string{"host": "git.whisk.run"}, true, "username=whisk\npassword=tok\n"},
		{"carriage returns", "protocol=https\r\nhost=git.whisk.run\r\n\r\nignored=1\n", map[string]string{"protocol": "https", "host": "git.whisk.run"}, true, "username=whisk\npassword=tok\n"},
		{"lines without equals", "protocol=https\nnonsense\n\n", map[string]string{"protocol": "https"}, true, "username=whisk\npassword=tok\n"},
		{"empty", "", map[string]string{}, true, "username=whisk\npassword=tok\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := parseCredentialRequest(strings.NewReader(c.input))
			if !reflect.DeepEqual(req, c.req) || credentialForUs(req) != c.ours || credentialAnswer(req, "tok") != c.reply {
				t.Errorf("request %v, ours %v, answer %q", req, credentialForUs(req), credentialAnswer(req, "tok"))
			}
		})
	}
	quit := credentialRefusal(output.New("AUTH_REQUIRED", "No token\nfor you.", "Run whisk login.", nil))
	if quit != "whisk: AUTH_REQUIRED: No token for you.\nwhisk: fix: Run whisk login.\n" {
		t.Errorf("refusal %q", quit)
	}
	if plain := credentialRefusal(errors.New("boom")); plain != "whisk: AUTH_REQUIRED: boom\nwhisk: fix: Run whisk login, then run the git command again.\n" {
		t.Errorf("plain refusal %q", plain)
	}
}

func TestCredentialLine(t *testing.T) {
	for _, c := range []struct {
		read bool
		text string
		line string
		more bool
	}{
		{true, "host=git.whisk.run\r", "host=git.whisk.run", true},
		{true, "\r", "", false},
		{true, "", "", false},
		{false, "left over", "left over", false},
	} {
		if line, more := credentialLine(c.read, c.text); line != c.line || more != c.more {
			t.Errorf("credentialLine(%v, %q) = %q %v", c.read, c.text, line, more)
		}
	}
}
