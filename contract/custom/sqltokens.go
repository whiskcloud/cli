package custom

import (
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type sqlToken struct {
	kind byte
	text string
	line int
}

type sqlPosition struct{ at, line int }

func sqlTokens(sql string) []sqlToken {
	all := over.Unfold(sqlPosition{line: 1}, func(p sqlPosition) (sqlToken, sqlPosition, bool) {
		if p.at >= len(sql) {
			return sqlToken{}, p, false
		}
		tok, n := sqlNext(sql[p.at:])
		next := sqlPosition{at: p.at + n, line: p.line + strings.Count(sql[p.at:p.at+n], "\n")}
		return sqlToken{kind: tok.kind, text: tok.text, line: p.line}, next, true
	})
	return over.Keep(all, func(t sqlToken) bool { return t.kind != 0 })
}

func sqlNext(s string) (sqlToken, int) {
	switch ch := s[0]; {
	case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\f' || ch == '\n':
		return sqlToken{}, 1
	case strings.HasPrefix(s, "--"):
		if end := strings.IndexByte(s, '\n'); end >= 0 {
			return sqlToken{}, end
		}
		return sqlToken{}, len(s)
	case strings.HasPrefix(s, "/*"):
		return sqlToken{}, blockComment(s)
	case ch == '\'':
		text, n := quoted(s, '\'', false)
		return sqlToken{kind: 's', text: text}, n
	case ch == '"':
		text, n := quoted(s, '"', false)
		return sqlToken{kind: 'q', text: text}, n
	case ch == '$' && dollarTag(s) != "":
		return dollarQuoted(s)
	case isWordStart(ch):
		return sqlWord(s)
	}
	return sqlToken{kind: 'p', text: s[:1]}, 1
}

type nesting struct{ at, depth int }

func blockComment(s string) int {
	open := over.While(nesting{at: 2, depth: 1},
		func(n nesting) bool { return n.depth != 0 && n.at < len(s) },
		func(n nesting) nesting {
			switch {
			case strings.HasPrefix(s[n.at:], "/*"):
				return nesting{n.at + 2, n.depth + 1}
			case strings.HasPrefix(s[n.at:], "*/"):
				return nesting{n.at + 2, n.depth - 1}
			}
			return nesting{n.at + 1, n.depth}
		})
	if open.depth == 0 {
		return open.at
	}
	return len(s)
}

func dollarQuoted(s string) (sqlToken, int) {
	tag := dollarTag(s)
	body := s[len(tag):]
	if end := strings.Index(body, tag); end >= 0 {
		return sqlToken{kind: 's', text: body[:end]}, len(tag) + end + len(tag)
	}
	return sqlToken{kind: 's', text: body}, len(s)
}

func sqlWord(s string) (sqlToken, int) {
	j := over.First(1, len(s), func(j int) bool { return !isWordPart(s[j]) })
	word := strings.ToLower(s[:j])
	if (word == "e" || word == "x" || word == "b" || word == "n") && strings.HasPrefix(s[j:], "'") {
		text, n := quoted(s[j:], '\'', word == "e")
		return sqlToken{kind: 's', text: text}, j + n
	}
	return sqlToken{kind: 'w', text: word}, j
}

type quotedPart struct {
	text string
	next int
}

func quoted(s string, q byte, backslash bool) (string, int) {
	parts := over.Unfold(1, func(i int) (quotedPart, int, bool) {
		p, ok := quotedAt(s, i, q, backslash)
		return p, p.next, ok
	})
	text := strings.Join(over.Map(parts, func(p quotedPart) string { return p.text }), "")
	end := quotedEnd(parts)
	if end < len(s) {
		return text, end + 1
	}
	return text, len(s)
}

func quotedEnd(parts []quotedPart) int {
	if len(parts) == 0 {
		return 1
	}
	return parts[len(parts)-1].next
}

func quotedAt(s string, i int, q byte, backslash bool) (quotedPart, bool) {
	switch {
	case i >= len(s):
		return quotedPart{}, false
	case backslash && s[i] == '\\' && i+1 < len(s):
		return quotedPart{s[i+1 : i+2], i + 2}, true
	case s[i] == q && i+1 < len(s) && s[i+1] == q:
		return quotedPart{s[i : i+1], i + 2}, true
	case s[i] == q:
		return quotedPart{}, false
	}
	return quotedPart{s[i : i+1], i + 1}, true
}

func dollarTag(s string) string {
	j := over.First(1, len(s), func(j int) bool {
		return s[j] == '$' || !isWordPart(s[j]) || j == 1 && s[j] >= '0' && s[j] <= '9'
	})
	if j < len(s) && s[j] == '$' {
		return s[:j+1]
	}
	return ""
}

func isWordStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isWordPart(c byte) bool { return isWordStart(c) || c >= '0' && c <= '9' || c == '$' }

func sqlStatements(t []sqlToken) [][]sqlToken {
	ends := over.Keep(over.MapAt(t, func(i int, _ sqlToken) int { return i }), func(i int) bool { return t[i].kind == 'p' && t[i].text == ";" })
	return over.Keep(cutAt(t, ends), func(st []sqlToken) bool { return len(st) > 0 })
}

func cutAt(t []sqlToken, separators []int) [][]sqlToken {
	return over.MapAt(slices.Concat(separators, []int{len(t)}), func(i int, end int) []sqlToken {
		if i == 0 {
			return t[:end]
		}
		return t[separators[i-1]+1 : end]
	})
}
