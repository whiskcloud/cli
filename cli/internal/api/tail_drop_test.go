package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestADroppedTailConnectsAgain(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		if asked > 1 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
	}))
	defer srv.Close()
	c := New(srv.URL, "", "", "test")
	c.Sleep = func(context.Context, time.Duration) error { return nil }
	err := c.followLines(context.Background(), func(string) string { return "/logs" }, "", func([]LogLine) error { return nil })
	if asked != 2 || err == nil {
		t.Fatalf("asked %d times, err %v", asked, err)
	}
}
