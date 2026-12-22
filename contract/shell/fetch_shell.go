//purity:shell
package shell

import (
	"context"
	"io"
	"net/http"
	"strings"
)

func request(ctx context.Context, c Call) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, c.Method, c.URL, strings.NewReader(c.Body))
	if err != nil {
		return nil, err
	}
	for _, name := range c.names() {
		req.Header.Set(name, c.Header[name])
	}
	return req, nil
}

func Fetch(ctx context.Context, client *http.Client, c Call) (Reply, error) {
	bounded, cancel := context.WithTimeout(ctx, c.within())
	defer cancel()
	req, err := request(bounded, c)
	if err != nil {
		return Reply{}, err
	}
	res, err := client.Do(req)
	if err != nil {
		return Reply{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, c.Limit))
	return Reply{Status: res.StatusCode, Header: res.Header, Body: body}, err
}
