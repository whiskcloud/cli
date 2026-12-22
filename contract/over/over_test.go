package over

import (
	"slices"
	"testing"

	"pgregory.net/rapid"
)

func TestLoops(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		xs := rapid.SliceOf(rapid.IntRange(0, 9)).Draw(t, "xs")
		joined := Fold(xs, []int{}, func(a []int, x int) []int { return append(slices.Clip(a), x) })
		if !slices.Equal(joined, xs) {
			t.Fatalf("Fold visited %v of %v", joined, xs)
		}
		sums := Scan(xs, 0, func(_, sum, x int) int { return sum + x })
		if want := Fold(xs, 0, func(a, x int) int { return a + x }); len(sums) != len(xs)+1 || sums[len(xs)] != want {
			t.Fatalf("Scan of %v is %v", xs, sums)
		}
		unique := Unique(xs)
		if len(unique) != len(Set(xs)) || slices.ContainsFunc(xs, func(x int) bool { return !slices.Contains(unique, x) }) {
			t.Fatalf("Unique of %v is %v", xs, unique)
		}
		if got, want := First(0, len(xs), func(i int) bool { return xs[i] == 3 }), slices.Index(xs, 3); got != want && (want != -1 || got != len(xs)) {
			t.Fatalf("First 3 in %v is %d", xs, got)
		}
		n := rapid.IntRange(0, 100_000).Draw(t, "n")
		if got := While(0, func(i int) bool { return i < n }, func(i int) int { return i + 1 }); got != n {
			t.Fatalf("While to %d stopped at %d", n, got)
		}
		m := n % 1000
		counted := Unfold(0, func(i int) (int, int, bool) { return i, i + 1, i < m })
		if len(counted) != m {
			t.Fatalf("Unfold to %d gave %d", m, len(counted))
		}
	})
}
