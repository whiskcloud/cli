package stub

import (
	"net/http"
	"testing"
)

func TestInternalCaller(t *testing.T) {
	for _, tc := range []struct {
		name, auth, want string
	}{
		{"the platform", "", callerPlatform},
		{"a scheme that is not bearer", "Basic abc", callerPlatform},
		{"an app with the token", "Bearer whsk_service_test", callerApp},
		{"a wrong token", "Bearer nope", callerInvalid},
		{"an empty bearer", "Bearer ", callerInvalid},
	} {
		if got := internalCaller(tc.auth, "whsk_service_test"); got != tc.want {
			t.Errorf("%s: internalCaller = %q, want %q", tc.name, got, tc.want)
		}
	}
	if callerLabel(callerApp, "demo") != "app demo" || callerLabel(callerPlatform, "demo") != "platform" {
		t.Error("callerLabel")
	}
}

func TestJobHeaders(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       [][2]string
	}{
		{"a run", `{"ctx":{"run_id":"01RUN","attempt":2}}`, [][2]string{{"X-Whisk-Job-Id", "01RUN"}, {"X-Whisk-Job-Attempt", "2"}}},
		{"no attempt", `{"ctx":{"run_id":"01RUN"}}`, [][2]string{{"X-Whisk-Job-Id", "01RUN"}, {"X-Whisk-Job-Attempt", "0"}}},
		{"no run id", `{"ctx":{"attempt":2}}`, [][2]string{}},
		{"not JSON", `nope`, [][2]string{}},
		{"empty", ``, [][2]string{}},
	} {
		got := jobHeaderPairs([]byte(tc.body))
		if len(got) != len(tc.want) {
			t.Errorf("%s: jobHeaderPairs = %v, want %v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s: jobHeaderPairs = %v, want %v", tc.name, got, tc.want)
			}
		}
	}
	for _, tc := range []struct {
		method, path string
		want         bool
	}{{"POST", "/.whisk/inngest", true}, {"GET", "/.whisk/inngest", false}, {"POST", "/other", false}} {
		if got := isJobRequest(tc.method, tc.path, "/.whisk/inngest"); got != tc.want {
			t.Errorf("isJobRequest(%s %s) = %v", tc.method, tc.path, got)
		}
	}
}

func TestOwnDelivery(t *testing.T) {
	for _, tc := range []struct {
		marker, expected string
		want             bool
	}{{"abc", "abc", true}, {"guess", "abc", false}, {"", "", false}, {"", "abc", false}} {
		if got := ownDelivery(tc.marker, tc.expected); got != tc.want {
			t.Errorf("ownDelivery(%q, %q) = %v", tc.marker, tc.expected, got)
		}
	}
}

func TestStripIdentityHeaders(t *testing.T) {
	forged := func() http.Header {
		return http.Header{
			"X-Whisk-User-Id": {"forged"}, "X-Whisk-Webhook-Id": {"01FAKE"}, "X-Whisk-Delivery-Signature": {"v1=00"},
			stubDeliveryMarker: {"guess"}, "Content-Type": {"application/json"}, "X-Whisk-Service-App": {"01APP"},
		}
	}
	other := forged()
	stripIdentityHeaders(other, false)
	if len(other) != 1 || other.Get("Content-Type") == "" {
		t.Errorf("an outside caller keeps nothing of Whisk's: %v", other)
	}
	own := forged()
	stripIdentityHeaders(own, true)
	if own.Get("X-Whisk-Webhook-Id") == "" || own.Get("X-Whisk-Delivery-Signature") == "" || own.Get("X-Whisk-User-Id") != "" || own.Get("X-Whisk-Service-App") != "" || own.Get(stubDeliveryMarker) != "" {
		t.Errorf("the stub's own delivery keeps its delivery headers and nothing else: %v", own)
	}
}
