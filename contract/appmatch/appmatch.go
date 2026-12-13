package appmatch

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

type App struct {
	Org  string
	Slug string
	Name string
}

type Match struct {
	App   App
	Score int
}

const (
	Exact     = 100
	Contains  = 80
	AllWords  = 60
	Misspelt  = 40
	maxTypos  = 2
	minForTyp = 4
)

var fillerWords = map[string]bool{"the": true, "my": true, "our": true, "app": true, "apps": true, "tool": true, "site": true, "website": true, "on": true, "whisk": true}

func Words(s string) []string {
	fields := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	kept := []string{}
	for _, w := range fields {
		if !fillerWords[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		return fields
	}
	return kept
}

func Score(query string, a App) int {
	q := Words(query)
	if len(q) == 0 {
		return 0
	}
	joined := strings.Join(q, "")
	names := []string{strings.Join(Words(a.Slug), ""), strings.Join(Words(a.Name), "")}
	hay := strings.Join(slices.Concat(Words(a.Slug), Words(a.Name)), " ")
	switch {
	case slices.Contains(names, joined):
		return Exact
	case slices.ContainsFunc(names, func(n string) bool { return n != "" && (strings.Contains(n, joined) || strings.Contains(joined, n)) }):
		return Contains
	case !slices.ContainsFunc(q, func(w string) bool { return !strings.Contains(hay, w) }):
		return AllWords
	case len(joined) >= minForTyp && slices.ContainsFunc(names, func(n string) bool { return distance(n, joined) <= maxTypos }):
		return Misspelt
	}
	return 0
}

func Find(query string, apps []App) []Match {
	out := []Match{}
	for _, a := range apps {
		if s := Score(query, a); s > 0 {
			out = append(out, Match{App: a, Score: s})
		}
	}
	slices.SortStableFunc(out, func(x, y Match) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.App.Org, y.App.Org), cmp.Compare(x.App.Slug, y.App.Slug))
	})
	return out
}

func distance(a, b string) int {
	y := []rune(b)
	row := upTo(len(y))
	for i, r := range []rune(a) {
		row = nextRow(row, r, y, i+1)
	}
	return row[len(y)]
}

func upTo(n int) []int {
	out := make([]int, 0, n+1)
	for j := range n + 1 {
		out = append(out, j)
	}
	return out
}

func nextRow(prev []int, r rune, y []rune, i int) []int {
	row := make([]int, 0, len(prev))
	row = append(row, i)
	for j := 1; j <= len(y); j++ {
		row = append(row, min(prev[j]+1, row[j-1]+1, prev[j-1]+cost(r, y[j-1])))
	}
	return row
}

func cost(a, b rune) int {
	if a == b {
		return 0
	}
	return 1
}
