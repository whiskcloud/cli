package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func waitsForPerson(terminal bool, askedOf apitypes.PersonRequestAskedOf) bool {
	return terminal && askedOf != apitypes.AskedOfOwners
}

func askedPerson(p api.PersonRequest) *output.Error {
	if p.AskedOf == apitypes.AskedOfOwners {
		return &output.Error{
			Code:    "NEEDS_HUMAN",
			Message: "The business's owners approve this before it happens: " + strings.Join(p.Summary, "; ") + ".",
			Fix: fmt.Sprintf("They were emailed a link to approve it, %s, and it waits 7 days. Tell the person it is waiting on them. Run whisk requests show %s to see whether they did.",
				p.URL, p.ID),
			Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
			Details: map[string]any{"url": p.URL, "request_id": p.ID, "summary": p.Summary, "expires_at": p.ExpiresAt, "asked_of": p.AskedOf},
		}
	}
	return &output.Error{
		Code:    "NEEDS_HUMAN",
		Message: "A person approves this before it happens: " + strings.Join(p.Summary, "; ") + ".",
		Fix: fmt.Sprintf("Show the person this link and ask them to approve it, signed in: %s. It waits 24 hours. Then run whisk requests show %s, or add --wait to wait for them.",
			p.URL, p.ID),
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": p.URL, "request_id": p.ID, "summary": p.Summary, "expires_at": p.ExpiresAt},
	}
}

func requestOutcome(p api.PersonRequest) error {
	switch p.Status {
	case apitypes.PersonRequestApproved:
		return nil
	case apitypes.PersonRequestFailed:
		if p.Error != nil {
			return &output.Error{Code: p.Error.Code, Message: p.Error.Message, Fix: p.Error.Fix, Docs: p.Error.Docs, Details: p.Error.Details}
		}
		return output.New("PLATFORM_UNAVAILABLE", "The change was approved but could not be made.", "Run the command again for a new request.", map[string]any{"request_id": p.ID})
	case apitypes.PersonRequestDeclined, apitypes.PersonRequestExpired:
		return output.New("REQUEST_CLOSED", "This request "+closedBecause(p)+", so nothing changed.",
			"If the change is still wanted, run the command again for a new request and show the person its link.", map[string]any{"request_id": p.ID, "status": p.Status})
	case apitypes.PersonRequestPending:
	}
	return askedPerson(p)
}

func closedBecause(p api.PersonRequest) string {
	if p.Status != apitypes.PersonRequestExpired {
		return "was declined"
	}
	if p.AskedOf == apitypes.AskedOfOwners {
		return "waited 7 days without an answer"
	}
	return "waited 24 hours without an answer"
}

func approvedText(p api.PersonRequest, m api.Member, unread error) string {
	link := lo.Ternary(unread == nil && m.InviteURL != "", fmt.Sprintf("Send them this link: %s\n", m.InviteURL), "")
	return fmt.Sprintf("Approved by %s: %s.\n", orDash(p.DecidedBy), strings.Join(p.Summary, "; ")) + link
}

func requestsCommand() *cobra.Command {
	return &cobra.Command{Use: "requests", Short: "Changes waiting for a person to approve them"}
}

func requestsShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id> [--wait]",
		Short: "Where a change you asked a person to approve stands",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}
