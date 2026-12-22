package supply

import (
	"slices"
	"strings"
)

func scannedLines(text string, limit int) []string {
	all := strings.Split(text, "\n")
	if all[len(all)-1] == "" {
		return trimmedCR(withinLimit(all[:len(all)-1], limit))
	}
	return trimmedCR(withinLimit(all, limit))
}

func withinLimit(lines []string, limit int) []string {
	if long := slices.IndexFunc(lines, func(l string) bool { return len(l) >= limit }); long >= 0 {
		return lines[:long]
	}
	return lines
}

func trimmedCR(lines []string) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, l := range lines {
			if !yield(strings.TrimSuffix(l, "\r")) {
				return
			}
		}
	})
}
