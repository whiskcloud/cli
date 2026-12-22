//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) ReportCLIMiss(ctx context.Context, m CLIMiss) error {
	_, err := Send(ctx, c, endpoints.PostCLIMiss, m)
	return err
}
