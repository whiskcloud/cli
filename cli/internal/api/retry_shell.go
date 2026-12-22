//purity:shell

package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

func retryWait(attempt int, safe bool, status int, retryAfter string, jitter float64, now time.Time) (time.Duration, bool) {
	asked, given := parseRetryAfter(retryAfter, now)
	return retryWaitFor(attempt, safe, status, asked, given, jitter)
}

func (c *Client) stream(ctx context.Context, path string, read func(io.Reader) error) error {
	_, err := streamed(ctx, c, path, func(r io.Reader) (struct{}, error) { return struct{}{}, read(r) })
	return err
}

func streamed[T any](ctx context.Context, c *Client, path string, read func(io.Reader) (T, error)) (T, error) {
	idle := idleFor(c.streamIdle)
	connCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(idle, func() { cancel(errStreamIdle) })
	defer timer.Stop()
	got, err := readStream(connCtx, c, path, timer, idle, read)
	return got, streamError(err, ctx.Err(), context.Cause(connCtx))
}

func readStream[T any](ctx context.Context, c *Client, path string, timer *time.Timer, idle time.Duration, read func(io.Reader) (T, error)) (T, error) {
	var none T
	resp, err := c.open(ctx, path, "text/event-stream")
	if err != nil {
		return none, err
	}
	defer resp.Body.Close()
	return read(&idleReader{r: resp.Body, timer: timer, idle: idle})
}

func (c *Client) pause(ctx context.Context, d time.Duration) error {
	if c.Sleep != nil {
		return c.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	date, err := http.ParseTime(strings.TrimSpace(v))
	return retryAfterAsked(v, date, err, now)
}

func readLineEvents(r io.Reader, fn func([]LogLine) error) error {
	return eachEvent(r, 8<<20, func(data []string) error {
		batch, ok := logBatch(data)
		if !ok {
			return nil
		}
		return fn(batch)
	})
}

func eachEvent(r io.Reader, longest int, handle func([]string) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), longest)
	var data []string
	for sc.Scan() {
		field := eventField(sc.Text())
		if field.holds {
			data = append(data, field.data)
		}
		if !field.ends {
			continue
		}
		if err := handle(data); err != nil {
			return err
		}
		data = nil
	}
	if err := handle(data); err != nil {
		return err
	}
	if err := sc.Err(); err != nil {
		return &Unavailable{Err: err}
	}
	return nil
}

func logBatch(data []string) ([]LogLine, bool) {
	var batch []LogLine
	empty := len(data) == 0
	if empty {
		return nil, false
	}
	err := json.Unmarshal([]byte(strings.Join(data, "\n")), &batch)
	return batch, err == nil
}
