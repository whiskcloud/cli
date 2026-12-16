package stub

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/webpush"
)

const pushKeep = 200

const keptPushDetail = "whisk dev kept this notification rather than sending it; on Whisk each device's status moves on as its push service answers"

type pushStore struct {
	key     string
	mu      sync.Mutex
	devices []keptDevice
	sends   []keptPush
}

type keptDevice struct {
	Device   apitypes.PushDevice
	Endpoint string
}

type keptPush struct {
	apitypes.PushSent
	To           []string                `json:"to"`
	Notification webpush.Notification    `json:"notification"`
	TTL          int                     `json:"ttl"`
	Urgency      string                  `json:"urgency"`
	Fallback     string                  `json:"fallback_email,omitempty"`
	CreatedAt    time.Time               `json:"created_at"`
	Deliveries   []apitypes.PushDelivery `json:"-"`
}

func (e *edge) servePush(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case webpush.PagePath:
		pushScript(w, webpush.Page, "public, max-age=3600")
	case webpush.WorkerPath:
		w.Header().Set("Service-Worker-Allowed", "/.whisk/push/")
		pushScript(w, webpush.Worker, "no-cache")
	case webpush.KeyPath:
		writeJSON(w, 200, map[string]string{"key": e.stub.push.key})
	case webpush.InstallPath:
		in := webpush.Install{Name: e.stub.manifest.Name}
		if look := e.stub.manifest.SignIn; look != nil {
			in.Colour, in.Background = look.Colour, look.Background
		}
		w.Header().Set("Content-Type", "application/manifest+json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(webpush.Manifest(in))
	default:
		return false
	}
	return true
}

func pushScript(w http.ResponseWriter, body []byte, cache string) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", cache)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func pushAction(rest, method string) (string, string) {
	switch {
	case rest == "/devices" && method == http.MethodPost:
		return "add", ""
	case rest == "/devices" && method == http.MethodGet:
		return "list", ""
	case rest == "/devices" && method == http.MethodDelete:
		return "remove", ""
	case rest == "/send" && method == http.MethodPost:
		return "send", ""
	case rest == "/sent" && method == http.MethodGet:
		return "sent", ""
	case strings.HasPrefix(rest, "/sends/") && method == http.MethodGet:
		return "status", strings.TrimPrefix(rest, "/sends/")
	}
	return "unknown", ""
}

func pushProblemBody(p *webpush.Problem) werrors.Body {
	return werrors.New(p.Code, p.Message, p.Fix, p.Details)
}

func pushBodyInvalid(fix string) werrors.Body {
	return werrors.New("INVALID_REQUEST", "The request body is not JSON.", fix, nil)
}

func pushUnknownRouteBody() werrors.Body {
	return werrors.New("NOT_FOUND", "No such push route.", "The push routes are …/push/devices, …/push/send, …/push/sent and …/push/sends/{id}.", nil)
}

func deviceUpserted(list []keptDevice, in apitypes.AddPushDeviceRequest, endpoint, service, id string, at time.Time) ([]keptDevice, apitypes.PushDevice) {
	known := slices.IndexFunc(list, func(d keptDevice) bool { return d.Endpoint == endpoint })
	if known < 0 {
		made := apitypes.PushDevice{ID: id, User: in.User, Label: in.Label, Service: service, CreatedAt: at}
		return slices.Concat(list, []keptDevice{{Device: made, Endpoint: endpoint}}), made
	}
	was := list[known].Device
	updated := apitypes.PushDevice{ID: was.ID, User: in.User, Label: in.Label, Service: was.Service, CreatedAt: was.CreatedAt, LastOKAt: was.LastOKAt}
	return slices.Concat(list[:known], []keptDevice{{Device: updated, Endpoint: endpoint}}, list[known+1:]), updated
}

func devicesOf(list []keptDevice, user string) []apitypes.PushDevice {
	out := []apitypes.PushDevice{}
	for _, d := range list {
		if user == "" || d.Device.User == user {
			out = append(out, d.Device)
		}
	}
	return out
}

func removeTargetBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "Name the person, the device's endpoint, or both.",
		"Send ?user=<key> to turn off every device of theirs, or ?endpoint=<subscription endpoint> for one.", nil)
}

func devicesWithout(list []keptDevice, user, endpoint string) ([]keptDevice, int) {
	kept := []keptDevice{}
	for _, d := range list {
		matches := (user == "" || d.Device.User == user) && (endpoint == "" || d.Endpoint == endpoint)
		if !matches {
			kept = append(kept, d)
		}
	}
	return kept, len(list) - len(kept)
}

func deliveriesFor(list []keptDevice, users []string, at time.Time) []apitypes.PushDelivery {
	out := []apitypes.PushDelivery{}
	for _, d := range list {
		if slices.Contains(users, d.Device.User) {
			out = append(out, apitypes.PushDelivery{Device: d.Device.ID, User: d.Device.User, Status: "kept", Detail: keptPushDetail, At: &at})
		}
	}
	return out
}

func keptPushOf(id string, send webpush.Send, deliveries []apitypes.PushDelivery, at time.Time) keptPush {
	status := "queued"
	if len(deliveries) == 0 {
		status = "no_devices"
	}
	was := send.Notification
	n := webpush.Notification{Title: was.Title, Body: was.Body, URL: was.URL, Tag: was.Tag, Icon: was.Icon, Data: was.Data, Send: id}
	return keptPush{PushSent: apitypes.PushSent{ID: id, Devices: len(deliveries), Status: status}, To: send.Users, Notification: n,
		TTL: send.TTL, Urgency: send.Urgency, Fallback: send.FallbackEmail, CreatedAt: at, Deliveries: deliveries}
}

func lastSends(sends []keptPush, k keptPush) []keptPush {
	all := slices.Concat(sends, []keptPush{k})
	return all[max(len(all)-pushKeep, 0):]
}

func newestFirst(sends []keptPush) []keptPush {
	out := []keptPush{}
	for i := len(sends) - 1; i >= 0; i-- {
		out = append(out, sends[i])
	}
	return out
}

func pushSendAnswer(sends []keptPush, id string) (apitypes.PushSend, *werrors.Body) {
	at := slices.IndexFunc(sends, func(k keptPush) bool { return k.ID == id })
	if at < 0 {
		b := werrors.New("PUSH_SEND_NOT_FOUND", fmt.Sprintf("whisk dev took no notification with id %s.", id),
			fmt.Sprintf("Send the id POST …/push/send answered in this whisk dev run; the stub keeps its last %d notifications in memory.", pushKeep),
			map[string]any{"id": id})
		return apitypes.PushSend{}, &b
	}
	k := sends[at]
	status := "kept"
	if k.Devices == 0 {
		status = "no_devices"
	}
	return apitypes.PushSend{ID: k.ID, Status: status, CreatedAt: k.CreatedAt, Deliveries: k.Deliveries}, nil
}
