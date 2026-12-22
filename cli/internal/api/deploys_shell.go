//purity:shell

package api

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) ListDeploys(ctx context.Context, org, app string, limit int) ([]Deploy, error) {
	return c.ListEnvDeploys(ctx, org, app, "", limit)
}

func (c *Client) ListEnvDeploys(ctx context.Context, org, app, env string, limit int) ([]Deploy, error) {
	out, err := Send(ctx, c, endpoints.ListDeploys, endpoints.ListDeploysQuery{Env: env, Limit: max(limit, 0)}, org, app)
	return orEmpty(out.Items), err
}

func (c *Client) RestartApp(ctx context.Context, org, app string) error {
	_, err := Call(ctx, c, endpoints.RestartOwnApp, org, app)
	return err
}

func (c *Client) DeployEvents(ctx context.Context, org, app, id string, fn func(DeployEvent) error) (bool, error) {
	return streamed(ctx, c, appPath(org, app)+"/deploys/"+pathSeg(id)+"/events", func(r io.Reader) (bool, error) {
		return readSSE(r, fn)
	})
}

func readSSE(r io.Reader, fn func(DeployEvent) error) (bool, error) {
	err := eachEvent(r, 4<<20, func(data []string) error {
		ev, ok := deployEvent(data)
		if !ok {
			return nil
		}
		refused := fn(ev)
		return stopAfter(ev.Done, refused)
	})
	return streamEnd(err)
}

func (c *Client) BuildLog(ctx context.Context, org, app, buildID string) (string, error) {
	resp, err := c.open(ctx, appPath(org, app)+"/builds/"+pathSeg(buildID)+"/log", "text/plain")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return string(raw), &Unavailable{Err: err}
	}
	return string(raw), nil
}

func (c *Client) StreamBuildLog(ctx context.Context, org, app, buildID string, w io.Writer) error {
	resp, err := c.open(ctx, appPath(org, app)+"/builds/"+pathSeg(buildID)+"/log", "text/plain")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if _, err := io.Copy(w, resp.Body); err != nil {
		return &Unavailable{Err: err}
	}
	return nil
}

func deployEvent(data []string) (DeployEvent, bool) {
	var ev DeployEvent
	empty := len(data) == 0
	if empty {
		return ev, false
	}
	err := json.Unmarshal([]byte(strings.Join(data, "\n")), &ev)
	return ev, err == nil
}
