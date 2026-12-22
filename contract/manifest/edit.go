package manifest

import (
	"bytes"
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func keptAlwaysOn(out []byte, got, asked bool) ([]byte, error) {
	if got != asked {
		return nil, errors.New("whisk.yaml's always_on could not be changed in place")
	}
	return out, nil
}

func alwaysOnEdit(src []byte, doc yaml.Node, on bool) ([]byte, error) {
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || doc.Content[0].Style&yaml.FlowStyle != 0 {
		return nil, errors.New("whisk.yaml's top level is not a block mapping, so always_on cannot be changed in place")
	}
	top := doc.Content[0].Content
	pairs := len(top) / 2
	switch at := over.First(0, pairs, func(i int) bool { return top[2*i].Value == "always_on" }); {
	case at < pairs:
		return rewrittenAlwaysOn(src, top[2*at], top[2*at+1], on)
	case on:
		return appendedAlwaysOn(src), nil
	}
	return nil, nil
}

func rewrittenAlwaysOn(src []byte, key, val *yaml.Node, on bool) ([]byte, error) {
	if val.Kind != yaml.ScalarNode || val.Line != key.Line {
		return nil, errors.New("whisk.yaml's always_on is not a value on its own line, so it cannot be changed in place")
	}
	lines := strings.SplitAfter(string(src), "\n")
	line := lines[key.Line-1]
	end := strings.TrimRight(line, "\r\n")
	fresh := end[:key.Column-1] + "always_on: " + strconv.FormatBool(on) + trailingComment(key, val) + line[len(end):]
	return []byte(strings.Join(slices.Concat(lines[:key.Line-1], []string{fresh}, lines[key.Line:]), "")), nil
}

func trailingComment(key, val *yaml.Node) string {
	if comment := cmp.Or(val.LineComment, key.LineComment); comment != "" {
		return " " + comment
	}
	return ""
}

func appendedAlwaysOn(src []byte) []byte {
	gap := map[bool]string{true: "", false: "\n"}[len(src) == 0 || bytes.HasSuffix(src, []byte("\n"))]
	return slices.Concat(src, []byte(gap+"always_on: true\n"))
}
