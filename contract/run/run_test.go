package run

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type reports struct {
	mu   sync.Mutex
	errs map[string][]error
}

func capture(t *testing.T) *reports {
	r := &reports{errs: map[string][]error{}}
	SetReporter(func(name string, err error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.errs[name] = append(r.errs[name], err)
	})
	t.Cleanup(func() { SetReporter(nil) })
	return r
}

func (r *reports) of(name string) []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]error(nil), r.errs[name]...)
}

func TestSafelyTurnsAPanicIntoAnError(t *testing.T) {
	err := Safely(context.Background(), func(context.Context) error { panic("boom") })
	var p Panic
	if !errors.As(err, &p) || p.Value != "boom" || !strings.Contains(p.Stack, "run_test.go") {
		t.Fatalf("Safely = %v", err)
	}
}

func TestBackoff(t *testing.T) {
	for _, tc := range []struct {
		failures int
		want     time.Duration
	}{{0, 0}, {1, time.Second}, {2, 2 * time.Second}, {6, 32 * time.Second}, {7, time.Minute}, {50, time.Minute}} {
		if got := Backoff(tc.failures); got != tc.want {
			t.Errorf("Backoff(%d) = %v, want %v", tc.failures, got, tc.want)
		}
	}
}

func TestGoRestartsAFailedLoopUntilItIsDone(t *testing.T) {
	r := capture(t)
	var waits []time.Duration
	instant := func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	runs := 0
	loop(context.Background(), "worker", func(context.Context) error {
		runs++
		switch runs {
		case 1:
			panic("crash")
		case 2:
			return errors.New("lost the connection")
		}
		return nil
	}, instant)
	if runs != 3 || len(r.of("worker")) != 2 {
		t.Fatalf("runs %d, reported %v", runs, r.of("worker"))
	}
	if len(waits) != 2 || waits[0] != time.Second || waits[1] != 2*time.Second {
		t.Fatalf("waited %v", waits)
	}
}

func TestRetryOnlyWhatIsMarked(t *testing.T) {
	ctx := NoWaits(context.Background())
	calls := 0
	err := Retry(ctx, 3, func(context.Context) error {
		calls++
		return errors.New("not safe to repeat")
	})
	if err == nil || calls != 1 {
		t.Fatalf("an unmarked failure was retried: %d calls", calls)
	}
	calls = 0
	err = Retry(ctx, 2, func(context.Context) error {
		calls++
		return Retryable(errors.New("503"))
	})
	if !IsRetryable(err) || calls != 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	calls = 0
	if err := Retry(ctx, 3, func(context.Context) error {
		calls++
		if calls == 1 {
			return Retryable(errors.New("reset"))
		}
		return nil
	}); err != nil || calls != 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
}
