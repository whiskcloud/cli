package custom

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

const MovedDir = "moved"

const movedNameMax = 200

type Moved struct {
	ID     string `json:"id"`
	Moves  []Move `json:"moved"`
	Values string `json:"values,omitempty"`
	Fix    string `json:"fix"`
}

type Move struct {
	From string `json:"from"`
	To   string `json:"to,omitempty"`
}

func MovedPath(id string) string { return MovedDir + "/" + id + ".yaml" }

func MovedID(p string) (string, bool) {
	dir, file := path.Split(p)
	id, ok := strings.CutSuffix(file, ".yaml")
	return id, ok && dir == MovedDir+"/" && ChangeName(id)
}

func InMoved(p string) bool { return strings.HasPrefix(p, MovedDir+"/") }

type noteField struct {
	key, text string
	moves     []Move
	problems  []Problem
}

func movedFrom(id string, pairs []yamlPair) (Moved, []Problem) {
	first := firstKeys(pairs)
	fields := over.MapAt(pairs, func(i int, p yamlPair) noteField {
		if first[p.key.Value] != i {
			return noteField{key: p.key.Value, problems: []Problem{{p.key.Line, p.key.Value + " is there twice"}}}
		}
		return noteFieldFrom(p.key, p.value)
	})
	named := over.Table(slices.Sorted(maps.Values(first)), func(i int) (string, noteField) { return fields[i].key, fields[i] })
	m := Moved{ID: id, Moves: named["moved"].moves, Values: named["values"].text, Fix: named["fix"].text}
	return m, slices.Concat(
		over.Flat(fields, func(f noteField) []Problem { return f.problems }),
		unsaid(first, "moved", "names nothing in moved: name each name that moved, with from and, unless it went away, to"),
		unsaid(first, "fix", "says nothing in fix: say what code that used what moved does instead"),
	)
}

func unsaid(said map[string]int, key, why string) []Problem {
	if _, ok := said[key]; ok {
		return nil
	}
	return []Problem{{Message: why}}
}

func noteFieldFrom(k, v *yaml.Node) noteField {
	switch k.Value {
	case "moved":
		list, ps := moves(k, v)
		return noteField{key: k.Value, moves: list, problems: ps}
	case "values", "fix":
		text, ps := noteText(k.Value, k, v)
		return noteField{key: k.Value, text: text, problems: ps}
	}
	return noteField{key: k.Value, problems: []Problem{{k.Line, fmt.Sprintf("has %s, which a note does not take: it takes moved, values and fix", k.Value)}}}
}

func noteText(key string, k, v *yaml.Node) (string, []Problem) {
	if v.Kind != yaml.ScalarNode {
		return "", []Problem{{v.Line, key + " is not text"}}
	}
	text := strings.TrimSpace(v.Value)
	switch {
	case text == "" || v.Tag == "!!null":
		return "", []Problem{{k.Line, "says nothing in " + key}}
	case utf8.RuneCountInString(text) > AskedMax:
		return text, []Problem{{v.Line, fmt.Sprintf("%s is over %d characters: say it in a few sentences", key, AskedMax)}}
	}
	return text, nil
}

func moves(k, v *yaml.Node) ([]Move, []Problem) {
	if v.Kind != yaml.SequenceNode || len(v.Content) == 0 {
		return nil, []Problem{{k.Line, "names nothing in moved: name each name that moved, with from and, unless it went away, to"}}
	}
	if len(v.Content) > ListMax {
		return nil, []Problem{{k.Line, fmt.Sprintf("moved names over %d names: write a note for each change of the migrations", ListMax)}}
	}
	entries := over.Map(v.Content, moveFrom)
	out := over.Flat(entries, func(e moveEntry) []Move { return e.moves })
	return out, over.Flat(entries, func(e moveEntry) []Problem { return e.problems })
}

type moveEntry struct {
	moves    []Move
	problems []Problem
}

type moveWord struct {
	key, name string
	problems  []Problem
}

func moveFrom(item *yaml.Node) moveEntry {
	if item.Kind != yaml.MappingNode {
		return moveEntry{problems: []Problem{{item.Line, "moved has an entry that is not a mapping of from and to"}}}
	}
	pairs := yamlPairs(item)
	first := firstKeys(pairs)
	words := over.MapAt(pairs, func(i int, p yamlPair) moveWord { return moveWordFrom(p, first[p.key.Value] != i) })
	problems := over.Flat(words, func(w moveWord) []Problem { return w.problems })
	if _, ok := first["from"]; !ok {
		return moveEntry{problems: slices.Concat(problems, []Problem{{item.Line, "moved has an entry with no from: name what moved"}})}
	}
	if len(problems) > 0 {
		return moveEntry{problems: problems}
	}
	named := over.Table(words, func(w moveWord) (string, string) { return w.key, w.name })
	return moveEntry{moves: []Move{{From: named["from"], To: named["to"]}}}
}

func moveWordFrom(p yamlPair, again bool) moveWord {
	ek, ev := p.key, p.value
	if ek.Value != "from" && ek.Value != "to" {
		return moveWord{problems: []Problem{{ek.Line, fmt.Sprintf("moved has %s, which an entry does not take: it takes from and to", ek.Value)}}}
	}
	if again {
		return moveWord{problems: []Problem{{ek.Line, "moved has an entry with " + ek.Value + " twice"}}}
	}
	name := strings.TrimSpace(ev.Value)
	if why := movedNameProblem(name, ev); why != "" {
		return moveWord{problems: []Problem{{ev.Line, fmt.Sprintf("moved has a %s that %s", ek.Value, why)}}}
	}
	return moveWord{key: ek.Value, name: name}
}

func movedNameProblem(name string, v *yaml.Node) string {
	switch {
	case v.Kind != yaml.ScalarNode || v.Tag == "!!null" || name == "":
		return "is not a name"
	case utf8.RuneCountInString(name) > movedNameMax:
		return fmt.Sprintf("is over %d characters", movedNameMax)
	case strings.ContainsAny(name, "\n\r\t"):
		return "is more than one line"
	}
	return ""
}

func SameName(a, b string) bool { return normalName(a) == normalName(b) }

func normalName(n string) string {
	bare, _, _ := strings.Cut(strings.TrimSpace(n), "(")
	parts := over.Map(strings.Split(bare, "."), normalPart)
	if len(parts) > 1 && parts[0] == "public" {
		return strings.Join(parts[1:], ".")
	}
	return strings.Join(parts, ".")
}

func normalPart(p string) string {
	if unq, ok := strings.CutPrefix(p, `"`); ok {
		return strings.ReplaceAll(strings.TrimSuffix(unq, `"`), `""`, `"`)
	}
	return strings.ToLower(p)
}

func Unexplained(moves []SQLMove, notes []Moved) []SQLMove {
	if moves == nil {
		return nil
	}
	left := over.Keep(moves, func(m SQLMove) bool {
		return !slices.ContainsFunc(notes, func(n Moved) bool {
			return slices.ContainsFunc(n.Moves, func(mv Move) bool { return normalName(mv.From) == m.Name })
		})
	})
	if left == nil {
		return []SQLMove{}
	}
	return left
}

type Use struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type Line struct {
	Number int
	Text   string
}

const useTextMax = 200

func NoteUses(n Moved, lines map[string][]Line) []Use {
	words := over.Flat(n.Moves, moveWords)
	paths := over.Flat(n.Moves, movePaths)
	used := func(l Line) bool {
		return slices.ContainsFunc(words, func(w *regexp.Regexp) bool { return w.MatchString(l.Text) }) ||
			slices.ContainsFunc(paths, func(f string) bool { return strings.Contains(l.Text, f) })
	}
	return over.Flat(slices.Sorted(maps.Keys(lines)), func(p string) []Use {
		return over.Flat(lines[p], func(l Line) []Use {
			if !used(l) {
				return nil
			}
			return []Use{{File: p, Line: l.Number, Text: clip(strings.TrimSpace(l.Text), useTextMax)}}
		})
	})
}

func movePaths(mv Move) []string {
	if !strings.Contains(mv.From, "/") {
		return nil
	}
	return []string{mv.From, strings.TrimSuffix(mv.From, path.Ext(mv.From))}
}

func moveWords(mv Move) []*regexp.Regexp {
	if strings.Contains(mv.From, "/") {
		return nil
	}
	parts := strings.Split(normalName(mv.From), ".")
	return []*regexp.Regexp{regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_$])` + regexp.QuoteMeta(parts[len(parts)-1]) + `($|[^A-Za-z0-9_$])`)}
}

func FileLines(text []byte) []Line {
	return over.MapAt(strings.Split(strings.TrimSuffix(string(text), "\n"), "\n"), func(i int, l string) Line { return Line{i + 1, l} })
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
