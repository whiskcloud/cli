package routes

import (
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

func CoversAll(patterns []string) bool {
	open := over.Keep(patterns, func(p string) bool { return allWildcards(segments(p)) })
	if len(open) == 0 {
		return false
	}
	deepest := slices.Max(over.Map(open, func(p string) int { return len(segments(p)) }))
	for depth := range deepest + 2 {
		if !MatchAny(open, "/"+strings.Repeat("x/", depth)) {
			return false
		}
	}
	return true
}

func allWildcards(segs []string) bool {
	for _, s := range segs {
		if strings.Trim(s, "*") != "" {
			return false
		}
	}
	return true
}
