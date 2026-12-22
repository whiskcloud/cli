package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func customersCommand() *cobra.Command {
	return &cobra.Command{Use: "customers", Short: "Customers of an app that declares customer_identity"}
}

func customersListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's customers and whether strangers may register",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func customersInviteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "invite <email> [--name n] [--email]",
		Short: "Invite a customer; prints the invite_url, and with --email Whisk emails it to them",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func customersRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <email>",
		Short: "Remove a customer and their access to the app",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func findCustomer(list []api.Customer, email string) (api.Customer, bool) {
	for _, c := range list {
		if strings.EqualFold(c.Email, strings.TrimSpace(email)) {
			return c, true
		}
	}
	return api.Customer{}, false
}

func customerBlocks(items []api.Customer, signup bool, loc *time.Location) []reportBlock {
	return slices.Concat(customerList(items, loc), []reportBlock{{Text: signupLine(signup)}})
}

func customerList(items []api.Customer, loc *time.Location) []reportBlock {
	if len(items) == 0 {
		return []reportBlock{{Text: "No customers yet. Invite one with whisk customers invite <email>."}}
	}
	return []reportBlock{{Header: []string{"EMAIL", "NAME", "STATUS", "LAST SEEN"}, Rows: lo.Map(items, func(c api.Customer, _ int) []string {
		return []string{c.Email, orDash(c.Name), string(c.Status), atIn(loc, c.LastSeenAt)}
	})}}
}

func signupLine(signup bool) string {
	if signup {
		return "Strangers may register themselves; switch that off in the dashboard."
	}
	return "Invitation only; the dashboard switch opens self-registration."
}

func customerInvitedBlocks(c api.Customer, emailed bool) []reportBlock {
	invited := reportBlock{Text: fmt.Sprintf("Invited %s (%s).", c.Email, c.Status)}
	switch {
	case emailed:
		return []reportBlock{invited, {Text: "Emailed them the invitation: " + c.InviteURL}}
	case c.InviteURL != "":
		return []reportBlock{invited, {Text: "Send them this link: " + c.InviteURL}}
	}
	return []reportBlock{invited}
}

func notACustomer(email, app string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a customer of %s.", email, app), "whisk customers list shows who is.", map[string]any{"email": email, "app": app})
}

func customerStatusCommand(use, short string, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   use + " <email>",
		Short: short,
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}
