//purity:shell

package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run/runhttp"
)

func (c *Client) AuthoriseUpload(ctx context.Context, org, app, filename, contentType, visibility string, size int64, parts bool, copies []string) (UploadAuthorisation, error) {
	return Send(ctx, c, endpoints.AuthoriseUpload, apitypes.AuthoriseUploadRequest{Filename: filename, ContentType: contentType,
		MaxBytes: size, Visibility: visibility, Parts: parts, Copies: copies}, org, app)
}

func (c *Client) UploadPartsOf(ctx context.Context, org, app, id, storeID string) (UploadParts, error) {
	return Send(ctx, c, endpoints.UploadParts, apitypes.UploadPartsRequest{UploadID: storeID}, org, app, id)
}

func (c *Client) PutPart(ctx context.Context, url string, r io.Reader, size int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, r)
	if err != nil {
		return "", &PartError{Err: err}
	}
	req.ContentLength = size
	req.Header.Set("User-Agent", c.UserAgent)
	hc := runhttp.Client(partWindow)
	hc.CheckRedirect = SafeRedirect
	res, err := hc.Do(req)
	if err != nil {
		return "", &PartError{Err: fmt.Errorf("sending a part: %w", err)}
	}
	defer res.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	refused := notStored(res.StatusCode)
	if refused {
		return "", &PartError{Status: res.StatusCode, Err: fmt.Errorf("the store refused a part: %s %s", res.Status, strings.TrimSpace(string(msg)))}
	}
	return res.Header.Get("ETag"), nil
}

func (c *Client) PostUpload(ctx context.Context, auth UploadAuthorisation, filename, contentType string, r io.Reader, size int64, progress func(sent int64)) error {
	return c.postForm(ctx, auth.URL, auth.Fields, filename, contentType, r, size, progress)
}

func (c *Client) ListUploads(ctx context.Context, org, app string) ([]Upload, error) {
	return c.ListEnvUploads(ctx, org, app, "")
}

func (c *Client) ListEnvUploads(ctx context.Context, org, app, env string) ([]Upload, error) {
	return AllOf(ctx, c, endpoints.ListUploads, endpoints.ListUploadsQuery{Env: env}, org, app)
}
