package manifest

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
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

type wantedSetting struct {
	key     string
	value   any
	changes bool
	err     error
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
	all := over.Map(keys, func(k string) wantedSetting { return wantedFrom(k, current, c) })
	if i := slices.IndexFunc(all, func(w wantedSetting) bool { return w.err != nil }); i >= 0 {
		return settingsPlan{}, all[i].err
	}
	changing := over.Keep(all, func(w wantedSetting) bool { return w.changes })
	return settingsPlan{
		changed: over.Map(changing, func(w wantedSetting) string { return w.key }),
		wanted:  over.Table(changing, func(w wantedSetting) (string, any) { return w.key, w.value }),
	}, nil
}

func wantedFrom(k string, current map[string]any, c Change) wantedSetting {
	v, err := wantedValue(k, current, c)
	if err != nil {
		return wantedSetting{key: k, err: err}
	}
	_, present := current[k]
	same := sameValue(current[k], v) && present == (v != nil)
	return wantedSetting{key: k, value: v, changes: !same}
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
	if slices.ContainsFunc(items, notWord) {
		return nil, errors.New(k + " is not a list of words, so nothing can be added to or removed from it; set it instead")
	}
	return over.Map(items, word), nil
}

func notWord(v any) bool {
	_, ok := v.(string)
	return !ok
}

func word(v any) string {
	s, _ := v.(string)
	return s
}

func without(list, drop []string) []string {
	return orEmpty(over.Unique(over.Keep(list, func(s string) bool { return !slices.Contains(drop, s) })))
}

func toAny(list []string) []any {
	return over.Map(list, func(s string) any { return s })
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
	return over.Table(p.changed, func(k string) (string, *yaml.Node) {
		return k, &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, valueNode(p.wanted[k])}}
	})
}

func valueNode(v any) *yaml.Node {
	switch x := v.(type) {
	case map[string]any:
		content := over.Flat(slices.Sorted(maps.Keys(x)), func(k string) []*yaml.Node {
			return []*yaml.Node{{Kind: yaml.ScalarNode, Tag: "!!str", Value: k}, valueNode(x[k])}
		})
		return &yaml.Node{Kind: yaml.MappingNode, Content: orEmpty(content)}
	case []any:
		content := over.Map(x, valueNode)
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

type settingEdit struct {
	text  string
	at    span
	found bool
}

func spliced(src []byte, top yaml.Node, p settingsPlan, texts map[string]string) []byte {
	if len(p.changed) == 0 {
		return src
	}
	text := string(src)
	lines := strings.SplitAfter(text, "\n")
	eol := map[bool]string{true: "\r\n", false: "\n"}[strings.Contains(text, "\r\n")]
	spans := keySpans(top.Content, lines)
	edits := over.Map(p.changed, func(k string) settingEdit {
		sp, ok := spans[k]
		return settingEdit{text: settingText(texts[k], p.wanted[k], sp.comment, eol), at: sp, found: ok}
	})
	body := editedLines(lines, over.Keep(edits, func(e settingEdit) bool { return e.found }))
	tail := strings.Join(over.Map(over.Keep(edits, func(e settingEdit) bool { return !e.found }), func(e settingEdit) string { return e.text }), "")
	if tail != "" && body != "" && !strings.HasSuffix(body, "\n") {
		return []byte(body + eol + tail)
	}
	return []byte(body + tail)
}

func editedLines(lines []string, edits []settingEdit) string {
	replaced := over.Table(edits, func(e settingEdit) (int, string) { return e.at.first, e.text })
	return strings.Join(over.MapAt(lines, func(i int, line string) string {
		if slices.ContainsFunc(edits, func(e settingEdit) bool { return i > e.at.first && i <= e.at.last }) {
			return ""
		}
		if r, swap := replaced[i]; swap {
			return r
		}
		return line
	}), "")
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
	pairs := over.MapAt(make([]struct{}, len(top)/2), func(i int, _ struct{}) int { return 2 * i })
	return over.Table(pairs, func(i int) (string, span) {
		key := top[i]
		last := over.While(lineBefore(top, i+2, len(lines)-1),
			func(n int) bool { return n > key.Line-1 && looseLine(lines[n]) },
			func(n int) int { return n - 1 })
		return key.Value, span{first: key.Line - 1, last: last, comment: cmp.Or(top[i+1].LineComment, key.LineComment)}
	})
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
	return over.Table(keys, func(k string) (string, any) { return k, all[k] })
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

type rendering struct {
	key, text string
	err       error
}

func renderedTexts(all []rendering) (map[string]string, error) {
	if i := slices.IndexFunc(all, func(r rendering) bool { return r.err != nil }); i >= 0 {
		return nil, all[i].err
	}
	return over.Table(all, func(r rendering) (string, string) { return r.key, r.text }), nil
}

func lineBefore(top []*yaml.Node, next, otherwise int) int {
	if next < len(top) {
		return top[next].Line - 2
	}
	return otherwise
}
