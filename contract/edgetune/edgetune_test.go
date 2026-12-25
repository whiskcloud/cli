package edgetune

import (
	"slices"
	"testing"
	"time"
)

func TestApply(t *testing.T) {
	t.Cleanup(func() { Apply(nil) })
	if got := DurationOf("edge.pass_lifetime"); got != 24*time.Hour {
		t.Fatalf("default %s", got)
	}
	refused := Apply(map[string]int64{"edge.pass_lifetime": int64(2 * time.Hour), "edge.trap_strikes": 0, "edge.nothing": 1})
	slices.Sort(refused)
	if !slices.Equal(refused, []string{"edge.nothing", "edge.trap_strikes"}) {
		t.Errorf("refused %v", refused)
	}
	if DurationOf("edge.pass_lifetime") != 2*time.Hour || Of("edge.trap_strikes") != 3 {
		t.Errorf("applied: %s %d", DurationOf("edge.pass_lifetime"), Of("edge.trap_strikes"))
	}
	Apply(map[string]int64{})
	if DurationOf("edge.pass_lifetime") != 24*time.Hour {
		t.Error("a value left out did not go back to its default")
	}
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		key  string
		v    int64
		want bool
	}{
		{"edge.trap_strikes", 1, true}, {"edge.trap_strikes", 20, true}, {"edge.trap_strikes", 0, false}, {"edge.trap_strikes", 21, false}, {"edge.nothing", 1, false},
	} {
		if got := allowed(c.key, c.v); got != c.want {
			t.Errorf("allowed(%q, %d) = %v", c.key, c.v, got)
		}
	}
}
