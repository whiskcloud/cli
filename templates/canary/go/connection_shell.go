//purity:shell

package main

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func diagConnection(w http.ResponseWriter, req *http.Request) {
	q := req.URL.Query()
	ask, err := askConnection(q, askBases{declared: os.Getenv("WHISK_CONNECTION_" + strings.ToUpper(q.Get("name")) + "_URL"), proposals: os.Getenv("WHISK_PROPOSED_CONNECTIONS_URL"), secrets: os.Getenv("WHISK_PROPOSED_SECRETS_URL")}, os.Getenv("WHISK_SERVICE_TOKEN"))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	u, err := url.Parse(ask.target)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 20*time.Second)
	defer cancel()
	resp, err := noRedirects.Do(connectionRequest(ctx, ask, u))
	if err != nil {
		writeJSON(w, 200, map[string]any{"status": 0, "error": err.Error()})
		return
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	writeJSON(w, 200, connectionAnswer(resp.StatusCode, resp.Header, answer))
}

func diagEnv(w http.ResponseWriter, req *http.Request) {
	set, err := envPresence(req.URL.Query().Get("names"), os.LookupEnv)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"set": set})
}
