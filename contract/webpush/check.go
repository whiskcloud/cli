package webpush

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/over"
)

const (
	MaxRecipients   = 500
	MaxUserKey      = 200
	DefaultTTL      = 24 * 60 * 60
	MaxTTL          = 28 * 24 * 60 * 60
	MaxTitle        = 200
	MaxBody         = 1000
	MaxPayload      = 3800
	MaxNotification = MaxPayload - 64
)

type Problem struct {
	Code    string
	Message string
	Fix     string
	Details map[string]any
}

func invalid(message, fix string) *Problem {
	return &Problem{Code: "INVALID_REQUEST", Message: message, Fix: fix}
}

type Notification struct {
	Title string         `json:"title"`
	Body  string         `json:"body,omitempty"`
	URL   string         `json:"url,omitempty"`
	Tag   string         `json:"tag,omitempty"`
	Icon  string         `json:"icon,omitempty"`
	Data  map[string]any `json:"data,omitempty"`
	Send  string         `json:"send"`
}

type Send struct {
	Users         []string
	Notification  Notification
	TTL           int
	Urgency       string
	FallbackEmail string
}

func CheckUser(s string) *Problem {
	if strings.TrimSpace(s) == "" {
		return invalid("A user key is empty.", "Name each person by the key your app knows them by.")
	}
	if len(s) > MaxUserKey || !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return invalid(fmt.Sprintf("A user key must be at most %d bytes of text without control characters.", MaxUserKey),
			"Name the person by your app's id for them, such as a database id.")
	}
	return nil
}

func Recipients(v any) ([]string, *Problem) {
	const fix = `Send "to" as the key your app knows the person by (X-Whisk-User-Id for Whisk's sign-in), or a list of them.`
	raw, p := named(v, fix)
	if p != nil {
		return nil, p
	}
	problems := over.Map(raw, CheckUser)
	if i := slices.IndexFunc(problems, func(p *Problem) bool { return p != nil }); i >= 0 {
		return nil, problems[i]
	}
	out := over.Unique(raw)
	switch {
	case len(out) == 0:
		return nil, invalid("The notification names no recipient.", fix)
	case len(out) > MaxRecipients:
		return nil, &Problem{Code: "INVALID_REQUEST", Message: fmt.Sprintf("One notification may go to at most %d people; this names %d.", MaxRecipients, len(out)),
			Fix: fmt.Sprintf("Send it in batches of %d.", MaxRecipients), Details: map[string]any{"limit": MaxRecipients}}
	}
	return out, nil
}

func named(v any, fix string) ([]string, *Problem) {
	switch got := v.(type) {
	case string:
		return []string{got}, nil
	case []string:
		return got, nil
	case []any:
		if slices.ContainsFunc(got, notText) {
			return nil, invalid("A recipient is not a string.", fix)
		}
		return over.Map(got, textOf), nil
	}
	return nil, invalid("The notification names no recipient.", fix)
}

func notText(v any) bool {
	_, ok := v.(string)
	return !ok
}

func textOf(v any) string {
	s, _ := v.(string)
	return s
}

type link struct {
	raw string
	u   *url.URL
	err error
}

func checkSend(in apitypes.SendPushRequest, url, icon link) (Send, *Problem) {
	to, p := Recipients(in.To)
	urgency, known := Urgency(in.Urgency)
	ttl := cmp.Or(in.TTL, DefaultTTL)
	out := Send{Users: to, TTL: ttl, Urgency: urgency, FallbackEmail: in.FallbackEmail,
		Notification: Notification{Title: strings.TrimSpace(in.Title), Body: in.Body, URL: url.address(), Tag: in.Tag, Icon: icon.address(), Data: in.Data}}
	if first := cmp.Or(p, wordsProblem(out.Notification), url.problem(), icon.problem(), ttlProblem(ttl), urgencyProblem(known), emailProblem(in.FallbackEmail)); first != nil {
		return Send{}, first
	}
	b, err := json.Marshal(out.Notification)
	if err != nil {
		return Send{}, invalid("data is not JSON.", "Send data as a JSON object.")
	}
	if len(b) > MaxNotification {
		return Send{}, &Problem{Code: "PUSH_TOO_LARGE", Message: fmt.Sprintf("The notification is %d bytes; one may hold %d.", len(b), MaxNotification),
			Fix:     "Send less in body and data: put an id in data and have the page it opens fetch the rest.",
			Details: map[string]any{"bytes": len(b), "limit_bytes": MaxNotification}}
	}
	return out, nil
}

func wordsProblem(n Notification) *Problem {
	switch {
	case n.Title == "":
		return invalid("The notification has no title.", "Send a short title, such as who it is from or what happened.")
	case utf8.RuneCountInString(n.Title) > MaxTitle || utf8.RuneCountInString(n.Body) > MaxBody:
		return &Problem{Code: "INVALID_REQUEST", Message: fmt.Sprintf("A title may hold %d characters and a body %d.", MaxTitle, MaxBody),
			Fix: "Shorten it; a phone shows two or three lines.", Details: map[string]any{"max_title": MaxTitle, "max_body": MaxBody}}
	}
	return nil
}

func ttlProblem(ttl int) *Problem {
	if ttl > 0 && ttl <= MaxTTL {
		return nil
	}
	return &Problem{Code: "INVALID_REQUEST", Message: fmt.Sprintf("ttl is seconds from 1 to %d.", MaxTTL),
		Fix: "Leave ttl out for a day, or give how long the notification stays worth seeing.", Details: map[string]any{"max_ttl": MaxTTL}}
}

func urgencyProblem(known bool) *Problem {
	if known {
		return nil
	}
	return invalid("urgency is very-low, low, normal or high.", "Leave urgency out for normal.")
}

func emailProblem(e string) *Problem {
	if e == "" || (strings.Contains(e, "@") && !strings.ContainsAny(e, " \r\n<>,;")) {
		return nil
	}
	return invalid("fallback_email is not one email address.", "Send the person's address, such as the X-Whisk-Email your app was given, or leave it out.")
}

func (l link) problem() *Problem {
	const fix = "Send a path on your app, such as /tickets/42, or a full https:// address."
	switch {
	case l.raw == "":
		return nil
	case l.err != nil:
		return invalid("The notification's link is not a URL.", fix)
	case l.u.IsAbs() && (l.u.Scheme != "https" || l.u.Host == ""):
		return invalid("The notification's link must be https.", fix)
	case !l.u.IsAbs() && (!strings.HasPrefix(l.raw, "/") || strings.HasPrefix(l.raw, "//") || strings.HasPrefix(l.raw, "/\\")):
		return invalid("The notification's link must start with /.", fix)
	}
	return nil
}

func (l link) address() string {
	if l.err == nil && l.u.IsAbs() {
		return l.u.String()
	}
	return l.raw
}

func service(u *url.URL, err error) (string, bool) {
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Host == "" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	for _, s := range services {
		if host == s.suffix || strings.HasSuffix(host, "."+s.suffix) {
			return s.name, true
		}
	}
	return "", false
}

type offered struct {
	endpoint, p256dh, auth  string
	served                  bool
	pub, secret             []byte
	pubErr, keyErr, authErr error
}

func checkSubscription(o offered) (Subscription, *Problem) {
	switch {
	case o.endpoint == "" || o.p256dh == "" || o.auth == "":
		return badSubscription("The subscription is missing its endpoint or keys.")
	case !o.served:
		return badSubscription("The subscription's endpoint is not a browser push service.")
	case o.pubErr != nil:
		return badSubscription("The subscription's p256dh key is not base64url.")
	case o.keyErr != nil:
		return badSubscription("The subscription's p256dh key is not a P-256 public key.")
	case o.authErr != nil || len(o.secret) != 16:
		return badSubscription("The subscription's auth secret is not 16 bytes of base64url.")
	}
	return Subscription{Endpoint: o.endpoint, P256DH: o.pub, Auth: o.secret}, nil
}

func badSubscription(message string) (Subscription, *Problem) {
	return Subscription{}, &Problem{Code: "PUSH_SUBSCRIPTION_INVALID", Message: message,
		Fix: "Send the subscription PushManager.subscribe answered, as its toJSON() gives it: {endpoint, keys: {p256dh, auth}}."}
}

func Urgency(v string) (string, bool) {
	switch v {
	case "":
		return "normal", true
	case "very-low", "low", "normal", "high":
		return v, true
	}
	return "", false
}

var services = []struct{ suffix, name string }{
	{"fcm.googleapis.com", "google"},
	{"android.googleapis.com", "google"},
	{"push.services.mozilla.com", "mozilla"},
	{"push.apple.com", "apple"},
	{"notify.windows.com", "microsoft"},
}

type Subscription struct {
	Endpoint string
	P256DH   []byte
	Auth     []byte
}

func unb64(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}
