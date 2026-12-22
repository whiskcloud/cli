//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func settingsCmd(s *session) *cobra.Command {
	settings := settingsCommand()
	settings.AddCommand(
		settingsVerbCmd(s, "set", "set <key> <value>", "Set a top-level key to a YAML value, such as always_on true or calls '[orders]'; null removes it", cobra.ExactArgs(2)),
		settingsVerbCmd(s, "add", "add <key> <item>...", "Add items to a list, such as accepted_callers website", cobra.MinimumNArgs(2)),
		settingsVerbCmd(s, "remove", "remove <key> <item>...", "Remove items from a list", cobra.MinimumNArgs(2)),
	)
	return settings
}

func settingsVerbCmd(s *session, verb, use, short string, args cobra.PositionalArgs) *cobra.Command {
	return settingsVerbCommand(use, short, args, func(cmd *cobra.Command, args []string) error {
		value, err := settingValue(args[0], settingValueText(verb, args))
		if err != nil {
			return err
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		out, err := api.Send(s.ctx, client, endpoints.ChangeWhiskYAML, settingsChange(verb, args, value), org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"commit": out.Commit, "changed": out.Changed, "deploy_id": out.DeployID, "in_place": out.InPlace}, func(w io.Writer) {
			fmt.Fprintln(w, settingsLine(org, app, out))
		})
		return nil
	})
}

func settingValue(key, raw string) (any, error) {
	var v any
	if err := yaml.Unmarshal([]byte(raw), &v); err != nil {
		return nil, output.New("INVALID_REQUEST", "The value for "+key+" is not YAML: "+err.Error()+".",
			"Quote it for the shell, such as whisk settings set calls '[orders, stock]'.", map[string]any{"key": key})
	}
	return v, nil
}
