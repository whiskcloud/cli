package config

import (
	"testing"
	"time"
)

func TestLockStep(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		age      time.Duration
		held     bool
		deadline time.Duration
		want     lockStep
	}{
		{"fresh lock in time", time.Second, true, time.Second, lockWaitOn},
		{"stale lock is broken even when late", lockStale + time.Second, true, -time.Second, lockBreak},
		{"exactly stale is not stale", lockStale, true, time.Second, lockWaitOn},
		{"lock gone is never stale", lockStale + time.Second, false, time.Second, lockWaitOn},
		{"late", time.Second, true, -time.Second, lockGiveUp},
	} {
		if got := lockStepAt(now.Add(-tc.age), tc.held, now, now.Add(tc.deadline)); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}
