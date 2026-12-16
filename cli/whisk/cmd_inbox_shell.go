//purity:shell

package whisk

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/whisk-run/contract/run/runhttp"
)

func sendToStub(ctx context.Context, url string, raw []byte) (map[string]any, error) {
	limited, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "message/rfc822")
	resp, err := runhttp.Client(30 * time.Second).Do(req)
	if err != nil {
		return nil, stubDown(url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	reply, bad := stubReply(url, resp.StatusCode, body)
	if bad != nil {
		return nil, bad
	}
	return reply, nil
}
