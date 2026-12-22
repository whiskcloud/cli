package whisk

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
)

func settingsVerbCommand(use, short string, args cobra.PositionalArgs, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: args, RunE: run}
}

func settingsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "settings",
		Short: "Change an app's whisk.yaml settings without a build",
		Long: "Changes a setting in the live app's whisk.yaml and applies it without building: Whisk commits the change\n" +
			"to the app's repository and starts the same image with it. Works on any app of the business you may manage,\n" +
			"so one app's agent can accept its callers in another app. Settings the image is built from (build, env,\n" +
			"static, b2b), its name, database, database_role and migrate still change only with a deploy.\n" +
			"Pull before you next push from a copy of that app.",
	}
}

func settingValueText(verb string, args []string) string {
	if verb == "set" && len(args) > 1 {
		return args[1]
	}
	return "null"
}

func settingsChange(verb string, args []string, value any) apitypes.WhiskYAMLChange {
	key := strings.TrimSpace(args[0])
	switch verb {
	case "add":
		return apitypes.WhiskYAMLChange{Add: map[string][]string{key: args[1:]}}
	case "remove":
		return apitypes.WhiskYAMLChange{Remove: map[string][]string{key: args[1:]}}
	}
	return apitypes.WhiskYAMLChange{Set: map[string]any{key: value}}
}

func settingsLine(org, app string, out apitypes.WhiskYAMLChanged) string {
	if len(out.Changed) == 0 {
		return org + "/" + app + "'s whisk.yaml already says that. Nothing changed."
	}
	line := "Changed " + strings.Join(out.Changed, ", ") + " in " + org + "/" + app + "'s whisk.yaml (commit " + shortSHA(out.Commit) + ")."
	if out.InPlace {
		return line + " Applied at once, with nothing restarted."
	}
	if out.DeployID == "" {
		return line + " It applies on the app's next deploy."
	}
	return line + " Applying it without a build as deploy " + out.DeployID + ": whisk deploys info " + out.DeployID
}
