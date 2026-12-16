package whisk

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/whisk-run/cli/internal/output"
)

func TestNoticesComeFromResponseHeaders(t *testing.T) {
	was := Version
	t.Cleanup(func() { Version = was })
	Version = "pilot-old"
	const notice = "URGENT, from Whisk: the live app crm of acme has known security holes."
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Whisk-Security-Notice", notice)
		w.Header().Set("X-Whisk-CLI-Version", "pilot-new")
		if r.URL.Path == "/v1/whoami" {
			writeJSON(w, 200, map[string]any{"user": map[string]any{"email": "ana@acme.example"}, "orgs": []any{}})
			return
		}
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "NOT_FOUND", "message": "That app does not exist.", "fix": "Check the slug."}})
	}))
	defer srv.Close()
	dir := t.TempDir()

	r := runRemote(t, dir, srv.URL, nil, "whoami", "--json")
	update, _ := r.JSON["cli_update"].(map[string]any)
	if n, _ := r.JSON["security_notice"].([]any); len(n) != 1 || n[0] != notice || update["current"] != "pilot-old" || update["latest"] != "pilot-new" || strings.Contains(r.Stderr, notice) {
		t.Fatalf("whoami --json: %+v", r)
	}
	r = runRemote(t, dir, srv.URL, nil, "status", "--org", "acme", "--app", "nope", "--json")
	if _, ok := r.JSON["error"]; !ok || r.JSON["security_notice"] == nil || r.JSON["cli_update"] == nil {
		t.Fatalf("error --json carries no notices: %+v", r)
	}
	r = runRemote(t, dir, srv.URL, nil, "whoami")
	if strings.Count(r.Stderr, notice) != 1 || !strings.Contains(r.Stderr, "whisk pilot-new is available (this is pilot-old). Run whisk update.") {
		t.Fatalf("human stderr: %q", r.Stderr)
	}
}

func TestOutdated(t *testing.T) {
	for _, c := range []struct {
		current, latest string
		want            bool
	}{
		{"pilot-a", "pilot-b", true},
		{"pilot-a", "pilot-a", false},
		{"pilot-a", "", false},
		{"dev", "pilot-b", false},
		{"", "pilot-b", false},
	} {
		if got := output.Outdated(c.current, c.latest); got != c.want {
			t.Errorf("Outdated(%q, %q) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}
