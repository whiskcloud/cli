package whisk

import (
	"slices"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
)

var lookupNames = []string{"info", "show", "get"}

func lookupAliasesFor(sub string, siblingNames []string) []string {
	if !slices.Contains(lookupNames, sub) {
		return nil
	}
	return lo.Filter(lookupNames, func(n string, _ int) bool { return !slices.Contains(siblingNames, n) })
}

func siblingNames(subs []*cobra.Command) []string {
	return lo.FlatMap(subs, func(s *cobra.Command, _ int) []string { return append([]string{s.Name()}, s.Aliases...) })
}
