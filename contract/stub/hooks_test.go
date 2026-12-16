package stub

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/inbound"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/webhook"
)

func testSource(t *testing.T, name string) manifest.Webhook {
	t.Helper()
	m, err := manifest.Parse([]byte(testManifest))
	if err != nil {
		t.Fatal(err)
	}
	src, ok := m.WebhookByName(name)
	if !ok {
		t.Fatalf("no source %s", name)
	}
	return src
}

func TestHookRoute(t *testing.T) {
	for _, tc := range []struct {
		parts []string
		want  bool
	}{
		{[]string{"01ORG", "01APP", "stripe"}, true},
		{[]string{"01ORG", "01APP", "legacy", "tok"}, true},
		{[]string{"01ORG", "01APP"}, false},
		{[]string{"other", "01APP", "stripe"}, false},
		{[]string{"01ORG", "other", "stripe"}, false},
		{[]string{""}, false},
	} {
		if got := hookNamesApp(tc.parts, "01ORG", "01APP"); got != tc.want {
			t.Errorf("hookNamesApp(%v) = %v, want %v", tc.parts, got, tc.want)
		}
	}
	if b := hookAppUnknownBody(); b.Error.Code != "WEBHOOK_SOURCE_UNKNOWN" || b.Error.Fix == "" {
		t.Errorf("app unknown = %+v", b.Error)
	}
	if b := hookSourceUnknownBody("nope", "demo"); b.Error.Code != "WEBHOOK_SOURCE_UNKNOWN" || b.Error.Details["source"] != "nope" || !strings.Contains(b.Error.Message, "demo") {
		t.Errorf("source unknown = %+v", b.Error)
	}
	for name, b := range map[string]struct{ code, fix string }{
		"refused":    {handshakeRefusedBody("legacy").Error.Code, handshakeRefusedBody("legacy").Error.Fix},
		"not post":   {hookNotPostBody().Error.Code, hookNotPostBody().Error.Fix},
		"too large":  {hookTooLargeBody().Error.Code, hookTooLargeBody().Error.Fix},
		"unknown":    {webhookUnknownRouteBody().Error.Code, webhookUnknownRouteBody().Error.Fix},
		"unverified": {hookUnverifiedBody("stripe", "signature_mismatch", "01E").Error.Code, hookUnverifiedBody("stripe", "signature_mismatch", "01E").Error.Fix},
	} {
		if b.code == "" || b.fix == "" {
			t.Errorf("%s lacks its code or fix", name)
		}
	}
}

func TestHookStep(t *testing.T) {
	stripe, legacy := testSource(t, "stripe"), testSource(t, "legacy")
	handshake := url.Values{"validationToken": {"abc-1"}}
	for _, tc := range []struct {
		name   string
		src    manifest.Webhook
		method string
		query  url.Values
		parts  []string
		step   string
		text   string
	}{
		{"a POST delivery", stripe, "POST", nil, nil, stepDeliver, ""},
		{"a GET is refused", stripe, "GET", nil, nil, stepNotPost, ""},
		{"a handshake with the token", legacy, "POST", handshake, []string{"tok123"}, stepEcho, "abc-1"},
		{"a handshake without the token", legacy, "POST", handshake, nil, stepRefused, ""},
		{"a handshake with the wrong token", legacy, "POST", handshake, []string{"nope"}, stepRefused, ""},
		{"a handshake with extra path", legacy, "POST", handshake, []string{"tok123", "x"}, stepRefused, ""},
		{"a delivery to the token source", legacy, "POST", nil, []string{"tok123"}, stepDeliver, ""},
		{"a source with no handshake ignores the query", stripe, "POST", handshake, nil, stepDeliver, ""},
	} {
		step, text := hookStep(tc.src, tc.method, tc.query, tc.parts, "tok123")
		if step != tc.step || text != tc.text {
			t.Errorf("%s: hookStep = %q, %q; want %q, %q", tc.name, step, text, tc.step, tc.text)
		}
	}
}

func TestHookVerdicts(t *testing.T) {
	if v := tokenVerdict([]string{"tok123"}, "tok123"); !v.Verified {
		t.Errorf("the token verifies: %+v", v)
	}
	for _, parts := range [][]string{nil, {"nope"}, {"tok123", "x"}} {
		if v := tokenVerdict(parts, "tok123"); v.Verified || v.Reason != "missing_signature" {
			t.Errorf("tokenVerdict(%v) = %+v", parts, v)
		}
	}
	stripe := testSource(t, "stripe")
	preset := presetFor(stripe)
	body := []byte(`{"id":"evt_1","type":"invoice.paid"}`)
	now := time.Now()
	req := webhook.Request{Method: "POST", URL: "http://api.test/hooks/o/a/stripe", Body: body}
	sig := webhook.Sign(preset, "whsec_test", req, itoa(now.Unix()), "")
	signed := webhook.Request{Method: req.Method, URL: req.URL, Body: body, Header: http.Header{"Stripe-Signature": {sig}}}
	if v := webhook.Verify(preset, "whsec_test", signed, now); !v.Verified {
		t.Errorf("a stripe delivery signed with the secret verifies: %+v", v)
	}
	forged := webhook.Request{Method: req.Method, URL: req.URL, Body: body, Header: http.Header{"Stripe-Signature": {"t=" + itoa(now.Unix()) + ",v1=" + strings.Repeat("0", 64)}}}
	if v := webhook.Verify(preset, "whsec_test", forged, now); v.Verified || v.Reason == "" {
		t.Errorf("a forged delivery is refused with a reason: %+v", v)
	}
}

func TestNewHookEvent(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	h := http.Header{"Content-Type": {"application/json"}, "Stripe-Signature": {"t=1"}}
	ok := newHookEvent("01E", "stripe", at, h, []byte("{}"), webhook.Verdict{Verified: true})
	if !ok.Verified || ok.DeliveryStatus != "queued" || ok.Source != "stripe" || ok.BodyText != "{}" || ok.Headers["Stripe-Signature"] != "t=1" {
		t.Errorf("verified event = %+v", ok)
	}
	bad := newHookEvent("01F", "stripe", at, h, []byte("{}"), webhook.Verdict{Reason: "signature_mismatch"})
	if bad.Verified || bad.DeliveryStatus != "never_delivered" || bad.Reason != "signature_mismatch" {
		t.Errorf("unverified event = %+v", bad)
	}
	if got := flattenHeaders(http.Header{"A": {"1", "2"}, "B": {}}); got["A"] != "1, 2" || len(got) != 1 {
		t.Errorf("flattenHeaders = %v", got)
	}
}

func TestWebhookActionAndReplay(t *testing.T) {
	for _, tc := range []struct {
		parts  []string
		method string
		action string
		id     string
	}{
		{[]string{"stripe", "events"}, "GET", "events", ""},
		{[]string{"stripe", "events", "01E", "replay"}, "POST", "replay", "01E"},
		{[]string{"stripe", "events"}, "POST", "unknown", ""},
		{[]string{"stripe", "events", "01E", "replay"}, "GET", "unknown", ""},
		{[]string{"stripe"}, "GET", "unknown", ""},
		{[]string{"stripe", "events", "01E"}, "GET", "unknown", ""},
	} {
		if action, id := webhookAction(tc.parts, tc.method); action != tc.action || id != tc.id {
			t.Errorf("webhookAction(%v, %s) = %q %q, want %q %q", tc.parts, tc.method, action, id, tc.action, tc.id)
		}
	}
	good := webhookEvent{ID: "01E", Source: "stripe", Verified: true}
	for _, tc := range []struct {
		name   string
		e      webhookEvent
		found  bool
		source string
		status int
		code   string
	}{
		{"a verified event", good, true, "stripe", 0, ""},
		{"no such event", webhookEvent{}, false, "stripe", 404, "NOT_FOUND"},
		{"another source's event", good, true, "legacy", 404, "NOT_FOUND"},
		{"an unverified event", webhookEvent{ID: "01E", Source: "stripe", Reason: "signature_mismatch"}, true, "stripe", 409, "WEBHOOK_UNVERIFIED"},
		{"a dropped message", webhookEvent{ID: "01E", Source: inbound.SourceName, Verified: true, Reason: inbound.ReasonSenderNotAllowed}, true, inbound.SourceName, 409, "INBOX_MESSAGE_DROPPED"},
	} {
		status, problem := replayProblem(tc.e, tc.found, tc.source, "01E")
		if status != tc.status || (tc.code == "") != (problem == nil) {
			t.Errorf("%s: replayProblem = %d, %v; want %d, %q", tc.name, status, problem, tc.status, tc.code)
			continue
		}
		if problem != nil && (problem.Error.Code != tc.code || problem.Error.Fix == "") {
			t.Errorf("%s: problem = %+v, want %s with a fix", tc.name, problem.Error, tc.code)
		}
	}
	if b := webhookSourceUnknownBody("nope"); b.Error.Details["source"] != "nope" {
		t.Errorf("unknown source = %+v", b.Error)
	}
}

func TestDeliveryAttempts(t *testing.T) {
	retries := []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}
	for _, tc := range []struct {
		name            string
		status, attempt int
		want            attemptOutcome
	}{
		{"delivered at once", 200, 0, attemptOutcome{"delivered", true}},
		{"delivered on a retry", 204, 2, attemptOutcome{"delivered", true}},
		{"failed, will retry", 500, 0, attemptOutcome{"failed", false}},
		{"unreachable, will retry", 0, 1, attemptOutcome{"failed", false}},
		{"redirect counts as failed", 302, 2, attemptOutcome{"failed", false}},
		{"failed the last time", 503, 3, attemptOutcome{"dead", true}},
		{"failed past the last", 503, 4, attemptOutcome{"dead", true}},
		{"delivered on the last", 200, 3, attemptOutcome{"delivered", true}},
	} {
		if got := attemptOf(tc.status, tc.attempt, len(retries)); got != tc.want {
			t.Errorf("%s: attemptOf = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	for attempt, want := range []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 0, 0} {
		if got := retryWait(retries, attempt); got != want {
			t.Errorf("retryWait(%d) = %v, want %v", attempt, got, want)
		}
	}
	evt := webhookEvent{ID: "01E", Source: "stripe"}
	for _, tc := range []struct {
		out     attemptOutcome
		status  int
		attempt int
		wait    time.Duration
		want    string
	}{
		{attemptOutcome{"delivered", true}, 200, 0, 0, "webhook stripe: 01E delivered (200)"},
		{attemptOutcome{"failed", false}, 500, 0, 2 * time.Second, "webhook stripe: 01E attempt 1 failed (500); retrying in 2s"},
		{attemptOutcome{"dead", true}, 503, 3, 0, "webhook stripe: 01E dead after 4 attempts (last 503); replay with POST http://api.test/v1/orgs/o/apps/a/webhooks/stripe/events/01E/replay"},
	} {
		if got := attemptLine(evt, tc.out, tc.status, tc.attempt, tc.wait, "http://api.test", "o", "a"); got != tc.want {
			t.Errorf("attemptLine = %q, want %q", got, tc.want)
		}
	}
	e := attempted(webhookEvent{ID: "01E", Attempts: 1, DeliveryStatus: "failed", seq: 7, Verified: true}, 200, "delivered")
	if e.Attempts != 2 || e.LastStatus != 200 || e.DeliveryStatus != "delivered" || e.seq != 7 || !e.Verified || e.ID != "01E" {
		t.Errorf("attempted = %+v", e)
	}
}

func TestPostHeaders(t *testing.T) {
	evt := webhookEvent{ID: "01E", Source: "stripe", Headers: map[string]string{"Content-Type": "application/json", "Content-Length": "2", "Stripe-Signature": "t=1"}}
	got := map[string]string{}
	for _, kv := range postHeaders(evt, "2026-12-01T09:00:00Z", "v1=abc", "marker") {
		got[kv[0]] = kv[1]
	}
	for k, v := range map[string]string{"X-Whisk-Webhook-Orig-Stripe-Signature": "t=1", "Content-Type": "application/json", "X-Whisk-Webhook-Id": "01E",
		"X-Whisk-Webhook-Source": "stripe", "X-Whisk-Webhook-Received-At": "2026-12-01T09:00:00Z", webhook.DeliverySignatureHeader: "v1=abc", stubDeliveryMarker: "marker"} {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	for k := range got {
		if strings.HasPrefix(k, "X-Whisk-Webhook-Orig-Content") {
			t.Errorf("%s should not be copied", k)
		}
	}
}
