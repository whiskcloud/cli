package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type Identity struct {
	Audience  string
	UserID    string
	Email     string
	Name      string
	Org       string
	Groups    []string
	Roles     []string
	RequestID string
	Agent     *Agent
}

type Agent struct {
	ID   string
	Name string
}

func startTracing(ctx context.Context) (func(context.Context) error, error) {
	if os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	provider := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	http.DefaultClient.Transport = otelhttp.NewTransport(http.DefaultTransport)
	return provider.Shutdown, nil
}

func list(v string) []string {
	return slices.Collect(strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' }))
}

func agentFrom(h http.Header) *Agent {
	name := h.Get("X-Whisk-Agent")
	if name == "" {
		return nil
	}
	return &Agent{ID: h.Get("X-Whisk-Agent-Id"), Name: name}
}

func identityFrom(h http.Header) Identity {
	return Identity{
		Audience: cmp.Or(h.Get("X-Whisk-Audience"), "anonymous"), UserID: h.Get("X-Whisk-User-Id"), Email: h.Get("X-Whisk-Email"), Name: h.Get("X-Whisk-Name"),
		Org: h.Get("X-Whisk-Org"), Groups: list(h.Get("X-Whisk-Groups")), Roles: list(h.Get("X-Whisk-Roles")), RequestID: h.Get("X-Whisk-Request-Id"),
		Agent: agentFrom(h),
	}
}

func (id Identity) HasRole(roles ...string) bool {
	return slices.ContainsFunc(roles, func(want string) bool { return slices.Contains(id.Roles, want) })
}

type Scope struct {
	Kind    string
	OwnerID string
}

func ScopeFor(id Identity) Scope {
	switch {
	case id.UserID == "":
		return Scope{Kind: "none"}
	case id.Audience == "team":
		return Scope{Kind: "all"}
	case id.Audience == "customer":
		return Scope{Kind: "owner", OwnerID: id.UserID}
	}
	return Scope{Kind: "none"}
}

func (s Scope) Includes(ownerID string) bool {
	return s.Kind == "all" || (s.Kind == "owner" && ownerID != "" && s.OwnerID == ownerID)
}

func (id Identity) CanSee(ownerID string) bool { return ScopeFor(id).Includes(ownerID) }

func (id Identity) CanChange(ownerID string) bool {
	return id.CanSee(ownerID) && (id.Audience != "team" || ownerID == id.UserID || id.HasRole("owner", "admin"))
}

func whiskHeaders(h http.Header) map[string]string {
	names := slices.Sorted(maps.Keys(h))
	return maps.Collect(func(yield func(string, string) bool) {
		for _, name := range names {
			lower := strings.ToLower(name)
			if strings.HasPrefix(lower, "x-whisk-") && len(h[name]) > 0 && !yield(lower, h[name][0]) {
				return
			}
		}
	})
}

type Decision struct {
	ApprovalID string            `json:"approval_id"`
	Decision   string            `json:"decision"`
	Actor      map[string]string `json:"actor,omitempty"`
	At         string            `json:"at,omitempty"`
	Note       string            `json:"note,omitempty"`
}

type ApprovalRequest struct {
	To      string
	Title   string
	Data    any
	Timeout time.Duration
}

type MediaLinks struct {
	ExpiresAt time.Time `json:"expires_at"`
	Links     []struct {
		ID   string `json:"id"`
		Path string `json:"path"`
		URL  string `json:"url"`
	} `json:"links"`
}

type PlatformError struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fix     string         `json:"fix"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *PlatformError) Error() string { return e.Code + ": " + e.Message }

func nonEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func unsetEnv(name, value string) error {
	if value == "" {
		return errors.New(name + " is not set")
	}
	return nil
}

func answerBody(status int, raw []byte) []byte {
	if status == http.StatusNoContent {
		return nil
	}
	return raw
}

func statusFailure(what string, status int, raw []byte) error {
	if status/100 != 2 {
		return fmt.Errorf("%s: %d %s", what, status, raw)
	}
	return nil
}

func platformFailure(method, path string, status int, raw []byte) error {
	if status/100 == 2 {
		return nil
	}
	var e struct {
		Error PlatformError `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil || e.Error.Code == "" {
		return statusFailure(method+" "+path, status, raw)
	}
	return &PlatformError{Status: status, Code: e.Error.Code, Message: e.Error.Message, Fix: e.Error.Fix, Details: e.Error.Details}
}

func jsonBody(body any) io.Reader {
	if body == nil {
		return nil
	}
	raw, _ := json.Marshal(body)
	return bytes.NewReader(raw)
}

type Domain struct {
	ID         string      `json:"id"`
	Hostname   string      `json:"hostname"`
	Kind       string      `json:"kind"`
	Verified   bool        `json:"verified"`
	CertStatus string      `json:"cert_status"`
	Status     string      `json:"status"`
	AddedBy    string      `json:"added_by,omitempty"`
	Records    []DNSRecord `json:"records,omitempty"`
	CreatedAt  time.Time   `json:"created_at"`
}

type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Delivery struct {
	ID         string
	Source     string
	ReceivedAt string
	Body       []byte
	Headers    http.Header
}

func deliverySignature(key []byte, id, receivedAt string, body []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id + "\n" + receivedAt + "\n"))
	m.Write(body)
	return "v1=" + hex.EncodeToString(m.Sum(nil))
}

func deliveryProblem(key []byte, h http.Header, expected string) string {
	id, receivedAt, sig := h.Get("X-Whisk-Webhook-Id"), h.Get("X-Whisk-Webhook-Received-At"), h.Get("X-Whisk-Delivery-Signature")
	switch {
	case len(key) == 0:
		return "no_key"
	case h.Get("X-Whisk-Service-App") != "":
		return "service_app"
	case id == "" || receivedAt == "" || !strings.HasPrefix(sig, "v1="):
		return "missing"
	case !hmac.Equal([]byte(sig), []byte(expected)):
		return "mismatch"
	}
	return ""
}

func unverifiedDelivery(why string) map[string]any {
	return map[string]any{"error": map[string]string{
		"code":    "DELIVERY_UNVERIFIED",
		"message": "This request is not a signed platform delivery (" + why + ").",
		"fix":     "Only the platform delivers to a webhook handler, signing each delivery under WHISK_DELIVERY_KEY. Send the webhook through the source URL, not to the handler directly.",
	}}
}

func deliveryFrom(h http.Header, body []byte) Delivery {
	return Delivery{ID: h.Get("X-Whisk-Webhook-Id"), Source: h.Get("X-Whisk-Webhook-Source"), ReceivedAt: h.Get("X-Whisk-Webhook-Received-At"), Body: body, Headers: originalHeaders(h)}
}

func originalHeaders(h http.Header) http.Header {
	names := slices.Sorted(maps.Keys(h))
	return maps.Collect(func(yield func(string, []string) bool) {
		for _, name := range names {
			if orig, ok := strings.CutPrefix(name, "X-Whisk-Webhook-Orig-"); ok && !yield(orig, h[name]) {
				return
			}
		}
	})
}

func deliveryPayload(body []byte) any {
	var payload any
	if json.Unmarshal(body, &payload) != nil {
		return map[string]string{"raw": "not json"}
	}
	return payload
}

type recordFunc func(ctx context.Context, id, kind string, payload any, verified bool) (Recorded, error)
