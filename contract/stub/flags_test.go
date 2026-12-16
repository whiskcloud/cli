package stub

import (
	"slices"
	"testing"

	"github.com/whisk-run/contract/manifest"
)

func TestOnFlags(t *testing.T) {
	m, err := manifest.Parse([]byte("whisk: 1\nname: flag-app\nflags:\n  zeta: {kind: permission}\n  alpha: {kind: permission}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := onFlags(m, []string{"zeta", "undeclared", "alpha", "zeta"}); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Fatalf("onFlags = %v", got)
	}
	if got := onFlags(m, nil); got == nil || len(got) != 0 {
		t.Fatalf("onFlags(nil) = %#v, want empty", got)
	}
}
