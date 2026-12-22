package whisk

import (
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func restartDeploy(recent []api.Deploy) (api.Deploy, bool) {
	for _, d := range recent {
		if d.Environment == "" || d.Environment == "production" {
			return d, true
		}
	}
	return api.Deploy{}, false
}

func restartCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "restart [<app>]",
		Short: "Start the live version again in a new container, without building",
		Args:  cobra.MaximumNArgs(1),
		RunE:  run,
	}
}
