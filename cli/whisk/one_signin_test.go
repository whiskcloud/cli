package whisk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/whisk-run/cli/internal/config"
)

func TestLoginForTheWholeAccountReplacesTheOthers(t *testing.T) {
	b := &boundAPI{allOrgs: true, orgs: []string{"acme"}}
	inner := b.server(t)
	defer inner.Close()
	var mu sync.Mutex
	revoked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.URL.Path == "/v1/tokens/self" {
			mu.Lock()
			revoked = append(revoked, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	defer srv.Close()
	store := &memStore{m: map[string]config.Credential{
		"default":      {Token: "whsk_old_default", API: srv.URL, Org: "northwind"},
		"contoso":      {Token: "whsk_old_contoso", API: srv.URL, Org: "contoso"},
		"staging":      {Token: "whsk_staging", API: "https://api.staging.example"},
		"jane":         {Token: "whsk_old_jane", API: srv.URL + "/"},
		"jane:pending": {API: srv.URL, PrivateKey: "x"},
	}}
	cfgDir := t.TempDir()
	run := func(args ...string) result {
		t.Helper()
		var out, errb bytes.Buffer
		e := Env{Stdout: &out, Stderr: &errb, Dir: t.TempDir(), ConfigDir: cfgDir, Store: store, Getenv: func(k string) string { return map[string]string{"WHISK_API": srv.URL}[k] }}
		code := Run(context.Background(), args, e)
		r := result{Code: code, Stdout: out.String(), Stderr: errb.String()}
		if strings.HasPrefix(strings.TrimSpace(r.Stdout), "{") {
			_ = json.Unmarshal([]byte(strings.SplitN(r.Stdout, "\n", 2)[0]), &r.JSON)
		}
		return r
	}

	r := run("login", "--profile", "jane", "--wait", "--json")
	if r.Code != 0 || r.JSON["all_orgs"] != true {
		t.Fatalf("login: %+v", r)
	}
	gone, _ := r.JSON["signed_out"].([]any)
	if len(gone) != 2 || gone[0] != "contoso" || gone[1] != "default" {
		t.Fatalf("signed out %v, want contoso and default", gone)
	}
	slices.Sort(revoked)
	if want := []string{"whsk_old_contoso", "whsk_old_default", "whsk_old_jane"}; !slices.Equal(revoked, want) {
		t.Fatalf("revoked %v, want %v", revoked, want)
	}
	names, _ := store.List()
	if want := []string{"jane", "staging"}; !slices.Equal(names, want) {
		t.Fatalf("profiles left %v, want %v", names, want)
	}
	cfg, err := config.Load(cfgDir)
	if err != nil || cfg.Profile != "jane" {
		t.Fatalf("the computer's profile is %q (%v), want jane", cfg.Profile, err)
	}
	if r := run("apps", "list", "--json"); r.Code != 0 {
		t.Fatalf("a command naming no profile uses the new sign-in: %+v", r)
	}
}

func TestReplacedBy(t *testing.T) {
	held := map[string]config.Credential{
		"default": {Token: "a", API: "https://api.whisk.run"},
		"other":   {Token: "b", API: "https://API.whisk.run/"},
		"dev":     {Token: "c", API: "http://localhost:8080"},
		"empty":   {API: "https://api.whisk.run"},
	}
	cases := []struct {
		name    string
		allOrgs bool
		current string
		want    []string
	}{
		{"whole account", true, "default", []string{"other"}},
		{"whole account into a new profile", true, "new", []string{"default", "other"}},
		{"one business", false, "default", []string{}},
	}
	for _, c := range cases {
		if got := replacedBy(c.allOrgs, c.current, "https://api.whisk.run", held); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProfileAfterLogin(t *testing.T) {
	for _, c := range []struct {
		name         string
		loaded       bool
		cfgProfile   string
		current      string
		lookupOK     bool
		stillHeld    bool
		check, moves bool
	}{
		{"the computer's profile is the one just signed in", true, "jane", "jane", false, false, false, false},
		{"another profile that is still signed in", true, "default", "jane", true, true, true, false},
		{"the default was replaced", true, "default", "jane", true, false, true, true},
		{"the store could not be asked", true, "default", "jane", false, false, true, false},
		{"the config could not be read", false, "", "jane", true, false, false, false},
	} {
		check := heldCheckNeeded(c.loaded, c.cfgProfile, c.current)
		if check != c.check || (check && profileMoves(c.lookupOK, c.stillHeld) != c.moves) {
			t.Errorf("%s: check %v moves %v", c.name, check, profileMoves(c.lookupOK, c.stillHeld))
		}
	}
	cfg := config.Config{API: "https://api.whisk.run", Profile: "default", Telemetry: true, Dashboard: "d"}
	if got := withProfile(cfg, "jane"); got.Profile != "jane" || got.API != cfg.API || !got.Telemetry || got.Dashboard != "d" || cfg.Profile != "default" {
		t.Errorf("%+v %+v", got, cfg)
	}
}

func TestHeldCredentials(t *testing.T) {
	store := map[string]config.Credential{"a": {Token: "1"}, "b": {Token: "2"}}
	lookup := func(name string) (config.Credential, bool, error) {
		if name == "broken" {
			return config.Credential{}, false, errors.New("keychain locked")
		}
		c, ok := store[name]
		return c, ok, nil
	}
	got := heldCredentials([]string{"a", "gone", "broken", "b"}, lookup)
	if len(got) != 2 || got["a"].Token != "1" || got["b"].Token != "2" {
		t.Errorf("%v", got)
	}
	if len(heldCredentials(nil, lookup)) != 0 {
		t.Error("nothing held")
	}
}
