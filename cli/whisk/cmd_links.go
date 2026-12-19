package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/apitypes"
)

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
