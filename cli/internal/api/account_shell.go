//purity:shell

package api

import (
	"context"
	"encoding/json"
	"net/http"
)

func (c *Client) ExportAccount(ctx context.Context) (AccountExport, []byte, error) {
	var raw json.RawMessage
	if err := c.Do(ctx, http.MethodGet, "/me/export", nil, &raw); err != nil {
		return AccountExport{}, nil, err
	}
	var out AccountExport
	if err := json.Unmarshal(raw, &out); err != nil {
		return AccountExport{}, nil, err
	}
	return out, raw, nil
}
