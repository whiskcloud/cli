package whisk

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
)

func TestRefusedAsAgent(t *testing.T) {
	cases := []struct {
		name string
		e    api.Error
		want bool
	}{
		{"an agent token's limit", api.Error{Code: "FORBIDDEN_ROLE", Details: map[string]any{"token": "agent"}}, true},
		{"a person without the role", api.Error{Code: "FORBIDDEN_ROLE"}, false},
		{"a person, signed in", api.Error{Code: "FORBIDDEN_ROLE", Details: map[string]any{"token": "user"}}, false},
		{"an agent identity", api.Error{Code: "AGENT_CATEGORY", Details: map[string]any{"required": "human"}}, true},
		{"an identity without a category", api.Error{Code: "AGENT_CATEGORY", Details: map[string]any{"required": "change"}}, false},
		{"an agent moving to a business not Whisk's own", api.Error{Code: "FORBIDDEN_ROLE", Details: map[string]any{"token": "agent", "org": "acme", "action": "app.move"}}, true},
		{"an identity without destroy", api.Error{Code: "AGENT_CATEGORY", Details: map[string]any{"required": "destroy"}}, false},
		{"anything else", api.Error{Code: "APP_MOVE_RUNNING"}, false},
	}
	for _, c := range cases {
		if got := refusedAsAgent(&c.e); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMoveLinks(t *testing.T) {
	if got, want := moveURL("https://whisk.run", "acme", "ledger", "demo"), "https://whisk.run/o/acme/apps/ledger/move?to=demo"; got != want {
		t.Errorf("moveURL = %q, want %q", got, want)
	}
	if got, want := movePage("https://whisk.run", "acme", "01J"), "https://whisk.run/o/acme/moves/01J"; got != want {
		t.Errorf("movePage = %q, want %q", got, want)
	}
	e := needsHumanMove("https://whisk.run", "acme", "ledger", "01J", "demo")
	if e.Code != "NEEDS_HUMAN" || e.Details["url"] != "https://whisk.run/o/acme/apps/ledger/move?to=demo" || e.Details["reason"] != "move_app" || e.Details["id"] != "01J" {
		t.Errorf("needsHumanMove: %+v", e)
	}
}

func TestMoveLines(t *testing.T) {
	done := api.AppMove{From: "mf", App: "ledger", To: "demo", NewApp: "ledger", URL: "https://ledger.demo.whisk.page", OldURL: "https://ledger.mf.whisk.page", Status: apitypes.AppMoveDone}
	if lines := moveLines(done, "p"); len(lines) != 2 || !strings.Contains(lines[0], "https://ledger.demo.whisk.page") || !strings.HasPrefix(lines[1], "https://ledger.mf.whisk.page now sends") {
		t.Errorf("done: %v", lines)
	}
	done.SecretsURL = "https://whisk.run/o/demo/apps/ledger/secrets?set=A"
	if lines := moveLines(done, "p"); len(lines) != 3 {
		t.Errorf("done with keys to set: %v", lines)
	}
	if lines := moveLines(api.AppMove{From: "mf", App: "ledger", Status: apitypes.AppMoveCancelled}, "p"); !strings.Contains(lines[0], "cancelled") {
		t.Errorf("cancelled: %v", lines)
	}
	if lines := moveLines(api.AppMove{From: "mf", App: "ledger", To: "demo", Status: apitypes.AppMoveRunning, Step: apitypes.MoveStepFiles}, "https://p"); !strings.Contains(lines[0], "https://p") {
		t.Errorf("going: %v", lines)
	}
}

func TestMoveFailed(t *testing.T) {
	var oe *output.Error
	err := moveFailed(api.AppMove{ID: "m1", Step: apitypes.MoveStepDatabase, Error: &werrors.Detail{Code: "SECRET_UNSET", Message: "A key has no value.", Fix: "Set it.", Details: map[string]any{"names": []string{"A"}}}}, "https://p")
	if !errors.As(err, &oe) || oe.Code != "SECRET_UNSET" || oe.Details["move"] != "m1" || oe.Details["url"] != "https://p" || !strings.Contains(oe.Fix, "https://p") {
		t.Errorf("a failed move's own error: %+v", err)
	}
	if err := moveFailed(api.AppMove{ID: "m1", Step: apitypes.MoveStepCode}, "https://p"); !errors.As(err, &oe) || oe.Code != "PLATFORM_UNAVAILABLE" {
		t.Errorf("a failed move without an error: %v", err)
	}
}

func TestMoveBackTo(t *testing.T) {
	done := api.AppMove{ID: "m1", From: "acme", To: "demo", Status: apitypes.AppMoveDone}
	if to, err := moveBackTo(done, "demo"); err != nil || to != "acme" {
		t.Errorf("a done move into demo = %q, %v", to, err)
	}
	running := api.AppMove{From: "acme", To: "demo", Status: apitypes.AppMoveRunning}
	for name, tc := range map[string]struct {
		m   api.AppMove
		org string
	}{"a move still running": {running, "demo"}, "a move into another business": {done, "other"}} {
		var oe *output.Error
		if _, err := moveBackTo(tc.m, tc.org); !errors.As(err, &oe) || oe.Code != "INVALID_REQUEST" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestFollowLine(t *testing.T) {
	m := api.AppMove{Status: apitypes.AppMoveRunning, Step: apitypes.MoveStepFiles, Files: &apitypes.AppMoveFiles{Total: 3400, Done: 120}}
	if got := followLine(m); got != "move: running, files, 120 of 3400 files" {
		t.Errorf("followLine = %q", got)
	}
	m.Step = apitypes.MoveStepSwitch
	if got := followLine(m); got != "move: running, switch" {
		t.Errorf("followLine = %q", got)
	}
}

func TestRefusedAgentCall(t *testing.T) {
	human := &api.Error{Code: "AGENT_CATEGORY", Details: map[string]any{"required": "human"}}
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{{"an agent refused", fmt.Errorf("move: %w", human), true}, {"another refusal", &api.Error{Code: "NOT_FOUND"}, false}, {"no answer", errors.New("late"), false}} {
		if got := refusedAgentCall(c.err); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
