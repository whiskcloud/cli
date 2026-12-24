package stub

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/webhook"
)

const testManifest = `
whisk: 1
name: demo
routes:
  public: ["/", "/health", "/whoami", "/contact"]
  challenge: ["/contact"]
  csrf_off: ["/embed/*"]
secrets: [STRIPE_WEBHOOK_SECRET]
webhooks:
  - { name: stripe, preset: stripe, secret: STRIPE_WEBHOOK_SECRET, handler: /hooks/stripe }
  - { name: legacy, preset: token, handler: /hooks/legacy, handshake: { query: validationToken } }
`

func echoApp(t *testing.T, seen chan<- http.Header) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			seen <- r.Header.Clone()
		}
		out := map[string]string{}
		for k, v := range r.Header {
			if strings.HasPrefix(k, "X-Whisk-") {
				out[k] = v[0]
			}
		}
		if r.URL.Path == "/hooks/stripe" {
			body, _ := io.ReadAll(r.Body)
			out["body"] = string(body)
		}
		w.Header().Set("Set-Cookie", "app=1; Domain=evil.example; Path=/")
		_ = json.NewEncoder(w).Encode(out)
	}))
}

func newTestStub(t *testing.T, app *httptest.Server) *stub {
	m, err := manifest.Parse([]byte(testManifest))
	if err != nil {
		t.Fatal(err)
	}
	up, _ := url.Parse(app.URL)
	s := &stub{
		manifest: m, orgID: newULID(), appID: newULID(), upstream: up,
		serviceToken: "whsk_service_test", sessionValue: "sess", sessionID: newULID(),
		deliveryKey: randomBytes(32), deliveryMarker: randomToken(16), mediaKey: randomBytes(32),
		secrets: map[string]string{"STRIPE_WEBHOOK_SECRET": "whsec_test"}, urlTokens: map[string]string{"legacy": "tok123"},
		bodyLimit: 8 << 20, altcha: altcha{key: []byte("k"), maxNumber: 1000}, store: newStore(), push: newPushStore(),
		identity: &identity{UserID: "01USER", Email: "ana@acme.example", Name: "Ana", Groups: []string{"finance"}, Roles: []string{"owner"}, Audience: "team"},
	}
	s.hooks = newHooks(s)
	s.hooks.retryAfter = []time.Duration{10 * time.Millisecond}
	return s
}

func get(t *testing.T, h http.Handler, method, path string, hdr map[string]string, body string) (*httptest.ResponseRecorder, map[string]string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]string{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestWebhookIngress(t *testing.T) {
	seen := make(chan http.Header, 4)
	app := echoApp(t, seen)
	defer app.Close()
	s := newTestStub(t, app)
	internalSrv := httptest.NewServer(newInternal(s))
	defer internalSrv.Close()
	s.internalURL = internalSrv.URL
	s.apiURL = "http://api.test"
	a := newAPI(s)

	body := `{"id":"evt_1","type":"invoice.paid"}`
	ts := time.Now().Unix()
	p := webhook.Presets()["stripe"]
	hookURL := "/hooks/" + s.orgID + "/" + s.appID + "/stripe"
	sig := webhook.Sign(p, "whsec_test", webhook.Request{Method: "POST", URL: s.apiURL + hookURL, Body: []byte(body)}, itoa(ts), "")
	rec, out := get(t, a, "POST", hookURL, map[string]string{"Stripe-Signature": sig, "Content-Type": "application/json"}, body)
	if rec.Code != 200 || out["id"] == "" {
		t.Fatalf("verified delivery: %d %s", rec.Code, rec.Body.String())
	}
	select {
	case h := <-seen:
		if why := webhook.VerifyDelivery(s.deliveryKey, h, []byte(body)); why != "" || h.Get("X-Whisk-Webhook-Id") != out["id"] {
			t.Fatalf("the app did not receive a delivery signed as the platform's (%q): %v", why, h)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no delivery")
	}
	rec, _ = get(t, a, "POST", "/v1/orgs/"+s.orgID+"/apps/"+s.appID+"/webhooks/stripe/events/"+out["id"]+"/replay", nil, "")
	if rec.Code != 202 {
		t.Fatalf("replay: %d %s", rec.Code, rec.Body.String())
	}
	select {
	case h := <-seen:
		if h.Get("X-Whisk-Webhook-Id") != out["id"] {
			t.Fatal("replay must reuse the webhook id")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no replay delivery")
	}
}

func TestAltchaRoundTrip(t *testing.T) {
	a := altcha{key: []byte("secret"), maxNumber: 500}
	c := a.newChallenge(time.Now())
	sol, ok := solve(c)
	if !ok || !a.verify(encodeSolution(sol), time.Now()) {
		t.Fatal("solution does not verify")
	}
	if a.verify(encodeSolution(sol), time.Now().Add(time.Hour)) {
		t.Fatal("expired challenge accepted")
	}
	sol.Number++
	if a.verify(encodeSolution(sol), time.Now()) {
		t.Fatal("wrong number accepted")
	}
}

func TestULID(t *testing.T) {
	a, b := newULID(), newULID()
	if len(a) != 26 || a == b || a[0] != '0' {
		t.Fatalf("ulids: %s %s", a, b)
	}
	for _, c := range a {
		if !strings.ContainsRune(crockford, c) {
			t.Fatalf("bad char %c", c)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestStubQuarantinesCookies(t *testing.T) {
	h := http.Header{}
	h.Add("Cookie", "planted=1; __Host-sid=mine; "+sessionCookie+"=sess")
	h.Add("Cookie", "planted=2; __Host-=x")
	clear := quarantineCookies(h)
	if got := h.Get("Cookie"); got != "sid=mine; "+sessionCookie+"=sess" {
		t.Fatalf("the app saw %q", got)
	}
	if len(clear) != 1 || clear[0] != "planted=; Max-Age=0; Path=/; Secure" {
		t.Fatalf("deletions: %q", clear)
	}
	only := http.Header{"Cookie": {"planted=1"}}
	quarantineCookies(only)
	if _, ok := only["Cookie"]; ok {
		t.Fatalf("no app cookie, no Cookie header: %q", only)
	}
	set := http.Header{"Set-Cookie": {"sid=1; Path=/app; Domain=localhost", "whisk_session=x", "=nameless"}}
	bindCookies(set)
	if got := set.Values("Set-Cookie"); len(got) != 1 || got[0] != "__Host-sid=1; Path=/; Secure; Priority=High" {
		t.Fatalf("Set-Cookie: %q", got)
	}
}

func TestStubKeepsSiteDataLocal(t *testing.T) {
	for in, want := range map[string]string{
		`"cookies"`:          "",
		`"cache", "cookies"`: `"cache"`,
		`"*"`:                `"cache", "storage", "executionContexts"`,
		`"storage"`:          `"storage"`,
	} {
		h := http.Header{"Clear-Site-Data": {in}}
		keepSiteDataLocal(h)
		if got := h.Get("Clear-Site-Data"); got != want {
			t.Errorf("Clear-Site-Data %s became %q, want %q", in, got, want)
		}
	}
}

func TestWorkerEnv(t *testing.T) {
	env := []string{"DATABASE_URL=pooled", "PORT=8080"}
	cases := []struct {
		name   string
		w      manifest.Worker
		direct string
		want   string
	}{
		{"pooled", manifest.Worker{Name: "jobs", Database: manifest.WorkerPooled}, "direct", "DATABASE_URL=pooled PORT=8080 WHISK_WORKER=jobs"},
		{"direct", manifest.Worker{Name: "q", Database: manifest.WorkerDirect}, "direct", "DATABASE_URL=pooled PORT=8080 WHISK_WORKER=q DATABASE_URL=direct"},
		{"direct with no session connection", manifest.Worker{Name: "q", Database: manifest.WorkerDirect}, "", "DATABASE_URL=pooled PORT=8080 WHISK_WORKER=q"},
	}
	for _, c := range cases {
		if got := strings.Join(WorkerEnv(env, c.w, c.direct), " "); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if env[0] != "DATABASE_URL=pooled" || len(env) != 2 {
		t.Errorf("the app's environment changed: %v", env)
	}
}

func TestHealthProblem(t *testing.T) {
	for status, healthy := range map[int]bool{200: true, 204: false, 503: false} {
		if got := healthProblem(status) == nil; got != healthy {
			t.Errorf("healthProblem(%d): healthy = %v", status, got)
		}
	}
}
