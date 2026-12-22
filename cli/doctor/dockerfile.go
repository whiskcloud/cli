package doctor

import (
	"slices"
	"strings"

	"github.com/moby/buildkit/frontend/dockerfile/parser"
	"github.com/samber/lo"

	"github.com/whisk-run/contract/over"
)

type instruction struct {
	Line    int
	Keyword string
	Text    string
	Flags   []string
	Args    []string
	Exec    bool
}

func instructionsIn(root *parser.Node) []instruction {
	return slices.Concat(lo.Map(root.Children, func(n *parser.Node, _ int) []instruction { return instructionOf(n) })...)
}

func instructionOf(n *parser.Node) []instruction {
	fields := strings.Fields(n.Original)
	if len(fields) == 0 {
		return nil
	}
	keyword := strings.ToUpper(n.Value)
	text := slices.Concat([]string{keyword}, fields[1:], lo.FlatMap(n.Heredocs, func(h parser.Heredoc, _ int) []string { return heredocFields(h.Content) }))
	return []instruction{{Line: n.StartLine, Keyword: keyword, Text: strings.Join(text, " "), Flags: n.Flags, Args: argsOf(n), Exec: n.Attributes["json"]}}
}

func argsOf(n *parser.Node) []string {
	return over.Unfold(n.Next, func(a *parser.Node) (string, *parser.Node, bool) {
		if a == nil {
			return "", nil, false
		}
		return a.Value, a.Next, true
	})
}

func heredocFields(content string) []string {
	return lo.FlatMap(strings.Split(content, "\n"), func(line string, _ int) []string {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			return nil
		}
		return []string{";", trimmed}
	})
}

func finalStage(ins []instruction) []instruction {
	for i, in := range slices.Backward(ins) {
		if in.Keyword == "FROM" {
			return ins[i:]
		}
	}
	return ins
}

func stageEnv(ins []instruction) map[string]string {
	return lo.SliceToMap(lo.FlatMap(ins, func(in instruction, _ int) [][]string { return envPairs(in) }), func(pair []string) (string, string) {
		return pair[0], unquoted(pair[1])
	})
}

func envPairs(in instruction) [][]string {
	if in.Keyword != "ENV" {
		return nil
	}
	return over.Keep(lo.Chunk(in.Args, 3), func(chunk []string) bool { return len(chunk) > 1 })
}

func unquoted(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func mountsSecret(dockerfile []instruction, name string) bool {
	return slices.ContainsFunc(dockerfile, func(in instruction) bool {
		return in.Keyword == "RUN" && slices.ContainsFunc(in.Flags, func(flag string) bool { return mountFlagFor(flag, name) })
	})
}

func mountFlagFor(flag, name string) bool {
	opts, ok := strings.CutPrefix(flag, "--mount=")
	if !ok {
		return false
	}
	pairs := strings.Split(opts, ",")
	secret := slices.Contains(pairs, "type=secret")
	named := slices.ContainsFunc(pairs, func(opt string) bool {
		k, v, _ := strings.Cut(opt, "=")
		return (k == "id" || k == "env") && v == name
	})
	return secret && named
}
