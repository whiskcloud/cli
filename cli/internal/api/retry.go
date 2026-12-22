package api

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/over"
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

type tailCursor struct {
	at   time.Time
	seen map[string]bool
}

func lineKey(l LogLine) string {
	return l.At.UTC().Format(time.RFC3339Nano) + "\x00" + l.Stream + "\x00" + l.Host + "\x00" + l.Unit + "\x00" + l.Line
}

func idleFor(set time.Duration) time.Duration {
	if set <= 0 {
		return streamIdle
	}
	return set
}

func streamError(err, ctxErr, cause error) error {
	if err != nil && ctxErr == nil && errors.Is(cause, errStreamIdle) {
		return &Unavailable{Err: errStreamIdle}
	}
	return err
}

func (c tailCursor) advance(batch []LogLine) ([]LogLine, tailCursor) {
	latest := over.Scan(batch, c.at, func(_ int, at time.Time, l LogLine) time.Time {
		if l.At.After(at) {
			return l.At
		}
		return at
	})
	keys := lo.Map(batch, func(l LogLine, _ int) string { return lineKey(l) })
	places := lo.GroupBy(lo.Range(len(keys)), func(i int) string { return keys[i] })
	fresh := lo.Filter(batch, func(l LogLine, i int) bool {
		return !l.At.Equal(latest[i]) || !c.seen[keys[i]] && places[keys[i]][0] == i
	})
	end := latest[len(batch)]
	kept := lo.Ternary(end.Equal(c.at), slices.Sorted(maps.Keys(c.seen)), nil)
	now := lo.FilterMap(batch, func(l LogLine, i int) (string, bool) { return keys[i], l.At.Equal(end) })
	return fresh, tailCursor{at: end, seen: over.Set(slices.Concat(kept, now))}
}

func (c tailCursor) since(asked string) string {
	if c.at.IsZero() {
		return asked
	}
	return c.at.UTC().Format(time.RFC3339Nano)
}

func retryAfterAsked(v string, date time.Time, dateErr error, now time.Time) (time.Duration, bool) {
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return 0, false
	}
	if n, err := strconv.Atoi(trimmed); err == nil {
		if n < 0 {
			return 0, false
		}
		return time.Duration(min(n, int(maxRetryAfter/time.Second)+1)) * time.Second, true
	}
	if dateErr == nil {
		return max(date.Sub(now), 0), true
	}
	return 0, false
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
