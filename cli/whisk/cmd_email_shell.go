//purity:shell
package whisk

import (
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func emailCmd(s *session) *cobra.Command {
	email := &cobra.Command{Use: "email", Short: "The mail the app sends"}
	status := emailStatusCommand(func(cmd *cobra.Command, args []string) error { return s.emailStatus(args[0]) })
	email.AddCommand(status, emailHeldCmd(s), emailDomainsCmd(s))
	return email
}

func (s *session) emailStatus(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	send, err := api.Call(s.ctx, client, endpoints.GetEmailSend, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "send": send}, func(w io.Writer) { s.printBlocks(w, emailSendBlocks(send, time.Local)) })
	return nil
}

func emailHeldCmd(s *session) *cobra.Command {
	c := emailHeldCommand(func(cmd *cobra.Command, args []string) error {
		env, _ := cmd.Flags().GetString("env")
		html, _ := cmd.Flags().GetBool("html")
		return s.emailHeld(args, env, html)
	})
	c.Flags().String("env", "", "one preview's held mail, by its environment name (preview:<branch>)")
	c.Flags().Bool("html", false, "show the message's HTML instead of its text")
	return c
}

func (s *session) emailHeld(args []string, env string, html bool) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	id, one := heldTarget(args)
	if one {
		return s.emailHeldOne(client, org, app, id, html)
	}
	list, err := api.Send(s.ctx, client, endpoints.ListHeldEmails, endpoints.HeldEmailsQuery{Env: env}, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "emails": list.Items}, func(w io.Writer) { s.printBlocks(w, heldEmailsBlocks(list.Items, time.Local)) })
	return nil
}

func (s *session) emailHeldOne(client *api.Client, org, app, id string, html bool) error {
	m, err := api.Call(s.ctx, client, endpoints.GetHeldEmail, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "email": m}, func(w io.Writer) { s.printBlocks(w, heldEmailBlocks(m, html, time.Local)) })
	return nil
}
