package whisk

import (
	"slices"
	"strings"

	"github.com/samber/lo"
)

type RefGroup struct {
	Name     string       `json:"name"`
	Short    string       `json:"short"`
	Commands []RefCommand `json:"commands"`
}

type RefCommand struct {
	Usage string    `json:"usage"`
	Short string    `json:"short"`
	Flags []RefFlag `json:"flags,omitempty"`
}

type RefFlag struct {
	Name  string `json:"name"`
	Usage string `json:"usage"`
}

var refLeftOut = map[string]bool{"operator": true, "completion": true, "help": true}

type refFlagFact struct {
	name, kind, usage string
	hidden            bool
}

func refFlagsOf(facts []refFlagFact) []RefFlag {
	flags := lo.FilterMap(facts, func(f refFlagFact, _ int) (RefFlag, bool) {
		typed := lo.Ternary(f.kind != "bool", " "+f.kind, "")
		return RefFlag{Name: "--" + f.name + typed, Usage: f.usage}, !f.hidden && f.name != "help"
	})
	return lo.Ternary(len(flags) == 0, nil, flags)
}

func sortedGroups(groups []RefGroup) []RefGroup {
	if len(groups) == 0 {
		return nil
	}
	return slices.SortedFunc(slices.Values(groups), func(a, b RefGroup) int { return strings.Compare(a.Name, b.Name) })
}

func listedUnder(name string, hidden bool) bool {
	return !hidden && name != "help"
}

func referenced(name string, hidden bool) bool {
	return !hidden && !refLeftOut[name]
}
