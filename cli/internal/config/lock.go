package config

import "time"

const (
	lockWait  = 5 * time.Second
	lockStale = 30 * time.Second
	lockEver  = time.Minute
	lockPause = 20 * time.Millisecond
)

type lockWaiting struct {
	Holder, Until, Ever time.Time
}

type lockStep string

const (
	lockAgain    lockStep = "again"
	lockTakeOver lockStep = "take over"
	lockGiveUp   lockStep = "give up"
)

func waitForLock(now time.Time) lockWaiting {
	return lockWaiting{Until: now.Add(lockWait), Ever: now.Add(lockEver)}
}

func (w lockWaiting) next(holder, now time.Time) (lockWaiting, lockStep) {
	switch {
	case now.After(w.Ever):
		return w, lockGiveUp
	case !holder.IsZero() && now.Sub(holder) > lockStale:
		return w, lockTakeOver
	case !holder.Equal(w.Holder):
		return lockWaiting{Holder: holder, Until: now.Add(lockWait), Ever: w.Ever}, lockAgain
	case now.After(w.Until):
		return w, lockGiveUp
	}
	return w, lockAgain
}
