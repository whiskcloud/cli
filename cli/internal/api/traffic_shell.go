//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) Traffic(ctx context.Context, org, app string, q TrafficQuery) (AppTraffic, error) {
	return Send(ctx, c, endpoints.GetTraffic, q.declared(false), org, app)
}

func (c *Client) TrafficRequests(ctx context.Context, org, app string, q TrafficQuery) (AppTrafficRequests, error) {
	return Send(ctx, c, endpoints.GetTrafficRequests, q.declared(true), org, app)
}
