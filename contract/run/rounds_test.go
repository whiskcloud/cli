package run

import (
	"errors"
	"testing"
	"time"
)

func TestARoundKeepsItsLastSuccessThroughFailures(t *testing.T) {
	t0 := time.Unix(1_800_000_000, 0)
	ok := nextRound(Round{}, "sweep", time.Minute, time.Second, t0, nil)
	failed := nextRound(ok, "sweep", time.Minute, time.Second, t0.Add(time.Minute), errors.New("down"))
	again := nextRound(failed, "sweep", time.Minute, time.Second, t0.Add(2*time.Minute), errors.New("down"))
	if again.Failures != 2 || nextRound(again, "sweep", time.Minute, time.Second, t0.Add(3*time.Minute), nil).Failures != 0 {
		t.Errorf("failures count in a row and a success clears them: %+v", again)
	}
	if failed.Last != t0.Add(time.Minute) || failed.LastOK != t0 || failed.Every != time.Minute || failed.Failures != 1 {
		t.Errorf("after a failure: %+v", failed)
	}
	if never := nextRound(Round{}, "sweep", time.Minute, time.Second, t0, errors.New("down")); !never.LastOK.IsZero() {
		t.Errorf("a round that never succeeded has no success: %+v", never)
	}
}

func TestQuietErrorsAreKnownAsLogged(t *testing.T) {
	if Quiet(nil) != nil || !IsLogged(Quiet(errors.New("x"))) || IsLogged(errors.New("x")) {
		t.Error("Quiet marks an error as logged and leaves nil alone")
	}
}
