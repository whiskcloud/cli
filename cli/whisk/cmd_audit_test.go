package whisk

import (
	"slices"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
)

func TestAuditQueryOf(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		o     auditOptions
		since string
		ok    bool
	}{
		{"defaults", auditOptions{Limit: 50}, "", true},
		{"limit 0", auditOptions{Limit: 0}, "", false},
		{"limit 501", auditOptions{Limit: 501}, "", false},
		{"limit 500", auditOptions{Limit: 500}, "", true},
		{"an RFC 3339 time", auditOptions{Limit: 20, Since: "2026-11-19T00:00:00Z"}, "2026-11-19T00:00:00Z", true},
		{"an age", auditOptions{Limit: 20, Since: "24h"}, "2026-11-19T12:00:00Z", true},
		{"not a time", auditOptions{Limit: 20, Since: "last tuesday"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			since, err := parseSince(time.Local, c.o.Since, now)
			q, e := auditQueryOf(c.o, since, err)
			if c.ok != (e == nil) || e != nil && e.Code != "INVALID_REQUEST" {
				t.Fatalf("auditQueryOf = %+v, %+v", q, e)
			}
			if c.ok && (q.Since != c.since || q.Limit != c.o.Limit) {
				t.Errorf("query %+v", q)
			}
		})
	}
	since, err := parseSince(time.Local, "2026-11-19T00:00:00Z", now)
	q, _ := auditQueryOf(auditOptions{Actor: "u1", Action: "deploy.created", Cursor: "c1", Limit: 5, Since: "2026-11-19T00:00:00Z"}, since, err)
	if q.Actor != "u1" || q.Action != "deploy.created" || q.Cursor != "c1" {
		t.Errorf("filters dropped: %+v", q)
	}
}

func TestAuditBlocks(t *testing.T) {
	at := time.Date(2026, 11, 20, 7, 0, 0, 0, time.UTC)
	items := []apitypes.AuditEvent{
		{ActorLabel: "Ann Lee", OnBehalfOf: "claude", Action: "deploy.created", TargetKind: "app", TargetID: "crm", At: at},
		{Action: "login"},
	}
	got := auditBlocks(items, "c2", time.UTC)
	wantRows := [][]string{{"2026-11-20 07:00", "Ann Lee for claude", "deploy.created", "app crm"}, {"-", "-", "login", " "}}
	if len(got) != 2 || !slices.EqualFunc(got[0].Rows, wantRows, slices.Equal[[]string]) || got[1].Text != "More: whisk audit --cursor c2" {
		t.Errorf("blocks %+v", got)
	}
	if got := auditBlocks(items[:1], "", time.UTC); len(got) != 1 {
		t.Errorf("no cursor, no more line: %+v", got)
	}
	if got := auditBlocks(nil, "c2", time.UTC); len(got) != 1 || got[0].Text != "Nothing in the audit log matches." {
		t.Errorf("empty: %+v", got)
	}
}
