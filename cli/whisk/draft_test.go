package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
)

type draftServer struct {
	calls   []string
	args    []map[string]any
	answers []string
}

func (d *draftServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	var in struct {
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	d.calls, d.args = append(d.calls, in.Params.Name), append(d.args, in.Params.Arguments)
	answer := d.answers[0]
	d.answers = d.answers[1:]
	_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":` + answer + `}`))
}

func deployAs(t *testing.T, dir, api, token string, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	env := map[string]string{"WHISK_API": api, "WHISK_TOKEN": token}
	code := runAs(context.Background(), append([]string{"deploy", "--json"}, args...), Env{Stdout: &out, Stderr: &errb, Stdin: strings.NewReader(""), Dir: dir, ConfigDir: t.TempDir(),
		Store: &memStore{m: map[string]config.Credential{}}, Git: gitcmd.Exec{}, Getenv: func(k string) string { return env[k] }, RetryWait: func(time.Duration) {}})
	r := result{Code: code, Stdout: out.String(), Stderr: errb.String()}
	if lines := jsonLines(r.Stdout); len(lines) > 0 {
		r.JSON = lines[len(lines)-1]
	}
	return r
}

// slow: a real git repository
func TestDeployWithNoAccountBuildsADraft(t *testing.T) {
	const url = "https://jobs-ab12cd.whisk.page/?whisk_draft=c0de"
	srv := &draftServer{answers: []string{
		`{"isError":false,"structuredContent":{"url":"` + url + `","claim_url":"https://whisk.run/drafts/c0de","draft_key":"k1","commit":"abc1234","expires_at":"2026-12-28T00:00:00Z","deploy":{"id":"d1","status":"building"}}}`,
		`{"isError":false,"structuredContent":{"id":"d1","status":"live","url":"` + url + `","claim_url":"https://whisk.run/drafts/c0de","expires_at":"2026-12-28T00:00:00Z","builds_left":49}}`,
		`{"isError":true,"structuredContent":{"error":{"code":"DRAFT_BUILDS_USED","message":"Used.","fix":"Sign up."}}}`,
		`{"isError":false,"structuredContent":{"claim_url":"https://whisk.run/drafts/c0de"}}`,
	}}
	h := httptest.NewServer(srv)
	defer h.Close()
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "whisk.yaml"), []byte("whisk: 1\nname: jobs\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "logo.png"), []byte{0xff, 0xd8, 0x00}, 0o644))
	must(t, os.Symlink("/etc/hostname", filepath.Join(dir, "outside")))

	first := deployAs(t, dir, h.URL, "")
	if first.Code != 0 || first.JSON["url"] != url || first.JSON["claim_url"] != "https://whisk.run/drafts/c0de" {
		t.Fatalf("a deploy with no account should answer the draft's link: %+v", first)
	}
	files, _ := json.Marshal(srv.args[0]["files"])
	if strings.Join(srv.calls, " ") != "build_draft get_draft" || srv.args[0]["app"] != "jobs" || srv.args[1]["draft_key"] != "k1" ||
		!strings.Contains(string(files), `"encoding":"base64"`) || strings.Contains(string(files), "outside") {
		t.Fatalf("called %v with %v", srv.calls, srv.args)
	}
	if again := deployAs(t, dir, h.URL, ""); again.Code == 0 || srv.args[2]["draft_key"] != "k1" || !strings.Contains(again.Stdout+again.Stderr, "DRAFT_BUILDS_USED") {
		t.Fatalf("a second deploy should change the same draft and say why it was refused: %+v", again)
	}
	if signedIn := deployAs(t, dir, h.URL, "whsk_agent_test"); signedIn.Code != 2 || !strings.Contains(signedIn.Stdout+signedIn.Stderr, "https://whisk.run/drafts/c0de") {
		t.Fatalf("signed in, the waiting draft is claimed before anything new is made: %+v", signedIn)
	}
	if strings.Contains(gitIn(t, dir, "ls-files"), "k1") || gitIn(t, dir, "status", "--porcelain") != "" {
		t.Fatal("the draft's key stays out of the repository")
	}
}

func TestDraftMoved(t *testing.T) {
	cases := []struct {
		name, commit, head string
		ok                 bool
	}{
		{"untouched since the draft", "abc1234", "abc1234def", true},
		{"changed since", "abc1234", "fff", false},
		{"no commit known", "", "abc", false},
	}
	for _, c := range cases {
		if err := draftMoved(savedDraft{Commit: c.commit}, c.head, "acme", "jobs"); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestDraftLost(t *testing.T) {
	lost := draftProblem{Code: "DRAFT_GONE"}.refusal()
	claimed := draftProblem{Code: "DRAFT_GONE", Details: map[string]any{"claimed": true}}.refusal()
	if !draftLost(savedDraft{Key: "k"}, lost) || draftLost(savedDraft{Key: "k"}, claimed) || draftLost(savedDraft{}, lost) || draftLost(savedDraft{Key: "k"}, nil) {
		t.Fatal("only a draft that was deleted starts again under a new key")
	}
}

func TestDeployDrafts(t *testing.T) {
	signedIn := config.Credential{Token: "whsk_agent_x"}
	for _, c := range []struct {
		name         string
		opts         deployOptions
		org, app     string
		bound, found bool
		cred         config.Credential
		failed       error
		want         bool
	}{
		{name: "nobody signed in and no app", want: true},
		{name: "a stored sign-in with no token", found: true, want: true},
		{name: "a token nothing holds", cred: signedIn, want: true},
		{name: "signed in", found: true, cred: signedIn},
		{name: "bound to an app", bound: true},
		{name: "a business named", org: "acme"},
		{name: "an app named", app: "crm"},
		{name: "an environment named", opts: deployOptions{Env: "preview"}},
		{name: "a branch named", opts: deployOptions{Branch: "main"}},
		{name: "the store could not be read", failed: errors.New("locked")},
	} {
		if got := deployDrafts(c.opts, c.org, c.app, c.bound, c.found, c.cred, c.failed); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
