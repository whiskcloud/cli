//purity:shell

package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/go-chi/chi/v5"
	"github.com/inngest/inngestgo"
	"github.com/inngest/inngestgo/step"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func env(name, fallback string) string {
	v := cmp.Or(os.Getenv(name), fallback)
	if err := unsetEnv(name, v); err != nil {
		panic(err.Error())
	}
	return v
}

func ptrIfSet(name string) *string {
	return nonEmpty(os.Getenv(name))
}

var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("app", os.Getenv("WHISK_APP_NAME"))

const spanFlush = 2 * time.Second

func traceRequests(next http.Handler) http.Handler {
	named := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		next.ServeHTTP(w, req)
		route := nonEmpty(chi.RouteContext(req.Context()).RoutePattern())
		if route != nil {
			span := trace.SpanFromContext(req.Context())
			span.SetName(req.Method + " " + *route)
			span.SetAttributes(attribute.String("http.route", *route))
		}
	})
	return otelhttp.NewHandler(named, "request")
}

func traceQueries(cfg *pgx.ConnConfig) { cfg.Tracer = otelpgx.NewTracer() }

func newInngest() (inngestgo.Client, error) {
	return inngestgo.NewClient(inngestgo.ClientOpts{
		AppID:           env("WHISK_APP_NAME", "whisk-go"),
		EventKey:        ptrIfSet("WHISK_INNGEST_EVENT_KEY"),
		SigningKey:      ptrIfSet("WHISK_INNGEST_SIGNING_KEY"),
		APIBaseURL:      ptrIfSet("WHISK_INNGEST_URL"),
		EventAPIBaseURL: ptrIfSet("WHISK_INNGEST_URL"),
		Dev:             inngestgo.BoolPtr(os.Getenv("WHISK_DEV") == "1"),
		Logger:          logger,
	})
}

func approval(ctx context.Context, runID, name string, req ApprovalRequest) (Decision, error) { //nolint:unused
	id := runID + ":" + name
	if _, err := step.Send(ctx, name+"/request", inngestgo.Event{
		Name: "whisk/approval.requested",
		Data: map[string]any{"approval_id": id, "to": req.To, "title": req.Title, "data": req.Data, "run_id": runID},
	}); err != nil {
		return Decision{}, err
	}
	timeout := cmp.Or(req.Timeout, 7*24*time.Hour)
	evt, err := step.WaitForEvent[inngestgo.GenericEvent[Decision]](ctx, name, step.WaitForEventOpts{
		Event:   "whisk/approval.decided",
		If:      inngestgo.StrPtr(fmt.Sprintf("async.data.approval_id == %q", id)),
		Timeout: timeout,
	})
	if errors.Is(err, step.ErrEventNotReceived) {
		return Decision{ApprovalID: id, Decision: "expired"}, nil
	}
	if err != nil {
		return Decision{}, err
	}
	return evt.Data, nil
}

func enqueue(ctx context.Context, name string, data any, dedupeKey string) (string, error) {
	body, _ := json.Marshal(map[string]any{"name": name, "data": data, "dedupe_key": dedupeKey})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, env("WHISK_QUEUE_URL", ""), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env("WHISK_SERVICE_TOKEN", ""))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if err := statusFailure("enqueue "+name, resp.StatusCode, raw); err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	return out.ID, json.Unmarshal(raw, &out)
}

func signMedia(ctx context.Context, paths []string, expiresIn time.Duration) (MediaLinks, error) {
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"paths": paths, "expires_in": int64(expiresIn / time.Second)})
	endpoint := strings.TrimSuffix(env("WHISK_QUEUE_URL", ""), "/events") + "/uploads/links"
	req, err := http.NewRequestWithContext(bounded, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return MediaLinks{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env("WHISK_SERVICE_TOKEN", ""))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return MediaLinks{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := statusFailure("signMedia", resp.StatusCode, raw); err != nil {
		return MediaLinks{}, err
	}
	var out MediaLinks
	return out, json.Unmarshal(raw, &out)
}

func platformURL() string {
	return strings.TrimSuffix(env("WHISK_QUEUE_URL", ""), "/events")
}

func platformCall(ctx context.Context, wait time.Duration, method, path string, body, out any) error {
	bounded, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	req, err := http.NewRequestWithContext(bounded, method, platformURL()+path, jsonBody(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+env("WHISK_SERVICE_TOKEN", ""))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err := platformFailure(method, path, resp.StatusCode, raw); err != nil {
		return err
	}
	answer := answerBody(resp.StatusCode, raw)
	if out == nil || answer == nil {
		return nil
	}
	return json.Unmarshal(answer, out)
}

var domains domainsHelper

type domainsHelper struct{}

func (domainsHelper) List(ctx context.Context) ([]Domain, error) {
	var out struct {
		Items []Domain `json:"items"`
	}
	err := platformCall(ctx, 15*time.Second, http.MethodGet, "/domains", nil, &out)
	return out.Items, err
}

func (domainsHelper) Add(ctx context.Context, hostname string) (Domain, error) {
	var d Domain
	err := platformCall(ctx, 15*time.Second, http.MethodPost, "/domains", map[string]string{"hostname": hostname}, &d)
	return d, err
}

func (domainsHelper) Verify(ctx context.Context, id string) (Domain, error) {
	var d Domain
	err := platformCall(ctx, 60*time.Second, http.MethodPost, "/domains/"+id+"/verify", nil, &d)
	return d, err
}

func (domainsHelper) Remove(ctx context.Context, id string) error {
	return platformCall(ctx, 15*time.Second, http.MethodDelete, "/domains/"+id, nil, nil)
}

var deliveries deliveriesHelper

type deliveriesHelper struct{}

func (deliveriesHelper) Verify(h http.Header, body []byte) string {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("WHISK_DELIVERY_KEY"))
	if err != nil {
		return "no_key"
	}
	return deliveryProblem(key, h, deliverySignature(key, h.Get("X-Whisk-Webhook-Id"), h.Get("X-Whisk-Webhook-Received-At"), body))
}

func (d deliveriesHelper) Handle(record recordFunc, fn func(req *http.Request, delivery Delivery) error) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 5<<20))
		if err != nil {
			writeJSON(w, 413, map[string]string{"error": "body too large"})
			return
		}
		why := nonEmpty(d.Verify(req.Header, body))
		if why != nil {
			writeJSON(w, 401, unverifiedDelivery(*why))
			return
		}
		delivery := deliveryFrom(req.Header, body)
		rec, err := record(req.Context(), delivery.ID, "webhook", map[string]any{"source": delivery.Source, "payload": deliveryPayload(body)}, true)
		if err != nil {
			respond(w, nil, err)
			return
		}
		if !rec.Duplicate {
			if err := fn(req, delivery); err != nil {
				respond(w, nil, err)
				return
			}
		}
		writeJSON(w, 200, rec)
	}
}

func deliverySignature(key []byte, id, receivedAt string, body []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id + "\n" + receivedAt + "\n"))
	m.Write(body)
	return "v1=" + hex.EncodeToString(m.Sum(nil))
}
