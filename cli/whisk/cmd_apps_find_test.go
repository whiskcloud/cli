package whisk

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsInEveryBusiness(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/whoami", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"orgs": []map[string]any{{"slug": "acme"}, {"slug": "beta"}}})
	})
	mux.HandleFunc("GET /v1/orgs/{org}/apps", func(w http.ResponseWriter, r *http.Request) {
		org := r.PathValue("org")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"slug": org + "-crm", "name": "CRM", "hostname": "crm." + org + ".whisk.page"},
			{"slug": "booking", "name": "Booking", "hostname": "booking." + org + ".whisk.page"},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := t.TempDir()

	cases := []struct {
		args []string
		code int
		want []string
	}{
		{[]string{"apps", "list"}, 0, []string{"acme-crm", "beta-crm", "booking.beta.whisk.page"}},
		{[]string{"apps", "find", "the", "booking", "app"}, 0, []string{"acme/booking", "beta/booking", "whisk clone beta/booking"}},
		{[]string{"apps", "find", "payroll"}, 1, []string{"NOT_FOUND"}},
	}
	for _, c := range cases {
		r := runRemote(t, dir, srv.URL, nil, c.args...)
		for _, w := range c.want {
			if r.Code != c.code || !strings.Contains(r.Stdout+r.Stderr, w) {
				t.Errorf("%v: %+v, want code %d with %q", c.args, r, c.code, w)
			}
		}
	}
}
