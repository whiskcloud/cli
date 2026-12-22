package appmatch

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/whisk-run/contract/over"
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
	kept := over.Keep(fields, func(w string) bool { return !fillerWords[w] })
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
	scored := over.Map(apps, func(a App) Match { return Match{App: a, Score: Score(query, a)} })
	found := over.Keep(scored, func(m Match) bool { return m.Score > 0 })
	return append([]Match{}, slices.SortedStableFunc(slices.Values(found), func(x, y Match) int {
		return cmp.Or(cmp.Compare(y.Score, x.Score), cmp.Compare(x.App.Org, y.App.Org), cmp.Compare(x.App.Slug, y.App.Slug))
	})...)
}

func distance(a, b string) int {
	y := []rune(b)
	last := over.Fold([]rune(a), upTo(len(y)), func(row []int, r rune) []int { return nextRow(row, r, y) })
	return last[len(y)]
}

func upTo(n int) []int {
	return over.MapAt(make([]int, n+1), func(j, _ int) int { return j })
}

func nextRow(prev []int, r rune, y []rune) []int {
	return over.Scan(y, prev[0]+1, func(j, left int, c rune) int {
		return min(prev[j+1]+1, left+1, prev[j]+cost(r, c))
	})
}

func cost(a, b rune) int {
	if a == b {
		return 0
	}
	return 1
}
