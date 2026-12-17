package whisk

import (
	"errors"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/output"
)

func TestDiscardOutcome(t *testing.T) {
	gotpl := deleteTarget{org: "acme", id: "01A", slug: "gotpl"}
	crm := deleteTarget{org: "acme", id: "01B", slug: "crm"}
	asked := needsHumanDelete("https://whisk.run", []deleteTarget{gotpl, crm})
	pushed := discardTry{target: crm, err: errors.New("pushed"), code: "CONFLICT", status: 409}
	for _, c := range []struct {
		name    string
		asked   error
		tries   []discardTry
		code    string
		deleted int
		text    string
	}{
		{"every app empty and theirs", asked, []discardTry{{target: gotpl}}, "", 0, "Deleted acme/gotpl. whisk apps restore 01A brings it back within 7 days.\n"},
		{"one deleted, one for a person", asked, []discardTry{{target: gotpl}, pushed}, "NEEDS_HUMAN", 1, ""},
		{"a platform without the route", asked, []discardTry{{target: crm, err: errors.New("404"), code: "HTTP_404", status: 404}}, "NEEDS_HUMAN", 0, ""},
		{"the platform failing", asked, []discardTry{{target: gotpl, err: &output.Error{Code: "PLATFORM_UNAVAILABLE"}, code: "PLATFORM_UNAVAILABLE", status: 503}}, "PLATFORM_UNAVAILABLE", 0, ""},
		{"the lookup failing", &output.Error{Code: "NOT_FOUND"}, nil, "NOT_FOUND", 0, ""},
	} {
		out, err := discardOutcome(c.asked, c.tries, "https://whisk.run")
		e, _ := errors.AsType[*output.Error](err)
		switch {
		case c.code == "" && (err != nil || out.text != c.text):
			t.Errorf("%s: %v %q", c.name, err, out.text)
		case c.code != "" && (e == nil || e.Code != c.code):
			t.Errorf("%s: got %v, want %s", c.name, err, c.code)
		case e != nil && c.deleted > 0 && len(e.Details["deleted"].([]map[string]any)) != c.deleted:
			t.Errorf("%s: %v", c.name, e.Details)
		}
		if e != nil && c.deleted > 0 && strings.Contains(e.Details["url"].(string), "01A") {
			t.Errorf("%s: the link names %s", c.name, e.Details["url"])
		}
	}
}

func TestHumanDeleteTargets(t *testing.T) {
	ts := []deleteTarget{{org: "acme", id: "01A", slug: "gotpl", name: "gotpl"}}
	if got := humanDeleteTargets(needsHumanDelete("https://whisk.run", ts)); len(got) != 1 || got[0] != ts[0] {
		t.Errorf("%+v", got)
	}
	if got := humanDeleteTargets(&output.Error{Code: "NOT_FOUND"}); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if got := humanDeleteTargets(nil); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
