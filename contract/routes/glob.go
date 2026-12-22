package routes

import (
	"strings"

	"github.com/whisk-run/contract/over"
)

func Match(pattern, path string) bool {
	return matchSegments(segments(pattern), segments(path))
}

func MatchAny(patterns []string, path string) bool {
	for _, p := range patterns {
		if Match(p, path) {
			return true
		}
	}
	return false
}

func segments(p string) []string {
	trimmed := strings.TrimSuffix(p, "/")
	if trimmed == "" {
		return []string{}
	}
	return strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
}

func matchSegments(pat, path []string) bool {
	return matchEnds(pat, path)[len(path)]
}

func matchEnds(pat, path []string) []bool {
	if len(pat) == 0 {
		return over.MapAt(make([]bool, len(path)+1), func(j int, _ bool) bool { return j == 0 })
	}
	last := pat[len(pat)-1]
	before := matchEnds(pat[:len(pat)-1], path)
	return over.Scan(path, last == "**" && before[0], func(j int, reached bool, seg string) bool {
		if last == "**" {
			return reached || before[j+1]
		}
		return before[j] && matchSegment(last, seg)
	})
}

func matchSegment(pat, s string) bool {
	if !strings.Contains(pat, "*") {
		return pat == s
	}
	parts := strings.Split(pat, "*")
	rest, ok := strings.CutPrefix(s, parts[0])
	return ok && matchParts(parts[1:], rest)
}

func matchParts(parts []string, s string) bool {
	if len(parts) == 1 {
		return strings.HasSuffix(s, parts[0])
	}
	_, rest, ok := strings.Cut(s, parts[0])
	return ok && matchParts(parts[1:], rest)
}
