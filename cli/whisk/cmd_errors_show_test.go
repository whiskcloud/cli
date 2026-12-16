package whisk

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func TestErrorsArgOf(t *testing.T) {
	for arg, want := range map[string]errorsArg{
		"BUILD_FAILED":                     errorsArgCode,
		"build_failed":                     errorsArgCode,
		"62":                               errorsArgUnknown,
		"8b0b5c4d1e2f4a5b9c8d7e6f5a4b3c2d": errorsArgGroup,
		"8b0b5c4d1e2f":                     errorsArgUnknown,
		"BUILD_FAILD":                      errorsArgUnknown,
		"6a":                               errorsArgUnknown,
		"":                                 errorsArgUnknown,
	} {
		if got := errorsArgOf(arg); got != want {
			t.Errorf("errorsArgOf(%q) = %v, want %v", arg, got, want)
		}
	}
}

func TestErrorShowLines(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	at := now.Add(-5 * time.Minute)
	group := &api.ErrorGroup{ID: "62", Title: "TypeError: x is undefined", Culprit: "src/orders.ts in total", Status: "unresolved", Count: 3, Users: 1, FirstSeen: now.Add(-48 * time.Hour), LastSeen: at}
	full := api.ErrorSample{
		ID: "e3", At: at, Message: "TypeError: x is undefined", RequestID: "01J9F7N2WC1MGJYC54CHS3J8MP", Group: group,
		Frames: []api.ErrorFrame{{Function: "handle", File: "node_modules/hono/dist/hono.js", Line: 80}, {Function: "total", File: "src/orders.ts", Line: 12, InApp: true}},
		Recent: []api.ErrorOccurrence{{ID: "e3", At: at, Message: "TypeError: x is undefined", RequestID: "01J9F7N2WC1MGJYC54CHS3J8MP"}, {ID: "e1", At: at.Add(-time.Hour), Message: "TypeError: x is undefined"}},
	}
	resolved := *group
	resolved.Status = "resolved"
	for _, tc := range []struct {
		name      string
		in        api.ErrorSample
		want, not []string
	}{
		{"everything", full, []string{
			"TypeError: x is undefined",
			"Group 62, unresolved: 3 times (1 user), first seen 2d ago, last seen 5m ago.",
			"Where: src/orders.ts in total",
			"Newest occurrence e3, 5m ago (2026-11-09 11:55:00Z).",
			"Request: 01J9F7N2WC1MGJYC54CHS3J8MP. Its trace: whisk traces show 01J9F7N2WC1MGJYC54CHS3J8MP.",
			"    handle  node_modules/hono/dist/hono.js:80",
			"  > total  src/orders.ts:12",
			"Recent occurrences, newest first:",
			"  2026-11-09 10:55:00Z  -",
			"whisk errors --resolve 62",
		}, []string{"Message:", "No stack"}},
		{"no request, no stack, no recent", api.ErrorSample{ID: "e1", At: at, Message: "boom", Group: group}, []string{
			"Message: boom", "Request: none recorded.", "No stack: the error carried none.",
		}, []string{"Recent occurrences", "> "}},
		{"resolved", api.ErrorSample{ID: "e1", At: at, Group: &resolved}, []string{"It is resolved", "whisk errors --ignore 62"}, []string{"--resolve"}},
		{"a server without the group", api.ErrorSample{ID: "e1", At: at, Message: "boom"}, []string{"boom", "Newest occurrence e1"}, []string{"Group 62"}},
		{"nothing at all", api.ErrorSample{}, []string{"Error group 62", "Newest occurrence -, never (-)."}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := strings.Join(errorShowLines("62", tc.in, now), "\n")
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in\n%s", w, got)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Errorf("unexpected %q in\n%s", n, got)
				}
			}
		})
	}
}

func TestErrorShowJSON(t *testing.T) {
	at := time.Date(2026, 11, 9, 10, 3, 0, 0, time.UTC)
	group := &api.ErrorGroup{ID: "62", Title: "Error: boom"}
	frames := []api.ErrorFrame{{Function: "crash", File: "main.go", Line: 12, InApp: true}}
	recent := []api.ErrorOccurrence{{ID: "e3", At: at}, {ID: "e1", At: at}}
	full := api.ErrorSample{ID: "e3", At: at, Message: "Error: boom", RequestID: "01REQ3", Group: group, Frames: frames, Recent: recent}
	for _, c := range []struct {
		name string
		in   api.ErrorSample
		want map[string]any
	}{
		{"full", full, map[string]any{"org": "acme", "app": "crm", "id": "62", "group": group, "request_id": "01REQ3", "recent": recent,
			"latest": map[string]any{"id": "e3", "at": at, "message": "Error: boom", "request_id": "01REQ3", "frames": frames, "tags": map[string]any(nil)}}},
		{"no group, frames or recent", api.ErrorSample{ID: "e1"}, map[string]any{"org": "acme", "app": "crm", "id": "62", "group": map[string]any{"id": "62"},
			"request_id": "", "recent": []api.ErrorOccurrence{},
			"latest": map[string]any{"id": "e1", "at": time.Time{}, "message": "", "request_id": "", "frames": []api.ErrorFrame{}, "tags": map[string]any(nil)}}},
	} {
		if got := errorShowJSON("acme", "crm", "62", c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %#v", c.name, got)
		}
	}
}

func TestNotAnErrorCode(t *testing.T) {
	const id = "8b0b5c4d1e2f4a5b9c8d7e6f5a4b3c2d"
	var e *output.Error
	if !errors.As(notAnErrorCode(id), &e) || e.Code != "NOT_AN_ERROR_CODE" || !strings.Contains(e.Fix, "whisk errors show "+id) || e.Details["show"] != "whisk errors show "+id {
		t.Errorf("%+v", e)
	}
}
