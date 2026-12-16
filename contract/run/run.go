package run

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync/atomic"
	"time"
)

type Reporter func(name string, err error)

var reporter atomic.Pointer[Reporter]

func SetReporter(r Reporter) { reporter.Store(&r) }

func Report(name string, err error) {
	if err == nil {
		return
	}
	if r := reporter.Load(); r != nil && *r != nil {
		(*r)(name, err)
	}
}

type Panic struct {
	Value any
	Stack string
}

func (p Panic) Error() string { return fmt.Sprintf("panic: %v", p.Value) }

func Safely(ctx context.Context, fn func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = Panic{Value: r, Stack: string(debug.Stack())}
		}
	}()
	return fn(ctx)
}

const healthy = time.Minute

func Go(ctx context.Context, name string, fn func(context.Context) error) {
	go loop(ctx, name, fn, time.After)
}

func loop(ctx context.Context, name string, fn func(context.Context) error, after func(time.Duration) <-chan time.Time) {
	failures := 0
	for ctx.Err() == nil {
		start := time.Now()
		err := Safely(ctx, fn)
		if err == nil || ctx.Err() != nil {
			return
		}
		Report(name, err)
		if time.Since(start) >= healthy {
			failures = 0
		}
		failures++
		select {
		case <-ctx.Done():
			return
		case <-after(Backoff(failures)):
		}
	}
}

func Detach(ctx context.Context, name string, timeout time.Duration, fn func(context.Context) error) {
	ctx = context.WithoutCancel(ctx)
	go func() { _ = once(ctx, name, timeout, fn) }()
}

func Ticker(every time.Duration) *time.Ticker { return time.NewTicker(every) }
