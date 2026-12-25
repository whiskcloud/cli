package whisk

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCallAddressUsable(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		a    callAddress
		want bool
	}{
		{"just saved", callAddress{URL: "https://crm--acme.whisk.page", Environment: "production", Saved: now}, true},
		{"59 minutes", callAddress{URL: "https://crm--acme.whisk.page", Environment: "production", Saved: now.Add(-59 * time.Minute)}, true},
		{"an hour", callAddress{URL: "https://crm--acme.whisk.page", Environment: "production", Saved: now.Add(-time.Hour)}, false},
		{"from the future", callAddress{URL: "https://crm--acme.whisk.page", Environment: "production", Saved: now.Add(time.Minute)}, false},
		{"no address", callAddress{Environment: "production", Saved: now}, false},
		{"no environment", callAddress{URL: "https://crm--acme.whisk.page", Saved: now}, false},
	}
	for _, c := range cases {
		if got := c.a.usable(now); got != c.want {
			t.Errorf("%s: usable = %v, want %v", c.name, got, c.want)
		}
	}
	a := callAddressPath("/c", "https://api.whisk.run", "acme", "crm", "")
	for _, other := range []string{
		callAddressPath("/c", "http://localhost:8080", "acme", "crm", ""),
		callAddressPath("/c", "https://api.whisk.run", "acme", "crm", "draft"),
		callAddressPath("/c", "https://api.whisk.run", "acme", "shop", ""),
		callAddressPath("/c", "https://api.whisk.run", "acmec", "rm", ""),
	} {
		if other == a {
			t.Errorf("two apps share a remembered address: %s", a)
		}
	}
}

func TestCallAddressStale(t *testing.T) {
	failed := errors.New("PLATFORM_UNAVAILABLE")
	cases := []struct {
		name      string
		a         callAnswer
		unreached bool
		err       error
		want      bool
	}{
		{"ok", callAnswer{Status: 200}, false, nil, false},
		{"app error", callAnswer{Status: 400}, false, nil, false},
		{"not found", callAnswer{Status: 404}, false, nil, true},
		{"misdirected", callAnswer{Status: 421}, false, nil, true},
		{"server error", callAnswer{Status: 502}, false, nil, false},
		{"nothing there", callAnswer{}, true, failed, true},
		{"timed out after sending", callAnswer{}, false, failed, false},
	}
	for _, c := range cases {
		if got := callAddressStale(c.a, c.unreached, c.err); got != c.want {
			t.Errorf("%s: stale = %v, want %v", c.name, got, c.want)
		}
	}
	dial := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	read := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset")}
	if !unreached(dial) || !unreached(&net.DNSError{Err: "no such host", Name: "x"}) || unreached(read) || unreached(context.DeadlineExceeded) {
		t.Errorf("unreached: dial %v, read %v", unreached(dial), unreached(read))
	}
}

func TestParseCallBatchLine(t *testing.T) {
	cases := []struct {
		raw, method, body, ct, err string
	}{
		{`{"method":"get","path":"/api/me"}`, "GET", "", "", ""},
		{`{"method":"POST","path":"/api/contacts","data":{ "first_name": "Ann" }}`, "POST", `{"first_name":"Ann"}`, "application/json", ""},
		{`{"method":"PUT","path":"/f","data":"plain text","headers":{"Content-Type":"text/plain"}}`, "PUT", "plain text", "text/plain", ""},
		{`{"method":"POST","path":"/f","data":"quoted"}`, "POST", `"quoted"`, "application/json", ""},
		{`{"method":"POST","path":"/f","data":null}`, "POST", "", "", ""},
		{`{"method":"FETCH","path":"/x"}`, "", "", "", "INVALID_REQUEST"},
		{`{"method":"GET","path":"/x","headers":{"Authorization":"Bearer x"}}`, "", "", "", "INVALID_REQUEST"},
		{`{"method":"GET","path":"/x","body":"{}"}`, "", "", "", "INVALID_REQUEST"},
		{`not json`, "", "", "", "INVALID_REQUEST"},
	}
	for _, c := range cases {
		it := parseCallBatchLine(3, []byte(c.raw))
		if c.err != "" {
			if it.Err == nil || !strings.Contains(callBatchResult(it, callAnswer{}, it.Err)["error"].(map[string]any)["code"].(string), c.err) {
				t.Errorf("%s: err %v, want %s", c.raw, it.Err, c.err)
			}
			continue
		}
		if it.Err != nil || it.Method != c.method || string(it.Body) != c.body || it.Header.Get("Content-Type") != c.ct {
			t.Errorf("%s: %+v (%v), body %q", c.raw, it, it.Err, it.Body)
		}
	}
}

func TestAddressRefresh(t *testing.T) {
	stale, ok := callAnswer{Status: 404}, callAnswer{Status: 200}
	failed := errors.New("PLATFORM_UNAVAILABLE")
	cases := []struct {
		name      string
		cached    bool
		a         callAnswer
		unreached bool
		err       error
		want      bool
	}{
		{"cache hit answered", true, ok, false, nil, false},
		{"cached 404", true, stale, false, nil, true},
		{"cached address unreachable", true, callAnswer{}, true, failed, true},
		{"uncached 404", false, stale, false, nil, false},
		{"cached but timed out", true, callAnswer{}, false, failed, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := needsRefresh(c.cached, c.a, c.unreached, c.err); got != c.want {
				t.Errorf("needsRefresh = %v, want %v", got, c.want)
			}
		})
	}
	for _, c := range []struct {
		cached, refreshed, want bool
	}{{true, false, true}, {true, true, false}, {false, false, false}, {false, true, false}} {
		if got := refreshLookup(c.cached, c.refreshed); got != c.want {
			t.Errorf("refreshLookup(%v, %v) = %v, want %v", c.cached, c.refreshed, got, c.want)
		}
	}
	for _, c := range []struct {
		was, fresh string
		want       bool
	}{{"https://a", "https://b", true}, {"https://a", "https://a", false}, {"https://a", "", false}} {
		if got := addressChanged(c.was, c.fresh); got != c.want {
			t.Errorf("addressChanged(%q, %q) = %v, want %v", c.was, c.fresh, got, c.want)
		}
	}
}

func TestBatchSummary(t *testing.T) {
	line := func(n int) callBatchItem { return callBatchItem{Line: n} }
	good, bad := map[string]any{"status": 201}, map[string]any{"error": map[string]any{}}
	t.Run("mixed", func(t *testing.T) {
		failed, err := batchSummary([]callBatchItem{line(1), line(3), line(4), line(5), line(6)}, []map[string]any{good, good, bad, bad, good})
		if !slices.Equal(failed, []int{4, 5}) || err == nil || err.Code != "CALL_FAILED" || err.Message != "2 of 5 requests in the batch failed." ||
			err.Details["failed"] != 2 || err.Details["requests"] != 5 || !slices.Equal(err.Details["lines"].([]int), []int{4, 5}) {
			t.Errorf("summary %v, %+v", failed, err)
		}
	})
	t.Run("all worked", func(t *testing.T) {
		failed, err := batchSummary([]callBatchItem{line(1)}, []map[string]any{good})
		if len(failed) != 0 || err != nil {
			t.Errorf("summary %v, %+v", failed, err)
		}
	})
	t.Run("only the first 50 lines are shown", func(t *testing.T) {
		items := make([]callBatchItem, 60)
		results := make([]map[string]any, 60)
		for i := range items {
			items[i], results[i] = line(i+1), bad
		}
		failed, err := batchSummary(items, results)
		if len(failed) != 60 || len(err.Details["lines"].([]int)) != 50 || err.Details["failed"] != 60 {
			t.Errorf("summary %d, %+v", len(failed), err.Details)
		}
	})
	if got := batchStatusLine(6, "acme", "crm", 1500*time.Millisecond, 2); got != "6 requests to acme/crm in 1.5s: 4 answered 2xx, 2 failed" {
		t.Errorf("status line %q", got)
	}
}

func TestValidateBatchArgs(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		data     string
		headers  []string
		parallel int
		timeout  time.Duration
		wantCode string
	}{
		{"fine", nil, "", nil, 4, time.Minute, ""},
		{"parallel 9", nil, "", nil, 9, time.Minute, "INVALID_REQUEST"},
		{"parallel 0", nil, "", nil, 0, time.Minute, "INVALID_REQUEST"},
		{"parallel 8", nil, "", nil, 8, time.Minute, ""},
		{"positional arguments", []string{"GET", "/x"}, "", nil, 1, time.Minute, "INVALID_REQUEST"},
		{"data", nil, "{}", nil, 1, time.Minute, "INVALID_REQUEST"},
		{"headers", nil, "", []string{"X: y"}, 1, time.Minute, "INVALID_REQUEST"},
		{"timeout 0", nil, "", nil, 1, 0, "INVALID_REQUEST"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := validateBatchArgs(c.args, c.data, c.headers, c.parallel, c.timeout)
			if c.wantCode == "" && e != nil || c.wantCode != "" && (e == nil || e.Code != c.wantCode) {
				t.Errorf("validateBatchArgs = %+v, want %q", e, c.wantCode)
			}
		})
	}
}

func TestNeverConnected(t *testing.T) {
	for _, c := range []struct {
		name           string
		err            error
		never, reached bool
	}{
		{"no such host", &net.DNSError{}, true, false},
		{"nothing listens", &net.OpError{Op: "dial", Err: errors.New("refused")}, true, false},
		{"cut off while reading", &net.OpError{Op: "read", Err: errors.New("reset")}, false, true},
		{"another server's certificate", x509.HostnameError{Certificate: &x509.Certificate{}}, false, false},
		{"a certificate nobody vouches for", x509.UnknownAuthorityError{}, false, false},
		{"a certificate that does not verify", &tls.CertificateVerificationError{Err: errors.New("expired")}, false, false},
		{"anything else", errors.New("late"), false, true},
	} {
		if never, away := neverConnected(c.err), unreached(c.err); never != c.never || away == c.reached {
			t.Errorf("%s: never connected %v, unreached %v", c.name, never, away)
		}
	}
}
