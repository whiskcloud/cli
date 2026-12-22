//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func emailDomainsCmd(s *session) *cobra.Command {
	domains := &cobra.Command{
		Use:   "domains",
		Short: "The business's own domains its apps send mail from",
		Long: `A sending domain lets the business's apps send from an address of its own, such as
orders@mail.yourbusiness.com, instead of the business's address on Whisk's domain. Add it, create
the DNS records it prints at the domain's DNS host, then verify it; an app's mail then names a
from address at it, or whisk email domains set makes one address the sender of mail that names none.
Adding, verifying, changing and removing need an owner or admin.`,
	}
	domains.AddCommand(emailDomainsListCmd(s), emailDomainsAddCmd(s), emailDomainsVerifyCmd(s), emailDomainsSetCmd(s), emailDomainsRemoveCmd(s))
	return domains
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
