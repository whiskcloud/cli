//purity:shell

package doctor

import (
	"slices"
	"strings"

	"github.com/samber/lo"
	"mvdan.cc/sh/v3/syntax"
)

func shellCommandsAt(text string, env map[string]string, offset, depth int) []shellCommand {
	bash := syntax.NewParser(syntax.Variant(syntax.LangBash))
	file, err := bash.Parse(strings.NewReader(text), "")
	if err != nil {
		return wholeCommand(text, offset)
	}
	return slices.Collect(func(yield func(shellCommand) bool) {
		syntax.Walk(file, func(n syntax.Node) bool {
			call, ok := commandCall(n)
			if !ok {
				return true
			}
			words := lo.Map(call.Args, func(w *syntax.Word, _ int) string { return wordText(w, env) })
			step := stepOfCall(words, int(call.Args[0].Pos().Line()), offset, depth)
			switch step.kind {
			case printsOnly:
				return false
			case runsScript:
				for _, c := range shellCommandsAt(step.script, env, step.offset, step.depth) {
					yield(c)
				}
				return false
			case runsItself:
				yield(step.command)
			}
			return true
		})
	})
}

func wordText(w *syntax.Word, env map[string]string) string {
	return partsText(w.Parts, env)
}

func partsText(ps []syntax.WordPart, env map[string]string) string {
	return strings.Join(lo.Map(ps, func(p syntax.WordPart, _ int) string { return partText(p, env) }), "")
}

func partText(p syntax.WordPart, env map[string]string) string {
	if text, ok := plainText(p, env); ok {
		return text
	}
	if quoted, ok := p.(*syntax.DblQuoted); ok {
		return partsText(quoted.Parts, env)
	}
	return printed(p)
}

func shellCommands(text string, env map[string]string) []shellCommand {
	return shellCommandsAt(text, env, 0, 0)
}

func printed(n syntax.Node) string {
	var b strings.Builder
	if syntax.NewPrinter().Print(&b, n) != nil {
		return ""
	}
	return b.String()
}
