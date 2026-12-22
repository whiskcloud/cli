//purity:shell

package api

import (
	"context"
	"net/http"
)

func (c *Client) CheckPackages(ctx context.Context, org, app string, files []Lockfile) (PackageCheck, error) {
	var out PackageCheck
	return out, c.Do(ctx, http.MethodPost, packagesPath(org, app)+"/check", map[string]any{"files": files}, &out)
}
