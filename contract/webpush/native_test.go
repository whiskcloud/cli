package webpush

import (
	"strings"
	"testing"

	"github.com/whisk-run/contract/apitypes"
)

func TestDevice(t *testing.T) {
	hex := strings.Repeat("ab", 32)
	fcm := strings.Repeat("f", 152) + ":APA91b"
	browser := apitypes.PushSubscription{Endpoint: "https://fcm.googleapis.com/fcm/send/x"}
	cases := []struct {
		name    string
		in      apitypes.AddPushDeviceRequest
		native  bool
		want    NativeDevice
		problem string
	}{
		{"a browser", apitypes.AddPushDeviceRequest{Subscription: browser}, false, NativeDevice{}, ""},
		{"an iPhone", apitypes.AddPushDeviceRequest{APNs: &apitypes.APNsDevice{Token: strings.ToUpper(hex), Topic: "com.example.jobs"}}, true,
			NativeDevice{Service: ServiceAPNs, Token: hex, Topic: "com.example.jobs"}, ""},
		{"a build from Xcode", apitypes.AddPushDeviceRequest{APNs: &apitypes.APNsDevice{Token: hex, Topic: "com.example.jobs", Environment: "sandbox"}}, true,
			NativeDevice{Service: ServiceAPNs, Token: hex, Topic: "com.example.jobs", Sandbox: true}, ""},
		{"an Android phone", apitypes.AddPushDeviceRequest{FCM: &apitypes.FCMDevice{Token: fcm}}, true, NativeDevice{Service: ServiceFCM, Token: fcm}, ""},
		{"two at once", apitypes.AddPushDeviceRequest{Subscription: browser, FCM: &apitypes.FCMDevice{Token: fcm}}, false, NativeDevice{}, "PUSH_SUBSCRIPTION_INVALID"},
		{"a token that is not hex", apitypes.AddPushDeviceRequest{APNs: &apitypes.APNsDevice{Token: "not-a-hex-token", Topic: "com.example.jobs"}}, true, NativeDevice{}, "PUSH_SUBSCRIPTION_INVALID"},
		{"no topic", apitypes.AddPushDeviceRequest{APNs: &apitypes.APNsDevice{Token: hex}}, true, NativeDevice{}, "PUSH_SUBSCRIPTION_INVALID"},
		{"another environment", apitypes.AddPushDeviceRequest{APNs: &apitypes.APNsDevice{Token: hex, Topic: "com.example.jobs", Environment: "dev"}}, true, NativeDevice{}, "PUSH_SUBSCRIPTION_INVALID"},
		{"short fcm token", apitypes.AddPushDeviceRequest{FCM: &apitypes.FCMDevice{Token: "abc"}}, true, NativeDevice{}, "PUSH_SUBSCRIPTION_INVALID"},
	}
	for _, c := range cases {
		d, native, p := Device(c.in)
		code := ""
		if p != nil {
			code = p.Code
		}
		if native != c.native || code != c.problem || (p == nil && d != c.want) {
			t.Errorf("%s: Device = %+v, %v, %q; want %+v, %v, %q", c.name, d, native, code, c.want, c.native, c.problem)
		}
	}
}

func TestNativeEndpointIsNoBrowsers(t *testing.T) {
	for _, d := range []NativeDevice{{Service: ServiceAPNs, Token: "ab"}, {Service: ServiceFCM, Token: "x:y"}} {
		if _, ok := Service(d.Endpoint()); ok {
			t.Errorf("%s reads as a browser's endpoint", d.Endpoint())
		}
	}
}
