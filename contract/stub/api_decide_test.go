package stub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEnqueueRules(t *testing.T) {
	if hasName(enqueueRequest{}) || !hasName(enqueueRequest{Name: "po.created"}) {
		t.Error("an event needs a name")
	}
	if got := dataOrEmpty(nil); string(got) != "{}" {
		t.Errorf("no data is {}: %s", got)
	}
	if got := dataOrEmpty(json.RawMessage(`{"po":1}`)); string(got) != `{"po":1}` {
		t.Errorf("data stays: %s", got)
	}
	at := time.UnixMilli(1_790_000_000_123)
	evt := inngestEvent("po.created", json.RawMessage(`{"po":1}`), "po-1", at)
	if evt["id"] != "po-1" || evt["name"] != "po.created" || evt["ts"] != int64(1_790_000_000_123) {
		t.Errorf("event = %v", evt)
	}
	if _, has := inngestEvent("x", nil, "", at)["id"]; has {
		t.Error("no dedupe key, no id")
	}
	for _, tc := range []struct {
		name   string
		status int
		raw    string
		dedupe string
		id     string
		err    string
	}{
		{"the engine's id", 200, `{"ids":["01EVT"],"status":200}`, "po-1", "01EVT", ""},
		{"no ids, dedupe key", 200, `{}`, "po-1", "po-1", ""},
		{"no ids, no key", 200, `not json`, "", "", ""},
		{"refused", 500, " engine down \n", "", "", "status 500: engine down"},
		{"unauthorised", 401, "", "", "", "status 401: "},
	} {
		id, err := eventIDFrom(tc.status, []byte(tc.raw), tc.dedupe)
		if id != tc.id || (tc.err == "") != (err == nil) || (err != nil && err.Error() != tc.err) {
			t.Errorf("%s: eventIDFrom = %q, %v; want %q, %q", tc.name, id, err, tc.id, tc.err)
		}
	}
	for _, b := range []struct{ code, fix string }{
		{enqueueInvalidBody().Error.Code, enqueueInvalidBody().Error.Fix},
		{engineRefusedBody(errors.New("x")).Error.Code, engineRefusedBody(errors.New("x")).Error.Fix},
		{decisionInvalidBody().Error.Code, decisionInvalidBody().Error.Fix},
		{decisionRefusedBody(errors.New("x")).Error.Code, decisionRefusedBody(errors.New("x")).Error.Fix},
		{approvalDecidedBody("a", "approved").Error.Code, approvalDecidedBody("a", "approved").Error.Fix},
		{approvalMissingBody("a", "http://api.test", "o", "p").Error.Code, approvalMissingBody("a", "http://api.test", "o", "p").Error.Fix},
	} {
		if b.code == "" || b.fix == "" {
			t.Errorf("a refusal lacks its code or fix: %+v", b)
		}
	}
	if b := approvalMissingBody("run1", "http://api.test", "o", "p"); !strings.Contains(b.Error.Fix, "http://api.test/v1/orgs/o/apps/p/approvals") {
		t.Errorf("missing approval fix = %q", b.Error.Fix)
	}
	if !strings.Contains(approvalDecidedBody("run1", "approved").Error.Message, "already decided: approved") {
		t.Error("the decided body names the status")
	}
}

func TestDecisions(t *testing.T) {
	for d, want := range map[string]bool{"approved": true, "rejected": true, "": false, "maybe": false, "Approved": false} {
		if got := validDecision(d); got != want {
			t.Errorf("validDecision(%q) = %v", d, got)
		}
	}
	if got := actorOf(nil); got["email"] != "" || len(got) != 3 {
		t.Errorf("no identity, no actor: %v", got)
	}
	if got := actorOf(&identity{UserID: "01USER", Email: "ana@acme.example", Name: "Ana"}); got["email"] != "ana@acme.example" || got["user_id"] != "01USER" || got["name"] != "Ana" {
		t.Errorf("actor = %v", got)
	}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("x", 3600))
	rec := decisionRecord("run1", "approved", map[string]any{"email": "a"}, at, "ok")
	if rec["approval_id"] != "run1" || rec["decision"] != "approved" || rec["note"] != "ok" || rec["at"] != "2026-12-01T08:00:00Z" {
		t.Errorf("record = %v", rec)
	}
}

func TestRequestedApprovals(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	one := `{"name":"whisk/approval.requested","data":{"approval_id":"run1:request-approval","to":"owner","title":"PO 1","data":{"po":1},"run_id":"run1","function":"po-approval"}}`
	got := requestedApprovals([]byte(one), at)
	if len(got) != 1 || got[0].ID != "run1:request-approval" || got[0].To != "owner" || got[0].Title != "PO 1" || got[0].RunID != "run1" || got[0].Function != "po-approval" ||
		got[0].Status != "pending" || !got[0].RequestedAt.Equal(at) {
		t.Fatalf("approvals = %+v", got)
	}
	many := `[` + one + `,{"name":"other","data":{"approval_id":"x"}},{"name":"whisk/approval.requested","data":{}},{"name":"whisk/approval.requested"}]`
	if got := requestedApprovals([]byte(many), at); len(got) != 1 {
		t.Errorf("only requested approvals with an id count: %+v", got)
	}
	for _, body := range []string{"", "nope", "null", "[]", "42", `{"name":"x"}`} {
		if got := requestedApprovals([]byte(body), at); got == nil || len(got) != 0 {
			t.Errorf("requestedApprovals(%q) = %#v, want none", body, got)
		}
	}
	if line := approvalLine(got[0], "http://api.test"); !strings.Contains(line, "approval requested: run1:request-approval (PO 1) for owner") || !strings.Contains(line, "http://api.test/approvals/run1:request-approval") {
		t.Errorf("line = %q", line)
	}
	if len(eventsIn([]byte(`[{"a":1},{"b":2}]`))) != 2 || len(eventsIn([]byte(`{"a":1}`))) != 1 || len(eventsIn([]byte(`x`))) != 0 {
		t.Error("eventsIn reads one event or many")
	}
	if errNoEngine.Error() != "no workflow engine configured" {
		t.Error("errNoEngine text")
	}
}
