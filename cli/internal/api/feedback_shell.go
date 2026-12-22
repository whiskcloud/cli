//purity:shell

package api

import (
	"context"

	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) SendFeedback(ctx context.Context, in FeedbackInput) (FeedbackReceipt, error) {
	return Send(ctx, c, endpoints.PostFeedback, in)
}

func (c *Client) ListOwnFeedback(ctx context.Context, q FeedbackQuery) (OwnFeedbackPage, error) {
	return Send(ctx, c, endpoints.OwnFeedback, endpoints.OwnFeedbackQuery{Status: q.Status, Kind: q.Kind, Org: q.Org, Cursor: q.Cursor, Limit: max(q.Limit, 0)})
}
