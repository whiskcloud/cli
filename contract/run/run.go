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

func failuresAfter(failures int, ran time.Duration) int {
	if ran >= healthy {
		return 1
	}
	return failures + 1
}
