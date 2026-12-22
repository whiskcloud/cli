//purity:shell

package run

import (
	"context"
	"errors"
	"time"
)

func Retry(ctx context.Context, attempts int, fn func(context.Context) error) error {
	for tried := range attempts {
		err := Safely(ctx, fn)
		over := lastWord(err, tried+1, attempts)
		if over {
			return err
		}
		if ctx.Value(noWaits{}) != nil {
			continue
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(Backoff(tried + 1)):
		}
	}
	return nil
}

func NoWaits(ctx context.Context) context.Context { return context.WithValue(ctx, noWaits{}, true) }

func Idle(ctx context.Context, quiet time.Duration) (context.Context, func(), context.CancelFunc) {
	watched, cancel := context.WithCancelCause(ctx)
	timer := time.AfterFunc(quiet, func() { cancel(ErrQuiet) })
	touch := func() { timer.Reset(quiet) }
	return watched, touch, func() { timer.Stop(); cancel(context.Canceled) }
}
