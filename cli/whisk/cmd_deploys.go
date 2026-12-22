package whisk

import "github.com/spf13/cobra"

func deploysCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: "deploys", Aliases: []string{"builds"}, Short: "Deploys of the app, each with its build",
		Long: `Deploys of the app, each with its build. With no subcommand, whisk deploys lists them as
whisk deploys list does, and takes its flags (--limit, --env).`, Args: groupArgs, RunE: run}
}

func deploysListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list [--env production|preview:<branch>]",
		Short: "List recent deploys, newest first",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func deploysRebuildCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "rebuild [--env name]",
		Short: "Build the live version again and deploy it, so it carries what a build gets now",
		Long: `Builds the environment's live commit again and deploys it, with no push. A build carries the
platform's engines and its base image as they were when it ran, so this is how a version already
live picks up an engine fix or a base image's fixes without a change of its own.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}
