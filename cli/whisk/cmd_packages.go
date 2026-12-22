package whisk

import "github.com/spf13/cobra"

func packagesCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "packages",
		Short: "Check the package versions a change adds before deploying them",
	}
}
