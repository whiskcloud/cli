package redirects

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

type Parsed struct {
	Rules []Rule
	Lines []int
}

type LineProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

func (p LineProblem) String() string { return fmt.Sprintf("line %d: %s", p.Line, p.Message) }

type fileLine struct {
	number int
	rule   Rule
	bad    string
}

func ParseFile(src []byte) (Parsed, []LineProblem) {
	if len(src) > MaxFileBytes {
		return Parsed{}, []LineProblem{{Line: 0, Message: fmt.Sprintf("the file is %d bytes; at most %d", len(src), MaxFileBytes)}}
	}
	lines := slices.Concat(over.MapAt(strings.Split(string(src), "\n"), readLine)...)
	good := over.Keep(lines, func(l fileLine) bool { return l.bad == "" })
	return Parsed{
		Rules: slices.Concat(over.Map(good, func(l fileLine) []Rule { return []Rule{l.rule} })...),
		Lines: slices.Concat(over.Map(good, func(l fileLine) []int { return []int{l.number} })...),
	}, slices.Concat(over.Map(lines, func(l fileLine) []LineProblem {
		if l.bad == "" {
			return nil
		}
		return []LineProblem{{Line: l.number, Message: l.bad}}
	})...)
}

func readLine(i int, text string) []fileLine {
	line := withoutMark(i, strings.TrimSpace(text))
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	r, msg := parseLine(strings.Fields(line))
	return []fileLine{{number: i + 1, rule: r, bad: msg}}
}

func withoutMark(i int, line string) string {
	if i == 0 {
		return strings.TrimPrefix(line, "\ufeff")
	}
	return line
}

type options struct {
	rule Rule
	bad  string
}

func parseLine(f []string) (Rule, string) {
	start := Rule{From: f[0]}
	switch {
	case len(f) > 1 && f[1] == "410":
		return parseOptions(Rule{From: f[0], Status: 410}, f[2:])
	case len(f) > 1:
		return parseOptions(Rule{From: f[0], To: f[1]}, f[2:])
	}
	return start, "a rule is from and to, such as /old-page /new-page, or from and 410"
}

func parseOptions(r Rule, words []string) (Rule, string) {
	read := over.Fold(words, options{rule: r}, readOption)
	return read.rule, read.bad
}

func readOption(o options, x string) options {
	r := o.rule
	switch {
	case o.bad != "":
		return o
	case strings.HasPrefix(x, "query="):
		return options{rule: Rule{From: r.From, To: r.To, Status: r.Status, Query: strings.TrimPrefix(x, "query=")}}
	case r.Status != 0:
		return options{rule: r, bad: "unexpected " + x + "; a rule is from, to, an optional status and an optional query=keep or query=drop"}
	}
	n, err := strconv.Atoi(x)
	if err != nil {
		return options{rule: r, bad: x + " is not a status or query=keep or query=drop"}
	}
	return options{rule: Rule{From: r.From, To: r.To, Status: n, Query: r.Query}}
}

func Format(rules []Rule) []byte { return []byte(strings.Join(over.Map(rules, formatRule), "")) }

func formatRule(r Rule) string {
	to := optional(r.To != "", " "+r.To)
	status := optional(r.Status != 0 && (r.Status != DefaultStatus || r.To == ""), " "+strconv.Itoa(r.Status))
	return r.From + to + status + optional(r.Query != "", " query="+r.Query) + "\n"
}

func optional(on bool, s string) string {
	if on {
		return s
	}
	return ""
}
