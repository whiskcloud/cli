package run

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReported(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		name       string
		err, cause error
		want       error
	}{
		{"no error", nil, nil, nil},
		{"failure", boom, nil, boom},
		{"failure after the deadline", boom, context.DeadlineExceeded, boom},
		{"failure after the caller left", boom, context.Canceled, nil},
		{"no error after the caller left", nil, context.Canceled, nil},
	} {
		if got := reported(tc.err, tc.cause); !errors.Is(got, tc.want) {
			t.Errorf("%s: reported = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSpawnReported(t *testing.T) {
	boom := errors.New("boom")
	crash := Panic{Value: "lost"}
	for _, tc := range []struct {
		name        string
		err, ctxErr error
		want        error
	}{
		{"no error", nil, nil, nil},
		{"crash", crash, nil, crash},
		{"failure", boom, nil, boom},
		{"failure once stopped", boom, context.Canceled, nil},
		{"panic once stopped", Panic{Value: "x"}, context.Canceled, Panic{Value: "x"}},
	} {
		if got := spawnReported(tc.err, tc.ctxErr); !errors.Is(got, tc.want) {
			t.Errorf("%s: spawnReported = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFirstOutcome(t *testing.T) {
	a, b := errors.New("a"), errors.New("b")
	for _, tc := range []struct {
		name     string
		outcomes []outcome
		want     error
	}{
		{"none", nil, nil},
		{"all fine", []outcome{{0, nil}, {1, nil}}, nil},
		{"one", []outcome{{0, nil}, {1, a}, {2, nil}}, a},
		{"lowest index wins however they arrive", []outcome{{2, b}, {1, a}, {0, nil}}, a},
	} {
		if got := firstOutcome(tc.outcomes); !errors.Is(got, tc.want) {
			t.Errorf("%s: firstOutcome = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestAtLeastOne(t *testing.T) {
	for _, tc := range []struct{ in, want int }{{-3, 1}, {0, 1}, {1, 1}, {4, 4}} {
		if got := atLeastOne(tc.in); got != tc.want {
			t.Errorf("atLeastOne(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestAtLeastSecond(t *testing.T) {
	for _, tc := range []struct{ in, want time.Duration }{
		{-time.Minute, time.Second}, {0, time.Second}, {time.Millisecond, time.Millisecond}, {time.Hour, time.Hour},
	} {
		if got := atLeastSecond(tc.in); got != tc.want {
			t.Errorf("atLeastSecond(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestWrittenOf(t *testing.T) {
	for _, c := range []struct {
		name string
		held int
		cut  bool
		fits int
		want bool
	}{
		{"room for all", 0, false, 4, false},
		{"exactly full", MaxOutput - 4, false, 4, false},
		{"room for some", MaxOutput - 1, false, 1, true},
		{"no room", MaxOutput, false, 0, true},
		{"cut before", 0, true, 4, true},
	} {
		if got := writtenOf([]byte("four"), c.held, c.cut); len(got.fits) != c.fits || got.cut != c.want {
			t.Errorf("%s: writtenOf = %q, %v", c.name, got.fits, got.cut)
		}
	}
}
