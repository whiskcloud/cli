//purity:shell

package stub

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/run/runhttp"
	"github.com/whisk-run/contract/webhook"
)

func (h *hooks) receive(w http.ResponseWriter, r *http.Request, rest string) {
	s := h.stub
	parts := strings.Split(rest, "/")
	named := hookNamesApp(parts, s.orgID, s.appID)
	if !named {
		writeError(w, r, 404, hookAppUnknownBody())
		return
	}
	src, found := s.manifest.WebhookByName(parts[2])
	if !found {
		writeError(w, r, 404, hookSourceUnknownBody(parts[2], s.manifest.Name))
		return
	}
	step, text := hookStep(src, r.Method, r.URL.Query(), parts[3:], s.urlTokens[src.Name])
	switch step {
	case stepRefused:
		writeError(w, r, 401, handshakeRefusedBody(src.Name))
		return
	case stepEcho:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, text)
		return
	case stepNotPost:
		writeError(w, r, 405, hookNotPostBody())
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 5<<20))
	if err != nil {
		writeError(w, r, 413, hookTooLargeBody())
		return
	}
	verdict := verifyHook(src, parts[3:], s.urlTokens[src.Name], s.secrets[src.Secret],
		webhook.Request{Method: r.Method, URL: s.apiURL + r.URL.RequestURI(), Header: r.Header, Body: body}, time.Now())
	evt := newHookEvent(newULID(), src.Name, time.Now().UTC(), r.Header, body, verdict)
	s.store.putEvent(&evt)
	if !verdict.Verified {
		s.logf("webhook %s: stored %s unverified (%s)", src.Name, evt.ID, verdict.Reason)
		writeError(w, r, 401, hookUnverifiedBody(src.Name, verdict.Reason, evt.ID))
		return
	}
	s.logf("webhook %s: stored %s verified; delivering to %s", src.Name, evt.ID, src.Handler)
	h.deliverLater(r.Context(), evt.ID)
	writeJSON(w, 200, map[string]any{"id": evt.ID, "verified": true})
}

func (a *api) webhooks(w http.ResponseWriter, r *http.Request, rest string) {
	parts := strings.Split(rest, "/")
	name := parts[0]
	_, known := a.stub.handlerFor(name)
	if !known {
		writeError(w, r, 404, webhookSourceUnknownBody(name))
		return
	}
	action, id := webhookAction(parts, r.Method)
	switch action {
	case "events":
		writeJSON(w, 200, map[string]any{"events": a.stub.store.eventsFor(name)})
	case "replay":
		a.replayWebhook(w, r, name, id)
	default:
		writeError(w, r, 404, webhookUnknownRouteBody())
	}
}

func (a *api) replayWebhook(w http.ResponseWriter, r *http.Request, name, id string) {
	e, found := a.stub.store.event(id)
	status, problem := replayProblem(storedEvent(e), found, name, id)
	if problem != nil {
		writeError(w, r, status, *problem)
		return
	}
	a.stub.hooks.deliverLater(r.Context(), e.ID)
	writeJSON(w, 202, map[string]string{"id": e.ID, "status": "queued"})
}

func storedEvent(e *webhookEvent) webhookEvent {
	if e == nil {
		return webhookEvent{}
	}
	return *e
}

func verifyHook(src manifest.Webhook, tokenParts []string, token, secret string, req webhook.Request, now time.Time) webhook.Verdict {
	byToken := src.Preset == webhook.PresetToken
	if byToken {
		return tokenVerdict(tokenParts, token)
	}
	return webhook.Verify(presetFor(src), secret, req, now)
}

func (h *hooks) deliver(ctx context.Context, id string) {
	evt, found := h.stub.store.event(id)
	if !found {
		return
	}
	handler, _ := h.stub.handlerFor(evt.Source)
	h.attempt(ctx, evt, handler, 0)
}

func (h *hooks) attempt(ctx context.Context, evt *webhookEvent, handler string, n int) {
	s := h.stub
	status := h.post(ctx, handler, evt)
	out := attemptOf(status, n, len(h.retryAfter))
	wait := retryWait(h.retryAfter, n)
	s.store.recordAttempt(evt.ID, status, out.Delivery)
	s.logf("%s", attemptLine(*evt, out, status, n, wait, s.apiURL, s.orgID, s.appID))
	if out.Finished {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	h.attempt(ctx, evt, handler, n+1)
}

func (h *hooks) post(ctx context.Context, handler string, evt *webhookEvent) int {
	s := h.stub
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.internalURL+handler, bytes.NewReader(evt.Body))
	if err != nil {
		return 0
	}
	receivedAt := evt.ReceivedAt.Format(time.RFC3339)
	signature := webhook.DeliverySignature(s.deliveryKey, evt.ID, receivedAt, evt.Body)
	for _, kv := range postHeaders(*evt, receivedAt, signature, s.deliveryMarker) {
		req.Header.Set(kv[0], kv[1])
	}
	resp, err := runhttp.Client(postTimeout).Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func (s *store) recordAttempt(id string, status int, delivery string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, found := s.events[id]
	if !found {
		return
	}
	next := attempted(*current, status, delivery)
	s.events[id] = &next
}
