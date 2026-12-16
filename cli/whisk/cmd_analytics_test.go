package whisk

import "testing"

func TestVisitLength(t *testing.T) {
	for in, want := range map[int]string{0: "0s", 42: "42s", 120: "2m", 95: "1m 35s"} {
		if got := visitLength(in); got != want {
			t.Errorf("visitLength(%d) = %q, want %q", in, got, want)
		}
	}
}
