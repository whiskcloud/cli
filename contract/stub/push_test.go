package stub

import (
	"testing"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/webpush"
)

func TestPushAction(t *testing.T) {
	for _, tc := range []struct {
		rest, method, action, arg string
	}{
		{"/devices", "POST", "add", ""},
		{"/devices", "GET", "list", ""},
		{"/devices", "DELETE", "remove", ""},
		{"/send", "POST", "send", ""},
		{"/sent", "GET", "sent", ""},
		{"/sends/01X", "GET", "status", "01X"},
		{"/sends/01X", "POST", "unknown", ""},
		{"/devices", "PUT", "unknown", ""},
		{"/other", "GET", "unknown", ""},
	} {
		if got := pushAction(tc.rest, tc.method); got != (pushStep{action: tc.action, id: tc.arg}) {
			t.Errorf("pushAction(%s %s) = %q %q, want %q %q", tc.method, tc.rest, got.action, got.id, tc.action, tc.arg)
		}
	}
	p := pushProblemBody(&webpush.Problem{Code: "PUSH_SUBSCRIPTION_INVALID", Message: "m", Fix: "f", Details: map[string]any{"k": 1}})
	if p.Error.Code != "PUSH_SUBSCRIPTION_INVALID" || p.Error.Message != "m" || p.Error.Fix != "f" || p.Error.Details["k"] != 1 {
		t.Errorf("problem body = %+v", p.Error)
	}
	for _, b := range []struct{ code, fix string }{
		{pushBodyInvalid("Send x.").Error.Code, pushBodyInvalid("Send x.").Error.Fix},
		{pushUnknownRouteBody().Error.Code, pushUnknownRouteBody().Error.Fix},
		{removeTargetBody().Error.Code, removeTargetBody().Error.Fix},
	} {
		if b.code == "" || b.fix == "" {
			t.Errorf("a refusal lacks its code or fix: %+v", b)
		}
	}
}

func TestPushDevices(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var list []keptDevice
	list, first := deviceUpserted(list, apitypes.AddPushDeviceRequest{User: "u1", Label: "Chrome on Android"}, "https://fcm.googleapis.com/a", "fcm", "01D1", at)
	if first.ID != "01D1" || first.User != "u1" || first.Service != "fcm" || !first.CreatedAt.Equal(at) || len(list) != 1 {
		t.Fatalf("first = %+v in %+v", first, list)
	}
	list, second := deviceUpserted(list, apitypes.AddPushDeviceRequest{User: "u2"}, "https://fcm.googleapis.com/b", "fcm", "01D2", at)
	again := list
	list, renamed := deviceUpserted(list, apitypes.AddPushDeviceRequest{User: "u3", Label: "Phone"}, "https://fcm.googleapis.com/a", "fcm", "01D3", at.Add(time.Hour))
	if len(list) != 2 || renamed.ID != "01D1" || renamed.User != "u3" || renamed.Label != "Phone" || !renamed.CreatedAt.Equal(at) || list[0].Device.User != "u3" || list[1].Device.ID != second.ID {
		t.Fatalf("the same endpoint is the same device: %+v, %+v", renamed, list)
	}
	if again[0].Device.User != "u1" {
		t.Errorf("upserting leaves the old list alone: %+v", again)
	}
	if got := devicesOf(list, ""); len(got) != 2 {
		t.Errorf("no user lists all: %+v", got)
	}
	if got := devicesOf(list, "u2"); len(got) != 1 || got[0].ID != "01D2" {
		t.Errorf("one user's: %+v", got)
	}
	if got := devicesOf(list, "nobody"); got == nil || len(got) != 0 {
		t.Errorf("nobody's is an empty list, not null: %#v", got)
	}
	for _, tc := range []struct {
		name, user, endpoint string
		removed              int
	}{
		{"by user", "u2", "", 1},
		{"by endpoint", "", "https://fcm.googleapis.com/a", 1},
		{"by both, matching", "u2", "https://fcm.googleapis.com/b", 1},
		{"by both, not the same device", "u2", "https://fcm.googleapis.com/a", 0},
		{"nobody", "ghost", "", 0},
	} {
		kept, removed := devicesWithout(list, tc.user, tc.endpoint)
		if removed != tc.removed || len(kept) != 2-tc.removed || len(list) != 2 {
			t.Errorf("%s: kept %d removed %d", tc.name, len(kept), removed)
		}
	}
}

func TestPushSends(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	devices := []keptDevice{
		{Device: apitypes.PushDevice{ID: "01D1", User: "u1"}},
		{Device: apitypes.PushDevice{ID: "01D2", User: "u2"}},
		{Device: apitypes.PushDevice{ID: "01D3", User: "u3"}},
	}
	got := deliveriesFor(devices, []string{"u1", "u2"}, at)
	if len(got) != 2 || got[0].Device != "01D1" || got[0].Status != "kept" || got[0].Detail == "" || got[0].At == nil || !got[0].At.Equal(at) {
		t.Fatalf("deliveries = %+v", got)
	}
	if none := deliveriesFor(devices, []string{"ghost"}, at); none == nil || len(none) != 0 {
		t.Errorf("no devices is an empty list: %#v", none)
	}
	send := webpush.Send{Users: []string{"u1", "u2"}, Notification: webpush.Notification{Title: "New mail", URL: "/mail/1"}, TTL: 60, Urgency: "normal", FallbackEmail: "a@b.example"}
	k := keptPushOf("01S", send, got, at)
	if k.ID != "01S" || k.Devices != 2 || k.Status != "queued" || k.Notification.Send != "01S" || k.Notification.Title != "New mail" || k.TTL != 60 || k.Fallback != "a@b.example" || send.Notification.Send != "" {
		t.Errorf("kept push = %+v", k)
	}
	if empty := keptPushOf("01T", send, nil, at); empty.Status != "no_devices" || empty.Devices != 0 {
		t.Errorf("no devices = %+v", empty)
	}
	var sends []keptPush
	for i := range pushKeep + 5 {
		sends = lastSends(sends, keptPush{PushSent: apitypes.PushSent{ID: itoa(int64(i))}})
	}
	if len(sends) != pushKeep || sends[0].ID != "5" || sends[len(sends)-1].ID != itoa(int64(pushKeep+4)) {
		t.Errorf("only the last %d are kept: %d from %s to %s", pushKeep, len(sends), sends[0].ID, sends[len(sends)-1].ID)
	}
	recent := newestFirst([]keptPush{{PushSent: apitypes.PushSent{ID: "a"}}, {PushSent: apitypes.PushSent{ID: "b"}}})
	if recent[0].ID != "b" || recent[1].ID != "a" {
		t.Errorf("newest first: %+v", recent)
	}
	if none := newestFirst(nil); none == nil || len(none) != 0 {
		t.Errorf("none is an empty list: %#v", none)
	}
	stored := []keptPush{k, keptPushOf("01T", send, nil, at)}
	if ans, missing := pushSendAnswer(stored, "01S"); missing != nil || ans.Status != "kept" || len(ans.Deliveries) != 2 || ans.Deliveries[0].User != "u1" {
		t.Errorf("status = %+v, %v", ans, missing)
	}
	if ans, missing := pushSendAnswer(stored, "01T"); missing != nil || ans.Status != "no_devices" {
		t.Errorf("status of a send to nobody = %+v, %v", ans, missing)
	}
	if _, missing := pushSendAnswer(stored, "01UNKNOWN"); missing == nil || missing.Error.Code != "PUSH_SEND_NOT_FOUND" || missing.Error.Fix == "" || missing.Error.Details["id"] != "01UNKNOWN" {
		t.Errorf("unknown send = %+v", missing)
	}
}
