//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) PauseConnection(ctx context.Context, org, app, name string, environment apitypes.ConnectionEnvironment) (ConnectionsChanged, error) {
	return Send(ctx, c, endpoints.PauseConnection, apitypes.ConnectionStateRequest{Environment: environment}, org, app, name)
}
