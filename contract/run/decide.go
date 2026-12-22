package run

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/whisk-run/contract/retry"
)

func panicked(err error) bool {
	var p Panic
	return errors.As(err, &p)
}

func reported(err, cause error) error {
	if errors.Is(cause, context.Canceled) && !panicked(err) {
		return nil
	}
	return err
}

func spawnReported(err, ctxErr error) error {
	if ctxErr != nil && !panicked(err) {
		return nil
	}
	return err
}

func firstOutcome(outcomes []outcome) error {
	first := slices.MinFunc(append([]outcome{{index: math.MaxInt}}, failed(outcomes)...), func(a, b outcome) int { return cmp.Compare(a.index, b.index) })
	return first.err
}

func failed(outcomes []outcome) []outcome {
	return slices.Collect(func(yield func(outcome) bool) {
		for _, o := range outcomes {
			if o.err != nil && !yield(o) {
				return
			}
		}
	})
}

func atLeastOne(n int) int {
	return max(n, 1)
}

func Backoff(failures int) time.Duration {
	if failures < 1 {
		return 0
	}
	return retry.Delay(retry.Curve{First: time.Second, Most: time.Minute}, failures)
}
