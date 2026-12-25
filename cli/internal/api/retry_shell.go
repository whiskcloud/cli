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

func (i *idleReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	if n > 0 {
		i.timer.Reset(i.idle)
	}
	return n, err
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

type followed struct {
	hand func([]LogLine) error
	cur  tailCursor
	got  bool
	err  error
}

func (f *followed) take(batch []LogLine) error {
	fresh, next := f.cur.advance(batch)
	f.got, f.cur = true, next
	if len(fresh) == 0 {
		return nil
	}
	f.err = f.hand(fresh)
	return f.err
}

func (f *followed) read(r io.Reader) error { return readLineEvents(r, f.take) }

func (c *Client) followLines(ctx context.Context, path func(since string) string, since string, fn func([]LogLine) error) error {
	cur := tailCursor{}
	failures := 0
	for {
		f := &followed{hand: fn, cur: cur}
		err := c.stream(ctx, path(cur.since(since)), f.read)
		if ctx.Err() != nil {
			return nil
		}
		if f.err != nil {
			return f.err
		}
		next, wait, ok := streamStep(failures, f.got, err, c.jitter())
		if !ok {
			return cutOff(err)
		}
		cur, failures = f.cur, next
		if c.pause(ctx, wait) != nil {
			return nil
		}
	}
}
