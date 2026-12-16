package whisk

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
)

type boundAPI struct {
	mu        sync.Mutex
	publicKey string
	device    map[string]string
	allOrgs   bool
	orgs      []string
	listed    []string
}

const boundToken = "whsk_agent_bound"

func (b *boundAPI) server(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/device/code", func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["public_key"] == "" {
			writeJSON(w, 400, map[string]any{"error": map[string]any{"code": "INVALID_REQUEST", "message": "no key", "fix": "Run whisk update"}})
			return
		}
		b.mu.Lock()
		b.publicKey, b.device = in["public_key"], in
		b.mu.Unlock()
		writeJSON(w, 200, map[string]any{"device_code": "dc-b", "user_code": "BBBB-CCCC", "verification_url": "https://whisk.run/device", "interval": 1, "expires_in": 60})
	})
	mux.HandleFunc("POST /v1/device/token", func(w http.ResponseWriter, r *http.Request) {
		if b.allOrgs {
			writeJSON(w, 200, map[string]any{"status": "approved", "token": boundToken, "expires_at": "2026-11-02T00:00:00Z", "scopes": []string{"orgs:*", "apps:*", "deploy"},
				"user": map[string]any{"id": "u1", "email": "ana@acme.example"}})
			return
		}
		writeJSON(w, 200, map[string]any{"status": "approved", "token": boundToken, "expires_at": "2026-11-02T00:00:00Z", "scopes": []string{"org:1", "deploy"},
			"org": map[string]any{"id": "01J", "slug": "acme"}, "user": map[string]any{"id": "u1", "email": "ana@acme.example"}})
	})
	signed := func(h func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			b.mu.Lock()
			pk := b.publicKey
			b.mu.Unlock()
			pub, err := tokensig.ParsePublic(pk)
			if err != nil || r.Header.Get("Authorization") != "Bearer "+boundToken ||
				tokensig.Verify(pub, r.Header.Get(tokensig.Header), r.Method, r.URL.RequestURI(), body, boundToken, time.Now()) != nil {
				writeJSON(w, 401, map[string]any{"error": map[string]any{"code": "TOKEN_SIGNATURE", "message": "not signed by this token's computer", "fix": "Run whisk login again on this computer."}})
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			h(w, r)
		}
	}
	mux.HandleFunc("GET /v1/whoami", signed(func(w http.ResponseWriter, r *http.Request) {
		orgs := []any{}
		for _, o := range b.orgs {
			orgs = append(orgs, map[string]any{"slug": o})
		}
		writeJSON(w, 200, map[string]any{"user": map[string]any{"email": "ana@acme.example"}, "orgs": orgs,
			"token": map[string]any{"kind": "agent", "scopes": []string{"deploy"}, "bound": true, "device_name": "ana-laptop"}})
	}))
	mux.HandleFunc("GET /v1/orgs/{org}/apps", signed(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		b.listed = append(b.listed, r.PathValue("org"))
		b.mu.Unlock()
		writeJSON(w, 200, map[string]any{"items": []any{}})
	}))
	mux.HandleFunc("POST /v1/tokens/git", signed(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "" {
			t.Error("the git password request carried an Idempotency-Key; its value would rest in the replay store")
		}
		writeJSON(w, 200, map[string]any{"username": "whisk", "password": "whsk_git_short", "expires_at": "2026-10-03T00:10:00Z"})
	}))
	return httptest.NewServer(mux)
}

func TestAgentName(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		flag string
		env  map[string]string
		want string
	}{
		{"Claude Code", map[string]string{"WHISK_AGENT": "Codex"}, "Claude Code"},
		{"  ", map[string]string{"WHISK_AGENT": " Codex "}, "Codex"},
		{"", map[string]string{"CLAUDECODE": "1"}, "Claude Code"},
		{"", map[string]string{"WHISK_AGENT": "Cursor", "CLAUDECODE": "1"}, "Cursor"},
		{"", map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := agentName(c.flag, env(c.env)); got != c.want {
			t.Errorf("agentName(%q, %v) = %q, want %q", c.flag, c.env, got, c.want)
		}
	}
}

func TestLoginWaits(t *testing.T) {
	cases := []struct {
		terminal, noWait, wait, want bool
	}{
		{true, false, false, true},
		{false, false, false, false},
		{false, false, true, true},
		{true, true, false, false},
		{true, true, true, false},
	}
	for _, c := range cases {
		if got := loginWaits(c.terminal, c.noWait, c.wait); got != c.want {
			t.Errorf("loginWaits(%v, %v, %v) = %v", c.terminal, c.noWait, c.wait, got)
		}
	}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	if got := resumeDeadline(time.Time{}, now); !got.Equal(now.Add(10 * time.Minute)) {
		t.Errorf("no kept expiry: %v", got)
	}
	if kept := now.Add(3 * time.Minute); !resumeDeadline(kept, now).Equal(kept) {
		t.Error("the kept expiry was not used")
	}
}

func TestResumeKey(t *testing.T) {
	kept := config.Credential{PrivateKey: "key", PendingCode: codeHash("dc-b")}
	cases := []struct {
		name    string
		pending config.Credential
		found   bool
		code    string
		want    string
		ok      bool
	}{
		{"no pending key", config.Credential{}, false, "dc-b", "", false},
		{"pending found with an empty key", config.Credential{PendingCode: codeHash("dc-b")}, true, "dc-b", "", false},
		{"another code", kept, true, "dc-other", "", false},
		{"matching code", kept, true, "dc-b", "key", true},
		{"stored but not found", kept, false, "dc-b", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := resumeKey(c.pending, c.found, c.code)
			if got != c.want || ok != c.ok {
				t.Errorf("resumeKey = %q, %v; want %q, %v", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestPollOutcome(t *testing.T) {
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Minute), now.Add(-time.Minute)
	cases := []struct {
		name     string
		tok      api.DeviceToken
		deadline time.Time
		want     pollState
	}{
		{"approved with a token", api.DeviceToken{Status: "approved", Token: "t"}, later, pollState{Approved: true}},
		{"approved after the deadline still collects", api.DeviceToken{Status: "approved", Token: "t"}, earlier, pollState{Approved: true}},
		{"approved with an empty token", api.DeviceToken{Status: "approved"}, later, pollState{Collected: true}},
		{"pending before the deadline", api.DeviceToken{Status: "pending"}, later, pollState{}},
		{"pending at the deadline", api.DeviceToken{Status: "pending"}, now, pollState{}},
		{"pending past the deadline", api.DeviceToken{Status: "pending"}, earlier, pollState{Expired: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := pollOutcome(c.tok, now, c.deadline); got != c.want {
				t.Errorf("pollOutcome = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestLoginNeedsHuman(t *testing.T) {
	e := loginNeedsHuman(api.DeviceCode{DeviceCode: "dc-b", UserCode: "BBBB-CCCC", VerificationURL: "https://whisk.run/device", ExpiresIn: 60})
	want := map[string]any{"url": "https://whisk.run/device", "user_code": "BBBB-CCCC", "device_code": "dc-b", "expires_in": 60, "resume": "whisk login --resume dc-b"}
	if e.Code != "NEEDS_HUMAN" || !reflect.DeepEqual(e.Details, want) {
		t.Errorf("details %v, want %v (code %s)", e.Details, want, e.Code)
	}
	if !strings.Contains(e.Message, "https://whisk.run/device") || !strings.Contains(e.Message, "BBBB-CCCC") || !strings.Contains(e.Fix, "whisk login --resume dc-b") {
		t.Errorf("message %q, fix %q", e.Message, e.Fix)
	}
}

func TestLoginResultAndSummary(t *testing.T) {
	expires := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	user := &apitypes.User{Email: "ana@acme.example"}
	cases := []struct {
		name      string
		tok       api.DeviceToken
		signedOut []string
		keys      map[string]any
		summary   string
	}{
		{"one org", api.DeviceToken{Token: "t", Org: &apitypes.Org{Slug: "acme"}, User: user, ExpiresAt: &expires},
			nil, map[string]any{"all_orgs": false, "org": apitypes.Org{Slug: "acme"}},
			"Signed in as ana@acme.example (org acme), profile default, token stored in the keychain and bound to this computer.\n"},
		{"all orgs, none listed", api.DeviceToken{Token: "t", User: user},
			nil, map[string]any{"all_orgs": true},
			"Signed in as ana@acme.example (all your orgs), profile default, token stored in the keychain and bound to this computer.\n"},
		{"all orgs, listed, others signed out", api.DeviceToken{Token: "t", User: user, Orgs: []apitypes.Org{{Slug: "acme"}, {Slug: "sober"}}},
			[]string{"work"}, map[string]any{"all_orgs": true, "orgs": []string{"acme", "sober"}},
			"Signed in as ana@acme.example (your businesses acme, sober), profile default, token stored in the keychain and bound to this computer.\nSigned out the other sign-ins on this computer: work.\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := loginResult(c.tok, "laptop", "default", "the keychain", c.signedOut)
			for k, want := range c.keys {
				if !reflect.DeepEqual(got[k], want) {
					t.Errorf("result[%s] = %v, want %v", k, got[k], want)
				}
			}
			_, hasOrg := got["org"]
			_, hasOrgs := got["orgs"]
			if hasOrg != (c.keys["org"] != nil) || hasOrgs != (c.keys["orgs"] != nil) || got["bound"] != true || got["device_name"] != "laptop" || got["profile"] != "default" {
				t.Errorf("result %v", got)
			}
			if s := loginSummary(c.tok, "default", "the keychain", c.signedOut); s != c.summary {
				t.Errorf("summary %q, want %q", s, c.summary)
			}
		})
	}
}

func TestPreviousSignOut(t *testing.T) {
	cases := []struct {
		had               bool
		previous, current string
		want              bool
	}{
		{false, "", "new", false},
		{true, "", "new", false},
		{true, "old", "old", false},
		{true, "old", "new", true},
	}
	for _, c := range cases {
		if got := previousSignOut(c.had, c.previous, c.current); got != c.want {
			t.Errorf("previousSignOut(%v, %q, %q) = %v", c.had, c.previous, c.current, got)
		}
	}
}
