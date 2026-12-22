package config

import (
	"time"
)

func renewed(stored Credential, held bool, token string, expires time.Time) (Credential, bool) {
	if !held || token == "" || stored.Token != token || !expires.After(stored.ExpiresAt) {
		return stored, false
	}
	stored.ExpiresAt = expires
	return stored, true
}

type updater interface {
	update(profile string, change func(Credential, bool) (Credential, bool)) (bool, error)
}

var (
	lockWait  = 5 * time.Second
	lockStale = 30 * time.Second
)

type lockStep int

const (
	lockWaitOn lockStep = iota
	lockBreak
	lockGiveUp
)

func lockStepAt(modified time.Time, held bool, now, deadline time.Time) lockStep {
	switch {
	case held && now.Sub(modified) > lockStale:
		return lockBreak
	case now.After(deadline):
		return lockGiveUp
	}
	return lockWaitOn
}

func Renew(s Store, profile, token string, expires time.Time) (bool, error) {
	change := func(c Credential, held bool) (Credential, bool) { return renewed(c, held, token, expires) }
	if u, ok := s.(updater); ok {
		return u.update(profile, change)
	}
	c, held, err := s.Get(profile)
	if err != nil {
		return false, err
	}
	next, ok := change(c, held)
	if !ok {
		return false, nil
	}
	return true, s.Set(profile, next)
}
