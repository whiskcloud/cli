package states

import (
	"strings"
)

func TLA(m Machine, source, test string) string {
	set := func(xs []string) string {
		q := make([]string, len(xs))
		for i, x := range xs {
			q[i] = `"` + x + `"`
		}
		return "{" + strings.Join(q, ", ") + "}"
	}
	pairs := make([]string, 0, len(m.Moves))
	for _, p := range m.Pairs() {
		pairs = append(pairs, `<<"`+p[0]+`", "`+p[1]+`">>`)
	}
	var b strings.Builder
	b.WriteString("---- MODULE " + m.Name + "Moves ----\n")
	b.WriteString("\\* The " + m.Name + " state machine as " + source + " names it. Written by its\n")
	b.WriteString("\\* test (UPDATE_GOLDEN=1 go test " + test + "); never edited by hand.\n")
	b.WriteString("States == " + set(m.States()) + "\n")
	b.WriteString("Starts == " + set(m.Starts) + "\n")
	b.WriteString("Moves == {\n  " + strings.Join(pairs, ",\n  ") + "\n}\n")
	b.WriteString("\\* None is a record not made yet.\n")
	b.WriteString("None == \"none\"\n")
	b.WriteString("\\* A step of a model leaves s where it was, starts a record or makes one of the moves.\n")
	b.WriteString("Step(s, t) == s = t \\/ (s = None /\\ t \\in Starts) \\/ <<s, t>> \\in Moves\n")
	b.WriteString("====\n")
	return b.String()
}
