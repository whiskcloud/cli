package whisk

import (
	"strings"

	"github.com/whisk-run/contract/apitypes"
)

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
