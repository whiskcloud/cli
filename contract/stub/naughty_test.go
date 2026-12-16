package stub

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/naughty"
)

func browserLocation(loc string) string {
	loc = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(loc)
	return strings.ReplaceAll(loc, `\`, "/")
}

func staysHere(loc string) bool {
	b := browserLocation(loc)
	return strings.HasPrefix(b, "/") && !strings.HasPrefix(b, "//")
}

func TestNaughtySafeReturn(t *testing.T) {
	for _, s := range naughty.Strings() {
		for _, ret := range []string{s, "/" + s, "/\\" + s, "/\t/" + s, "//" + s} {
			if got := safeReturn(ret); !staysHere(got) || strings.ContainsAny(got, "\x00\r\n") {
				t.Errorf("safeReturn(%q) = %q leaves the host", ret, got)
			}
		}
	}
}

func TestNaughtyHelpers(t *testing.T) {
	a := altcha{key: []byte("k"), maxNumber: 1000}
	for _, n := range naughty.Strings() {
		if a.verify(n, time.Now()) || a.verify(base64.StdEncoding.EncodeToString([]byte(n)), time.Now()) {
			t.Errorf("altcha accepted %q", n)
		}
		sol, _ := json.Marshal(altchaSolution{Algorithm: "SHA-256", Challenge: n, Salt: n, Signature: n})
		if a.verify(base64.StdEncoding.EncodeToString(sol), time.Now()) {
			t.Errorf("altcha accepted a solution made of %q", n)
		}
		for _, item := range SplitList(n + "," + n) {
			if item == "" || item != strings.TrimSpace(item) {
				t.Errorf("SplitList(%q) gave %q", n, item)
			}
		}
		h := http.Header{"Set-Cookie": {n, "a=1; Domain=" + n + "; Path=/", "__Host-whisk_session=" + n}}
		bindCookies(h)
		for _, c := range h.Values("Set-Cookie") {
			if strings.Contains(strings.ToLower(c), "domain=") && !strings.Contains(strings.ToLower(n), "domain=") {
				t.Errorf("cookie %q kept a domain: %q", n, c)
			}
			if !strings.HasPrefix(c, "__Host-") || !strings.HasSuffix(c, "; Secure") && !strings.Contains(c, "Secure") {
				t.Errorf("cookie %q came out as %q, not bound to the host", n, c)
			}
			if strings.HasPrefix(strings.TrimSpace(c), "__Host-whisk_session=") {
				t.Errorf("the platform session cookie %q reached the browser", c)
			}
		}
		body := werrors.New("INVALID_REQUEST", n, n, map[string]any{"input": n})
		if raw, err := json.Marshal(body); err != nil || !json.Valid(raw) {
			t.Errorf("the error body for %q is not JSON", n)
		}
		page := errorPage(body)
		if strings.Contains(page, "<script") {
			t.Errorf("errorPage(%q) let markup through: %q", n, page)
		}
		if _, err := parseSecrets("secrets.env", "# secrets\nNAME="+n+"\n"+n+"\n"); err == nil {
			got, _ := parseSecrets("secrets.env", "NAME="+n)
			want := strings.Trim(strings.TrimSpace(strings.SplitN(n, "\n", 2)[0]), `"`)
			if got["NAME"] != want {
				t.Errorf("parseSecrets read NAME=%q as %q", n, got["NAME"])
			}
		}
		for _, pair := range jobHeaderPairs([]byte(`{"ctx":{"run_id":` + string(mustJSON(n)) + `,"attempt":1}}`)) {
			if strings.ContainsAny(pair[1], "\r\n") && pair[0] == "X-Whisk-Job-Attempt" {
				t.Errorf("job header %v carries a line break", pair)
			}
		}
	}
}

func mustJSON(s string) []byte {
	raw, _ := json.Marshal(s)
	return raw
}

func TestParseSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       map[string]string
		bad        bool
	}{
		{"empty", "", map[string]string{}, false},
		{"comments and blanks", "# a\n\n  \nK=v\n", map[string]string{"K": "v"}, false},
		{"quotes and spaces", " K = \"v w\" \r\nL=2", map[string]string{"K": "v w", "L": "2"}, false},
		{"equals in value", "K=a=b", map[string]string{"K": "a=b"}, false},
		{"no equals", "K=v\nnope", nil, true},
	} {
		got, err := parseSecrets("secrets.env", tc.text)
		if (err != nil) != tc.bad {
			t.Errorf("%s: error %v", tc.name, err)
			continue
		}
		if tc.bad {
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
		for k, v := range tc.want {
			if got[k] != v {
				t.Errorf("%s: %s = %q want %q", tc.name, k, got[k], v)
			}
		}
	}
}
