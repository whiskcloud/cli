package custom

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

const ChangesDir = "custom/changes"

const (
	AskedMax  = 1000
	ListMax   = 200
	RecordMax = 64 << 10
	pathMax   = 512
)

type Change struct {
	Name    string   `json:"name"`
	Asked   string   `json:"asked"`
	Touches []string `json:"touches"`
	Checks  []string `json:"checks"`
}

type Problem struct {
	Line    int    `json:"line,omitempty"`
	Message string `json:"message"`
}

var changeName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func ChangeName(name string) bool { return changeName.MatchString(name) }

func RecordPath(name string) string { return ChangesDir + "/" + name + ".yaml" }

func RecordName(p string) (string, bool) {
	dir, file := path.Split(p)
	name, ok := strings.CutSuffix(file, ".yaml")
	return name, ok && dir == ChangesDir+"/" && ChangeName(name)
}

func InChanges(p string) bool { return strings.HasPrefix(p, ChangesDir+"/") }

func Exempt(p string) bool { return InChanges(p) || strings.HasPrefix(p, ".whisk/") }

func WhiskSQL(p string) bool {
	return strings.HasSuffix(strings.ToLower(p), ".sql") && !strings.HasPrefix(p, "custom/")
}

type changeField struct {
	asked, key      string
	touches, checks []string
	problems        []Problem
}

func changeFrom(name string, pairs []yamlPair) (Change, []Problem) {
	first := firstKeys(pairs)
	fields := over.MapAt(pairs, func(i int, p yamlPair) changeField {
		if first[p.key.Value] != i {
			return changeField{key: p.key.Value, problems: []Problem{{p.key.Line, p.key.Value + " is there twice"}}}
		}
		return changeFieldFrom(p.key, p.value)
	})
	named := over.Table(slices.Sorted(maps.Values(first)), func(i int) (string, changeField) { return fields[i].key, fields[i] })
	c := Change{Name: name, Asked: named["asked"].asked, Touches: named["touches"].touches, Checks: named["checks"].checks}
	missing := over.Flat([]struct{ key, why string }{
		{"asked", "says nothing in asked: write what the business asked for, in its own plain words"},
		{"touches", "names nothing in touches: name each file the change adds, changes or deletes"},
		{"checks", "names nothing in checks: name the tests that prove the change works"},
	}, func(m struct{ key, why string }) []Problem {
		if _, seen := first[m.key]; seen {
			return nil
		}
		return []Problem{{Message: m.why}}
	})
	return c, slices.Concat(over.Flat(fields, func(f changeField) []Problem { return f.problems }), missing)
}

func changeFieldFrom(k, v *yaml.Node) changeField {
	switch k.Value {
	case "asked":
		text, ps := asked(k, v)
		return changeField{key: k.Value, asked: text, problems: ps}
	case "touches":
		touches, ps := paths("touches", k, v, true)
		return changeField{key: k.Value, touches: touches, problems: ps}
	case "checks":
		checks, ps := paths("checks", k, v, false)
		return changeField{key: k.Value, checks: checks, problems: ps}
	}
	return changeField{key: k.Value, problems: []Problem{{k.Line, fmt.Sprintf("has %s, which a record does not take: it takes asked, touches and checks", k.Value)}}}
}

func asked(k, v *yaml.Node) (string, []Problem) {
	if v.Kind != yaml.ScalarNode {
		return "", []Problem{{v.Line, "asked is not text: write what the business asked for, in its own plain words"}}
	}
	text := strings.TrimSpace(v.Value)
	switch {
	case text == "" || v.Tag == "!!null":
		return "", []Problem{{k.Line, "says nothing in asked: write what the business asked for, in its own plain words"}}
	case utf8.RuneCountInString(text) > AskedMax:
		return text, []Problem{{v.Line, fmt.Sprintf("asked is over %d characters: say what was asked in a few sentences", AskedMax)}}
	}
	return text, nil
}

func paths(key string, k, v *yaml.Node, folder bool) ([]string, []Problem) {
	if v.Kind != yaml.SequenceNode {
		if v.Kind == yaml.ScalarNode && v.Tag == "!!null" {
			return nil, []Problem{{k.Line, emptyList(key)}}
		}
		return nil, []Problem{{v.Line, key + " is not a list: write each path on a line of its own starting -"}}
	}
	if len(v.Content) == 0 {
		return nil, []Problem{{k.Line, emptyList(key)}}
	}
	if len(v.Content) > ListMax {
		return nil, []Problem{{k.Line, fmt.Sprintf("%s names over %d paths: name a folder ending / for everything in it", key, ListMax)}}
	}
	entries := over.Map(v.Content, func(item *yaml.Node) pathEntry { return pathEntryFrom(key, item, folder) })
	out := over.Flat(entries, func(e pathEntry) []string { return e.paths })
	return out, over.Flat(entries, func(e pathEntry) []Problem { return e.problems })
}

type pathEntry struct {
	paths    []string
	problems []Problem
}

func pathEntryFrom(key string, item *yaml.Node, folder bool) pathEntry {
	if item.Kind != yaml.ScalarNode {
		return pathEntry{problems: []Problem{{item.Line, key + " has an entry that is not a path"}}}
	}
	p := strings.TrimSpace(item.Value)
	if why := PathProblem(p, folder); why != "" {
		return pathEntry{problems: []Problem{{item.Line, fmt.Sprintf("%s has %s, which %s", key, strconv.Quote(p), why)}}}
	}
	return pathEntry{paths: []string{p}}
}

func emptyList(key string) string {
	if key == "checks" {
		return "names nothing in checks: name the tests that prove the change works"
	}
	return "names nothing in touches: name each file the change adds, changes or deletes"
}

func PathProblem(p string, folder bool) string {
	file := strings.TrimSuffix(p, "/")
	switch {
	case p == "":
		return "is empty"
	case len(p) > pathMax:
		return fmt.Sprintf("is over %d characters", pathMax)
	case strings.ContainsAny(p, "*?[]{}"):
		if folder {
			return "is a pattern: name each file, or a folder ending / for everything in it"
		}
		return "is a pattern: name each test file"
	case strings.ContainsFunc(p, func(r rune) bool { return r == '\\' || unicode.IsControl(r) }):
		return "is not a path from the code's root: write it with / between folders"
	case !folder && file != p:
		return "is a folder: name each test file"
	case file == "" || path.IsAbs(file) || path.Clean(file) != file || file == "." || file == ".." || strings.HasPrefix(file, "../"):
		return "is not a path from the code's root, such as custom/server/warehouse.ts"
	case InChanges(p) || file == ChangesDir:
		return "is where the records are kept, which are never a change"
	}
	return ""
}

func Covers(touch, p string) bool {
	return touch == p || strings.HasSuffix(touch, "/") && strings.HasPrefix(p, touch)
}

func Uncovered(changed []string, changes []Change) []string {
	return slices.Sorted(maps.Keys(maps.Collect(func(yield func(string, bool) bool) {
		for _, p := range changed {
			if !Exempt(p) && !slices.ContainsFunc(changes, func(c Change) bool { return names(c, p) }) && !yield(p, true) {
				return
			}
		}
	})))
}

func Unchanged(changed []string, c Change) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, t := range c.Touches {
			if !slices.ContainsFunc(changed, func(p string) bool { return !Exempt(p) && Covers(t, p) }) && !yield(t) {
				return
			}
		}
	})
}

func names(c Change, p string) bool {
	return slices.ContainsFunc(c.Touches, func(t string) bool { return Covers(t, p) })
}

func sortRecords(records []record) ([]Change, map[string][]Problem) {
	problems := over.Table(over.Keep(records, record.bad), func(r record) (string, []Problem) { return r.path, r.problems })
	good := over.Flat(records, func(r record) []Change {
		if r.bad() {
			return nil
		}
		return []Change{r.change}
	})
	return slices.SortedFunc(slices.Values(good), func(a, b Change) int { return strings.Compare(a.Name, b.Name) }), problems
}

type record struct {
	path     string
	change   Change
	problems []Problem
}

func (r record) bad() bool { return len(r.problems) > 0 }

var yamlLine = regexp.MustCompile(`^yaml: line (\d+): `)

func yamlProblems(err error) []Problem {
	line, text := yamlError(err)
	return []Problem{{Line: line, Message: "does not parse as YAML: " + text}}
}

func yamlError(err error) (int, string) {
	text := err.Error()
	if m := yamlLine.FindStringSubmatch(text); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n, strings.TrimPrefix(text, m[0])
	}
	return 0, strings.TrimPrefix(text, "yaml: ")
}
