//purity:shell

package whisk

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func customersCmd(s *session) *cobra.Command {
	customers := customersCommand()

	list := customersListCommand(s.listCustomers)
	invite := customersInviteSub(s)
	block := customerStatusSub(s, "block", "Block a customer; they are signed out on their next request", "blocked", "Blocked")
	unblock := customerStatusSub(s, "unblock", "Let a blocked customer in again", "active", "Unblocked")
	remove := customersRemoveCommand(s.removeCustomer)

	customers.AddCommand(list, invite, block, unblock, remove)
	return customers
}

func (s *session) listCustomers(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	pool, err := client.ListCustomers(s.ctx, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "customers": pool.Items, "signup": pool.Signup}, func(w io.Writer) { s.printBlocks(w, customerBlocks(pool.Items, pool.Signup, time.Local)) })
	return nil
}

func customersInviteSub(s *session) *cobra.Command {
	invite := customersInviteCommand(s.runCustomerInvite)
	invite.Flags().String("name", "", "the person's name")
	invite.Flags().Bool("email", false, "Whisk emails them the invitation (once a day at most)")
	return invite
}

func (s *session) runCustomerInvite(cmd *cobra.Command, args []string) error {
	emailed, _ := cmd.Flags().GetBool("email")
	return s.inviteCustomer(args[0], flagText(cmd, "name"), emailed)
}

func customerStatusSub(s *session, use, short, status, verb string) *cobra.Command {
	return customerStatusCommand(use, short, func(_ *cobra.Command, args []string) error {
		return s.setCustomerStatus(args[0], status, verb)
	})
}

func (s *session) removeCustomer(cmd *cobra.Command, args []string) error {
	org, app, client, c, err := s.customerByEmail(args[0])
	if err != nil {
		return err
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteCustomer, org, app, c.ID); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "email": c.Email, "removed": true}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("Removed %s from %s.", c.Email, app)}})
	})
	return nil
}

func (s *session) inviteCustomer(email, name string, emailed bool) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	c, err := api.Send(s.ctx, client, endpoints.InviteCustomer, apitypes.InviteCustomerRequest{Email: strings.TrimSpace(email), Name: name}, org, app)
	if err != nil {
		return wrap(err)
	}
	if err := s.emailInvite(emailed, client, org, app, c.ID); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "customer": c, "invite_url": c.InviteURL, "emailed": emailed}, func(w io.Writer) {
		s.printBlocks(w, customerInvitedBlocks(c, emailed))
	})
	return nil
}

func (s *session) emailInvite(emailed bool, client *api.Client, org, app, id string) error {
	if !emailed {
		return nil
	}
	_, err := api.Call(s.ctx, client, endpoints.EmailCustomerInvite, org, app, id)
	return err
}

func (s *session) setCustomerStatus(email, status, verb string) error {
	org, app, client, found, err := s.customerByEmail(email)
	if err != nil {
		return err
	}
	c, err := api.Send(s.ctx, client, endpoints.PatchCustomer, apitypes.PatchCustomerRequest{Status: status}, org, app, found.ID)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "customer": c}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("%s %s (%s). It takes effect on their next request.", verb, c.Email, c.Status)}})
	})
	return nil
}

func (s *session) customerByEmail(email string) (string, string, *api.Client, api.Customer, error) {
	org, app, err := s.target()
	if err != nil {
		return org, app, nil, api.Customer{}, err
	}
	client, _, err := s.client()
	if err != nil {
		return org, app, client, api.Customer{}, err
	}
	pool, err := client.ListCustomers(s.ctx, org, app)
	if err != nil {
		return org, app, client, api.Customer{}, wrap(err)
	}
	c, ok := findCustomer(pool.Items, email)
	if !ok {
		return org, app, client, c, notACustomer(email, app)
	}
	return org, app, client, c, nil
}
