package connect

import (
	"slices"
	"strings"
)

func Destinations(c Connection) []string {
	all := slices.Sorted(slices.Values(slices.Concat([]string{destinationOf(c.URL)}, tokenDestinations(c.Auth.Token), signInDestinations(c.Auth.SignIn))))
	return slices.Collect(func(yield func(string) bool) {
		for i, p := range all {
			if p != "" && (i == 0 || all[i-1] != p) && !yield(p) {
				return
			}
		}
	})
}

func tokenDestinations(t *TokenStep) []string {
	if t == nil {
		return nil
	}
	return []string{destinationOf(t.URL)}
}

func signInDestinations(s *SignIn) []string {
	if s == nil {
		return nil
	}
	return []string{destinationOf(s.Token)}
}

func destinationOf(raw string) string {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return ""
	}
	host := destinationUpTo(rest, "/?#")
	return strings.ToLower(host[strings.LastIndex(host, "@")+1:])
}

func destinationUpTo(s, chars string) string {
	if i := strings.IndexAny(s, chars); i >= 0 {
		return s[:i]
	}
	return s
}
