package doctor

import (
	"strings"

	"github.com/whisk-run/contract/over"

	"github.com/whisk-run/cli/internal/stack"
)

func blankComments(lang stack.Lang, content []byte) []byte {
	src := string(content)
	return []byte(strings.Join(over.Unfold(0, func(i int) (string, int, bool) {
		if i >= len(src) {
			return "", i, false
		}
		piece, end := pieceAt(lang, src, i)
		return piece, end, true
	}), ""))
}

func stripComments(lang stack.Lang, content []byte) []byte { return blankComments(lang, content) }

func pieceAt(lang stack.Lang, src string, i int) (string, int) {
	c, py := src[i], lang == stack.PY
	switch {
	case py && c == '#':
		return blanked(src, i, skipTo(src, i, "\n"))
	case !py && strings.HasPrefix(src[i:], "//"):
		return blanked(src, i, skipTo(src, i, "\n"))
	case !py && strings.HasPrefix(src[i:], "/*"):
		return blanked(src, i, skipTo(src, i+2, "*/"))
	case py && (strings.HasPrefix(src[i:], `"""`) || strings.HasPrefix(src[i:], "'''")):
		return kept(src, i, stringEnd(src, i, src[i:i+3], true))
	case c == '"' || c == '\'':
		return kept(src, i, stringEnd(src, i, src[i:i+1], true))
	case !py && c == '`':
		return kept(src, i, stringEnd(src, i, "`", lang != stack.GO))
	case lang == stack.JS && c == '/' && regexCanStart(src[:i]):
		return kept(src, i, regexEnd(src, i))
	}
	return kept(src, i, over.First(i+1, len(src), func(j int) bool { return strings.IndexByte("#/\"'`", src[j]) >= 0 }))
}

func kept(src string, from, to int) (string, int) { return src[from:to], to }

func blanked(src string, from, to int) (string, int) {
	return strings.Repeat("\n", strings.Count(src[from:to], "\n")), to
}

func skipTo(src string, i int, end string) int {
	j := strings.Index(src[i:], end)
	switch {
	case j < 0:
		return len(src)
	case end == "\n":
		return i + j
	}
	return i + j + len(end)
}

type cursor struct {
	at          int
	class, done bool
}

func scanning(src string) func(cursor) bool {
	return func(c cursor) bool { return !c.done && c.at < len(src) }
}

func stringEnd(src string, i int, q string, escapes bool) int {
	multiline := len(q) == 3 || q == "`"
	return over.While(cursor{at: i + len(q)}, scanning(src), func(c cursor) cursor {
		j := c.at
		switch {
		case escapes && src[j] == '\\' && j+1 < len(src):
			return cursor{at: j + 2}
		case strings.HasPrefix(src[j:], q):
			return cursor{at: j + len(q), done: true}
		case src[j] == '\n' && !multiline:
			return cursor{at: j, done: true}
		}
		return cursor{at: j + 1}
	}).at
}

func regexCanStart(before string) bool {
	t := strings.TrimRight(before, " \t")
	if t == "" || strings.HasSuffix(t, "\n") {
		return true
	}
	if strings.ContainsRune("(,=:[!&|?{};+-*%<>~^", rune(t[len(t)-1])) {
		return true
	}
	for _, kw := range []string{"return", "typeof", "case", "in", "of", "yield", "await", "void", "delete"} {
		if strings.HasSuffix(t, kw) && (len(t) == len(kw) || !isIdent(t[len(t)-len(kw)-1])) {
			return true
		}
	}
	return false
}

func isIdent(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func regexEnd(src string, i int) int {
	return over.While(cursor{at: i + 1}, func(c cursor) bool { return scanning(src)(c) && src[c.at] != '\n' }, func(c cursor) cursor {
		j := c.at
		switch b := src[j]; {
		case b == '\\' && j+1 < len(src):
			return cursor{at: j + 2, class: c.class}
		case b == '[':
			return cursor{at: j + 1, class: true}
		case b == ']':
			return cursor{at: j + 1}
		case b == '/' && !c.class:
			return cursor{at: over.First(j+1, len(src), func(k int) bool { return !isIdent(src[k]) }), done: true}
		}
		return cursor{at: j + 1, class: c.class}
	}).at
}
