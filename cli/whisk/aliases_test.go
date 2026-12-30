package whisk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWordsAgentsReachFor(t *testing.T) {
	root := newRoot(&session{ctx: context.Background()})
	for typed, want := range map[string]string{
		"apps get":     "whisk apps info",
		"apps show":    "whisk apps info",
		"uploads info": "whisk uploads show",
		"uploads get":  "whisk uploads show",
		"deploys get":  "whisk deploys info",
		"restart":      "whisk restart",
		"usage":        "whisk billing",
		"cache":        "whisk cdn",
		"cache purge":  "whisk cdn purge",
		"storage":      "whisk uploads",
		"products":     "whisk managed",
		"env":          "whisk envs",
		"previews":     "whisk envs",
		"preview list": "whisk envs list",
		"audit":        "whisk audit",
		"builds":       "whisk deploys",
		"builds list":  "whisk deploys list",
		"builds log":   "whisk deploys log",
		"deploys logs": "whisk deploys log",
		"connection":   "whisk connections",
		"explain":      "whisk errors",
	} {
		c, _, err := root.Find(strings.Fields(typed))
		if err != nil || c.CommandPath() != want {
			t.Errorf("whisk %s: reached %v (%v), want %s", typed, c.CommandPath(), err, want)
		}
	}
	if f := root.PersistentFlags().ShorthandLookup("q"); f == nil || f.Name != "quiet" {
		t.Errorf("-q is %v, want --quiet", f)
	}
	call, _, _ := root.Find([]string{"call"})
	if err := call.ParseFlags([]string{"--body", `{"a":1}`, "-o", "out.json", "-X", "POST", "-H", "Accept: text/html"}); err != nil {
		t.Fatal(err)
	}
	if v, _ := call.Flags().GetString("data"); v != `{"a":1}` {
		t.Errorf("--body set --data to %q", v)
	}
	if v, _ := call.Flags().GetString("output"); v != "out.json" {
		t.Errorf("-o set --output to %q", v)
	}
}

func TestCallArgs(t *testing.T) {
	for _, c := range []struct {
		method     string
		args, want []string
	}{
		{"", []string{"GET", "/a"}, []string{"GET", "/a"}},
		{"POST", []string{"/a"}, []string{"POST", "/a"}},
		{"POST", []string{"GET", "/a"}, []string{"POST", "GET", "/a"}},
	} {
		if got := callArgs(c.method, c.args); !slices.Equal(got, c.want) {
			t.Errorf("callArgs(%q, %v) = %v, want %v", c.method, c.args, got, c.want)
		}
	}
}

func TestLookupAliasesFor(t *testing.T) {
	cases := []struct {
		name     string
		sub      string
		siblings []string
		want     []string
	}{
		{"alone", "info", []string{"info"}, []string{"show", "get", "infos"}},
		{"sibling already has show and get", "info", []string{"info", "show", "get"}, []string{"infos"}},
		{"sibling aliased get", "info", []string{"info", "list", "get"}, []string{"show", "infos"}},
		{"show takes the others", "show", []string{"show", "list"}, []string{"info", "get", "shows"}},
		{"no sibling named", "info", nil, []string{"info", "show", "get", "infos"}},
		{"a plural agents type", "log", []string{"log", "info"}, []string{"logs"}},
		{"already plural", "logs", []string{"logs"}, nil},
		{"a sibling has the plural", "env", []string{"env", "envs"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lookupAliasesFor(c.sub, c.siblings); !slices.Equal(got, c.want) {
				t.Errorf("lookupAliasesFor(%q, %v) = %v, want %v", c.sub, c.siblings, got, c.want)
			}
		})
	}
}

func TestSaveCallAnswer(t *testing.T) {
	dir := t.TempDir()
	s := &session{env: Env{Dir: dir, Stdout: &strings.Builder{}, Stderr: &strings.Builder{}}}
	s.printer.Out, s.printer.Err = s.env.Stdout, s.env.Stderr
	if err := s.saveCallAnswer("page.json", "acme", "crm", "production", "GET", "https://crm--acme.whisk.page/x", callAnswer{Status: 200, Body: []byte(`{"ok":true}`)}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "page.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("saved %v %v", info, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "page.json")); string(b) != `{"ok":true}` {
		t.Errorf("saved %q", b)
	}
	if !strings.Contains(s.env.Stdout.(*strings.Builder).String(), "Saved 11 bytes to page.json.") {
		t.Errorf("stdout %q", s.env.Stdout)
	}
	err = s.saveCallAnswer("big.bin", "acme", "crm", "production", "GET", "https://crm--acme.whisk.page/x", callAnswer{Status: 200, Body: []byte("cut"), Truncated: true})
	if err == nil || !strings.Contains(err.Error(), "holds only its first") {
		t.Errorf("a cut answer: %v", err)
	}
}
