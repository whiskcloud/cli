package whisk

import "github.com/spf13/cobra"

func accessCommand() *cobra.Command {
	return &cobra.Command{Use: "access", Short: "Who can open the app"}
}

func accessGrantCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "grant --group <name> | --user <email> | --everyone [--audience team|customer]",
		Short: "Let a group, a person or everyone open the app (a person approves it)",
		Long:  personOnly("Let a group, a person or everyone open the app."),
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func accessRevokeCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "revoke --group <name> | --user <email> | --everyone [--audience team|customer]",
		Short: "Stop a group, a person or everyone opening the app (a person approves it)",
		Long:  personOnly("Stop a group, a person or everyone opening the app."),
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func accessSetCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "set --only <me|email|group|everyone> [--only ...] [--audience team|customer]",
		Short: "Make these the only ones who can open the app, in one change (a person approves it)",
		Long:  personOnly("Make the people and groups named with --only the only ones who can open the app, in one change.\nme is you; everyone is everyone in the business."),
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
