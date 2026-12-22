//purity:shell

package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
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
