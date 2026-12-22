//purity:shell

package api

import (
	"context"
	"strings"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

const MCP = "/mcp"

func address(base, path string) string {
	if path == MCP {
		return base + path
	}
	return base + "/v1" + path
}

func Call[Out any](ctx context.Context, c *Client, r endpoints.Route[endpoints.None, Out], values ...string) (Out, error) {
	return endpoints.Call(ctx, c.doer, r, values...)
}

func Send[In, Out any](ctx context.Context, c *Client, r endpoints.Route[In, Out], in In, values ...string) (Out, error) {
	return endpoints.Send(ctx, c.doer, r, in, values...)
}

func (c *Client) doer(ctx context.Context, method, path string, in, out any) error {
	return c.Do(ctx, method, strings.TrimPrefix(path, "/v1"), in, out)
}

func Exec(ctx context.Context, c *Client, r endpoints.Route[endpoints.None, endpoints.None], values ...string) error {
	return endpoints.Exec(ctx, c.doer, r, values...)
}

func All[In, T any](ctx context.Context, c *Client, r endpoints.Route[In, apitypes.Page[T]], values ...string) ([]T, error) {
	var in In
	return endpoints.All(ctx, c.doer, r, in, values...)
}

func AllOf[In, T any](ctx context.Context, c *Client, r endpoints.Route[In, apitypes.Page[T]], in In, values ...string) ([]T, error) {
	return endpoints.All(ctx, c.doer, r, in, values...)
}
