package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	// nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used
	mathrand "math/rand/v2"
	"net/http"

	"github.com/samber/lo"
	"net/url"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run/runhttp"
	"github.com/whisk-run/contract/tokensig"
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

func New(base, token, agent, version string) *Client {
	ua := fmt.Sprintf("whisk-cli/%s (%s", version, runtime.GOOS)
	if agent != "" {
		ua += "; agent=" + agent
	}
	ua += ")"
	return &Client{
		Base:      strings.TrimRight(base, "/"),
		Token:     token,
		UserAgent: ua,
		HTTP:      httpClient(),
		nonce:     randomHex(8),
	}
}

func httpClient() *http.Client {
	c := runhttp.Client(60 * time.Second)
	c.CheckRedirect = SafeRedirect
	return c
}

const streamFirstByte = 5 * time.Minute

func SafeRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("refusing a redirect from https to %s", req.URL.Scheme)
	}
	if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		req.Header.Del("Authorization")
		req.Header.Del(tokensig.Header)
	}
	return nil
}

func pathSeg(s string) string {
	switch s {
	case ".":
		return "%2E"
	case "..":
		return "%2E%2E"
	}
	return url.PathEscape(s)
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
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

func (c *Client) Do(ctx context.Context, method, path string, in any, out any) error {
	_, err := c.do(ctx, method, path, in, out)
	return err
}

func (c *Client) authorize(req *http.Request, body []byte) {
	if c.Token == "" {
		return
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.Key != nil {
		req.Header.Set(tokensig.Header, tokensig.Sign(c.Key, req.Method, req.URL.RequestURI(), time.Now(), body, c.Token))
	}
}

func (c *Client) do(ctx context.Context, method, path string, in any, out any) (int, error) {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return 0, err
		}
	}
	key := ""
	if method != http.MethodGet && method != http.MethodHead && !NoReplay(path) {
		key = c.IdempotencyKey(method, path, body)
	}
	safe := method == http.MethodGet || method == http.MethodHead || key != ""
	for attempt := 1; ; attempt++ {
		status, retryAfter, raw, err := c.once(ctx, method, path, body, in != nil, key)
		if err == nil && status < 300 {
			return status, decodeBody(method, path, status, raw, out)
		}
		if err == nil {
			err = parseError(status, raw)
		}
		failed := status
		var u *Unavailable
		if errors.As(err, &u) {
			failed = 0
		}
		wait, again := retryWait(attempt, safe, failed, retryAfter, c.random(), time.Now())
		if !again || ctx.Err() != nil || c.pause(ctx, wait) != nil {
			return status, err
		}
	}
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

func decodeBody(method, path string, status int, raw []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &Error{Status: status, Code: "PLATFORM_UNAVAILABLE",
			Message: fmt.Sprintf("%s %s answered HTTP %d with a body that is not the API's JSON: %v.", method, path, status, err),
			Fix:     "Retry with backoff. If it persists, check that WHISK_API points at the Whisk API and that nothing between you and it (a proxy, a captive portal) answers instead; status is at https://whisk.run/status."}
	}
	return nil
}

func (c *Client) random() float64 {
	if c.jitter != nil {
		return c.jitter()
	}
	return mathrand.Float64()
}

const CLIVersionHeader = "X-Whisk-CLI-Version"

func (c *Client) noteCLIVersion(resp *http.Response) {
	if v := strings.TrimSpace(resp.Header.Get(CLIVersionHeader)); v != "" && c.OnCLIVersion != nil {
		c.OnCLIVersion(v)
	}
	if v := strings.TrimSpace(resp.Header.Get(SecurityNoticeHeader)); v != "" && c.OnSecurityNotice != nil {
		c.OnSecurityNotice(v)
	}
}

const SecurityNoticeHeader = "X-Whisk-Security-Notice"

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
	code := "PLATFORM_UNAVAILABLE"
	fix := "Retry with backoff; if it persists, check https://whisk.run/status."
	if status < 500 {
		code = "INVALID_REQUEST"
		fix = "The platform answered without its error object; report the status and body."
	}
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 200 {
		cut := 200
		for cut > 0 && !utf8.RuneStart(msg[cut]) {
			cut--
		}
		msg = msg[:cut] + "…"
	}
	return &Error{Status: status, Code: code, Message: fmt.Sprintf("HTTP %d: %s", status, msg), Fix: fix}
}

func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

func (c *Client) RequestDeviceCode(ctx context.Context, in DeviceCodeRequest) (DeviceCode, error) {
	out, err := Send(ctx, c, endpoints.DeviceCode, in)
	if out.Interval <= 0 {
		out.Interval = 5
	}
	return out, err
}

func (c *Client) PollDeviceToken(ctx context.Context, deviceCode string) (DeviceToken, error) {
	var out DeviceToken
	status, err := c.do(ctx, http.MethodPost, "/device/token", map[string]string{"device_code": deviceCode}, &out)
	if err != nil {
		return out, err
	}
	if status == http.StatusAccepted || out.Status == "pending" {
		out.Status = "pending"
	} else {
		out.Status = "approved"
	}
	return out, nil
}

func getPage[T any](ctx context.Context, c *Client, path string, cursor string, limit int) (Page[T], error) {
	var p Page[T]
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", fmt.Sprint(limit))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	full := path
	if enc := q.Encode(); enc != "" {
		if strings.Contains(path, "?") {
			full += "&" + enc
		} else {
			full += "?" + enc
		}
	}
	err := c.Do(ctx, http.MethodGet, full, nil, &p)
	if p.Items == nil {
		p.Items = []T{}
	}
	return p, err
}

func listAll[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	all := []T{}
	cursor := ""
	for {
		p, err := getPage[T](ctx, c, path, cursor, 100)
		if err != nil {
			return nil, err
		}
		all = append(all, p.Items...)
		if p.NextCursor == "" {
			return all, nil
		}
		cursor = p.NextCursor
	}
}

func (c *Client) open(ctx context.Context, path, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/v1"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.UserAgent)
	c.authorize(req, nil)
	streaming := runhttp.StreamClient(streamFirstByte)
	streaming.CheckRedirect = c.HTTP.CheckRedirect
	resp, err := streaming.Do(req)
	if err != nil {
		return nil, &Unavailable{Err: err}
	}
	c.noteCLIVersion(resp)
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return nil, parseError(resp.StatusCode, raw)
	}
	return resp, nil
}

func (c *Client) PatchApp(ctx context.Context, org, app, name string) (App, error) {
	return Send(ctx, c, endpoints.PatchApp, apitypes.PatchAppRequest{Name: &name}, org, app)
}

func (c *Client) RenameApp(ctx context.Context, org, app, slug string) (App, error) {
	return Send(ctx, c, endpoints.RenameApp, apitypes.RenameAppRequest{Slug: slug}, org, app)
}

type AppMove = apitypes.AppMove

func (c *Client) MoveApp(ctx context.Context, org, app, to string) (AppMove, error) {
	return Send(ctx, c, endpoints.MoveApp, apitypes.AppMoveRequest{ToOrg: to}, org, app)
}

func (c *Client) GetMove(ctx context.Context, org, app string) (AppMove, error) {
	return Call(ctx, c, endpoints.GetMove, org, app)
}

type DeletedApp = apitypes.DeletedApp

func (c *Client) RestoreDeletedApp(ctx context.Context, org, id string) (App, *PersonRequest, error) {
	return ask(ctx, c, endpoints.RestoreDeletedApp, endpoints.None{}, org, id)
}

func (c *Client) Validate(ctx context.Context, org, app string, manifestYAML []byte) (Validation, error) {
	return Send(ctx, c, endpoints.Validate, apitypes.ValidateRequest{Manifest: string(manifestYAML)}, org, app)
}
