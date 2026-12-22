package whisk

import (
	"strings"

	"github.com/samber/lo"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
)

func inboxAddressesCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "addresses",
		Short: "Named addresses the app receives at, such as one per customer",
		Long: `Lists the app's named addresses, a page at a time (--cursor for the next, --name for one). Each name reaches the app as <name>.<app>.<business> at
Whisk's receiving domain and as <name>@ each of the business's verified receiving domains, and
each delivery carries the name and label it came to. Once an app has a name, its own domains take
mail only for its names. The app's code creates them itself with its service token, through the
same API (GET, POST and DELETE /v1/orgs/<org>/apps/<app>/inbox/addresses).`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func inboxAddressAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <name>",
		Short: "Create a named address, such as northside",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func inboxAddressRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <id>",
		Short: "Stop a named address receiving mail (by id, from whisk inbox addresses)",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func inboxAddressesText(list []apitypes.InboxAddress) string {
	if len(list) == 0 {
		return "No named addresses. Create one with whisk inbox addresses add <name> --label <what it is for>.\n"
	}
	return strings.Join(lo.Map(list, func(a apitypes.InboxAddress, _ int) string {
		return a.Name + "  " + a.Label + "  (" + a.ID + ")\n  " + strings.Join(a.Addresses, "\n  ")
	}), "\n") + "\n"
}

func nextAddressesText(next string) string {
	if next == "" {
		return ""
	}
	return "More: whisk inbox addresses --cursor " + next + "\n"
}
