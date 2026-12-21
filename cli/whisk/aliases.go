package whisk

import (
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
)

func lookupNames() []string { return []string{"info", "show", "get"} }

func lookupAliasesFor(sub string, siblingNames []string) []string {
	return lo.Filter(lo.Uniq(slices.Concat(lookupsOf(sub), []string{pluralOf(sub)})), func(n string, _ int) bool { return n != "" && !slices.Contains(siblingNames, n) })
}

func lookupsOf(sub string) []string {
	return lo.Ternary(slices.Contains(lookupNames(), sub), lookupNames(), nil)
}

func pluralOf(sub string) string {
	return lo.Ternary(strings.HasSuffix(sub, "s"), "", sub+"s")
}

func siblingNames(subs []*cobra.Command) []string {
	return lo.FlatMap(subs, func(s *cobra.Command, _ int) []string { return append([]string{s.Name()}, s.Aliases...) })
}
