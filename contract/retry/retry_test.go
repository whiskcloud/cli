package retry

import (
	"testing"
	"time"
)

func TestDelay(t *testing.T) {
	c := Curve{First: 5 * time.Second, Most: time.Minute}
	for attempt, want := range map[int]time.Duration{-1: 5 * time.Second, 0: 5 * time.Second, 1: 5 * time.Second, 2: 10 * time.Second, 4: 40 * time.Second, 5: time.Minute, 1000: time.Minute} {
		if got := Delay(c, attempt); got != want {
			t.Errorf("Delay(%d) = %v, want %v", attempt, got, want)
		}
	}
}

func TestSpread(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		key  string
	}{
		{"a minute", time.Minute, "job-1"},
		{"another key", time.Minute, "job-2"},
		{"an hour", time.Hour, "job-1"},
		{"a nanosecond", time.Nanosecond, "job-1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Spread(c.d, c.key, 3)
			if got < c.d/2 || got > c.d || got != Spread(c.d, c.key, 3) {
				t.Fatalf("Spread(%v) = %v, want the same wait between half and all of it", c.d, got)
			}
		})
	}
	if Spread(time.Hour, "job-1", 3) == Spread(time.Hour, "job-2", 3) {
		t.Error("two keys wait the same, so they retry together")
	}
}

func TestStatuses(t *testing.T) {
	cases := []struct {
		status               int
		unreached, transient bool
	}{
		{200, false, false}, {400, false, false}, {404, false, false}, {429, true, true},
		{500, false, true}, {501, false, true}, {502, true, true}, {503, true, true}, {504, true, true},
	}
	for _, c := range cases {
		if Unreached(c.status) != c.unreached || Transient(c.status) != c.transient {
			t.Errorf("%d: Unreached %v Transient %v, want %v %v", c.status, Unreached(c.status), Transient(c.status), c.unreached, c.transient)
		}
	}
}
