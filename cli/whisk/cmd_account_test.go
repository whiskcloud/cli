package whisk

import (
	"testing"
	"time"
)

func TestExportFileName(t *testing.T) {
	cases := []struct {
		in   time.Time
		want string
	}{
		{time.Date(2026, 10, 7, 1, 2, 3, 0, time.UTC), "whisk-account-2026-10-07.json"},
		{time.Date(2026, 10, 7, 1, 2, 3, 0, time.FixedZone("NZDT", 13*3600)), "whisk-account-2026-10-06.json"},
		{time.Time{}, "whisk-account-export.json"},
	}
	for _, c := range cases {
		if got := exportFileName(c.in); got != c.want {
			t.Errorf("%v: %q, want %q", c.in, got, c.want)
		}
	}
}
