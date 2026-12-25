package doctor

import (
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func yamlLine(root *yaml.Node, pointer string) int {
	if root == nil {
		return 0
	}
	segments := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	return over.Fold(segments, yamlPlace{node: documentBody(root)}, yamlStep).node.Line
}

type yamlPlace struct {
	node *yaml.Node
	lost bool
}

func yamlStep(at yamlPlace, seg string) yamlPlace {
	if at.lost || seg == "" {
		return at
	}
	next := childNode(at.node, seg)
	if next == nil {
		return yamlPlace{node: at.node, lost: true}
	}
	return yamlPlace{node: next}
}

func childNode(node *yaml.Node, seg string) *yaml.Node {
	switch node.Kind {
	case yaml.MappingNode:
		return mappingValue(node, seg)
	case yaml.SequenceNode:
		i, err := strconv.Atoi(seg)
		if err != nil || i < 0 || i >= len(node.Content) {
			return nil
		}
		return node.Content[i]
	default:
		return nil
	}
}

func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := range len(m.Content) / 2 {
		if m.Content[2*i].Value == key {
			return m.Content[2*i+1]
		}
	}
	return nil
}

func strNode(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }

func withContent(n *yaml.Node, content []*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: n.Kind, Style: n.Style, Tag: n.Tag, Value: n.Value, Anchor: n.Anchor, Alias: n.Alias, Content: content,
		HeadComment: n.HeadComment, LineComment: n.LineComment, FootComment: n.FootComment, Line: n.Line, Column: n.Column}
}

func withKey(m *yaml.Node, key string, value *yaml.Node) *yaml.Node {
	i := over.First(0, len(m.Content)/2, func(i int) bool { return m.Content[2*i].Value == key })
	if i == len(m.Content)/2 {
		return withContent(m, slices.Concat(m.Content, []*yaml.Node{{Kind: yaml.ScalarNode, Value: key}, value}))
	}
	return withContent(m, slices.Concat(m.Content[:2*i+1], []*yaml.Node{value}, m.Content[2*i+2:]))
}

func isMapping(doc yaml.Node) bool {
	return len(doc.Content) > 0 && doc.Content[0].Kind == yaml.MappingNode
}

func rootMapping(doc yaml.Node) *yaml.Node {
	if !isMapping(doc) {
		return &yaml.Node{Kind: yaml.MappingNode}
	}
	return doc.Content[0]
}

func rooted(doc yaml.Node, root *yaml.Node) *yaml.Node {
	if !isMapping(doc) {
		return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
	}
	return withContent(&doc, slices.Concat([]*yaml.Node{root}, doc.Content[1:]))
}

func ofKind(n *yaml.Node, kind yaml.Kind, otherwise *yaml.Node) *yaml.Node {
	if n == nil || n.Kind != kind {
		return otherwise
	}
	return n
}

func secretAdded(root *yaml.Node, name string) (*yaml.Node, bool) {
	list := ofKind(mappingValue(root, "secrets"), yaml.SequenceNode, &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle})
	if slices.ContainsFunc(list.Content, func(n *yaml.Node) bool { return n.Value == name }) {
		return root, false
	}
	return withKey(root, "secrets", withContent(list, slices.Concat(list.Content, []*yaml.Node{strNode(name)}))), true
}

func publicRemoved(root *yaml.Node, entries []string) (*yaml.Node, bool) {
	routes := mappingValue(root, "routes")
	if routes == nil {
		return root, false
	}
	list := ofKind(mappingValue(routes, "public"), yaml.SequenceNode, nil)
	if list == nil {
		return root, false
	}
	kept := over.Keep(list.Content, func(n *yaml.Node) bool { return !slices.Contains(entries, n.Value) })
	return withKey(root, "routes", withKey(routes, "public", withContent(list, kept))), true
}

func healthPathSet(root *yaml.Node, path string) *yaml.Node {
	health := ofKind(mappingValue(root, "health"), yaml.MappingNode, &yaml.Node{Kind: yaml.MappingNode})
	return withKey(root, "health", withKey(health, "path", strNode(path)))
}
