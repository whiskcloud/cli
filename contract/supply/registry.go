//purity:shell

package supply

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/url"
	"time"

	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/run/runhttp"
)

func Ages(ctx context.Context, o Options, ps []Package) map[string]Age {
	client := clientOr(o.Client, runhttp.Client(60*time.Second))
	known := o.Cache.snapshot()
	asks := AsksFor(ps, known, RegistriesOf(o))
	got := make(chan Answer, len(asks))
	_ = run.Each(ctx, 8, asks, func(ctx context.Context, a Ask) error {
		body, err := fetch(ctx, client, a.URL)
		got <- Answer{Ask: a, Body: body, Err: err}
		return nil
	})
	close(got)
	ages := AgesOf(known, collect(got))
	o.Cache.learn(Learned(ages))
	return ages
}

func collect(ch <-chan Answer) []Answer {
	return over.Map(make([]struct{}, len(ch)), func(struct{}) Answer { return <-ch })
}

func fetch(ctx context.Context, client *http.Client, u string) ([]byte, error) {
	var body []byte
	err := run.Retry(ctx, 3, func(ctx context.Context) error {
		return fetchOnce(ctx, client, u, &body)
	})
	return body, err
}

func fetchOnce(ctx context.Context, client *http.Client, u string, into *[]byte) error {
	target, err := url.Parse(u)
	if err != nil {
		return err
	}
	resp, err := client.Do(getRequest(ctx, target))
	if err != nil {
		return run.Retryable(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return run.Retryable(err)
	}
	*into = body
	return statusProblem(u, resp.StatusCode)
}

func (c *Cache) snapshot() map[string]time.Time {
	if c == nil {
		return map[string]time.Time{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.seen)
}

func (c *Cache) learn(found map[string]time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = admitted(c.seen, found, c.max)
}

func FetchReleases(ctx context.Context, o Options, ecosystem, name string) ([]Release, error) {
	client := clientOr(o.Client, runhttp.Client(60*time.Second))
	body, err := fetch(ctx, client, ReleasesURL(ecosystem, name, RegistriesOf(o)))
	if err != nil {
		return nil, err
	}
	return ReleasesOf(ecosystem, body), nil
}
