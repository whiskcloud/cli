package stub

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httputil"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/webhook"
)

type internal struct {
	stub  *stub
	proxy *httputil.ReverseProxy
}

func newInternal(s *stub) *internal {
	return &internal{stub: s, proxy: httputil.NewSingleHostReverseProxy(s.upstream)}
}

const stubDeliveryMarker = "Whisk-Stub-Delivery"

const (
	callerPlatform = "platform"
	callerApp      = "app"
	callerInvalid  = "invalid"
)

func internalCaller(authorization, token string) string {
	bearer, isBearer := strings.CutPrefix(authorization, "Bearer ")
	switch {
	case !isBearer:
		return callerPlatform
	case bearer != token:
		return callerInvalid
	}
	return callerApp
}

func ownDelivery(marker, expected string) bool { return marker == expected && expected != "" }

func callerLabel(caller, app string) string {
	if caller == callerApp {
		return "app " + app
	}
	return "platform"
}

func isJobRequest(method, path, endpoint string) bool {
	return method == http.MethodPost && path == endpoint
}

func jobHeaderPairs(body []byte) [][2]string {
	var payload struct {
		Ctx struct {
			RunID   string `json:"run_id"`
			Attempt int    `json:"attempt"`
		} `json:"ctx"`
	}
	if json.Unmarshal(body, &payload) != nil || payload.Ctx.RunID == "" {
		return [][2]string{}
	}
	return [][2]string{{"X-Whisk-Job-Id", payload.Ctx.RunID}, {"X-Whisk-Job-Attempt", strconv.Itoa(payload.Ctx.Attempt)}}
}

func foreignIdentity(h http.Header, ownDelivery bool) []string {
	return over.Keep(slices.Sorted(maps.Keys(h)), func(name string) bool {
		lower := strings.ToLower(name)
		delivery := strings.HasPrefix(lower, "x-whisk-webhook-") || lower == strings.ToLower(webhook.DeliverySignatureHeader)
		return strings.HasPrefix(lower, "x-whisk-") && !(ownDelivery && delivery)
	})
}
