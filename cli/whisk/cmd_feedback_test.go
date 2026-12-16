package whisk

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

func TestFeedbackMessage(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		stdin string
		want  string
		code  string
	}{
		{"no words", nil, "", "", "INVALID_REQUEST"},
		{"empty word", []string{""}, "", "", "INVALID_REQUEST"},
		{"blank words", []string{"  ", " "}, "", "", "INVALID_REQUEST"},
		{"dash reads stdin", []string{"-"}, "  from stdin\n", "from stdin", ""},
		{"dash with empty stdin", []string{"-"}, "", "", "INVALID_REQUEST"},
		{"words are joined", []string{"a", "b"}, "ignored", "a b", ""},
		{"dash among words is text", []string{"a", "-"}, "ignored", "a -", ""},
	}
	for _, c := range cases {
		got, err := feedbackMessage(c.args, []byte(c.stdin))
		if got != c.want || (err == nil) != (c.code == "") || (err != nil && err.Code != c.code) {
			t.Errorf("%s: got %q %v, want %q %q", c.name, got, err, c.want, c.code)
		}
	}
}

func TestFeedbackReadsStdin(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{{nil, false}, {[]string{"-"}, true}, {[]string{" - "}, true}, {[]string{"a", "-"}, false}, {[]string{"x"}, false}}
	for _, c := range cases {
		if got := feedbackReadsStdin(c.args); got != c.want {
			t.Errorf("%q: got %v", c.args, got)
		}
	}
}

func TestBuildFeedbackInput(t *testing.T) {
	bound := config.Binding{Org: "acme", App: "crm"}
	cases := []struct {
		name     string
		f        feedbackFlags
		b        config.Binding
		ok       bool
		org, app string
		agent    string
		want     api.FeedbackInput
	}{
		{"no binding, no agent", feedbackFlags{kind: "bug"}, config.Binding{}, false, "", "", "",
			api.FeedbackInput{Kind: "bug", Message: "m", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64"}}},
		{"binding only", feedbackFlags{}, bound, true, "", "", "claude-code",
			api.FeedbackInput{Message: "m", Org: "acme", App: "crm", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64", "agent": "claude-code"}}},
		{"flags override the binding", feedbackFlags{}, bound, true, "beta", "shop", "",
			api.FeedbackInput{Message: "m", Org: "beta", App: "shop", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64"}}},
		{"org flag only", feedbackFlags{}, bound, true, "beta", "", "",
			api.FeedbackInput{Message: "m", Org: "beta", App: "crm", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64"}}},
		{"app flag without a binding", feedbackFlags{}, config.Binding{}, false, "", "shop", "",
			api.FeedbackInput{Message: "m", App: "shop", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64"}}},
		{"code is upper-cased and command trimmed", feedbackFlags{kind: "bug", code: " health_check_failed ", command: " whisk deploy "}, bound, true, "", "", "",
			api.FeedbackInput{Kind: "bug", Message: "m", Org: "acme", App: "crm", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64", "code": "HEALTH_CHECK_FAILED", "command": "whisk deploy"}}},
		{"blank code and command are left out", feedbackFlags{code: "  ", command: ""}, config.Binding{}, false, "", "", "",
			api.FeedbackInput{Message: "m", Context: map[string]string{"cli_version": "dev", "os": "linux", "arch": "amd64"}}},
	}
	for _, c := range cases {
		got := buildFeedbackInput("m", c.f, c.b, c.ok, c.org, c.app, c.agent, "dev", "linux", "amd64")
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestRetryAnonymously(t *testing.T) {
	coded := func(code string) error { return &api.Error{Code: code} }
	cases := []struct {
		name     string
		hasToken bool
		err      error
		want     bool
	}{
		{"auth required", true, coded("AUTH_REQUIRED"), true},
		{"token expired", true, coded("TOKEN_EXPIRED"), true},
		{"token revoked", true, coded("TOKEN_REVOKED"), true},
		{"token signature", true, coded("TOKEN_SIGNATURE"), true},
		{"another code", true, coded("NOT_FOUND"), false},
		{"no token", false, coded("TOKEN_EXPIRED"), false},
		{"no error", true, nil, false},
		{"not an api error", true, output.New("AUTH_REQUIRED", "x", "y", nil), false},
	}
	for _, c := range cases {
		if got := retryAnonymously(c.hasToken, c.err); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestRenderFeedbackReceipt(t *testing.T) {
	cases := []struct {
		redacted int
		want     []string
	}{
		{0, []string{"Thanks (feedback 01FB)"}},
		{1, []string{"Thanks (feedback 01FB)", "1 value that looked like credentials was masked before it was stored."}},
		{2, []string{"Thanks (feedback 01FB)", "2 values that looked like credentials were masked before it was stored."}},
	}
	for _, c := range cases {
		got := renderFeedbackReceipt(api.FeedbackReceipt{ID: "01FB", Message: "Thanks", Redacted: c.redacted})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("redacted %d: got %q", c.redacted, got)
		}
	}
}

func TestRenderOwnFeedback(t *testing.T) {
	created := time.Date(2026, 9, 29, 3, 0, 0, 0, time.UTC)
	items := []api.OwnFeedback{
		{ID: "01FB", Kind: "bug", Status: "resolved", Org: "acme", App: "crm", SentByYou: true, CreatedAt: created,
			Message: "whisk deploy printed\nHEALTH_CHECK_FAILED", Note: "The excerpt now names\nthe port."},
		{ID: "01FC", Kind: "idea", Status: "open", Org: "acme", CreatedAt: created, Message: strings.Repeat("a", 80)},
	}
	header := []string{"ID", "WHEN", "KIND", "STATUS", "WHERE", "FROM", "MESSAGE"}
	rows := [][]string{
		{"01FB", "2026-09-29 03:00", "bug", "resolved", "acme/crm", "you", "whisk deploy printed HEALTH_CHECK_FAILED"},
		{"01FC", "2026-09-29 03:00", "idea", "open", "acme", "your org", strings.Repeat("a", 60) + "…"},
	}
	cases := []struct {
		name string
		page api.OwnFeedbackPage
		want tabledText
	}{
		{"empty", api.OwnFeedbackPage{}, tabledText{Before: "No feedback from you or your org matches. Send some with whisk feedback \"...\".\n"}},
		{"rows, note and cursor", api.OwnFeedbackPage{Items: items, NextCursor: "01FA"},
			tabledText{Header: header, Rows: rows, After: "01FB, from the Whisk team: The excerpt now names the port.\nMore with --cursor 01FA. whisk feedback show <id> prints one in full.\n"}},
		{"no cursor, no note", api.OwnFeedbackPage{Items: items[1:]},
			tabledText{Header: header, Rows: rows[1:], After: "whisk feedback show <id> prints one in full.\n"}},
	}
	for _, c := range cases {
		if got := renderOwnFeedback(time.UTC, c.page); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestFeedbackQuery(t *testing.T) {
	got := feedbackQuery(api.FeedbackQuery{Status: "resolved", Kind: "bug", Org: "old", Cursor: "c", Limit: 5}, "acme")
	if want := (api.FeedbackQuery{Status: "resolved", Kind: "bug", Org: "acme", Cursor: "c", Limit: 5}); got != want {
		t.Errorf("got %+v", got)
	}
}

func TestRenderFeedback(t *testing.T) {
	created := time.Date(2026, 9, 29, 3, 0, 0, 0, time.UTC)
	resolved := created.Add(time.Hour)
	cases := []struct {
		name string
		f    api.OwnFeedback
		want string
	}{
		{"resolved with a note", api.OwnFeedback{ID: "01FB", Kind: "bug", Status: "resolved", Org: "acme", App: "crm", CreatedAt: created, ResolvedAt: &resolved, Message: "m", Note: "Fixed."},
			"Feedback 01FB, a bug sent " + "2026-09-29 03:00" + " about acme/crm, is resolved (resolved " + "2026-09-29 04:00" + ").\n\nm\n\nFrom the Whisk team: Fixed.\n"},
		{"open without a note", api.OwnFeedback{ID: "01FD", Kind: "difficulty", Status: "open", CreatedAt: created, Message: "m"},
			"Feedback 01FD, a difficulty sent " + "2026-09-29 03:00" + ", is open.\n\nm\n\nThe Whisk team has not resolved it yet.\n"},
		{"org only", api.OwnFeedback{ID: "01FE", Kind: "idea", Status: "open", Org: "acme", CreatedAt: created, Message: "m", Note: "Noted."},
			"Feedback 01FE, a idea sent " + "2026-09-29 03:00" + " about acme, is open.\n\nm\n\nFrom the Whisk team: Noted.\n"},
		{"resolved without a note", api.OwnFeedback{ID: "01FF", Kind: "praise", Status: "resolved", CreatedAt: created, ResolvedAt: &resolved, Message: "m"},
			"Feedback 01FF, a praise sent " + "2026-09-29 03:00" + ", is resolved (resolved " + "2026-09-29 04:00" + ").\n\nm\n"},
	}
	for _, c := range cases {
		if got := renderFeedback(time.UTC, c.f); got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.want)
		}
	}
}
