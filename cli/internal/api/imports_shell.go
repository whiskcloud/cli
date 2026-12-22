//purity:shell

package api

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run/runhttp"
)

func (c *Client) AuthoriseImport(ctx context.Context, org, app string, size int64) (ImportAuthorisation, error) {
	return Send(ctx, c, endpoints.AuthoriseImport, apitypes.AuthoriseImportRequest{Bytes: size}, org, app)
}

func (c *Client) ImportDatabase(ctx context.Context, org, app, id string, swap bool) (Restore, error) {
	return Send(ctx, c, endpoints.StartRestore, apitypes.StartRestoreRequest{Import: id, Swap: swap}, org, app)
}

func (c *Client) UploadDump(ctx context.Context, auth ImportAuthorisation, r io.Reader, size int64, progress func(sent int64)) error {
	return c.postForm(ctx, auth.URL, auth.Fields, "dump.pgc", "application/octet-stream", r, size, progress)
}

func (c *Client) postForm(ctx context.Context, url string, fields map[string]string, filename, contentType string, r io.Reader, size int64, progress func(sent int64)) error {
	head, tail, formType, err := formParts(fields, filename, contentType)
	if err != nil {
		return err
	}
	body := io.MultiReader(bytes.NewReader(head), &counting{r: io.LimitReader(r, size), report: progress}, bytes.NewReader(tail))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(head)) + size + int64(len(tail))
	req.Header.Set("Content-Type", formType)
	req.Header.Set("User-Agent", c.UserAgent)
	hc := runhttp.Client(uploadWindow)
	hc.CheckRedirect = SafeRedirect
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("uploading: %w", err)
	}
	defer res.Body.Close()
	refused := notStored(res.StatusCode)
	if refused {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("the store refused it: %s %s", res.Status, strings.TrimSpace(string(msg)))
	}
	return nil
}

func formParts(fields map[string]string, filename, fileType string) (head, tail []byte, contentType string, err error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if err := w.WriteField(k, fields[k]); err != nil {
			return nil, nil, "", err
		}
	}
	h := textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="` + quoted(filename) + `"`},
		"Content-Type":        {fileType},
	}
	if _, err := w.CreatePart(h); err != nil {
		return nil, nil, "", err
	}
	opening := bytes.Clone(buf.Bytes())
	if err := w.Close(); err != nil {
		return nil, nil, "", err
	}
	return opening, bytes.Clone(buf.Bytes()[len(opening):]), w.FormDataContentType(), nil
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.report != nil && n > 0 {
		c.report(c.n)
	}
	return n, err
}
