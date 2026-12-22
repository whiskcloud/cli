package stub

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/inbound"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/webhook"
)

func hookNamesApp(parts []string, org, app string) bool {
	return len(parts) >= 3 && parts[0] == org && parts[1] == app
}

func hookAppUnknownBody() werrors.Body {
	return werrors.New("WEBHOOK_SOURCE_UNKNOWN", "The URL does not name this stub's org and app.", "Use the URL printed when the stub started.", nil)
}

func hookSourceUnknownBody(source, app string) werrors.Body {
	return werrors.New("WEBHOOK_SOURCE_UNKNOWN", "No webhook source named "+source+" exists on app "+app+".", "Declare the source under webhooks in whisk.yaml and restart the stub.", map[string]any{"source": source})
}

const (
	stepEcho    = "echo"
	stepRefused = "refused"
	stepNotPost = "not-post"
	stepDeliver = "deliver"
)

func hookStep(src manifest.Webhook, method string, query url.Values, tokenParts []string, token string) (string, string) {
	if src.Handshake != nil {
		if text, ok := src.Handshake.Echo(method, query); ok {
			if src.Preset == webhook.PresetToken && (len(tokenParts) != 1 || tokenParts[0] != token) {
				return stepRefused, ""
			}
			return stepEcho, text
		}
	}
	if method != http.MethodPost {
		return stepNotPost, ""
	}
	return stepDeliver, ""
}

func handshakeRefusedBody(source string) werrors.Body {
	return werrors.New("WEBHOOK_UNVERIFIED", "This handshake to source "+source+" does not carry the source's token.", "Give the provider the whole URL the stub printed, token included.", map[string]any{"source": source})
}

func hookNotPostBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "Webhook deliveries are POST.", "POST the provider's payload to this URL.", nil)
}

func hookTooLargeBody() werrors.Body {
	return werrors.New("BODY_TOO_LARGE", "The delivery exceeds 5 MB.", "Webhook bodies are limited to 5 MB.", nil)
}

func tokenVerdict(tokenParts []string, token string) webhook.Verdict {
	if len(tokenParts) == 1 && tokenParts[0] == token {
		return webhook.Verdict{Verified: true}
	}
	return webhook.Verdict{Reason: "missing_signature"}
}

func presetFor(src manifest.Webhook) webhook.Preset {
	if src.Preset == webhook.PresetHMAC {
		return *src.HMAC
	}
	return webhook.Presets()[src.Preset]
}

func newHookEvent(id, source string, at time.Time, header http.Header, body []byte, verdict webhook.Verdict) webhookEvent {
	return webhookEvent{ID: id, Source: source, ReceivedAt: at, Headers: flattenHeaders(header), Body: body, BodyText: string(body),
		Verified: verdict.Verified, Reason: verdict.Reason, DeliveryStatus: firstStatus(verdict.Verified)}
}

func firstStatus(verified bool) string {
	if verified {
		return "queued"
	}
	return "never_delivered"
}

func hookUnverifiedBody(source, reason, eventID string) werrors.Body {
	return werrors.New("WEBHOOK_UNVERIFIED", "The signature on this delivery to source "+source+" did not verify ("+reason+").", "Confirm the secret in the secrets file matches the provider's signing secret and that the preset matches the provider.", map[string]any{"source": source, "reason": reason, "event_id": eventID})
}

func webhookAction(parts []string, method string) (string, string) {
	switch {
	case len(parts) == 2 && parts[1] == "events" && method == http.MethodGet:
		return "events", ""
	case len(parts) == 4 && parts[1] == "events" && parts[3] == "replay" && method == http.MethodPost:
		return "replay", parts[2]
	}
	return "unknown", ""
}

func webhookSourceUnknownBody(name string) werrors.Body {
	return werrors.New("WEBHOOK_SOURCE_UNKNOWN", "No webhook source named "+name+" is declared in whisk.yaml.", "Declare it under webhooks and restart the stub.", map[string]any{"source": name})
}

func webhookUnknownRouteBody() werrors.Body {
	return werrors.New("NOT_FOUND", "Unknown webhooks endpoint.", "Use GET .../webhooks/<name>/events or POST .../webhooks/<name>/events/<id>/replay.", nil)
}

func replayProblem(e webhookEvent, found bool, name, id string) (int, *werrors.Body) {
	switch {
	case !found || e.Source != name:
		b := werrors.New("NOT_FOUND", "No event "+id+" for source "+name+".", "List events with GET .../webhooks/"+name+"/events.", nil)
		return 404, &b
	case inbound.Dropped(e.Reason):
		b := werrors.New("INBOX_MESSAGE_DROPPED", "Message "+e.ID+" was not kept ("+e.Reason+"), so there is nothing to send again.", "Send the message again once the reason no longer holds.", map[string]any{"event_id": e.ID, "reason": e.Reason})
		return 409, &b
	case !e.Verified:
		b := werrors.New("WEBHOOK_UNVERIFIED", "Event "+e.ID+" did not verify and cannot be replayed.", "Fix the secret and ask the provider to resend.", map[string]any{"source": name, "event_id": e.ID, "reason": e.Reason})
		return 409, &b
	}
	return 0, nil
}

func flattenHeaders(h http.Header) map[string]string {
	return maps.Collect(func(yield func(string, string) bool) {
		for _, name := range slices.Sorted(maps.Keys(h)) {
			if len(h[name]) > 0 && !yield(http.CanonicalHeaderKey(name), strings.Join(h[name], ", ")) {
				return
			}
		}
	})
}

type attemptOutcome struct {
	Delivery string
	Finished bool
}

func attemptOf(status, attempt, retries int) attemptOutcome {
	switch {
	case status/100 == 2:
		return attemptOutcome{Delivery: "delivered", Finished: true}
	case attempt >= retries:
		return attemptOutcome{Delivery: "dead", Finished: true}
	}
	return attemptOutcome{Delivery: "failed"}
}

func retryWait(retryAfter []time.Duration, attempt int) time.Duration {
	if attempt >= len(retryAfter) {
		return 0
	}
	return retryAfter[attempt]
}

func attemptLine(evt webhookEvent, out attemptOutcome, status, attempt int, wait time.Duration, apiURL, org, app string) string {
	switch {
	case out.Delivery == "delivered":
		return fmt.Sprintf("webhook %s: %s delivered (%d)", evt.Source, evt.ID, status)
	case out.Finished:
		return fmt.Sprintf("webhook %s: %s dead after %d attempts (last %d); replay with POST %s/v1/orgs/%s/apps/%s/webhooks/%s/events/%s/replay", evt.Source, evt.ID, attempt+1, status, apiURL, org, app, evt.Source, evt.ID)
	}
	return fmt.Sprintf("webhook %s: %s attempt %d failed (%d); retrying in %s", evt.Source, evt.ID, attempt+1, status, wait)
}

func attempted(e webhookEvent, status int, delivery string) webhookEvent {
	return webhookEvent{ID: e.ID, Source: e.Source, ReceivedAt: e.ReceivedAt, Headers: e.Headers, Body: e.Body, BodyText: e.BodyText,
		Verified: e.Verified, Reason: e.Reason, DeliveryStatus: delivery, Attempts: e.Attempts + 1, LastStatus: status, seq: e.seq}
}

func postHeaders(evt webhookEvent, receivedAt, signature, marker string) [][2]string {
	names := over.Keep(slices.Sorted(maps.Keys(evt.Headers)), func(name string) bool {
		lower := strings.ToLower(name)
		return lower != "content-type" && lower != "content-length"
	})
	originals := over.Map(names, func(name string) [2]string { return [2]string{"X-Whisk-Webhook-Orig-" + name, evt.Headers[name]} })
	return slices.Concat(originals, contentTypeHeader(evt.Headers), [][2]string{
		{"X-Whisk-Webhook-Id", evt.ID},
		{"X-Whisk-Webhook-Source", evt.Source},
		{"X-Whisk-Webhook-Received-At", receivedAt},
		{webhook.DeliverySignatureHeader, signature},
		{stubDeliveryMarker, marker}})
}

func contentTypeHeader(headers map[string]string) [][2]string {
	ct, ok := headers["Content-Type"]
	if !ok {
		return nil
	}
	return [][2]string{{"Content-Type", ct}}
}

func hookTarget(parts []string, org, app string, m manifest.Manifest) (manifest.Webhook, *werrors.Body) {
	if !hookNamesApp(parts, org, app) {
		body := hookAppUnknownBody()
		return manifest.Webhook{}, &body
	}
	src, found := m.WebhookByName(parts[2])
	if !found {
		body := hookSourceUnknownBody(parts[2], m.Name)
		return manifest.Webhook{}, &body
	}
	return src, nil
}

func hookRefusal(step, source string) (int, werrors.Body) {
	if step == stepRefused {
		return 401, handshakeRefusedBody(source)
	}
	return 405, hookNotPostBody()
}

func receivedLine(evt webhookEvent, handler string) string {
	if !evt.Verified {
		return fmt.Sprintf("webhook %s: stored %s unverified (%s)", evt.Source, evt.ID, evt.Reason)
	}
	return fmt.Sprintf("webhook %s: stored %s verified; delivering to %s", evt.Source, evt.ID, handler)
}
