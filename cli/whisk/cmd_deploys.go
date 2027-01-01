package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/status"
)

const deploysSearched = 200

func deploysCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: "deploys", Aliases: []string{"builds"}, Short: "Deploys of the app, each with its build",
		Long: `Deploys of the app, each with its build. With no subcommand, whisk deploys lists them as
whisk deploys list does, and takes its flags (--limit, --env, --status).`, Args: groupArgs, RunE: run}
}

func deploysListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list [--env production|preview:<branch>] [--status <status>]",
		Short: "List recent deploys, newest first",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func deploysAsked(wanted string, limit int) int {
	return lo.Ternary(anyStatus(wanted), limit, deploysSearched)
}

func anyStatus(wanted string) bool { return wanted == "" || wanted == "all" }

func deployStatusError(wanted string) error {
	if anyStatus(wanted) || status.Deploy(wanted).Valid() {
		return nil
	}
	names := lo.Map(status.Deploys(), func(d status.Deploy, _ int) string { return string(d) })
	return &output.Error{Code: "INVALID_REQUEST", Message: fmt.Sprintf("%q is not a deploy status.", wanted),
		Fix: "Pass --status with one of " + strings.Join(names, ", ") + ", or all.", Exit: output.ExitValidation}
}

func deploysIn(all []api.Deploy, wanted string, limit int) []api.Deploy {
	if anyStatus(wanted) {
		return all
	}
	return lo.Slice(lo.Filter(all, func(d api.Deploy, _ int) bool { return d.Status == status.Deploy(wanted) }), 0, limit)
}

func noDeploysIn(wanted, environment string) string {
	if anyStatus(wanted) {
		return noDeploys(environment)
	}
	return fmt.Sprintf("None of the newest %d deploys is %s.\n", deploysSearched, wanted)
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
