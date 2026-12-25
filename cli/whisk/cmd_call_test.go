package whisk

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

func TestCallTarget(t *testing.T) {
	cases := []struct {
		base, path, want string
	}{
		{"https://site--acme.whisk.page", "/cms/api/pages?limit=5", "https://site--acme.whisk.page/cms/api/pages?limit=5"},
		{"https://shop.example.com/", "/cms/api/product-pages/4", "https://shop.example.com/cms/api/product-pages/4"},
		{"https://acme.example/shop", "/files/a%2Fb?x=1", "https://acme.example/shop/files/a%2Fb?x=1"},
		{"https://site--acme.whisk.page", "/a/../b", "https://site--acme.whisk.page/b"},
		{"https://site--acme.whisk.page", "https://evil.example/x", ""},
		{"https://site--acme.whisk.page", "//evil.example/x", ""},
		{"https://site--acme.whisk.page", `/\evil.example`, ""},
		{"https://site--acme.whisk.page", "cms/api", ""},
		{"https://site--acme.whisk.page", "", ""},
		{"", "/x", ""},
		{"ftp://site", "/x", ""},
	}
	for _, c := range cases {
		u, err := callTarget(c.base, c.path)
		got := ""
		if err == nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("callTarget(%q, %q) = %q, %v; want %q", c.base, c.path, got, err, c.want)
		}
	}
}

func TestCallHeaders(t *testing.T) {
	h, err := callHeaders([]string{"Content-Type: text/plain", "X-Trace:  a:b "})
	if err != nil || h.Get("Content-Type") != "text/plain" || h.Get("X-Trace") != "a:b" {
		t.Fatalf("headers: %v %v", h, err)
	}
	for _, bad := range []string{"Authorization: Bearer x", "cookie: a=b", "Host: x", "no colon", ": empty", "Two words: x"} {
		if _, err := callHeaders([]string{bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestCallOutcome(t *testing.T) {
	u, _ := url.Parse("https://site--acme.whisk.page/cms/api/pages/4")
	edge := `{"error":{"code":"AGENT_CATEGORY","message":"x","fix":"y","docs":"https://skill.whisk.run/errors/AGENT_CATEGORY"}}`
	appOwn := `{"error":{"code":"AGENT_CATEGORY","message":"x","fix":"y"}}`
	cases := []struct {
		name string
		a    callAnswer
		want string
	}{
		{"ok", callAnswer{Status: 200}, ""},
		{"created", callAnswer{Status: 201}, ""},
		{"edge refusal", callAnswer{Status: 403, ContentType: "application/json", Body: []byte(edge)}, "AGENT_CATEGORY"},
		{"app's own error shaped alike", callAnswer{Status: 403, ContentType: "application/json", Body: []byte(appOwn)}, "CALL_FAILED"},
		{"app error", callAnswer{Status: 400, ContentType: "application/json", Body: []byte(`{"errors":[]}`)}, "CALL_FAILED"},
		{"html failure", callAnswer{Status: 502, ContentType: "text/html", Body: []byte("<h1>x</h1>")}, "CALL_FAILED"},
		{"redirect", callAnswer{Status: 302, Location: "/login"}, "CALL_FAILED"},
	}
	for _, c := range cases {
		err := callOutcome("PATCH", u, c.a)
		got := ""
		if err != nil {
			got = wrap(err).(interface{ Body() map[string]any }).Body()["error"].(map[string]any)["code"].(string)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestValidateCallArgs(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		timeout time.Duration
		want    bool
	}{
		{"get", []string{"GET", "/x"}, time.Minute, true},
		{"lower case method", []string{"patch", "/x"}, time.Minute, true},
		{"unknown method", []string{"FETCH", "/x"}, time.Minute, false},
		{"no path", []string{"GET"}, time.Minute, false},
		{"no arguments", nil, time.Minute, false},
		{"timeout 0", []string{"GET", "/x"}, 0, false},
		{"timeout over 10m", []string{"GET", "/x"}, 11 * time.Minute, false},
		{"timeout 10m", []string{"GET", "/x"}, 10 * time.Minute, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := validateCallArgs(c.args, c.timeout)
			if c.want != (e == nil) || e != nil && e.Code != "INVALID_REQUEST" {
				t.Errorf("validateCallArgs = %+v, want ok %v", e, c.want)
			}
		})
	}
}

func TestPickEnvironment(t *testing.T) {
	envs := []apitypes.Environment{{Name: "production", URL: "https://app"}, {Name: "preview:draft", URL: "https://preview"}}
	cases := []struct {
		want, url, name string
	}{
		{"production", "https://app", "production"},
		{"draft", "https://preview", "preview:draft"},
		{"preview:draft", "https://preview", "preview:draft"},
		{"nope", "", ""},
	}
	for _, c := range cases {
		url, name, err := pickEnvironment("acme", "crm", envs, c.want)
		if url != c.url || name != c.name || c.url == "" != (err != nil) {
			t.Errorf("pickEnvironment(%q) = %q, %q, %v", c.want, url, name, err)
		}
	}
	_, _, err := pickEnvironment("acme", "crm", envs, "nope")
	var e *output.Error
	if !errors.As(err, &e) || e.Code != "NOT_FOUND" || e.Fix != "Pass one of: production, preview:draft." || e.Message != `acme/crm has no environment "nope".` {
		t.Errorf("unknown environment: %v", err)
	}
}

func TestCallCredentialPlan(t *testing.T) {
	cases := []struct {
		name      string
		cred      config.Credential
		found     bool
		envToken  bool
		wantToken string
		wantKey   bool
		wantCode  string
	}{
		{"login with key", config.Credential{Token: "whsk_agent_login", PrivateKey: "k"}, true, false, "whsk_agent_login", true, ""},
		{"WHISK_TOKEN set with a stored key", config.Credential{Token: "whsk_agent_ci", PrivateKey: "k"}, true, true, "whsk_agent_ci", false, ""},
		{"agent token without a key", config.Credential{Token: "whsk_agent_ci"}, true, false, "whsk_agent_ci", false, ""},
		{"nothing stored", config.Credential{}, false, false, "", false, "AUTH_REQUIRED"},
		{"stored with an empty token", config.Credential{PrivateKey: "k"}, true, false, "", false, "AUTH_REQUIRED"},
		{"deploy token", config.Credential{Token: "whsk_deploy_x"}, true, true, "", false, "TOKEN_SCOPE"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan, err := callCredentialPlan("default", c.cred, c.found, c.envToken)
			var e *output.Error
			code := ""
			if errors.As(err, &e) {
				code = e.Code
			}
			if plan.Token != c.wantToken || plan.Signed != c.wantKey || code != c.wantCode || (code == "") != (err == nil) {
				t.Errorf("plan = %q, %v, %v; want %q, %v, %q", plan.Token, plan.Signed, err, c.wantToken, c.wantKey, c.wantCode)
			}
		})
	}
	if e := keyUnreadable("default", errors.New("bad")); e == nil || !strings.Contains(e.Error(), "cannot be read") {
		t.Errorf("unreadable key: %v", e)
	}
}

func TestCallBodyPlan(t *testing.T) {
	for _, c := range []struct {
		name, data, ct string
		raw            string
		wantBody       string
		wantType       string
		wantCode       string
	}{
		{"no body", "", "", "", "", "", ""},
		{"json default type", `{"a":1}`, "", `{"a":1}`, `{"a":1}`, "application/json", ""},
		{"bad json", `{not json`, "", `{not json`, "", "", "INVALID_REQUEST"},
		{"bad json under another type", `{not json`, "text/plain", `{not json`, `{not json`, "text/plain", ""},
		{"file body", "@b.json", "", `{"a":2}`, `{"a":2}`, "application/json", ""},
		{"bad json in a file", "@b.json", "", `nope`, "", "", "INVALID_REQUEST"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := http.Header{}
			if c.ct != "" {
				h.Set("Content-Type", c.ct)
			}
			body, got, err := callBodyPlan(c.data, []byte(c.raw), h)
			var e *output.Error
			code := ""
			if errors.As(err, &e) {
				code = e.Code
			}
			if string(body) != c.wantBody || code != c.wantCode || (c.data != "" && code == "" && got.Get("Content-Type") != c.wantType) {
				t.Errorf("body %q type %q err %v", body, got.Get("Content-Type"), err)
			}
		})
	}
}
