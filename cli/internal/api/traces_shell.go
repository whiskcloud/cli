//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) Traces(ctx context.Context, org, app string, q TraceQuery) (TraceList, error) {
	return Send(ctx, c, endpoints.ListTraces, endpoints.ListTracesQuery{Env: q.Env, Since: q.Since, Until: q.Until, Q: q.Q,
		MinMS: int(max(q.MinMS, 0)), Sort: q.Sort, Limit: max(q.Limit, 0)}, org, app)
}
