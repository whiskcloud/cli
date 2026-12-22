package config

import (
	"testing"
	"time"
)

func TestALockGivesUpOnAHolderThatKeepsItNotOnAQueue(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at := func(d time.Duration) time.Time { return start.Add(d) }
	held := lockWaiting{Holder: at(0), Until: at(lockWait), Ever: at(lockEver)}
	for name, c := range map[string]struct {
		holder, now time.Time
		want        lockStep
		until       time.Time
	}{
		"the same holder, still in time": {at(0), at(4 * time.Second), lockAgain, held.Until},
		"the same holder, too long":      {at(0), at(6 * time.Second), lockGiveUp, held.Until},
		"another holder starts the wait": {at(5 * time.Second), at(6 * time.Second), lockAgain, at(6*time.Second + lockWait)},
		"nobody holds it now":            {time.Time{}, at(6 * time.Second), lockAgain, at(6*time.Second + lockWait)},
		"a holder that died":             {at(0), at(31 * time.Second), lockTakeOver, held.Until},
		"a queue that never reaches it":  {at(61 * time.Second), at(61 * time.Second), lockGiveUp, held.Until},
	} {
		next, step := held.next(c.holder, c.now)
		if step != c.want || !next.Until.Equal(c.until) {
			t.Errorf("%s: %s until %s, want %s until %s", name, step, next.Until, c.want, c.until)
		}
	}
}
