package shell

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/whisk-run/contract/run/runhttp"
)

func TestFetch(t *testing.T) {
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Seen", r.Method+" "+r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write(body)
	}))
	defer served.Close()
	client := runhttp.Client(10 * time.Second)
	got, err := Fetch(context.Background(), client, Call{Method: http.MethodPost, URL: served.URL, Body: "abcdef", Header: map[string]string{"Authorization": "Bearer k"}, Limit: 4})
	if err != nil || got.Status != http.StatusTeapot || string(got.Body) != "abcd" || got.Header.Get("Seen") != "POST Bearer k" {
		t.Errorf("Fetch = %d %q %q, %v", got.Status, got.Body, got.Header.Get("Seen"), err)
	}
	for name, c := range map[string]Call{
		"past its timeout": {Method: http.MethodGet, URL: served.URL + "/slow", Timeout: 20 * time.Millisecond, Limit: 1},
		"a broken address": {Method: http.MethodGet, URL: "http://a b/", Limit: 1},
	} {
		if got, err := Fetch(context.Background(), client, c); err == nil || got.Status != 0 {
			t.Errorf("%s: %d, %v", name, got.Status, err)
		}
	}
}
