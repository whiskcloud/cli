package states

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/whisk-run/contract/over"
)

type Machine struct {
	Name          string
	Table, Column string
	Starts        []string
	Moves         map[string][]string
}

func (m Machine) States() []string {
	froms := slices.Sorted(maps.Keys(m.Moves))
	tos := over.Flat(froms, func(s string) []string { return m.Moves[s] })
	return slices.Sorted(maps.Keys(over.Set(slices.Concat(m.Starts, froms, tos))))
}

func (m Machine) Pairs() [][2]string {
	pairs := m.edges(slices.Sorted(maps.Keys(m.Moves)))
	return slices.SortedFunc(slices.Values(pairs), func(a, b [2]string) int { return strings.Compare(a[0]+"\x00"+a[1], b[0]+"\x00"+b[1]) })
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
	fresh := over.Keep(frontier, func(s string) bool { return !seen[s] })
	if len(fresh) == 0 {
		return seen
	}
	next := over.Flat(fresh, func(s string) []string { return m.Moves[s] })
	return m.reach(next, over.Set(slices.Concat(slices.Sorted(maps.Keys(seen)), fresh)))
}

func (m Machine) edges(from []string) [][2]string {
	return over.Flat(from, func(s string) [][2]string {
		return over.Map(m.Moves[s], func(t string) [2]string { return [2]string{s, t} })
	})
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
	added := over.Keep(slices.Sorted(maps.Keys(grown)), func(s string) bool {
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
