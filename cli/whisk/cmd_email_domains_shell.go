//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func emailDomainsCmd(s *session) *cobra.Command {
	domains := emailDomainsCommand()
	domains.AddCommand(emailDomainsListCmd(s), emailDomainsAddCmd(s), emailDomainsVerifyCmd(s), emailDomainsSetCmd(s), emailDomainsRemoveCmd(s))
	return domains
}

func (s *session) emailDomainNamed(client *api.Client, org, name, fix string) (api.EmailDomain, error) {
	all, err := client.EmailDomains(s.ctx, org)
	if err != nil {
		return api.EmailDomain{}, wrap(err)
	}
	d, ok := findEmailDomain(all, name)
	if !ok {
		return api.EmailDomain{}, emailDomainNotFound(org, emailDomainName(name), fix)
	}
	return d, nil
}

func emailDomainsListCmd(s *session) *cobra.Command {
	return emailDomainsListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		all, err := client.EmailDomains(s.ctx, org)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "domains": all}, func(w io.Writer) { s.printBlocks(w, emailDomainListBlocks(org, all, time.Local)) })
		return nil
	})
}

func emailDomainsAddCmd(s *session) *cobra.Command {
	return emailDomainsAddCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		d, err := api.Send(s.ctx, client, endpoints.AddEmailDomain, apitypes.AddEmailDomainRequest{Domain: emailDomainName(args[0])}, org)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "domain": d, "records": emailDomainRecords(d)}, func(w io.Writer) { s.printBlocks(w, emailDomainBlocks(d)) })
		return nil
	})
}

func emailDomainsVerifyCmd(s *session) *cobra.Command {
	return emailDomainsVerifyCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		name := emailDomainName(args[0])
		found, err := s.emailDomainNamed(client, org, name, "Run whisk email domains add "+name+" first; whisk email domains list shows the sending domains.")
		if err != nil {
			return err
		}
		d, err := api.Call(s.ctx, client, endpoints.VerifyEmailDomain, org, found.ID)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "domain": d, "records": emailDomainRecords(d)}, func(w io.Writer) { s.printBlocks(w, emailDomainBlocks(d)) })
		return nil
	})
}

func emailDomainsSetCmd(s *session) *cobra.Command {
	cmd := emailDomainsSetCommand(s.setEmailDomain)
	cmd.Flags().String("only-app", "", "the one app that sends from this domain")
	cmd.Flags().Bool("every-app", false, "let every app of the business send from this domain")
	cmd.Flags().String("default-from", "", `the sender when an app names none, such as "Acme <hello@acme.com>"`)
	cmd.Flags().Bool("no-default", false, "stop using this domain when an app names no sender")
	cmd.MarkFlagsMutuallyExclusive("only-app", "every-app")
	cmd.MarkFlagsMutuallyExclusive("default-from", "no-default")
	return cmd
}

func (s *session) setEmailDomain(cmd *cobra.Command, args []string) error {
	app, _ := cmd.Flags().GetString("only-app")
	everyApp, _ := cmd.Flags().GetBool("every-app")
	from, _ := cmd.Flags().GetString("default-from")
	noDefault, _ := cmd.Flags().GetBool("no-default")
	in, asked := emailDomainUse(app, everyApp, from, noDefault, cmd.Flags().Changed("only-app"), cmd.Flags().Changed("default-from"))
	if !asked {
		return output.New("INVALID_REQUEST", "Nothing to change was named.", "Pass --only-app, --every-app, --default-from or --no-default.", nil)
	}
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	named, err := s.emailDomainNamed(client, org, args[0], "whisk email domains list shows the sending domains.")
	if err != nil {
		return err
	}
	d, err := api.Send(s.ctx, client, endpoints.PatchEmailDomain, in, org, named.ID)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "domain": d}, func(w io.Writer) { fmt.Fprintln(w, emailDomainSays(d)) })
	return nil
}

func emailDomainsRemoveCmd(s *session) *cobra.Command {
	return emailDomainsRemoveCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		d, err := s.emailDomainNamed(client, org, args[0], "whisk email domains list shows the sending domains.")
		if err != nil {
			return err
		}
		if err := api.Exec(s.ctx, client, endpoints.DeleteEmailDomain, org, d.ID); err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "domain": d.Domain, "removed": true}, func(w io.Writer) {
			s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("Removed %s. Nothing is sent from it now; its DNS records can be deleted.", d.Domain)}})
		})
		return nil
	})
}
