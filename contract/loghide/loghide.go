package loghide

import (
	"fmt"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type Rules struct {
	Fields   []string `json:"fields"`
	Patterns []string `json:"patterns"`
	Cards    bool     `json:"card_numbers"`
	Emails   bool     `json:"email_addresses"`
}

const (
	MaxFields       = 50
	MaxPatterns     = 20
	MaxNameLength   = 64
	MaxPattern      = 64
	MinPlaceholders = 4
)

func (r Rules) Empty() bool {
	return len(r.Fields) == 0 && len(r.Patterns) == 0 && !r.Cards && !r.Emails
}

type Problem struct {
	Entry   string
	Message string
	Fix     string
}

func (p *Problem) Error() string { return p.Message }

func Normalize(r Rules) (Rules, *Problem) {
	fields := listed(r.Fields, fieldName)
	if i := slices.IndexFunc(fields, func(f string) bool { return !ValidName(f) }); i >= 0 {
		return Rules{}, &Problem{fields[i], fmt.Sprintf("%q is not a field name.", fields[i]), fmt.Sprintf("Use up to %d letters, digits, dots, dashes and underscores, such as tax_number.", MaxNameLength)}
	}
	patterns := listed(r.Patterns, strings.TrimSpace)
	if i := slices.IndexFunc(patterns, func(p string) bool { return !ValidPattern(p) }); i >= 0 {
		return Rules{}, &Problem{patterns[i], fmt.Sprintf("%q is not a pattern.", patterns[i]), fmt.Sprintf("Use # for a digit and ? for a letter, with at least %d of them and up to %d characters, such as ###-##-####.", MinPlaceholders, MaxPattern)}
	}
	switch {
	case len(fields) > MaxFields:
		return Rules{}, &Problem{"", fmt.Sprintf("A business hides up to %d fields.", MaxFields), "Remove the fields you need least."}
	case len(patterns) > MaxPatterns:
		return Rules{}, &Problem{"", fmt.Sprintf("A business hides up to %d patterns.", MaxPatterns), "Remove the patterns you need least."}
	}
	return Rules{Fields: fields, Patterns: patterns, Cards: r.Cards, Emails: r.Emails}, nil
}

func fieldName(f string) string { return asciiLower(strings.TrimSpace(f)) }

func listed(entries []string, clean func(string) string) []string {
	kept := over.Keep(over.Map(entries, clean), func(e string) bool { return e != "" })
	return append([]string{}, over.Unique(kept)...)
}

func ValidName(name string) bool {
	if name == "" || len(name) > MaxNameLength {
		return false
	}
	return over.First(0, len(name), func(i int) bool { return !isNameByte(name[i]) }) == len(name)
}

func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || isDigit(c) || c == '_' || c == '-' || c == '.'
}

func ValidPattern(p string) bool {
	if len(p) > MaxPattern {
		return false
	}
	if over.First(0, len(p), func(i int) bool { return p[i] < 0x20 || p[i] >= 0x7f }) < len(p) {
		return false
	}
	return strings.Count(p, "#")+strings.Count(p, "?") >= MinPlaceholders
}

func Mask(name string) string { return "[HIDDEN:" + name + "]" }

var CardShapes = []string{"#### #### #### ####", "####-####-####-####", "#### ###### #####", "####-######-#####"}

func Hide(message string, r Rules) string {
	named := over.Fold(r.Fields, message, hideField)
	shaped := over.Fold(r.Patterns, named, func(m, p string) string { return hideShape(m, p, Mask("pattern"), nil) })
	return hideEmailsIf(r.Emails, hideCardsIf(r.Cards, shaped))
}

func hideCardsIf(on bool, m string) string {
	if !on {
		return m
	}
	return hideCardRuns(over.Fold(CardShapes, m, func(m, s string) string { return hideShape(m, s, Mask("card"), luhn) }))
}

func hideEmailsIf(on bool, m string) string {
	if !on {
		return m
	}
	return hideEmails(m)
}

type span struct{ from, to int }

func masked(m, mask string, spans []span) string {
	if len(spans) == 0 {
		return m
	}
	gaps := over.MapAt(spans, func(i int, s span) string {
		if i == 0 {
			return m[:s.from]
		}
		return m[spans[i-1].to:s.from]
	})
	return strings.Join(gaps, mask) + mask + m[spans[len(spans)-1].to:]
}

type occurrence struct {
	span
	hidden bool
}

func hideField(m, name string) string {
	lower := asciiLower(m)
	if !strings.Contains(lower, name) {
		return m
	}
	found := over.Unfold(0, func(i int) (occurrence, int, bool) {
		j := strings.Index(lower[i:], name)
		if j < 0 {
			return occurrence{}, i, false
		}
		value, resume, hidden := fieldValue(m, i+j, i+j+len(name))
		return occurrence{value, hidden}, resume, true
	})
	hidden := over.Keep(found, func(o occurrence) bool { return o.hidden })
	return masked(m, Mask(name), over.Map(hidden, func(o occurrence) span { return o.span }))
}

func fieldValue(m string, p, end int) (span, int, bool) {
	if p > 0 && isWord(m[p-1]) {
		return span{}, p + 1, false
	}
	sep := skipSpaces(m, pastQuote(m, end))
	if sep >= len(m) || (m[sep] != ':' && m[sep] != '=') {
		return span{}, p + 1, false
	}
	q := skipSpaces(m, sep+1)
	if isQuoteAt(m, q) {
		closing := closingQuote(m, q)
		return span{q + 1, closing}, min(closing+1, len(m)), true
	}
	k := over.First(q, len(m), func(k int) bool { return stopsBare(m[k]) })
	if k == q {
		return span{}, p + 1, false
	}
	return span{q, k}, k, true
}

func isQuoteAt(m string, i int) bool { return i < len(m) && (m[i] == '"' || m[i] == '\'') }

func pastQuote(m string, i int) int {
	if isQuoteAt(m, i) {
		return i + 1
	}
	return i
}

func closingQuote(m string, q int) int {
	return over.First(q+1, len(m), func(k int) bool { return m[k] == m[q] && !escaped(m, q+1, k) })
}

func escaped(m string, from, k int) bool {
	slashes := over.First(0, k-from, func(n int) bool { return m[k-1-n] != '\\' })
	return slashes%2 == 1
}

func skipSpaces(m string, i int) int {
	return over.First(i, len(m), func(i int) bool { return m[i] != ' ' && m[i] != '\t' })
}

func stopsBare(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ',', ';', '&', '{', '}', '[', ']', '(', ')', '"', '\'':
		return true
	}
	return false
}

func spansFrom(next func(int) (span, bool)) []span {
	first, found := next(0)
	if !found {
		return nil
	}
	return append([]span{first}, over.Unfold(first.to, func(i int) (span, int, bool) {
		s, ok := next(i)
		return s, s.to, ok
	})...)
}

func hideShape(m, shape, mask string, check func(string) bool) string {
	limit := len(m) - len(shape) + 1
	return masked(m, mask, spansFrom(func(i int) (span, bool) {
		p := over.First(i, limit, func(p int) bool { return standsAt(m, p, shape, check) })
		return span{p, p + len(shape)}, p < limit
	}))
}

func standsAt(m string, p int, shape string, check func(string) bool) bool {
	e := p + len(shape)
	return shapeAt(m, p, shape) && (p == 0 || !isAlnum(m[p-1])) && (e >= len(m) || !isAlnum(m[e])) && (check == nil || check(m[p:e]))
}

func shapeAt(m string, p int, shape string) bool {
	for k := range len(shape) {
		if !fits(m[p+k], shape[k]) {
			return false
		}
	}
	return true
}

func fits(c, s byte) bool {
	switch s {
	case '#':
		return isDigit(c)
	case '?':
		return isLetter(c)
	}
	return lowerByte(c) == lowerByte(s)
}

func hideCardRuns(m string) string {
	return masked(m, Mask("card"), spansFrom(func(i int) (span, bool) {
		p := over.First(i, len(m), func(p int) bool { return cardRunAt(m, p) })
		if p >= len(m) {
			return span{}, false
		}
		return span{p, digitsEnd(m, p)}, true
	}))
}

func digitsEnd(m string, p int) int {
	return over.First(p, len(m), func(e int) bool { return !isDigit(m[e]) })
}

func cardRunAt(m string, p int) bool {
	if !isDigit(m[p]) || (p > 0 && (isDigit(m[p-1]) || isLetter(m[p-1]))) {
		return false
	}
	e := digitsEnd(m, p)
	return e-p >= 13 && e-p <= 19 && (e == len(m) || !isLetter(m[e])) && luhn(m[p:e])
}

func luhn(s string) bool {
	digits := over.Keep([]byte(s), isDigit)
	worth := over.MapAt(digits, func(i int, c byte) int { return luhnWorth(int(c-'0'), (len(digits)-1-i)%2 == 1) })
	return over.Fold(worth, 0, func(sum, d int) int { return sum + d })%10 == 0
}

func luhnWorth(d int, double bool) int {
	switch {
	case !double:
		return d
	case d > 4:
		return d*2 - 9
	}
	return d * 2
}

func hideEmails(m string) string {
	return masked(m, Mask("email"), spansFrom(func(from int) (span, bool) {
		at := over.First(from, len(m), func(p int) bool {
			_, ok := emailAt(m, from, p)
			return ok
		})
		if at >= len(m) {
			return span{}, false
		}
		return emailAt(m, from, at)
	}))
}

func emailAt(m string, from, p int) (span, bool) {
	if m[p] != '@' {
		return span{}, false
	}
	l := p - over.First(0, p-from, func(n int) bool { return !isLocal(m[p-1-n]) })
	end := over.First(p+1, len(m), func(r int) bool { return !isAlnum(m[r]) && m[r] != '.' && m[r] != '-' })
	r := end - over.First(0, end-p-1, func(n int) bool { return m[end-1-n] != '.' })
	return span{l, r}, l != p && emailDomain(m[p+1:r])
}

func emailDomain(d string) bool {
	dot := strings.LastIndexByte(d, '.')
	if dot <= 0 || len(d)-dot-1 < 2 {
		return false
	}
	return over.First(dot+1, len(d), func(i int) bool { return !isLetter(d[i]) }) == len(d)
}

func isLocal(c byte) bool {
	return isAlnum(c) || c == '.' || c == '_' || c == '%' || c == '+' || c == '-'
}

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isAlnum(c byte) bool  { return isDigit(c) || isLetter(c) }
func isWord(c byte) bool   { return isAlnum(c) || c == '_' }

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func asciiLower(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' }) {
		return s
	}
	return string(over.Map([]byte(s), lowerByte))
}
