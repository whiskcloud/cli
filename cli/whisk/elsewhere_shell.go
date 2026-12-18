//purity:shell

package whisk

import (
	"slices"

	"github.com/samber/lo"
	"github.com/spf13/cobra"
)

func commandPaths(c *cobra.Command) []string {
	return slices.Concat([]string{c.CommandPath()}, lo.FlatMap(c.Commands(), func(k *cobra.Command, _ int) []string { return commandPaths(k) }))
}

func groupCommands(c *cobra.Command) []*cobra.Command {
	return slices.Concat(lo.Ternary(c.HasSubCommands() && !c.Runnable(), []*cobra.Command{c}, nil),
		lo.FlatMap(c.Commands(), func(k *cobra.Command, _ int) []*cobra.Command { return groupCommands(k) }))
}

func withElsewhere(build func(*session) *cobra.Command) func(*session) *cobra.Command {
	return func(s *session) *cobra.Command {
		root := build(s)
		lo.ForEach(aliasesFor(commandPaths(root)), func(a commandAlias, _ int) { addAlias(root, a) })
		paths := commandPaths(root)
		lo.ForEach(groupCommands(root), func(g *cobra.Command, _ int) {
			g.Args = func(cmd *cobra.Command, args []string) error { return unknownWord(cmd.CommandPath(), args, paths) }
			g.RunE = func(cmd *cobra.Command, _ []string) error { return cmd.Help() }
		})
		return root
	}
}

func addAlias(root *cobra.Command, a commandAlias) {
	c, _, err := root.Find(a.Path)
	if err != nil {
		return
	}
	c.Aliases = slices.Concat(c.Aliases, []string{a.Alias})
}
