//purity:shell

package edgetune

import (
	"maps"
	"sync/atomic"
	"time"
)

var stored atomic.Pointer[map[string]int64]

func current() map[string]int64 {
	p := stored.Load()
	if p == nil {
		return nil
	}
	return *p
}

func Values() map[string]int64 { return maps.Collect(maps.All(current())) }

func (k Knob) Get() int64 { return k.in(current()) }

func Of(key string) int64 { return named(key).Get() }

func DurationOf(key string) time.Duration { return time.Duration(Of(key)) }
