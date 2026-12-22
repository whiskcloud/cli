package doctor

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"github.com/whisk-run/contract/over"
)

type shellCommand struct {
	Text string
	Line int
}

var printers = map[string]bool{"echo": true, "printf": true, ":": true, "true": true, "false": true}

var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "ash": true, "zsh": true}

func shellCommands(text string, env map[string]string) []shellCommand {
	return shellCommandsAt(text, env, 0, 0)
}

type callKind int

const (
	runsItself callKind = iota
	printsOnly
	runsScript
)

type callStep struct {
	kind    callKind
	command shellCommand
	script  string
	offset  int
	depth   int
}

func commandCall(n syntax.Node) (*syntax.CallExpr, bool) {
	call, ok := n.(*syntax.CallExpr)
	if !ok || len(call.Args) == 0 {
		return nil, false
	}
	return call, true
}

func stepOfCall(words []string, at, offset, depth int) callStep {
	line := offset + at
	name := words[0][strings.LastIndex(words[0], "/")+1:]
	if printers[name] {
		return callStep{kind: printsOnly}
	}
	if script, nested := scriptOf(name, words); nested && depth < 3 {
		return callStep{kind: runsScript, script: script, offset: line - 1, depth: depth + 1}
	}
	return callStep{kind: runsItself, command: shellCommand{Text: strings.Join(words, " "), Line: line}}
}

func plainText(p syntax.WordPart, env map[string]string) (string, bool) {
	switch x := p.(type) {
	case *syntax.Lit:
		return unescaped(x.Value), true
	case *syntax.SglQuoted:
		return x.Value, true
	case *syntax.ParamExp:
		return plainValue(x, env)
	}
	return "", false
}

func plainValue(x *syntax.ParamExp, env map[string]string) (string, bool) {
	v, ok := env[x.Param.Value]
	return v, ok && x.Exp == nil && x.Repl == nil && x.Slice == nil && !x.Length && !x.Excl
}

func wholeCommand(text string, offset int) []shellCommand {
	if t := strings.Join(strings.Fields(text), " "); t != "" {
		return []shellCommand{{Text: t, Line: offset + 1}}
	}
	return nil
}

func scriptOf(name string, words []string) (string, bool) {
	if !shells[name] {
		return "", false
	}
	i := over.First(1, len(words)-1, func(i int) bool { return takesScript(words[i]) })
	if i >= len(words)-1 {
		return "", false
	}
	return words[i+1], true
}

func takesScript(word string) bool {
	return word == "-c" || (strings.HasPrefix(word, "-") && strings.HasSuffix(word, "c") && !strings.HasPrefix(word, "--"))
}

func unescaped(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	return strings.Join(over.Unfold(0, func(i int) (string, int, bool) {
		if i >= len(s) {
			return "", i, false
		}
		piece, end := unescapedAt(s, i)
		return piece, end, true
	}), "")
}

func unescapedAt(s string, i int) (string, int) {
	if s[i] != '\\' || i+1 >= len(s) {
		end := over.First(i+1, len(s), func(j int) bool { return s[j] == '\\' })
		return s[i:end], end
	}
	if s[i+1] == '\n' {
		return "", i + 2
	}
	return s[i+1 : i+2], i + 2
}

func printed(n syntax.Node) string {
	var b strings.Builder
	if syntax.NewPrinter().Print(&b, n) != nil {
		return ""
	}
	return b.String()
}
