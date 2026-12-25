package whisk

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func TestUndoLine(t *testing.T) {
	at := time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)
	cases := []struct {
		restorable bool
		want       string
	}{
		{true, "whisk restore --at 2026-10-06T09:00:00Z"},
		{false, "no self-service restore"},
	}
	for _, c := range cases {
		if got := undoLine(api.Snapshot{CreatedAt: at, Restorable: c.restorable}); !strings.Contains(got, c.want) {
			t.Errorf("%v: %q lacks %q", c.restorable, got, c.want)
		}
	}
}

func TestRestoreEndedAndRow(t *testing.T) {
	for status, want := range map[string]bool{"queued": false, "running": false, "done": true, "failed": true} {
		if restoreEnded(status) != want {
			t.Errorf("%s: want %v", status, want)
		}
	}
	row := restoreRow(api.Restore{ID: "r1", Status: "failed", Environment: "production", At: ptr(time.Date(2026, 9, 7, 14, 13, 0, 0, time.UTC)), Error: json.RawMessage(`{"code":"RESTORE_FAILED"}`)})
	if !strings.Contains(row, "r1") || !strings.Contains(row, "2026-09-07T14:13:00Z") || !strings.Contains(row, "RESTORE_FAILED") {
		t.Errorf("row %q", row)
	}
	if row := restoreRow(api.Restore{ID: "r2", Status: "done", Environment: "production", Before: "d1", At: ptr(time.Date(2026, 9, 7, 14, 12, 58, 0, time.UTC)), TargetDatabase: "app_a1"}); row != "r2  done     production to before deploy d1 (2026-09-07T14:12:58Z) into app_a1" {
		t.Errorf("row before a deploy %q", row)
	}
}

func TestRestoreFailed(t *testing.T) {
	said := api.Restore{ID: "r2", Status: "failed", Error: json.RawMessage(`{"code":"RESTORE_FAILED","message":"The restore could not finish.","fix":"Try again.","details":{"table":"customers"}}`)}
	e, ok := errors.AsType[*output.Error](restoreFailed(said))
	if !ok || e.Code != "RESTORE_FAILED" || e.Message != "The restore could not finish." || e.Fix != "Try again." || e.Details["restore"] != "r2" || e.Details["table"] != "customers" {
		t.Errorf("an error the platform recorded: %+v", e)
	}
	for name, raw := range map[string]json.RawMessage{"none": nil, "null": json.RawMessage("null")} {
		e, ok := errors.AsType[*output.Error](restoreFailed(api.Restore{ID: "r3", Status: "failed", Error: raw}))
		if !ok || e.Code != "RESTORE_FAILED" || e.Message != "Restore r3 failed without saying why." || e.Details["restore"] != "r3" || !strings.Contains(e.Fix, "whisk restore show r3") {
			t.Errorf("%s: %+v", name, e)
		}
	}
	e, ok = errors.AsType[*output.Error](restoreFailed(api.Restore{ID: "r4", Error: json.RawMessage(`[1]`)}))
	if !ok || e.Code != "RESTORE_FAILED" || e.Message != "The restore recorded an error the CLI cannot read." || e.Details["restore"] != "r4" {
		t.Errorf("an unreadable error: %+v", e)
	}
}

func ptr[T any](v T) *T { return &v }

func TestRestoreFollowed(t *testing.T) {
	for _, c := range []struct {
		wait   bool
		status string
		want   bool
	}{
		{true, "queued", true}, {true, "done", false}, {true, "failed", false}, {false, "queued", false}, {false, "done", false},
	} {
		if got := restoreFollowed(c.wait, c.status); got != c.want {
			t.Errorf("restoreFollowed(%v, %q) = %v", c.wait, c.status, got)
		}
	}
}
