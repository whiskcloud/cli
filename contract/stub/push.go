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
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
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

type pushStep struct{ action, id string }

func pushAction(rest, method string) pushStep {
	switch {
	case rest == "/devices" && method == http.MethodPost:
		return pushStep{action: "add"}
	case rest == "/devices" && method == http.MethodGet:
		return pushStep{action: "list"}
	case rest == "/devices" && method == http.MethodDelete:
		return pushStep{action: "remove"}
	case rest == "/send" && method == http.MethodPost:
		return pushStep{action: "send"}
	case rest == "/sent" && method == http.MethodGet:
		return pushStep{action: "sent"}
	case strings.HasPrefix(rest, "/sends/") && method == http.MethodGet:
		return pushStep{action: "status", id: strings.TrimPrefix(rest, "/sends/")}
	}
	return pushStep{action: "unknown"}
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
	theirs := over.Keep(list, func(d keptDevice) bool { return user == "" || d.Device.User == user })
	return over.Map(theirs, func(d keptDevice) apitypes.PushDevice { return d.Device })
}

func removeTargetBody() werrors.Body {
	return werrors.New("INVALID_REQUEST", "Name the person, the device's endpoint, or both.",
		"Send ?user=<key> to turn off every device of theirs, or ?endpoint=<subscription endpoint> for one.", nil)
}

func devicesWithout(list []keptDevice, user, endpoint string) ([]keptDevice, int) {
	kept := append([]keptDevice{}, over.Keep(list, func(d keptDevice) bool {
		return !((user == "" || d.Device.User == user) && (endpoint == "" || d.Endpoint == endpoint))
	})...)
	return kept, len(list) - len(kept)
}

func deliveriesFor(list []keptDevice, users []string, at time.Time) []apitypes.PushDelivery {
	theirs := over.Keep(list, func(d keptDevice) bool { return slices.Contains(users, d.Device.User) })
	return over.Map(theirs, func(d keptDevice) apitypes.PushDelivery {
		return apitypes.PushDelivery{Device: d.Device.ID, User: d.Device.User, Status: "kept", Detail: keptPushDetail, At: &at}
	})
}

func keptPushOf(id string, send webpush.Send, deliveries []apitypes.PushDelivery, at time.Time) keptPush {
	was := send.Notification
	n := webpush.Notification{Title: was.Title, Body: was.Body, URL: was.URL, Tag: was.Tag, Icon: was.Icon, Data: was.Data, Send: id}
	return keptPush{PushSent: apitypes.PushSent{ID: id, Devices: len(deliveries), Status: sendStatus(len(deliveries), "queued")}, To: send.Users, Notification: n,
		TTL: send.TTL, Urgency: send.Urgency, Fallback: send.FallbackEmail, CreatedAt: at, Deliveries: deliveries}
}

func sendStatus(devices int, reached string) string {
	if devices == 0 {
		return "no_devices"
	}
	return reached
}

func lastSends(sends []keptPush, k keptPush) []keptPush {
	all := slices.Concat(sends, []keptPush{k})
	return all[max(len(all)-pushKeep, 0):]
}

func newestFirst(sends []keptPush) []keptPush {
	return over.MapAt(sends, func(i int, _ keptPush) keptPush { return sends[len(sends)-1-i] })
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
	return apitypes.PushSend{ID: k.ID, Status: sendStatus(k.Devices, "kept"), CreatedAt: k.CreatedAt, Deliveries: k.Deliveries}, nil
}

func installOf(m manifest.Manifest) webpush.Install {
	if m.SignIn == nil {
		return webpush.Install{Name: m.Name}
	}
	return webpush.Install{Name: m.Name, Colour: m.SignIn.Colour, Background: m.SignIn.Background}
}

type pushFile struct {
	headers [][2]string
	body    []byte
}

func pushFileAt(path string, m manifest.Manifest) pushFile {
	switch path {
	case webpush.PagePath:
		return pushScript(webpush.Page, "public, max-age=3600")
	case webpush.WorkerPath:
		script := pushScript(webpush.Worker, "no-cache")
		return pushFile{headers: slices.Concat([][2]string{{"Service-Worker-Allowed", "/.whisk/push/"}}, script.headers), body: script.body}
	}
	return pushFile{headers: [][2]string{{"Content-Type", "application/manifest+json"}}, body: webpush.Manifest(installOf(m))}
}

func pushScript(body []byte, cache string) pushFile {
	return pushFile{headers: [][2]string{{"Content-Type", "text/javascript; charset=utf-8"}, {"Cache-Control", cache}}, body: body}
}

func removeProblem(user, endpoint string) *werrors.Body {
	if user == "" && endpoint == "" {
		b := removeTargetBody()
		return &b
	}
	return nil
}
