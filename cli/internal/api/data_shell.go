//purity:shell

package api

import (
	"context"
	"time"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (c *Client) DatabaseURL(ctx context.Context, org, app, environment string) (DBURL, error) {
	return Send(ctx, c, endpoints.DbURL, apitypes.DbEnvironmentRequest{Environment: environment}, org, app)
}

func (c *Client) DatabaseReader(ctx context.Context, org, app, environment string) (DBURL, error) {
	return Send(ctx, c, endpoints.DbReader, apitypes.DbEnvironmentRequest{Environment: environment}, org, app)
}

func (c *Client) SnapshotDatabase(ctx context.Context, org, app, environment string) (Snapshot, error) {
	return Send(ctx, c, endpoints.DbSnapshot, apitypes.DbEnvironmentRequest{Environment: environment}, org, app)
}

func (c *Client) RestoreDatabase(ctx context.Context, org, app, environment string, at time.Time, swap bool) (Restore, error) {
	return Send(ctx, c, endpoints.StartRestore, apitypes.StartRestoreRequest{Environment: environment, At: at.UTC(), Swap: swap}, org, app)
}

func (c *Client) RestoreBefore(ctx context.Context, org, app, environment, deploy string, swap bool) (Restore, error) {
	return Send(ctx, c, endpoints.StartRestore, apitypes.StartRestoreRequest{Environment: environment, Before: deploy, Swap: swap}, org, app)
}

func (c *Client) GetRestore(ctx context.Context, org, app, id string) (Restore, error) {
	return Call(ctx, c, endpoints.GetRestore, org, app, id)
}

func (c *Client) DiscardRestore(ctx context.Context, org, app, id string) (Restore, error) {
	return Call(ctx, c, endpoints.DiscardRestore, org, app, id)
}

func (c *Client) ListRestores(ctx context.Context, org, app string) ([]Restore, error) {
	out, err := Call(ctx, c, endpoints.ListRestores, org, app)
	return out.Items, err
}

func (c *Client) QueryDatabase(ctx context.Context, org, app string, req QueryRequest) (QueryResult, error) {
	return Send(ctx, c, endpoints.DbQuery, req, org, app)
}

func (c *Client) DatabaseSchema(ctx context.Context, org, app, environment, database string) (DBSchema, error) {
	return Send(ctx, c, endpoints.DbSchema, apitypes.DbSchemaRequest{Environment: environment, Database: database}, org, app)
}

func (c *Client) RestoreFiles(ctx context.Context, org, app string, since time.Time, prefix string) (FilesRestored, error) {
	return Send(ctx, c, endpoints.RestoreFiles, apitypes.RestoreFilesRequest{Since: since.UTC(), Prefix: prefix}, org, app)
}
