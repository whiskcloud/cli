//purity:shell

package whisk

import (
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func Reference(root *cobra.Command) []RefGroup {
	tops := lo.Filter(root.Commands(), func(top *cobra.Command, _ int) bool { return referenced(top.Name(), top.Hidden) })
	return sortedGroups(lo.Map(tops, func(top *cobra.Command, _ int) RefGroup {
		return RefGroup{Name: top.Name(), Short: top.Short, Commands: refCommands(top)}
	}))
}

func refCommands(cmd *cobra.Command) []RefCommand {
	own := ownReference(cmd)
	subs := slices.SortedFunc(slices.Values(cmd.Commands()), func(a, b *cobra.Command) int { return strings.Compare(a.Name(), b.Name()) })
	below := lo.FlatMap(subs, func(sub *cobra.Command, _ int) []RefCommand { return refSubcommands(sub) })
	return slices.Concat(own, below)
}

func refSubcommands(sub *cobra.Command) []RefCommand {
	shown := listedUnder(sub.Name(), sub.Hidden)
	if shown {
		return refCommands(sub)
	}
	return nil
}

func ownReference(cmd *cobra.Command) []RefCommand {
	runs := cmd.Runnable()
	if runs {
		return []RefCommand{{Usage: strings.TrimSuffix(cmd.UseLine(), " [flags]"), Short: cmd.Short, Flags: refFlags(cmd)}}
	}
	return nil
}

func refFlags(cmd *cobra.Command) []RefFlag {
	facts := lo.Map(flagsOf(cmd.LocalNonPersistentFlags()), func(f *pflag.Flag, _ int) refFlagFact {
		return refFlagFact{name: f.Name, kind: f.Value.Type(), usage: f.Usage, hidden: f.Hidden}
	})
	return refFlagsOf(facts)
}
