package whisk

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/apitypes"
)

func linkCmdsLinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "link <caller> <target> [why]",
		Short: "Let one of the business's apps call another, with no deploy; why is shown to the person who approves it",
		Args:  cobra.RangeArgs(2, 3),
		RunE:  run,
	}
}

func linkCmdsLinksCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "links",
		Short: "List the links between the business's apps",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func linkCmdsApproveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "approve <id>",
		Short: "Approve a proposed link, so its calls pass",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func linkCmdsUnlinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "unlink <id>",
		Short: "Remove a link; its calls are refused at once",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func linkStateText(l apitypes.AppLink) string {
	if l.State == apitypes.AppLinkApproved {
		return "approved: calls pass"
	}
	return "waiting for a person of the business to approve it"
}

func linkLine(l apitypes.AppLink) string {
	return fmt.Sprintf("%s  %s may call %s  %s", l.ID, l.Caller, l.Target, linkStateText(l))
}

func linksText(links []apitypes.AppLink) string {
	if len(links) == 0 {
		return "The business's apps have no links. Link two with: whisk link <caller> <target>\n"
	}
	return strings.Join(lo.Map(links, func(l apitypes.AppLink, _ int) string { return linkLine(l) }), "\n") + "\n"
}

func linkedText(l apitypes.AppLink) string {
	if l.State == apitypes.AppLinkApproved {
		return fmt.Sprintf("%s may call %s now, with no deploy. Remove it with: whisk unlink %s\n", l.Caller, l.Target, l.ID)
	}
	return fmt.Sprintf("Proposed %s calling %s (%s). A person of the business approves it on the Approvals page or with: whisk links approve %s\n", l.Caller, l.Target, l.ID, l.ID)
}

func linkReason(args []string) string {
	return strings.Join(lo.Drop(args, 2), " ")
}
