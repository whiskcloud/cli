//purity:shell

package stub

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"github.com/whisk-run/contract/run/runhttp"
)

func (a *api) enqueue(w http.ResponseWriter, r *http.Request) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The queue endpoint needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	var req enqueueRequest
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	err := dec.Decode(&req)
	named := hasName(req)
	if err != nil || !named {
		writeError(w, r, 400, enqueueInvalidBody())
		return
	}
	id, err := a.stub.sendEvent(req.Name, dataOrEmpty(req.Data), req.DedupeKey)
	if err != nil {
		writeError(w, r, 503, engineRefusedBody(err))
		return
	}
	a.stub.logf("event %s enqueued as %s", req.Name, id)
	writeJSON(w, 200, map[string]string{"id": id})
}

func (s *stub) sendEvent(name string, data json.RawMessage, dedupe string) (string, error) {
	if s.inngestURL == nil {
		return "", errNoEngine
	}
	body, _ := json.Marshal(inngestEvent(name, data, dedupe, time.Now()))
	resp, err := runhttp.Client(eventTimeout).Post(s.inngestURL.String()+"/e/"+s.eventKey, "application/json", bytes.NewReader(body)) //nolint:noctx
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return eventIDFrom(resp.StatusCode, raw, dedupe)
}

func (s *stub) observeEvents(body []byte) {
	for _, ap := range requestedApprovals(body, time.Now().UTC()) {
		s.store.putApproval(&ap)
		s.logf("%s", approvalLine(ap, s.apiURL))
	}
}

func (a *api) decide(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		Decision string `json:"decision"`
		Note     string `json:"note"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	err := dec.Decode(&req)
	valid := validDecision(req.Decision)
	if err != nil || !valid {
		writeError(w, r, 400, decisionInvalidBody())
		return
	}
	_, ok := a.stub.store.approval(id)
	if !ok {
		writeError(w, r, 404, approvalMissingBody(id, a.stub.apiURL, a.stub.orgID, a.stub.appID))
		return
	}
	actor := actorOf(a.stub.identity)
	decision := decisionRecord(id, req.Decision, actor, time.Now(), req.Note)
	ap, decided := a.stub.store.decide(id, decision)
	if !decided {
		writeError(w, r, 409, approvalDecidedBody(id, ap.Status))
		return
	}
	data, _ := json.Marshal(decision)
	if _, err := a.stub.sendEvent(approvalDecided, data, ""); err != nil {
		writeError(w, r, 503, decisionRefusedBody(err))
		return
	}
	a.stub.logf("approval %s %s by %s", id, req.Decision, actor["email"])
	writeJSON(w, 200, ap)
}

func (a *api) flagsOn(w http.ResponseWriter, r *http.Request) {
	authed := a.bearerOK(r)
	if !authed {
		writeError(w, r, 401, authRequired("The flags endpoint needs the service token.", "Send Authorization: Bearer $WHISK_SERVICE_TOKEN."))
		return
	}
	writeJSON(w, 200, map[string]any{"flags": a.stub.flags})
}

func (a *api) proxyInngest(w http.ResponseWriter, r *http.Request) {
	if a.inngest == nil {
		writeError(w, r, 404, noEngineRouteBody(r.Method, r.URL.Path))
		return
	}
	events := sendsEvents(r.Method, r.URL.Path)
	if events {
		a.observeRequest(r)
	}
	a.inngest.ServeHTTP(w, r)
}

func (a *api) observeRequest(r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return
	}
	a.stub.observeEvents(body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
}

func newAPI(s *stub) *api {
	a := &api{stub: s, sendingDomains: newEmailDomains()}
	if s.inngestURL != nil {
		a.inngest = engineProxy(s.inngestURL)
	}
	return a
}

func engineProxy(engine *url.URL) *httputil.ReverseProxy {
	forward := httputil.NewSingleHostReverseProxy(engine).Director
	// nosemgrep: go.lang.security.reverseproxy-director.reverseproxy-director
	return &httputil.ReverseProxy{Director: func(r *http.Request) {
		forward(r)
		r.Host = engine.Host
	}}
}
