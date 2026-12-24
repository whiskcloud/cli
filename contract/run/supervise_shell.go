//purity:shell

package run

import (
	"context"
	"runtime/debug"
	"time"
)

func Report(name string, err error) {
	if err == nil {
		return
	}
	if r := reporter.Load(); r != nil && *r != nil {
		(*r)(name, err)
	}
}

func Go(ctx context.Context, name string, fn func(context.Context) error) {
	go loop(ctx, name, fn, time.After)
}

type streak struct{ failures int }

func loop(ctx context.Context, name string, fn func(context.Context) error, after func(time.Duration) <-chan time.Time) {
	var s streak
	for {
		if ctx.Err() != nil {
			return
		}
		start := time.Now()
		err := Safely(ctx, fn)
		finished := err == nil || ctx.Err() != nil
		if finished {
			return
		}
		Report(name, err)
		s.failures = failuresAfter(s.failures, time.Since(start))
		select {
		case <-ctx.Done():
			return
		case <-after(Backoff(s.failures)):
		}
	}
}

func Detach(ctx context.Context, name string, timeout time.Duration, fn func(context.Context) error) {
	kept := context.WithoutCancel(ctx)
	go func() { _ = once(kept, name, timeout, fn) }()
}

func Ticker(every time.Duration) *time.Ticker { return time.NewTicker(every) }

func SetReporter(r Reporter) {
	slot := &reporter
	slot.Store(&r)
}

func Safely(ctx context.Context, fn func(context.Context) error) (err error) {
	defer recovered(&err)
	return fn(ctx)
}

func recovered(err *error) {
	if r := recover(); r != nil {
		*err = Panic{Value: r, Stack: string(debug.Stack())}
	}
}
