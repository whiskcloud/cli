package states

import (
	"strings"

	"github.com/whisk-run/contract/over"
)

func TLA(m Machine, source, test string) string {
	pairs := over.Map(m.Pairs(), func(p [2]string) string { return `<<"` + p[0] + `", "` + p[1] + `">>` })
	return "---- MODULE " + m.Name + "Moves ----\n" +
		"\\* The " + m.Name + " state machine as " + source + " names it. Written by its\n" +
		"\\* test (UPDATE_GOLDEN=1 go test " + test + "); never edited by hand.\n" +
		"States == " + tlaSet(m.States()) + "\n" +
		"Starts == " + tlaSet(m.Starts) + "\n" +
		"Moves == {\n  " + strings.Join(pairs, ",\n  ") + "\n}\n" +
		"\\* None is a record not made yet.\n" +
		"None == \"none\"\n" +
		"\\* A step of a model leaves s where it was, starts a record or makes one of the moves.\n" +
		"Step(s, t) == s = t \\/ (s = None /\\ t \\in Starts) \\/ <<s, t>> \\in Moves\n" +
		"====\n"
}

func tlaSet(xs []string) string {
	return "{" + strings.Join(over.Map(xs, func(x string) string { return `"` + x + `"` }), ", ") + "}"
}
