package whisk

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func TestPartRetryPlan(t *testing.T) {
	schedule := []time.Duration{2 * time.Second, 4 * time.Second}
	for _, c := range []struct {
		name    string
		status  int
		attempt int
		ctxDone bool
		want    retryDecision
	}{
		{"no answer from the store", 0, 0, false, retryDecision{Retry: true, Wait: 2 * time.Second}},
		{"a server error is retried", 500, 0, false, retryDecision{Retry: true, Wait: 2 * time.Second}},
		{"a later attempt waits longer", 503, 1, false, retryDecision{Retry: true, Wait: 4 * time.Second}},
		{"the address expired: refresh it", 403, 0, false, retryDecision{Retry: true, Refresh: true, Wait: 2 * time.Second}},
		{"timeout", 408, 0, false, retryDecision{Retry: true, Wait: 2 * time.Second}},
		{"slow down", 429, 0, false, retryDecision{Retry: true, Wait: 2 * time.Second}},
		{"a bad part is final", 400, 0, false, retryDecision{}},
		{"not found is final", 404, 0, false, retryDecision{}},
		{"retries used up", 500, 2, false, retryDecision{}},
		{"cancelled", 500, 0, true, retryDecision{}},
	} {
		if got := partRetryPlan(c.status, c.attempt, schedule, c.ctxDone); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if partStatusOf(fmt.Errorf("wrapped: %w", &api.PartError{Status: 403})) != 403 || partStatusOf(errors.New("x")) != 0 {
		t.Error("partStatusOf")
	}
}

func TestPartsToSend(t *testing.T) {
	for _, c := range []struct {
		name  string
		parts []api.UploadPart
		todo  []int
		sent  int64
	}{
		{"nothing stored", []api.UploadPart{{Number: 1, Bytes: 4}, {Number: 2, Bytes: 4}}, []int{1, 2}, 0},
		{"some stored", []api.UploadPart{{Number: 1, Bytes: 4, ETag: `"e1"`}, {Number: 2, Bytes: 4}, {Number: 3, Bytes: 2, ETag: `"e3"`}}, []int{2}, 6},
		{"all stored", []api.UploadPart{{Number: 1, Bytes: 4, ETag: `"e1"`}}, []int{}, 4},
		{"none", nil, []int{}, 0},
	} {
		todo, sent := partsToSend(c.parts)
		if fmt.Sprint(todo) != fmt.Sprint(c.todo) || sent != c.sent {
			t.Errorf("%s: %v %d", c.name, todo, sent)
		}
	}
	if storedParts(api.UploadParts{Parts: []api.UploadPart{{ETag: "a"}, {}, {ETag: "b"}}}) != 2 {
		t.Error("storedParts")
	}
}

func TestUrlsStale(t *testing.T) {
	now := time.Date(2026, 10, 19, 2, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name    string
		expires time.Time
		force   bool
		want    bool
	}{
		{"no expiry named", time.Time{}, false, false},
		{"plenty of time", now.Add(time.Hour), false, false},
		{"just over five minutes", now.Add(5*time.Minute + time.Second), false, false},
		{"five minutes left", now.Add(5 * time.Minute), false, false},
		{"under five minutes", now.Add(5*time.Minute - time.Second), false, true},
		{"already expired", now.Add(-time.Minute), false, true},
		{"forced", now.Add(time.Hour), true, true},
		{"forced with no expiry", time.Time{}, true, true},
	} {
		if got := urlsStale(c.expires, now, c.force); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestPartOrError(t *testing.T) {
	parts := []api.UploadPart{{Number: 1, URL: "u1"}, {Number: 2, URL: "u2"}}
	if p, err := partOrError(parts, 2); err != nil || p.URL != "u2" {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := partOrError(parts, 3); err == nil || err.Error() != "the platform did not name part 3" {
		t.Errorf("%v", err)
	}
}

func TestResumeDecision(t *testing.T) {
	for _, c := range []struct {
		name  string
		found bool
		err   error
		want  resumeChoice
	}{
		{"no saved state", false, nil, startFresh},
		{"no saved state, an answer anyway", false, errors.New("x"), startFresh},
		{"the store still has it", true, nil, carryOn},
		{"no longer resumable", true, &api.Error{Code: "UPLOAD_NOT_RESUMABLE"}, startAgain},
		{"not found", true, &api.Error{Code: "NOT_FOUND"}, startAgain},
		{"wrapped not found", true, fmt.Errorf("x: %w", &api.Error{Code: "NOT_FOUND"}), startAgain},
		{"another platform error", true, &api.Error{Code: "PLATFORM_UNAVAILABLE"}, giveUp},
		{"a network error", true, errors.New("connection reset"), giveUp},
	} {
		if got := resumeDecision(c.found, c.err); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

func TestPartsStopped(t *testing.T) {
	got := partsStopped(errors.New("part 3 of 5: boom"), "hero.mp4", "/w/hero.mp4", "01UP")
	if got.Code != "PLATFORM_UNAVAILABLE" || got.Message != "hero.mp4 stopped part way: part 3 of 5: boom." || !strings.Contains(got.Fix, "carries on from the parts already stored") ||
		got.Details["file"] != "/w/hero.mp4" || got.Details["upload"] != "01UP" {
		t.Errorf("%+v", got)
	}
	first, other := errors.New("first"), errors.New("other")
	if !errors.Is(firstFailure(first, other), first) || !errors.Is(firstFailure(nil, other), other) || firstFailure(nil, nil) != nil {
		t.Error("firstFailure")
	}
}

func TestPartsStatePath(t *testing.T) {
	at := time.Date(2026, 10, 19, 2, 0, 0, 0, time.UTC)
	a := partsStatePath("/c", "acme", "crm", "/v/hero.mp4", 10, at)
	for _, b := range []string{
		partsStatePath("/c", "acme", "site", "/v/hero.mp4", 10, at),
		partsStatePath("/c", "acme", "crm", "/v/hero.mp4", 11, at),
		partsStatePath("/c", "acme", "crm", "/v/hero.mp4", 10, at.Add(time.Second)),
	} {
		if a == b {
			t.Errorf("another upload shares %s", a)
		}
	}
	if a != partsStatePath("/c", "acme", "crm", "/v/hero.mp4", 10, at) || !strings.HasPrefix(a, filepath.Join("/c", "uploads")) {
		t.Errorf("partsStatePath = %s", a)
	}
}
