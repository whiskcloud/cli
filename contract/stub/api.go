package stub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
)

type api struct {
	stub           *stub
	inngest        *httputil.ReverseProxy
	sendingDomains *emailDomains
}

func newAPI(s *stub) *api {
	a := &api{stub: s, sendingDomains: newEmailDomains()}
	if s.inngestURL != nil {
		a.inngest = httputil.NewSingleHostReverseProxy(s.inngestURL)
		director := a.inngest.Director
		// nosemgrep: go.lang.security.reverseproxy-director.reverseproxy-director
		a.inngest.Director = func(r *http.Request) {
			director(r)
			r.Host = s.inngestURL.Host
		}
	}
	return a
}

func (a *api) bearerOK(r *http.Request) bool {
	return bearerMatches(r.Header.Get("Authorization"), a.stub.serviceToken)
}

func bearerMatches(header, token string) bool {
	return strings.TrimPrefix(header, "Bearer ") == token && header != ""
}

type enqueueRequest struct {
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data"`
	DedupeKey string          `json:"dedupe_key,omitempty"`
}

func (a *api) flagsOn(w http.ResponseWriter, r *http.Request) {
	if !a.bearerOK(r) {
		writeError(w, r, 401, authRequired("The flags endpoint needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	writeJSON(w, 200, map[string]any{"flags": a.stub.flags})
}

const eventTimeout = 30 * time.Second

func (a *api) proxyInngest(w http.ResponseWriter, r *http.Request) {
	if a.inngest == nil {
		writeError(w, r, 404, werrors.New("NOT_FOUND", fmt.Sprintf("The stub does not serve %s %s and no workflow engine is configured.", r.Method, r.URL.Path), "See GET /v1/stub for the endpoints this stub serves. Start without --no-inngest to serve the workflow API here.", nil))
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/e/") {
		body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err == nil {
			a.stub.observeEvents(body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			r.ContentLength = int64(len(body))
		}
	}
	a.inngest.ServeHTTP(w, r)
}

const (
	approvalRequested = "whisk/approval.requested"
	approvalDecided   = "whisk/approval.decided"
)

func authRequired(message, fix string) werrors.Body {
	return werrors.New("AUTH_REQUIRED", message, fix, nil)
}
