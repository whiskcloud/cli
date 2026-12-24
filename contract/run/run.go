package run

import (
	"fmt"
	"sync/atomic"
	"time"
)

type Reporter func(name string, err error)

var reporter atomic.Pointer[Reporter]

type Panic struct {
	Value any
	Stack string
}

func (p Panic) Error() string { return fmt.Sprintf("panic: %v", p.Value) }

const healthy = time.Minute

func failuresAfter(failures int, ran time.Duration) int {
	if ran >= healthy {
		return 1
	}
	return failures + 1
}
