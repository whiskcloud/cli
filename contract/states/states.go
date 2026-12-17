package states

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Machine struct {
	Name          string
	Table, Column string
	Starts        []string
	Moves         map[string][]string
}

func (m Machine) States() []string {
	seen := map[string]bool{}
	for _, s := range m.Starts {
		seen[s] = true
	}
	for from, tos := range m.Moves {
		seen[from] = true
		for _, to := range tos {
			seen[to] = true
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func (m Machine) Pairs() [][2]string {
	var out [][2]string
	for _, from := range slices.Sorted(maps.Keys(m.Moves)) {
		for _, to := range m.Moves[from] {
			out = append(out, [2]string{from, to})
		}
	}
	slices.SortFunc(out, func(a, b [2]string) int { return strings.Compare(a[0]+"\x00"+a[1], b[0]+"\x00"+b[1]) })
	return out
}

func (m Machine) Can(from, to string) bool {
	return from == to || slices.Contains(m.Moves[from], to)
}

func (m Machine) Final(s string) bool { return len(m.Moves[s]) == 0 }

func (m Machine) CanStart(s string) bool { return slices.Contains(m.Starts, s) }

func (m Machine) Move(from, to string) error {
	if m.Can(from, to) {
		return nil
	}
	return &Refused{Machine: m.Name, From: from, To: to}
}

func (m Machine) Start(s string) error {
	if m.CanStart(s) {
		return nil
	}
	return &Refused{Machine: m.Name, To: s}
}

type Refused struct {
	Machine, From, To string
}

func (e *Refused) Error() string {
	if e.From == "" {
		return fmt.Sprintf("%s: a record cannot start %s", e.Machine, e.To)
	}
	return fmt.Sprintf("%s: a record cannot go from %s to %s", e.Machine, e.From, e.To)
}

const Code = "STATE_CHANGED"

const SQLState = "WS409"

func Check(m Machine) error {
	if m.Name == "" || len(m.Starts) == 0 {
		return fmt.Errorf("states: machine %q needs a name and a start", m.Name)
	}
	if (m.Table == "") != (m.Column == "") {
		return fmt.Errorf("states: %s names a table without a column or a column without a table", m.Name)
	}
	reached := m.reach(m.Starts, map[string]bool{})
	if i := slices.IndexFunc(m.States(), func(s string) bool { return !reached[s] }); i >= 0 {
		return fmt.Errorf("states: %s names %s, which no start reaches", m.Name, m.States()[i])
	}
	froms := slices.Sorted(maps.Keys(m.Moves))
	if i := slices.IndexFunc(froms, func(from string) bool { return slices.Contains(m.Moves[from], from) }); i >= 0 {
		return fmt.Errorf("states: %s moves %s to itself; staying put is never a move", m.Name, froms[i])
	}
	return nil
}

func (m Machine) reach(frontier []string, seen map[string]bool) map[string]bool {
	fresh := keep(frontier, func(s string) bool { return !seen[s] })
	if len(fresh) == 0 {
		return seen
	}
	return m.reach(slices.Concat(m.targets(fresh)...), maps.Collect(func(yield func(string, bool) bool) {
		for _, s := range slices.Concat(slices.Sorted(maps.Keys(seen)), fresh) {
			if !yield(s, true) {
				return
			}
		}
	}))
}

func keep(xs []string, f func(string) bool) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, x := range xs {
			if f(x) && !yield(x) {
				return
			}
		}
	})
}

func (m Machine) targets(from []string) [][]string {
	out := make([][]string, len(from))
	for i, s := range from {
		out[i] = m.Moves[s]
	}
	return out
}

func (m Machine) edges(from []string) [][2]string {
	out := make([][][2]string, len(from))
	for i, s := range from {
		row := make([][2]string, len(m.Moves[s]))
		for j, t := range m.Moves[s] {
			row[j] = [2]string{s, t}
		}
		out[i] = row
	}
	return slices.Concat(out...)
}

func (m Machine) Path(from, to string) []string {
	if from == to {
		return nil
	}
	prev := m.parents([]string{from}, map[string]string{from: ""}, to)
	if _, ok := prev[to]; !ok {
		return nil
	}
	return walkBack(prev, from, to)
}

func (m Machine) parents(frontier []string, prev map[string]string, to string) map[string]string {
	if _, found := prev[to]; found || len(frontier) == 0 {
		return prev
	}
	edges := slices.Backward(m.edges(frontier))
	grown := maps.Collect(func(yield func(string, string) bool) {
		for _, e := range edges {
			if !yield(e[1], e[0]) {
				return
			}
		}
		for _, k := range slices.Sorted(maps.Keys(prev)) {
			if !yield(k, prev[k]) {
				return
			}
		}
	})
	added := keep(slices.Sorted(maps.Keys(grown)), func(s string) bool {
		_, before := prev[s]
		return !before
	})
	return m.parents(added, grown, to)
}

func walkBack(prev map[string]string, from, s string) []string {
	if s == from {
		return nil
	}
	return slices.Concat(walkBack(prev, from, prev[s]), []string{s})
}
