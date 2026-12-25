package whisk

import (
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

func TestSplitLocal(t *testing.T) {
	cases := []struct {
		paths, commit, local []string
	}{
		{nil, nil, nil},
		{[]string{"whisk.yaml", "src/app.ts"}, []string{"whisk.yaml", "src/app.ts"}, nil},
		{[]string{".whisk/dev/secrets.env", "whisk.yaml"}, []string{"whisk.yaml"}, []string{".whisk/dev/secrets.env"}},
		{[]string{"app/.whisk/dev/compose.yaml"}, nil, []string{"app/.whisk/dev/compose.yaml"}},
		{[]string{`".whisk/dev/odd name.env"`}, nil, []string{`".whisk/dev/odd name.env"`}},
		{[]string{"notes.txt -> .whisk/dev/secrets.env"}, nil, []string{"notes.txt -> .whisk/dev/secrets.env"}},
		{[]string{".whisk/app.json", ".whisk/devices.txt", "x.whisk/dev/y"}, []string{".whisk/app.json", ".whisk/devices.txt", "x.whisk/dev/y"}, nil},
	}
	for _, c := range cases {
		commit, local := splitLocal(c.paths)
		if strings.Join(commit, "|") != strings.Join(c.commit, "|") || strings.Join(local, "|") != strings.Join(c.local, "|") {
			t.Errorf("splitLocal(%v) = %v, %v; want %v, %v", c.paths, commit, local, c.commit, c.local)
		}
	}
}

func TestBindingVerdict(t *testing.T) {
	const gitURL = "https://git.whisk.run/01J/a1.git"
	cases := []struct {
		name      string
		remote    string
		remoteOK  bool
		wantFix   string
		wantShown string
	}{
		{"no remote yet", "", false, "", ""},
		{"remote read but empty", "", true, "", ""},
		{"the bound app's remote", gitURL, true, "", ""},
		{"the bound app's remote with a trailing slash", gitURL + "/", true, "", ""},
		{"remote of another app with credentials", "https://user:pw@git.whisk.run/02K/b7.git", true, "whisk use acme/crm", "https://git.whisk.run/02K/b7.git"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := bindingVerdict(c.remote, gitcmd.Redact(c.remote), c.remoteOK, gitURL, "acme/crm")
			if c.wantFix == "" {
				if e != nil {
					t.Fatalf("refused: %+v", e)
				}
				return
			}
			if e == nil || e.Code != "INVALID_REQUEST" || !strings.Contains(e.Fix, c.wantFix) {
				t.Fatalf("verdict %+v, want INVALID_REQUEST with fix naming %s", e, c.wantFix)
			}
			if strings.Contains(e.Message, "pw@") || e.Details["remote"] != c.wantShown || e.Details["reason"] != "binding_mismatch" {
				t.Errorf("remote shown wrongly: %+v", e)
			}
		})
	}
}

func TestAppNamed(t *testing.T) {
	for _, c := range []struct {
		org, app string
		want     bool
	}{{"", "", false}, {"acme", "", true}, {"", "crm", true}, {"acme", "crm", true}} {
		if got := appNamed(c.org, c.app); got != c.want {
			t.Errorf("appNamed(%q, %q) = %v", c.org, c.app, got)
		}
	}
}

func TestPushedCommit(t *testing.T) {
	for _, c := range []struct {
		src, branch string
		want        bool
	}{{"HEAD", "main", true}, {"main", "main", true}, {"draft", "main", false}} {
		if got := headPushed(c.src, c.branch); got != c.want {
			t.Errorf("headPushed(%q, %q) = %v", c.src, c.branch, got)
		}
	}
	if sha, err := branchSHA("draft", gitcmd.Result{Stdout: "abc\n"}); sha != "abc" || err != nil {
		t.Errorf("a branch that exists: %q %v", sha, err)
	}
	if sha, err := branchSHA("draft", gitcmd.Result{ExitCode: 1, Stdout: "abc"}); sha != "" || output.ExitCode(err) != 1 {
		t.Errorf("a branch that does not exist: %q %v", sha, err)
	}
}
