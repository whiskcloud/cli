package output

import (
	"bytes"
	"io"
	"unicode/utf8"

	"github.com/whisk-run/contract/over"
)

func Terminal(w io.Writer) io.Writer { return terminal{w} }

type terminal struct{ w io.Writer }

func (t terminal) Write(p []byte) (int, error) {
	if _, err := t.w.Write(Clean(p)); err != nil {
		return 0, err
	}
	return len(p), nil
}

func Clean(p []byte) []byte {
	return append([]byte{}, bytes.Join(over.Unfold(0, func(at int) ([]byte, int, bool) {
		if at >= len(p) {
			return nil, at, false
		}
		kept, width := cleanStep(p[at:])
		return kept, at + width, true
	}), nil)...)
}

func plain(c byte) bool {
	return c == '\n' || c == '\t' || c >= 0x20 && c < 0x7f
}

func cleanStep(p []byte) ([]byte, int) {
	run := over.First(0, len(p), func(i int) bool { return !plain(p[i]) })
	switch c := p[0]; {
	case run > 0:
		return p[:run], run
	case c == 0x1b:
		n := sgrLength(p)
		return p[:n], max(n, 1)
	case c < utf8.RuneSelf:
		return nil, 1
	}
	r, size := utf8.DecodeRune(p)
	if r == utf8.RuneError || r >= 0x80 && r <= 0x9f {
		return nil, size
	}
	return p[:size], size
}

func sgrLength(p []byte) int {
	if len(p) < 3 || p[1] != '[' {
		return 0
	}
	limit := min(len(p), 32)
	end := over.First(2, limit, func(j int) bool { return p[j] != ';' && (p[j] < '0' || p[j] > '9') })
	if end < limit && p[end] == 'm' {
		return end + 1
	}
	return 0
}
