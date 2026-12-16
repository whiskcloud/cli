package whisk

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/config"
)

func TestErrorLines(t *testing.T) {
	cases := []struct {
		details map[string]any
		want    string
	}{
		{map[string]any{}, ""},
		{map[string]any{"log": []any{"a", "b"}}, "a|b"},
		{map[string]any{"log_tail": []any{"old"}}, "old"},
		{map[string]any{"log": []any{"new"}, "log_tail": []any{"old"}}, "new"},
		{map[string]any{"log": []any{"a", 3}}, "a"},
	}
	for _, c := range cases {
		if got := strings.Join(errorLines(c.details), "|"); got != c.want {
			t.Errorf("%v: got %q, want %q", c.details, got, c.want)
		}
	}
}

func TestDeploysLogFollowsARunningBuild(t *testing.T) {
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/deploys/d1", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"id": "d1", "build_id": "b1", "status": "building", "phases": []any{}})
	})
	mux.HandleFunc("GET /v1/orgs/acme/apps/crm/builds/b1/log", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("#1 FROM node\n"))
		w.(http.Flusher).Flush()
		<-release
		_, _ = w.Write([]byte("#9 DONE"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	dir := boundDir(t, srv.URL)

	stdout := &watchedWriter{seen: make(chan struct{}), want: "#1 FROM node"}
	env := map[string]string{"WHISK_API": srv.URL, "WHISK_TOKEN": "whsk_agent_test", "WHISK_AGENT": "claude"}
	e := Env{Stdout: stdout, Stderr: io.Discard, Stdin: strings.NewReader(""), Dir: dir, ConfigDir: t.TempDir(), Store: &memStore{m: map[string]config.Credential{}}, Getenv: func(k string) string { return env[k] }}
	done := make(chan int, 1)
	go func() { done <- Run(context.Background(), []string{"deploys", "log", "d1"}, e) }()
	select {
	case <-stdout.seen:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("the first line was not printed while the build ran")
	}
	close(release)
	if code := <-done; code != 0 || stdout.String() != "#1 FROM node\n#9 DONE\n" {
		t.Fatalf("deploys log: exit %d, stdout %q", code, stdout.String())
	}
}

type watchedWriter struct {
	mu   sync.Mutex
	b    strings.Builder
	want string
	seen chan struct{}
	once sync.Once
}

func (w *watchedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.b.Write(p)
	if strings.Contains(w.b.String(), w.want) {
		w.once.Do(func() { close(w.seen) })
	}
	return len(p), nil
}

func (w *watchedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

func TestLogTail(t *testing.T) {
	cases := []struct {
		writes []string
		want   string
	}{
		{nil, "No build log is kept for this deploy.\n"},
		{[]string{"\n", "  "}, "No build log is kept for this deploy.\n"},
		{[]string{"a\n", "b"}, "a\nb\n"},
		{[]string{"a\n"}, "a\n"},
	}
	for _, c := range cases {
		var b strings.Builder
		tail := &logTail{w: &b}
		for _, w := range c.writes {
			_, _ = tail.Write([]byte(w))
		}
		tail.finish()
		if b.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.writes, b.String(), c.want)
		}
	}
}
