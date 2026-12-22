//purity:shell

package api

import (
	"context"
	"net/http"
)

func (c *Client) DownloadEngine(ctx context.Context, goos, goarch, have string) (Engine, error) {
	return c.DownloadEngineAt(ctx, "commerce-engine", goos, goarch, have)
}

func (c *Client) DownloadEngineAt(ctx context.Context, which, goos, goarch, have string) (Engine, error) {
	return c.DownloadProgram(ctx, "/v1/"+pathSeg(which)+"/"+pathSeg(goos)+"/"+pathSeg(goarch), have)
}

func (c *Client) DownloadProgram(ctx context.Context, path, have string) (Engine, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+path, nil)
	if err != nil {
		return Engine{}, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	req.Header.Set("User-Agent", c.UserAgent)
	cached := have != ""
	if cached {
		req.Header.Set("If-None-Match", `"`+have+`"`)
	}
	c.authorize(req, nil)
	resp, err := c.startStream(req)
	if err != nil {
		return Engine{}, err
	}
	return engineAnswer(resp, have)
}

func engineAnswer(resp *http.Response, have string) (Engine, error) {
	if resp.StatusCode == http.StatusNotModified {
		resp.Body.Close()
		return Engine{Digest: have, Current: true}, nil
	}
	if err := answerRefusal(resp); err != nil {
		return Engine{}, err
	}
	return Engine{Body: resp.Body, Digest: resp.Header.Get(EngineDigestHeader)}, nil
}
