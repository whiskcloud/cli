//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) PurgeCDN(ctx context.Context, org, app string, paths []string) (CDNPurge, error) {
	return Send(ctx, c, endpoints.PurgeAppCDN, apitypes.CdnPurgeRequest{Paths: orEmpty(paths)}, org, app)
}
