package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/config"
)

type memStore struct{ m map[string]config.Credential }

func (s *memStore) Get(p string) (config.Credential, bool, error) { c, ok := s.m[p]; return c, ok, nil }
func (s *memStore) Set(p string, c config.Credential) error       { s.m[p] = c; return nil }
func (s *memStore) Delete(p string) error                         { delete(s.m, p); return nil }
func (s *memStore) Where() string                                 { return "memory" }
func (s *memStore) List() ([]string, error) {
	out := []string{}
	for p := range s.m {
		if !strings.HasSuffix(p, ":pending") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out, nil
}

type result struct {
	Code   int
	Stdout string
	Stderr string
	JSON   map[string]any
}

func runCLI(t *testing.T, dir string, env map[string]string, store config.Store, args ...string) result {
	t.Helper()
	var out, errb bytes.Buffer
	if store == nil {
		store = &memStore{m: map[string]config.Credential{}}
	}
	e := Env{Stdout: &out, Stderr: &errb, Dir: dir, ConfigDir: t.TempDir(), Store: store, Getenv: func(k string) string { return env[k] }, RetryWait: func(time.Duration) {}}
	code := runAs(context.Background(), args, e)
	r := result{Code: code, Stdout: out.String(), Stderr: errb.String()}
	if strings.HasPrefix(strings.TrimSpace(r.Stdout), "{") {
		_ = json.Unmarshal([]byte(strings.SplitN(r.Stdout, "\n", 2)[0]), &r.JSON)
	}
	return r
}

func TestCronListFromTheManifest(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "whisk.yaml"), []byte("whisk: 1\nname: crm\nfunctions:\n  - name: nightly\n    cron: \"0 6 * * *\"\n    tz: Australia/Sydney\n    graph: workflows/nightly.graph.yaml\n"), 0o644))
	r := runCLI(t, dir, nil, &memStore{}, "cron", "list", "--json")
	if r.Code != 0 {
		t.Fatalf("cron list: %+v", r)
	}
	fns := r.JSON["functions"].([]any)
	if len(fns) != 1 || fns[0].(map[string]any)["tz"] != "Australia/Sydney" || len(fns[0].(map[string]any)["next"].([]any)) != 3 {
		t.Fatalf("cron list: %v", fns)
	}
}

func TestNotLoggedIn(t *testing.T) {
	r := runCLI(t, t.TempDir(), nil, &memStore{m: map[string]config.Credential{}}, "whoami", "--json")
	if r.Code != 4 {
		t.Fatalf("whoami without a token should exit 4: %+v", r)
	}
	if e := r.JSON["error"].(map[string]any); e["code"] != "AUTH_REQUIRED" {
		t.Fatalf("error: %v", e)
	}
}

func fakeAPI(t *testing.T) (*httptest.Server, *int32) {
	var polls int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/device/code", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"device_code": "dc-1", "user_code": "ABCD-EFGH", "verification_url": "https://whisk.run/device", "interval": 1, "expires_in": 60})
	})
	mux.HandleFunc("POST /v1/device/token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "" {
			t.Errorf("the device poll sent an Idempotency-Key")
		}
		if atomic.AddInt32(&polls, 1) < 2 {
			writeJSON(w, 202, map[string]any{"status": "pending"})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "approved", "token": "whsk_agent_test", "expires_at": "2026-10-07T00:00:00Z", "scopes": []string{"org:1", "deploy"},
			"org": map[string]any{"id": "01J", "slug": "acme", "name": "Acme", "plan": "team", "status": "active"}, "user": map[string]any{"id": "u1", "email": "ana@acme.example", "name": "Ana"}})
	})
	mux.HandleFunc("GET /v1/whoami", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer whsk_agent_test" {
			writeJSON(w, 401, map[string]any{"error": map[string]any{"code": "AUTH_REQUIRED", "message": "no", "fix": "login"}})
			return
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "whisk-cli/dev (") || !strings.Contains(r.Header.Get("User-Agent"), "agent=claude") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		writeJSON(w, 200, map[string]any{"user": map[string]any{"id": "u1", "email": "ana@acme.example", "name": "Ana"}, "orgs": []map[string]any{{"id": "01J", "slug": "acme", "role": "owner", "plan": "team", "status": "active"}}, "token": map[string]any{"kind": "agent", "scopes": []string{"deploy"}, "expires_at": "2026-10-07T00:00:00Z"}})
	})
	mux.HandleFunc("DELETE /v1/tokens/self", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": r.URL.Path + " is not a resource", "fix": "check the path"}})
	})
	return httptest.NewServer(mux), &polls
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestLoginWhoamiLogout(t *testing.T) {
	srv, _ := fakeAPI(t)
	defer srv.Close()
	store := &memStore{m: map[string]config.Credential{}}
	env := map[string]string{"WHISK_API": srv.URL, "WHISK_AGENT": "claude"}
	dir := t.TempDir()

	r := runCLI(t, dir, env, store, "login", "--no-wait", "--json")
	if r.Code != 2 || r.JSON["error"].(map[string]any)["code"] != "NEEDS_HUMAN" {
		t.Fatalf("login --no-wait: %+v", r)
	}
	details := r.JSON["error"].(map[string]any)["details"].(map[string]any)
	if details["user_code"] != "ABCD-EFGH" || details["device_code"] != "dc-1" {
		t.Fatalf("details: %v", details)
	}
	r = runCLI(t, dir, env, store, "login", "--resume", "dc-1", "--json")
	if r.Code != 0 || store.m["default"].Token != "whsk_agent_test" || store.m["default"].Org != "acme" {
		t.Fatalf("login --resume: %+v store %+v", r, store.m)
	}
	r = runCLI(t, dir, env, store, "whoami", "--json")
	if r.Code != 0 || r.JSON["user"].(map[string]any)["email"] != "ana@acme.example" || r.JSON["token_source"] != "memory" {
		t.Fatalf("whoami: %+v", r)
	}
	r = runCLI(t, t.TempDir(), map[string]string{"WHISK_API": srv.URL, "WHISK_TOKEN": "whsk_agent_test", "WHISK_AGENT": "claude"}, &memStore{m: map[string]config.Credential{}}, "whoami", "--json")
	if r.Code != 0 || r.JSON["token_source"] != "WHISK_TOKEN" {
		t.Fatalf("whoami via WHISK_TOKEN: %+v", r)
	}
	r = runCLI(t, dir, env, store, "logout", "--json")
	if r.Code != 0 || r.JSON["revoked"] != true || len(store.m) != 0 {
		t.Fatalf("logout: %+v", r)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestUnknownFlagIsAnErrorNotACrash(t *testing.T) {
	r := runCLI(t, t.TempDir(), nil, nil, "--no-such-flag")
	if r.Code != 1 || !strings.Contains(r.Stderr, "UNKNOWN_COMMAND") || !strings.Contains(r.Stderr, "unknown flag") || !strings.Contains(r.Stderr, "whisk update") {
		t.Errorf("code %d, stderr %q", r.Code, r.Stderr)
	}
}

func TestFlagHint(t *testing.T) {
	cases := []struct{ msg, command, want string }{
		{"unknown flag: --output", "whisk connections list", "Run whisk connections list --json."},
		{"unknown flag: --format", "whisk apps list", "machine output is --json"},
		{"unknown shorthand flag: 'o' in -ojson", "whisk logs", "whisk has no -o:"},
		{"unknown flag: --env", "whisk status", "whisk envs list"},
		{"unknown flag: --environment", "whisk status", "whisk envs list"},
		{"unknown flag: --env", "whisk apps list", ""},
		{"unknown flag: --outputs", "whisk apps list", ""},
		{"unknown shorthand flag: 'x' in -x", "whisk apps list", ""},
		{`unknown command "nosuch" for "whisk"`, "whisk", ""},
	}
	for _, c := range cases {
		got := flagHint(c.command, unknownFlag(c.msg))
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s on %s: %q, want %q", c.msg, c.command, got, c.want)
		}
	}
}

func TestStoredTokenStaysWithItsAPI(t *testing.T) {
	var hits int32
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&hits, 1) }))
	defer elsewhere.Close()
	store := &memStore{m: map[string]config.Credential{"default": {Token: "whsk_agent_stored", API: "https://api.whisk.run"}}}
	r := runCLI(t, t.TempDir(), map[string]string{"WHISK_API": elsewhere.URL}, store, "whoami", "--json")
	if r.Code == 0 || r.JSON["error"] == nil || r.JSON["error"].(map[string]any)["code"] != "AUTH_REQUIRED" {
		t.Fatalf("whoami with WHISK_API elsewhere: %+v", r)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("the stored token was sent to %s", elsewhere.URL)
	}
	srv, _ := fakeAPI(t)
	defer srv.Close()
	store.m["default"] = config.Credential{Token: "whsk_agent_test", API: srv.URL + "/"}
	if r := runCLI(t, t.TempDir(), map[string]string{"WHISK_API": srv.URL, "WHISK_AGENT": "claude"}, store, "whoami", "--json"); r.Code != 0 {
		t.Fatalf("whoami with WHISK_API matching the token's API: %+v", r)
	}
}
