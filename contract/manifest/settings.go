package manifest

import (
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Change struct {
	Set    map[string]any      `json:"set,omitempty"`
	Add    map[string][]string `json:"add,omitempty"`
	Remove map[string][]string `json:"remove,omitempty"`
}

type Applied struct {
	YAML    []byte
	Changed []string
	Before  map[string]any
	After   map[string]any
}

type settingsPlan struct {
	changed []string
	wanted  map[string]any
}

type span struct {
	first, last int
	comment     string
}

var heldKeys = map[string]string{
	"whisk":         "it is the file's own version",
	"name":          "it names the app; rename the app with whisk apps rename",
	"database":      "it moves the app's data",
	"database_role": "it changes the login the app's database is reached with",
	"migrate":       "it runs against the app's data",
}

func HeldKey(key string) string {
	return heldKeys[key]
}

func (c Change) Keys() []string {
	all := slices.Concat(slices.Sorted(maps.Keys(c.Set)), slices.Sorted(maps.Keys(c.Add)), slices.Sorted(maps.Keys(c.Remove)))
	return without(slices.Sorted(slices.Values(all)), nil)
}

func planSettings(top yaml.Node, current map[string]any, c Change) (settingsPlan, error) {
	keys := c.Keys()
	if len(keys) == 0 {
		return settingsPlan{}, errors.New("name at least one setting to change")
	}
	if top.Kind != yaml.MappingNode || top.Style&yaml.FlowStyle != 0 {
		return settingsPlan{}, errors.New("whisk.yaml's top level is not a block mapping, so it cannot be changed in place")
	}
	if err := refusedKeys(keys, c); err != nil {
		return settingsPlan{}, err
	}
	wanted := make(map[string]any, len(keys))
	changed := make([]string, 0, len(keys))
	for _, k := range keys {
		v, err := wantedValue(k, current, c)
		if err != nil {
			return settingsPlan{}, err
		}
		_, present := current[k]
		if sameValue(current[k], v) && present == (v != nil) {
			continue
		}
		wanted[k] = v
		changed = append(changed, k)
	}
	return settingsPlan{changed: changed, wanted: wanted}, nil
}

func refusedKeys(keys []string, c Change) error {
	for _, k := range keys {
		if why := HeldKey(k); why != "" {
			return errors.New(k + " changes only with a deploy, because " + why)
		}
		_, set := c.Set[k]
		_, add := c.Add[k]
		_, remove := c.Remove[k]
		if set && (add || remove) {
			return errors.New(k + " is both set and added to or removed from; do one")
		}
	}
	return nil
}

func wantedValue(k string, current map[string]any, c Change) (any, error) {
	if v, ok := c.Set[k]; ok {
		return normalized(v)
	}
	list, err := stringList(k, current[k])
	if err != nil {
		return nil, err
	}
	added := slices.Concat(list, without(c.Add[k], list))
	return toAny(without(added, c.Remove[k])), nil
}

func stringList(k string, v any) ([]string, error) {
	if v == nil {
		return []string{}, nil
	}
	items, ok := v.([]any)
	if !ok {
		return nil, errors.New(k + " is not a list, so nothing can be added to or removed from it; set it instead")
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		s, ok := it.(string)
		if !ok {
			return nil, errors.New(k + " is not a list of words, so nothing can be added to or removed from it; set it instead")
		}
		out = append(out, s)
	}
	return out, nil
}

func without(list, drop []string) []string {
	out := make([]string, 0, len(list))
	for _, s := range list {
		if !slices.Contains(drop, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func toAny(list []string) []any {
	out := make([]any, 0, len(list))
	for _, s := range list {
		out = append(out, s)
	}
	return out
}

func normalized(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func sameValue(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(ja) == string(jb)
}

func settingDocs(p settingsPlan) map[string]*yaml.Node {
	out := make(map[string]*yaml.Node, len(p.changed))
	for _, k := range p.changed {
		out[k] = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, valueNode(p.wanted[k])}}
	}
	return out
}

func valueNode(v any) *yaml.Node {
	switch x := v.(type) {
	case map[string]any:
		keys := slices.Sorted(maps.Keys(x))
		content := make([]*yaml.Node, 0, 2*len(keys))
		for _, k := range keys {
			content = append(content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, valueNode(x[k]))
		}
		return &yaml.Node{Kind: yaml.MappingNode, Content: content}
	case []any:
		content := make([]*yaml.Node, 0, len(x))
		for _, it := range x {
			content = append(content, valueNode(it))
		}
		flat := !slices.ContainsFunc(content, func(n *yaml.Node) bool { return n.Kind != yaml.ScalarNode })
		return &yaml.Node{Kind: yaml.SequenceNode, Style: map[bool]yaml.Style{true: yaml.FlowStyle}[flat], Content: content}
	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: x}
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(x)}
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(int64(x), 10)}
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(x, 'g', -1, 64)}
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

func spliced(src []byte, top yaml.Node, p settingsPlan, texts map[string]string) []byte {
	if len(p.changed) == 0 {
		return src
	}
	text := string(src)
	lines := strings.SplitAfter(text, "\n")
	eol := map[bool]string{true: "\r\n", false: "\n"}[strings.Contains(text, "\r\n")]
	spans := keySpans(top.Content, lines)
	replaced := map[int]string{}
	dropped := map[int]bool{}
	tail := ""
	for _, k := range p.changed {
		line := settingText(texts[k], p.wanted[k], spans[k].comment, eol)
		sp, ok := spans[k]
		if !ok {
			tail += line
			continue
		}
		replaced[sp.first] = line
		for i := sp.first + 1; i <= sp.last; i++ {
			dropped[i] = true
		}
	}
	var b strings.Builder
	for i, line := range lines {
		r, swap := replaced[i]
		switch {
		case dropped[i]:
		case swap:
			b.WriteString(r)
		default:
			b.WriteString(line)
		}
	}
	body := b.String()
	if tail != "" && body != "" && !strings.HasSuffix(body, "\n") {
		body += eol
	}
	return []byte(body + tail)
}

func settingText(rendered string, v any, comment, eol string) string {
	if v == nil {
		return ""
	}
	text := strings.ReplaceAll(rendered, "\n", eol)
	if comment != "" && strings.Count(rendered, "\n") == 1 {
		return strings.TrimRight(text, "\r\n") + " " + comment + eol
	}
	return text
}

func keySpans(top []*yaml.Node, lines []string) map[string]span {
	out := map[string]span{}
	for i := 0; i+1 < len(top); i += 2 {
		key := top[i]
		last := len(lines) - 1
		if i+2 < len(top) {
			last = top[i+2].Line - 2
		}
		for last > key.Line-1 && looseLine(lines[last]) {
			last--
		}
		comment := top[i+1].LineComment
		if comment == "" {
			comment = key.LineComment
		}
		out[key.Value] = span{first: key.Line - 1, last: last, comment: comment}
	}
	return out
}

func looseLine(line string) bool {
	t := strings.TrimRight(line, "\r\n")
	return strings.TrimSpace(t) == "" || strings.HasPrefix(t, "#")
}

func settled(out []byte, before, next Manifest, current, after map[string]any, p settingsPlan) (Applied, error) {
	if !SameBuild(before, next) {
		return Applied{}, errors.New(strings.Join(p.changed, ", ") + " changes how the app's image is built, so it changes only with a deploy")
	}
	for _, k := range p.changed {
		if !sameValue(after[k], p.wanted[k]) {
			return Applied{}, errors.New("whisk.yaml's " + k + " could not be changed in place")
		}
	}
	return Applied{YAML: out, Changed: p.changed, Before: pick(current, p.changed), After: pick(after, p.changed)}, nil
}

func pick(all map[string]any, keys []string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		out[k] = all[k]
	}
	return out
}

func topNode(doc yaml.Node) yaml.Node {
	if len(doc.Content) != 1 {
		return yaml.Node{}
	}
	return *doc.Content[0]
}

func (a Applied) Unchanged() bool {
	return len(a.Changed) == 0
}
