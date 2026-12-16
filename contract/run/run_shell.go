//purity:shell

package run

import (
	"context"
	"slices"
	"time"
)

type outcome struct {
	index int
	err   error
}

func once(ctx context.Context, name string, timeout time.Duration, fn func(context.Context) error) error {
	timed, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	err := Safely(timed, fn)
	Report(name, reported(err, context.Cause(timed)))
	return err
}

func Spawn(ctx context.Context, name string, fn func(context.Context) error) {
	go func() {
		err := Safely(ctx, fn)
		Report(name, spawnReported(err, ctx.Err()))
	}()
}

func All(ctx context.Context, fns ...func(context.Context) error) error {
	done := make(chan outcome, len(fns))
	for i, fn := range fns {
		go func() { done <- outcome{i, Safely(ctx, fn)} }()
	}
	return firstOutcome(collect(done, len(fns)))
}

func Each[T any](ctx context.Context, limit int, items []T, fn func(context.Context, T) error) error {
	slots := make(chan struct{}, atLeastOne(limit))
	done := make(chan outcome, len(items))
	for i, item := range items {
		slots <- struct{}{}
		go func() {
			err := Safely(ctx, func(ctx context.Context) error { return fn(ctx, item) })
			<-slots
			done <- outcome{i, err}
		}()
	}
	return firstOutcome(collect(done, len(items)))
}

func collect(done <-chan outcome, n int) []outcome {
	return slices.Collect(func(yield func(outcome) bool) {
		for range n {
			yield(<-done)
		}
	})
}
