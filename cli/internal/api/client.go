package api

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/over"
)

type Client struct {
	Base             string
	Token            string
	Key              ed25519.PrivateKey
	UserAgent        string
	HTTP             *http.Client
	OnCLIVersion     func(string)
	OnSecurityNotice func(string)
	nonce            string
	Sleep            func(context.Context, time.Duration) error
	streamIdle       time.Duration
	jitter           func() float64
}

const streamFirstByte = 5 * time.Minute

func pathSeg(s string) string {
	switch s {
	case ".":
		return "%2E"
	case "..":
		return "%2E%2E"
	}
	return url.PathEscape(s)
}

type Error struct {
	Status  int
	Code    string
	Message string
	Fix     string
	Docs    string
	Details map[string]any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

type Unavailable struct{ Err error }

func (u *Unavailable) Error() string { return "platform unavailable: " + u.Err.Error() }
func (u *Unavailable) Unwrap() error { return u.Err }

func (c *Client) IdempotencyKey(method, path string, body []byte) string {
	sum := sha256.Sum256([]byte(c.nonce + "\n" + method + " " + path + "\n" + string(body)))
	return hex.EncodeToString(sum[:16])
}

const maxAnswer = 64 << 20

func requestHeaders(agent string, hasBody bool, key string) http.Header {
	return http.Header{
		"Accept":          {"application/json"},
		"User-Agent":      {agent},
		"Content-Type":    lo.Ternary(hasBody, []string{"application/json"}, nil),
		"Idempotency-Key": lo.Ternary(key != "", []string{key}, nil),
	}
}

func tooLarge(method, path string, status, size int) error {
	if size <= maxAnswer {
		return nil
	}
	return &Error{Status: status, Code: "PLATFORM_UNAVAILABLE",
		Message: fmt.Sprintf("%s %s answered more than %d MB, more than whisk reads, so it was cut off.", method, path, maxAnswer>>20),
		Fix:     "Ask for less: a narrower window or filter, or a smaller --limit."}
}

const CLIVersionHeader = "X-Whisk-CLI-Version"

const SecurityNoticeHeader = "X-Whisk-Security-Notice"

func userAgent(version, goos, agent string) string {
	return "whisk-cli/" + version + " (" + goos + lo.Ternary(agent != "", "; agent="+agent, "") + ")"
}

func redirectRefusal(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("refusing a redirect from https to %s", req.URL.Scheme)
	}
	return nil
}

func encodeBody(in any) ([]byte, error) {
	if in == nil {
		return nil, nil
	}
	return json.Marshal(in)
}

func (c *Client) replayKey(method, path string, body []byte) string {
	if method == http.MethodGet || method == http.MethodHead || NoReplay(path) {
		return ""
	}
	return c.IdempotencyKey(method, path, body)
}

func replaySafe(method, key string) bool {
	return method == http.MethodGet || method == http.MethodHead || key != ""
}

func answerError(status int, raw []byte, err error) error {
	switch {
	case err != nil:
		return err
	case status >= 300:
		return parseError(status, raw)
	}
	return nil
}

func failedStatus(status int, err error) int {
	var u *Unavailable
	if errors.As(err, &u) {
		return 0
	}
	return status
}

func queryValues(given map[string]string) url.Values {
	kept := lo.Filter(slices.Sorted(maps.Keys(given)), func(k string, _ int) bool { return given[k] != "" })
	return url.Values(lo.SliceToMap(kept, func(k string) (string, []string) { return k, []string{given[k]} }))
}

func pageQuery(path, cursor string, limit int) string {
	enc := queryValues(map[string]string{"limit": positive(limit), "cursor": cursor}).Encode()
	if enc == "" {
		return path
	}
	return path + lo.Ternary(strings.Contains(path, "?"), "&", "?") + enc
}

func positive(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func orEmpty[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func polled(status int, answered DeviceToken) DeviceToken {
	token := new(answered)
	token.Status = pollStatus(status, answered.Status)
	return *token
}

func pollStatus(status int, answered apitypes.DeviceStatus) apitypes.DeviceStatus {
	if status == http.StatusAccepted || answered == "pending" {
		return "pending"
	}
	return "approved"
}

func pollInterval(seconds int) int {
	if seconds <= 0 {
		return 5
	}
	return seconds
}

func shortened(msg string) string {
	if len(msg) <= 200 {
		return msg
	}
	cut := over.First(0, 200, func(back int) bool { return utf8.RuneStart(msg[200-back]) })
	return msg[:200-cut] + "…"
}

func parseError(status int, raw []byte) error {
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Fix     string         `json:"fix"`
			Docs    string         `json:"docs"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err == nil && body.Error.Code != "" {
		return &Error{Status: status, Code: body.Error.Code, Message: body.Error.Message, Fix: body.Error.Fix, Docs: body.Error.Docs, Details: body.Error.Details}
	}
	server := status >= 500
	return &Error{Status: status,
		Code:    lo.Ternary(server, "PLATFORM_UNAVAILABLE", "INVALID_REQUEST"),
		Message: fmt.Sprintf("HTTP %d: %s", status, shortened(strings.TrimSpace(string(raw)))),
		Fix: lo.Ternary(server, "Retry with backoff; if it persists, check https://whisk.run/status.",
			"The platform answered without its error object; report the status and body.")}
}

func badJSON(method, path string, status int, cause error) error {
	return &Error{Status: status, Code: "PLATFORM_UNAVAILABLE",
		Message: fmt.Sprintf("%s %s answered HTTP %d with a body that is not the API's JSON: %v.", method, path, status, cause),
		Fix:     "Retry with backoff. If it persists, check that WHISK_API points at the Whisk API and that nothing between you and it (a proxy, a captive portal) answers instead; status is at https://whisk.run/status."}
}

func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

type AppMove = apitypes.AppMove

type DeletedApp = apitypes.DeletedApp

func notStored(status int) bool { return status/100 != 2 }

func address(base, path string) string {
	if path == MCP {
		return base + path
	}
	return base + "/v1" + path
}

func Platform(e *werrors.Detail) bool {
	if e == nil {
		return false
	}
	if f, ok := e.Details["fault"].(string); ok {
		return f == "platform"
	}
	return strings.HasPrefix(e.Code, "PLATFORM_")
}
