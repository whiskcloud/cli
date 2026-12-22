package custom

import (
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type sqlCursor struct {
	t []sqlToken
	i int
}

func (c sqlCursor) at(i int) sqlCursor { return sqlCursor{t: c.t, i: i} }

func (c sqlCursor) line() int { return c.lineOr(0) }

func (c sqlCursor) lineOr(line int) int {
	if c.i < len(c.t) {
		return c.t[c.i].line
	}
	if len(c.t) > 0 {
		return c.t[len(c.t)-1].line
	}
	return line
}

func (c sqlCursor) words(ws ...string) (sqlCursor, bool) {
	if c.i+len(ws) > len(c.t) {
		return c, false
	}
	for k, w := range ws {
		if tok := c.t[c.i+k]; tok.kind != 'w' || tok.text != w {
			return c, false
		}
	}
	return c.at(c.i + len(ws)), true
}

func (c sqlCursor) past(ws ...string) sqlCursor {
	after, _ := c.words(ws...)
	return after
}

func (c sqlCursor) anyWord(ws ...string) (sqlCursor, bool) {
	for _, w := range ws {
		if after, ok := c.words(w); ok {
			return after, true
		}
	}
	return c, false
}

func (c sqlCursor) punct(p string) (sqlCursor, bool) {
	if c.i < len(c.t) && c.t[c.i].kind == 'p' && c.t[c.i].text == p {
		return c.at(c.i + 1), true
	}
	return c, false
}

func (c sqlCursor) pastPunct(p string) sqlCursor {
	after, _ := c.punct(p)
	return after
}

func (c sqlCursor) ident() (string, sqlCursor, bool) {
	if c.i < len(c.t) && (c.t[c.i].kind == 'w' || c.t[c.i].kind == 'q') {
		return c.t[c.i].text, c.at(c.i + 1), true
	}
	return "", c, false
}

func (c sqlCursor) str() (string, sqlCursor, bool) {
	if c.i < len(c.t) && c.t[c.i].kind == 's' {
		return c.t[c.i].text, c.at(c.i + 1), true
	}
	return "", c, false
}

type namePart struct {
	text  string
	after sqlCursor
	ok    bool
}

func (c sqlCursor) name() (string, sqlCursor, bool) {
	first, start, found := c.ident()
	if !found {
		return "", c, false
	}
	rest := over.Unfold(start, dotted)
	if slices.ContainsFunc(rest, func(p namePart) bool { return !p.ok }) {
		return "", start, false
	}
	parts := slices.Concat([]string{first}, over.Map(rest, func(p namePart) string { return p.text }))
	end := lastAfter(rest, start)
	if len(parts) > 1 && parts[0] == "public" {
		return strings.Join(parts[1:], "."), end, true
	}
	return strings.Join(parts, "."), end, true
}

func dotted(c sqlCursor) (namePart, sqlCursor, bool) {
	dot, more := c.punct(".")
	if !more {
		return namePart{}, c, false
	}
	text, after, named := dot.ident()
	if !named {
		return namePart{}, c.at(len(c.t)), true
	}
	return namePart{text, after, true}, after, true
}

func lastAfter(parts []namePart, otherwise sqlCursor) sqlCursor {
	if len(parts) == 0 {
		return otherwise
	}
	return parts[len(parts)-1].after
}

func (c sqlCursor) skipParens() sqlCursor {
	inside, ok := c.punct("(")
	if !ok {
		return c
	}
	closed := over.While(nesting{at: inside.i, depth: 1},
		func(n nesting) bool { return n.at < len(c.t) && n.depth > 0 },
		func(n nesting) nesting { return nesting{n.at + 1, n.depth + parenStep(c.t[n.at])} })
	return c.at(closed.at)
}

func parenStep(tok sqlToken) int {
	switch {
	case tok.kind == 'p' && tok.text == "(":
		return 1
	case tok.kind == 'p' && tok.text == ")":
		return -1
	}
	return 0
}

func (c sqlCursor) actions() []sqlCursor {
	rest := c.t[c.i:]
	depths := over.Scan(rest, 0, func(_ int, depth int, tok sqlToken) int { return depth + parenStep(tok) })
	commas := over.Keep(over.MapAt(rest, func(i int, _ sqlToken) int { return i }), func(i int) bool {
		return rest[i].kind == 'p' && rest[i].text == "," && depths[i] == 0
	})
	return over.Map(cutAt(rest, commas), func(action []sqlToken) sqlCursor { return sqlCursor{t: action} })
}
