package over

import (
	"maps"
	"slices"
)

func Map[T, U any](xs []T, f func(T) U) []U {
	return slices.AppendSeq(make([]U, 0, len(xs)), func(yield func(U) bool) {
		for _, x := range xs {
			if !yield(f(x)) {
				return
			}
		}
	})
}

func MapAt[T, U any](xs []T, f func(int, T) U) []U {
	return slices.AppendSeq(make([]U, 0, len(xs)), func(yield func(U) bool) {
		for i, x := range xs {
			if !yield(f(i, x)) {
				return
			}
		}
	})
}

func Keep[T any](xs []T, f func(T) bool) []T {
	return slices.Collect(func(yield func(T) bool) {
		for _, x := range xs {
			if f(x) && !yield(x) {
				return
			}
		}
	})
}

func Flat[T, U any](xs []T, f func(T) []U) []U {
	return slices.Concat(Map(xs, f)...)
}

func Set[T comparable](xs []T) map[T]bool {
	return Table(xs, func(x T) (T, bool) { return x, true })
}

func Table[T any, K comparable, V any](xs []T, f func(T) (K, V)) map[K]V {
	return maps.Collect(func(yield func(K, V) bool) {
		for _, x := range xs {
			if !yield(f(x)) {
				return
			}
		}
	})
}

func Fold[T, A any](xs []T, a A, f func(A, T) A) A {
	switch len(xs) {
	case 0:
		return a
	case 1:
		return f(a, xs[0])
	}
	half := len(xs) / 2
	return Fold(xs[half:], Fold(xs[:half], a, f), f)
}

const doublings = 62

func While[S any](s S, more func(S) bool, step func(S) S) S {
	return steps(doublings, s, more, step)
}

func steps[S any](k int, s S, more func(S) bool, step func(S) S) S {
	switch {
	case !more(s):
		return s
	case k == 0:
		return step(s)
	}
	return steps(k-1, steps(k-1, s, more, step), more, step)
}

func Scan[T, A any](xs []T, first A, f func(int, A, T) A) []A {
	return slices.AppendSeq(make([]A, 0, len(xs)+1), func(yield func(A) bool) {
		if yield(first) {
			scan(xs, 0, len(xs), carried[A]{first, true}, f, yield)
		}
	})
}

type carried[A any] struct {
	value A
	on    bool
}

func scan[T, A any](xs []T, from, to int, c carried[A], f func(int, A, T) A, yield func(A) bool) carried[A] {
	switch {
	case !c.on || from >= to:
		return c
	case to-from == 1:
		next := f(from, c.value, xs[from])
		return carried[A]{next, yield(next)}
	}
	half := from + (to-from)/2
	return scan(xs, half, to, scan(xs, from, half, c, f, yield), f, yield)
}

func KeepAt[T any](xs []T, f func(int, T) bool) []T {
	return slices.Collect(func(yield func(T) bool) {
		for i, x := range xs {
			if f(i, x) && !yield(x) {
				return
			}
		}
	})
}

func Unique[T comparable](xs []T) []T {
	first := maps.Collect(func(yield func(T, int) bool) {
		for i, x := range slices.Backward(xs) {
			if !yield(x, i) {
				return
			}
		}
	})
	return KeepAt(xs, func(i int, x T) bool { return first[x] == i })
}

func First(from, to int, is func(int) bool) int {
	for i := range max(to-from, 0) {
		if is(from + i) {
			return from + i
		}
	}
	return max(from, to)
}

func Unfold[S, T any](s S, next func(S) (T, S, bool)) []T {
	return slices.Collect(func(yield func(T) bool) {
		While(carried[S]{s, true}, isOn[S], func(c carried[S]) carried[S] {
			t, after, ok := next(c.value)
			return carried[S]{after, ok && yield(t)}
		})
	})
}

func isOn[S any](c carried[S]) bool { return c.on }
