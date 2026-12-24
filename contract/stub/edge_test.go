package stub

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/webpush"
)

func TestEdgeRoute(t *testing.T) {
	for _, tc := range []struct {
		path    string
		service bool
		want    string
	}{
		{"/.whisk/login", false, routeLogin},
		{"/.whisk/logout", false, routeLogout},
		{"/.whisk/ready", false, routeReady},
		{"/.whisk/img/01UP", false, routeMedia},
		{"/.whisk/media/01UP", false, routeMedia},
		{"/.whisk/file/01UP", false, routeMedia},
		{"/hooks/stripe", true, routeService},
		{"/.whisk/login", true, routeLogin},
		{"/notes", false, routeApp},
		{"/.whisk/other", false, routeApp},
	} {
		if got := edgeRoute(tc.path, tc.service); got != tc.want {
			t.Errorf("edgeRoute(%q, %v) = %q, want %q", tc.path, tc.service, got, tc.want)
		}
	}
}

func TestEdgeAccess(t *testing.T) {
	team := identity{UserID: "01USER", Email: "ana@acme.example", Name: "Ana", Groups: []string{"finance"}, Roles: []string{"owner"}, Audience: "team"}
	in := func(f func(*accessIn)) accessIn {
		a := accessIn{Identity: team, Org: "01ORG", Session: "01SES", SameOrigin: true}
		f(&a)
		return a
	}
	for _, tc := range []struct {
		name     string
		in       accessIn
		action   string
		audience string
		headers  int
	}{
		{"public, signed out", in(func(a *accessIn) { a.Public = true }), actionProxy, "anonymous", 1},
		{"private, signed out, fetch", in(func(a *accessIn) {}), actionDeny, "anonymous", 0},
		{"private, signed out, navigation", in(func(a *accessIn) { a.Navigation = true }), actionLogin, "anonymous", 0},
		{"public, navigation, signed out", in(func(a *accessIn) { a.Public, a.Navigation = true, true }), actionProxy, "anonymous", 1},
		{"private, signed in", in(func(a *accessIn) { a.SignedIn = true }), actionProxy, "team", 8},
		{"public, signed in", in(func(a *accessIn) { a.SignedIn, a.Public = true, true }), actionProxy, "team", 8},
		{"cross-site POST with a session", in(func(a *accessIn) { a.SignedIn, a.Mutating, a.SameOrigin = true, true, false }), actionCSRF, "team", 0},
		{"same-origin POST with a session", in(func(a *accessIn) { a.SignedIn, a.Mutating = true, true }), actionProxy, "team", 8},
		{"cross-site POST with app cookies, public", in(func(a *accessIn) { a.Public, a.AppCookies, a.Mutating, a.SameOrigin = true, true, true, false }), actionCSRF, "anonymous", 0},
		{"cross-site POST to a csrf_off route", in(func(a *accessIn) { a.SignedIn, a.Mutating, a.SameOrigin, a.CSRFExempt = true, true, false, true }), actionProxy, "team", 8},
		{"cross-site POST with an Authorization header", in(func(a *accessIn) { a.SignedIn, a.Mutating, a.SameOrigin, a.HasAuthorization = true, true, false, true }), actionProxy, "team", 8},
		{"cross-site POST with no cookies", in(func(a *accessIn) { a.Public, a.Mutating, a.SameOrigin = true, true, false }), actionProxy, "anonymous", 1},
		{"cross-site GET with a session", in(func(a *accessIn) { a.SignedIn, a.SameOrigin = true, false }), actionProxy, "team", 8},
	} {
		got := edgeAccess(tc.in)
		if got.Action != tc.action || got.Audience != tc.audience || len(got.Headers) != tc.headers {
			t.Errorf("%s: edgeAccess = %q, %q, %d headers; want %q, %q, %d", tc.name, got.Action, got.Audience, len(got.Headers), tc.action, tc.audience, tc.headers)
		}
	}
}

func TestIdentityHeaders(t *testing.T) {
	headers := func(id identity) map[string]string {
		out := map[string]string{}
		for _, kv := range identityHeaders(id, "01ORG", "01SES") {
			out[kv[0]] = kv[1]
		}
		return out
	}
	team := headers(identity{UserID: "01USER", Email: "ana@acme.example", Name: "Ana", Groups: []string{"finance", "ops"}, Roles: []string{"owner", "admin"}, Audience: "team"})
	for k, v := range map[string]string{"X-Whisk-Audience": "team", "X-Whisk-User-Id": "01USER", "X-Whisk-Email": "ana@acme.example", "X-Whisk-Name": "Ana",
		"X-Whisk-Org": "01ORG", "X-Whisk-Session-Id": "01SES", "X-Whisk-Groups": "finance,ops", "X-Whisk-Roles": "owner,admin"} {
		if team[k] != v {
			t.Errorf("team %s = %q, want %q", k, team[k], v)
		}
	}
	noGroups := headers(identity{Audience: "team", Roles: []string{"owner"}})
	if _, ok := noGroups["X-Whisk-Groups"]; ok || noGroups["X-Whisk-Roles"] != "owner" {
		t.Errorf("no groups, no groups header: %v", noGroups)
	}
	customer := headers(identity{UserID: "c1", Audience: "customer", Groups: []string{"g"}, Roles: []string{"r"}})
	if _, ok := customer["X-Whisk-Roles"]; ok || customer["X-Whisk-Groups"] != "" || customer["X-Whisk-Audience"] != "customer" {
		t.Errorf("only the team gets roles and groups: %v", customer)
	}
	if got := identityOf(nil); got.Audience != "" {
		t.Errorf("no identity is the zero identity: %+v", got)
	}
	if got := identityOf(&identity{Audience: "team"}); got.Audience != "team" {
		t.Errorf("identityOf = %+v", got)
	}
}

func TestEdgeSmallDecisions(t *testing.T) {
	if got := flagHeaders([]string{"alpha", "zeta"}); len(got) != 1 || got[0] != [2]string{"X-Whisk-Flags", "alpha,zeta"} {
		t.Errorf("flagHeaders = %v", got)
	}
	if got := flagHeaders(nil); got == nil || len(got) != 0 {
		t.Errorf("no flags, no header: %#v", got)
	}
	for _, tc := range []struct {
		foreign, exempt, want bool
	}{{true, false, true}, {true, true, false}, {false, false, false}, {false, true, false}} {
		if got := dropForeignCookie(tc.foreign, tc.exempt); got != tc.want {
			t.Errorf("dropForeignCookie(%v, %v) = %v", tc.foreign, tc.exempt, got)
		}
	}
	for _, tc := range []struct {
		method string
		needed bool
		want   bool
	}{{"POST", true, true}, {"GET", true, false}, {"POST", false, false}, {"PUT", true, false}} {
		if got := wantsChallenge(tc.method, tc.needed); got != tc.want {
			t.Errorf("wantsChallenge(%s, %v) = %v", tc.method, tc.needed, got)
		}
	}
	if got := cacheHeaders(false); len(got) != 1 || got[0] != [2]string{"Cache-Control", "private, no-store"} {
		t.Errorf("a private route is not cached: %v", got)
	}
	if got := cacheHeaders(true); len(got) != 0 {
		t.Errorf("a public route is left alone: %v", got)
	}
	if got := loginRedirect("/notes?a=1&b=2"); got != "/.whisk/login?return=%2Fnotes%3Fa%3D1%26b%3D2" {
		t.Errorf("loginRedirect = %q", got)
	}
	if got := wwwAuthenticate("app.test"); got != `Whisk realm="app.test"` {
		t.Errorf("wwwAuthenticate = %q", got)
	}
}

func TestEdgeBodiesNameACodeAndAFix(t *testing.T) {
	for name, b := range map[string]werrors.Body{
		"ambiguous": pathAmbiguousBody(), "service": serviceRouteBody("/hooks/x"), "sign in": signInRequiredBody("/notes"),
		"csrf": csrfBody("POST", "/notes", "cross-site"), "challenge": challengeBody("/contact", altchaChallenge{}), "no identity": noIdentityBody(),
	} {
		if b.Error.Code == "" || b.Error.Message == "" || b.Error.Fix == "" {
			t.Errorf("%s: %+v lacks a code, a sentence or a fix", name, b.Error)
		}
	}
	if b := signInRequiredBody("/notes"); !strings.Contains(b.Error.Fix, "/.whisk/login?return=/notes") || b.Error.Details["audience"] != "anonymous" {
		t.Errorf("sign in body = %+v", b.Error)
	}
	if b := csrfBody("POST", "/notes", "cross-site"); b.Error.Code != "CSRF_REJECTED" || !strings.Contains(b.Error.Message, "POST to /notes") || b.Error.Details["sec_fetch_site"] != "cross-site" {
		t.Errorf("csrf body = %+v", b.Error)
	}
}

func TestSameOriginAndCookies(t *testing.T) {
	req := func(host string, header map[string]string, cookies ...*http.Cookie) *http.Request {
		r := httptest.NewRequest("POST", "http://"+host+"/notes", nil)
		for k, v := range header {
			r.Header.Set(k, v)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		return r
	}
	for _, tc := range []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"same-origin", req("app.test", map[string]string{"Sec-Fetch-Site": "same-origin"}), true},
		{"typed address", req("app.test", map[string]string{"Sec-Fetch-Site": "none"}), true},
		{"cross-site", req("app.test", map[string]string{"Sec-Fetch-Site": "cross-site"}), false},
		{"same-site", req("app.test", map[string]string{"Sec-Fetch-Site": "same-site"}), false},
		{"no headers", req("app.test", nil), true},
		{"own origin", req("app.test", map[string]string{"Origin": "https://app.test"}), true},
		{"foreign origin", req("app.test", map[string]string{"Origin": "https://evil.example"}), false},
		{"unreadable origin", req("app.test", map[string]string{"Origin": "://"}), false},
	} {
		if got := sameOrigin(tc.r); got != tc.want {
			t.Errorf("%s: sameOrigin = %v, want %v", tc.name, got, tc.want)
		}
	}
	if appCookies(req("app.test", nil, &http.Cookie{Name: sessionCookie, Value: "x"})) || !appCookies(req("app.test", nil, &http.Cookie{Name: "planted", Value: "1"})) || appCookies(req("app.test", nil)) {
		t.Error("only a cookie other than the session's is an app cookie")
	}
	if isNavigation(req("app.test", map[string]string{"Sec-Fetch-Mode": "navigate"})) != true ||
		isNavigation(httptest.NewRequest("GET", "/", nil)) ||
		!isNavigation(func() *http.Request {
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept", "text/html")
			return r
		}()) {
		t.Error("a navigation says so, or a GET asks for HTML")
	}
}

func TestForeignRead(t *testing.T) {
	for _, c := range []struct {
		method, site, mode string
		want               bool
	}{
		{"GET", "same-site", "cors", true},
		{"GET", "cross-site", "websocket", true},
		{"GET", "same-site", "navigate", false},
		{"GET", "same-origin", "cors", false},
		{"POST", "cross-site", "cors", false},
		{"GET", "cross-site", "", false},
	} {
		if got := foreignRead(c.method, c.site, c.mode); got != c.want {
			t.Errorf("foreignRead(%s %s %s) = %v", c.method, c.site, c.mode, got)
		}
	}
}

func TestSessionCookieAndSecurityHeaders(t *testing.T) {
	in, out := sessionCookieFor("sess", 12*3600), sessionCookieFor("", -1)
	if in.Name != sessionCookie || in.Value != "sess" || !in.HttpOnly || in.MaxAge != 12*3600 || in.SameSite != http.SameSiteLaxMode || in.Path != "/" {
		t.Errorf("login cookie = %+v", in)
	}
	if out.Value != "" || out.MaxAge != -1 {
		t.Errorf("logout cookie = %+v", out)
	}
	h := http.Header{}
	securityHeaders(h, false)
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Server") != "whisk" || h.Get("X-Robots-Tag") != "" || h.Get("Strict-Transport-Security") == "" {
		t.Errorf("security headers: %v", h)
	}
	securityHeaders(h, true)
	if h.Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("previews are not indexed: %v", h)
	}
}

func TestStripWhiskHeaders(t *testing.T) {
	h := http.Header{"X-Whisk-User-Id": {"forged"}, "X-Whisk-Roles": {"owner"}, "Accept": {"*/*"}, "X-Other": {"1"}}
	stripWhiskHeaders(h)
	if len(h) != 2 || h.Get("Accept") == "" || h.Get("X-Other") == "" {
		t.Errorf("only x-whisk-* headers go: %v", h)
	}
}

func TestErrorReply(t *testing.T) {
	body := werrors.New("INVALID_REQUEST", `<script>alert("x")</script>`, "Fix it & retry.", nil)
	page := errorPage(body)
	if strings.Contains(page, "<script>") || !strings.Contains(page, "&lt;script&gt;") || !strings.Contains(page, "INVALID_REQUEST") || !strings.Contains(page, "Fix it &amp; retry.") {
		t.Errorf("error page = %q", page)
	}
	if errorContentType(true) != "text/html; charset=utf-8" || errorContentType(false) != "application/json" {
		t.Error("content types")
	}
	nav := func(accept string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		if accept != "" {
			r.Header.Set("Accept", accept)
		}
		return r
	}
	for _, tc := range []struct {
		name string
		r    *http.Request
		want bool
	}{
		{"no request", nil, false},
		{"a browser page", nav("text/html"), true},
		{"a navigation asking for JSON", nav("application/json"), false},
		{"a fetch", httptest.NewRequest("GET", "/", nil), false},
	} {
		if got := pageWanted(tc.r); got != tc.want {
			t.Errorf("%s: pageWanted = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEntryRoute(t *testing.T) {
	for _, tc := range []struct {
		escaped, path string
		service       bool
		want          string
	}{
		{"/a/../.whisk/push/key", "/.whisk/push/key", false, routeAmbiguous},
		{webpush.KeyPath, webpush.KeyPath, true, routePush},
		{"/.whisk/login", "/.whisk/login", true, routeLogin},
		{"/hooks/x", "/hooks/x", true, routeService},
		{"/.whisk/push/nothing", "/.whisk/push/nothing", false, routeApp},
	} {
		if got := entryRoute(tc.escaped, tc.path, tc.service); got != tc.want {
			t.Errorf("entryRoute(%q, %q, %v) = %q, want %q", tc.escaped, tc.path, tc.service, got, tc.want)
		}
	}
}

func TestSignInHeaders(t *testing.T) {
	if got := signInHeaders(refusal{}); len(got) != 0 {
		t.Errorf("a refusal with nothing to sign in to sends %v", got)
	}
	if got := signInHeaders(refusal{authenticate: "Bearer"}); len(got) != 1 || got[0] != [2]string{"WWW-Authenticate", "Bearer"} {
		t.Errorf("a refusal to sign in to sends %v", got)
	}
}
