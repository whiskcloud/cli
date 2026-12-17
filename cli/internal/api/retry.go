package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/whisk-run/contract/retry"
)

const (
	maxRetries     = 3
	retryBase      = 500 * time.Millisecond
	maxRetryAfter  = 10 * time.Second
	streamIdle     = 45 * time.Second
	streamFailures = 5
	streamMaxWait  = 8 * time.Second
)

func transientStatus(status int) bool {
	switch status {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func retryWaitFor(attempt int, safe bool, status int, asked time.Duration, given bool, jitter float64) (time.Duration, bool) {
	if !safe || attempt > maxRetries || (status != 0 && !transientStatus(status)) {
		return 0, false
	}
	if given {
		return min(asked, maxRetryAfter), true
	}
	return spread(retry.Delay(retry.Curve{First: retryBase, Most: maxRetryAfter}, attempt), jitter), true
}

func spread(base time.Duration, jitter float64) time.Duration {
	return time.Duration(float64(base) * (0.75 + 0.5*jitter))
}

func parseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0, false
		}
		return time.Duration(min(n, int(maxRetryAfter/time.Second)+1)) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0), true
	}
	return 0, false
}

func streamStep(failures int, gotData bool, err error, jitter float64) (int, time.Duration, bool) {
	var e *Error
	if errors.As(err, &e) && !transientStatus(e.Status) {
		return failures, 0, false
	}
	var u *Unavailable
	if err != nil && e == nil && !errors.As(err, &u) {
		return failures, 0, false
	}
	next := lo.Ternary(gotData, 0, failures) + 1
	if next >= streamFailures {
		return next, 0, false
	}
	return next, spread(retry.Delay(retry.Curve{First: retryBase, Most: streamMaxWait}, next), jitter), true
}

var errStreamIdle = errors.New("the stream sent nothing for too long")

var errStreamEnded = errors.New("the stream kept ending without sending anything")

func (c *Client) stream(ctx context.Context, path string, read func(io.Reader) error) error {
	idle := c.streamIdle
	if idle <= 0 {
		idle = streamIdle
	}
	connCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(idle, func() { cancel(errStreamIdle) })
	defer timer.Stop()
	resp, err := c.open(connCtx, path, "text/event-stream")
	if err == nil {
		defer resp.Body.Close()
		err = read(&idleReader{r: resp.Body, timer: timer, idle: idle})
	}
	if err != nil && ctx.Err() == nil && errors.Is(context.Cause(connCtx), errStreamIdle) {
		return &Unavailable{Err: errStreamIdle}
	}
	return err
}

type idleReader struct {
	r     io.Reader
	timer *time.Timer
	idle  time.Duration
}

func (i *idleReader) Read(p []byte) (int, error) {
	n, err := i.r.Read(p)
	if n > 0 {
		i.timer.Reset(i.idle)
	}
	return n, err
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

type tailCursor struct {
	at   time.Time
	seen map[string]bool
}

func lineKey(l LogLine) string {
	return l.At.UTC().Format(time.RFC3339Nano) + "\x00" + l.Stream + "\x00" + l.Host + "\x00" + l.Unit + "\x00" + l.Line
}

func (c tailCursor) advance(batch []LogLine) ([]LogLine, tailCursor) {
	at := c.at
	seen := make(map[string]bool, len(c.seen))
	for k := range c.seen {
		seen[k] = true
	}
	fresh := make([]LogLine, 0, len(batch))
	for _, l := range batch {
		key := lineKey(l)
		if l.At.Equal(at) && seen[key] {
			continue
		}
		if l.At.After(at) {
			at, seen = l.At, map[string]bool{}
		}
		if l.At.Equal(at) {
			seen[key] = true
		}
		fresh = append(fresh, l)
	}
	return fresh, tailCursor{at: at, seen: seen}
}

func (c tailCursor) since(asked string) string {
	if c.at.IsZero() {
		return asked
	}
	return c.at.UTC().Format(time.RFC3339Nano)
}

func (c *Client) followLines(ctx context.Context, path func(since string) string, since string, fn func([]LogLine) error) error {
	cur := tailCursor{}
	failures := 0
	for {
		got := false
		var fnErr error
		err := c.stream(ctx, path(cur.since(since)), func(r io.Reader) error {
			return readLineEvents(r, func(batch []LogLine) error {
				got = true
				fresh, next := cur.advance(batch)
				cur = next
				if len(fresh) == 0 {
					return nil
				}
				fnErr = fn(fresh)
				return fnErr
			})
		})
		if ctx.Err() != nil {
			return nil
		}
		if fnErr != nil {
			return fnErr
		}
		next, wait, again := streamStep(failures, got, err, c.jitter())
		if !again {
			if err == nil {
				return &Unavailable{Err: errStreamEnded}
			}
			return err
		}
		failures = next
		if c.pause(ctx, wait) != nil {
			return nil
		}
	}
}
