//purity:shell

package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"

	// nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used
	mathrand "math/rand/v2"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run/runhttp"
	"github.com/whisk-run/contract/tokensig"
)

func (c *Client) once(ctx context.Context, method, path string, body []byte, hasBody bool, key string) (int, string, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, address(c.Base, path), bytes.NewReader(body))
	if err != nil {
		return 0, "", nil, err
	}
	req.Header = requestHeaders(c.UserAgent, hasBody, key)
	c.authorize(req, body)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, "", nil, &Unavailable{Err: err}
	}
	defer resp.Body.Close()
	c.noteCLIVersion(resp)
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return resp.StatusCode, resp.Header.Get("Retry-After"), raw, &Unavailable{Err: err}
	}
	return resp.StatusCode, resp.Header.Get("Retry-After"), raw, tooLarge(method, path, resp.StatusCode, len(raw))
}

func New(base, token, agent, version string) *Client {
	return &Client{
		Base:      strings.TrimRight(base, "/"),
		Token:     token,
		UserAgent: userAgent(version, runtime.GOOS, agent),
		HTTP:      httpClient(),
		nonce:     randomHex(8),
		jitter:    mathrand.Float64,
	}
}

func httpClient() *http.Client {
	c := runhttp.Client(60 * time.Second)
	c.CheckRedirect = SafeRedirect
	return c
}

func SafeRedirect(req *http.Request, via []*http.Request) error {
	if err := redirectRefusal(req, via); err != nil {
		return err
	}
	if !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
		req.Header.Del("Authorization")
		req.Header.Del(tokensig.Header)
	}
	return nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *Client) authorize(req *http.Request, body []byte) {
	anonymous := c.Token == ""
	if anonymous {
		return
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.Key != nil {
		req.Header.Set(tokensig.Header, tokensig.Sign(c.Key, req.Method, req.URL.RequestURI(), time.Now(), body, c.Token))
	}
}

func (c *Client) Do(ctx context.Context, method, path string, in any, out any) error {
	_, err := c.do(ctx, method, path, in, out)
	return err
}

func (c *Client) do(ctx context.Context, method, path string, in any, out any) (int, error) {
	body, err := encodeBody(in)
	if err != nil {
		return 0, err
	}
	return c.attempt(ctx, 1, method, path, body, in != nil, c.replayKey(method, path, body), out)
}

func (c *Client) attempt(ctx context.Context, attempt int, method, path string, body []byte, hasBody bool, key string, out any) (int, error) {
	status, retryAfter, raw, err := c.once(ctx, method, path, body, hasBody, key)
	refused := answerError(status, raw, err)
	if refused == nil {
		return status, decodeBody(method, path, status, raw, out)
	}
	wait, again := retryWait(attempt, replaySafe(method, key), failedStatus(status, refused), retryAfter, c.random(), time.Now())
	if !again || ctx.Err() != nil || c.pause(ctx, wait) != nil {
		return status, refused
	}
	return c.attempt(ctx, attempt+1, method, path, body, hasBody, key, out)
}

func (c *Client) random() float64 {
	if c.jitter != nil {
		return c.jitter()
	}
	return mathrand.Float64()
}

func (c *Client) noteCLIVersion(resp *http.Response) {
	tell(c.OnCLIVersion, resp.Header.Get(CLIVersionHeader))
	tell(c.OnSecurityNotice, resp.Header.Get(SecurityNoticeHeader))
}

func tell(heard func(string), header string) {
	said := strings.TrimSpace(header)
	if said != "" && heard != nil {
		heard(said)
	}
}

func decodeBody(method, path string, status int, raw []byte, out any) error {
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return badJSON(method, path, status, err)
	}
	return nil
}

func (c *Client) RequestDeviceCode(ctx context.Context, in DeviceCodeRequest) (DeviceCode, error) {
	out, err := Send(ctx, c, endpoints.DeviceCode, in)
	out.Interval = pollInterval(out.Interval)
	return out, err
}

func (c *Client) PollDeviceToken(ctx context.Context, deviceCode string) (DeviceToken, error) {
	var out DeviceToken
	status, err := c.do(ctx, http.MethodPost, "/device/token", map[string]string{"device_code": deviceCode}, &out)
	if err != nil {
		return out, err
	}
	return polled(status, out), nil
}

func getPage[T any](ctx context.Context, c *Client, path string, cursor string, limit int) (Page[T], error) {
	var p Page[T]
	err := c.Do(ctx, http.MethodGet, pageQuery(path, cursor, limit), nil, &p)
	return Page[T]{Items: orEmpty(p.Items), NextCursor: p.NextCursor}, err
}

func listAll[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	return listFrom[T](ctx, c, path, "", nil)
}

func listFrom[T any](ctx context.Context, c *Client, path, cursor string, had [][]T) ([]T, error) {
	p, err := getPage[T](ctx, c, path, cursor, 100)
	if err != nil {
		return nil, err
	}
	pages := slices.Concat(had, [][]T{p.Items})
	last := p.NextCursor == ""
	if last {
		return orEmpty(slices.Concat(pages...)), nil
	}
	return listFrom(ctx, c, path, p.NextCursor, pages)
}

func (c *Client) open(ctx context.Context, path, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/v1"+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.UserAgent)
	c.authorize(req, nil)
	resp, err := c.startStream(req)
	if err != nil {
		return nil, err
	}
	if err := answerRefusal(resp); err != nil {
		return nil, err
	}
	return resp, nil
}

func (c *Client) startStream(req *http.Request) (*http.Response, error) {
	streaming := runhttp.StreamClient(streamFirstByte)
	streaming.CheckRedirect = c.HTTP.CheckRedirect
	resp, err := streaming.Do(req)
	if err != nil {
		return nil, &Unavailable{Err: err}
	}
	c.noteCLIVersion(resp)
	return resp, nil
}

func (c *Client) PatchApp(ctx context.Context, org, app, name string) (App, error) {
	return Send(ctx, c, endpoints.PatchApp, apitypes.PatchAppRequest{Name: &name}, org, app)
}

func (c *Client) RenameApp(ctx context.Context, org, app, slug string) (App, error) {
	return Send(ctx, c, endpoints.RenameApp, apitypes.RenameAppRequest{Slug: slug}, org, app)
}

func (c *Client) MoveApp(ctx context.Context, org, app, to string) (AppMove, error) {
	return Send(ctx, c, endpoints.MoveApp, apitypes.AppMoveRequest{ToOrg: to}, org, app)
}

func (c *Client) GetMove(ctx context.Context, org, app string) (AppMove, error) {
	return Call(ctx, c, endpoints.GetMove, org, app)
}

func (c *Client) RestoreDeletedApp(ctx context.Context, org, id string) (App, *PersonRequest, error) {
	return ask(ctx, c, endpoints.RestoreDeletedApp, endpoints.None{}, org, id)
}

func (c *Client) Validate(ctx context.Context, org, app string, manifestYAML []byte) (Validation, error) {
	return Send(ctx, c, endpoints.Validate, apitypes.ValidateRequest{Manifest: string(manifestYAML)}, org, app)
}

func answerRefusal(resp *http.Response) error {
	if resp.StatusCode < 300 {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return parseError(resp.StatusCode, raw)
}
