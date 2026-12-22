package whisk

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func emailDomainName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.TrimPrefix(name, "@")
	name = strings.TrimSuffix(name, ".")
	return strings.ToLower(strings.TrimSpace(name))
}

func findEmailDomain(all []api.EmailDomain, name string) (api.EmailDomain, bool) {
	want := emailDomainName(name)
	for _, d := range all {
		if want != "" && emailDomainName(d.Domain) == want {
			return d, true
		}
	}
	return api.EmailDomain{}, false
}

func emailDomainRecords(d api.EmailDomain) []map[string]string {
	if d.Status != apitypes.EmailDomainPending {
		return []map[string]string{}
	}
	out := make([]map[string]string, len(d.DNSRecords))
	for i, r := range d.DNSRecords {
		out[i] = map[string]string{"type": r.Type, "name": r.Name, "value": r.Value}
		if r.Host != "" {
			out[i]["host"] = r.Host
		}
	}
	return out
}

func emailDomainSays(d api.EmailDomain) string {
	who := "the business's apps send"
	if d.App != "" {
		who = d.App + " alone sends"
	}
	switch d.Status {
	case apitypes.EmailDomainVerified:
		if d.DefaultFrom != "" {
			return fmt.Sprintf("%s is verified: %s from any address at it, and as %s when a message names no sender.", d.Domain, who, d.DefaultFrom)
		}
		return fmt.Sprintf("%s is verified: %s from any address at it.", d.Domain, who)
	case apitypes.EmailDomainPending:
		return fmt.Sprintf("%s is pending: its DNS records are not verified yet.", d.Domain)
	case apitypes.EmailDomainPaused:
		return fmt.Sprintf("%s is paused: nothing is sent from it (bounce rate %.1f%%, complaint rate %.2f%%). An owner resumes it in the dashboard under Settings, Email, once the cause is fixed.",
			d.Domain, d.BounceRate*100, d.ComplaintRate*100)
	}
	return fmt.Sprintf("%s is %s.", d.Domain, d.Status)
}

func printEmailDomain(p output.Printer, w io.Writer, d api.EmailDomain) {
	records := emailDomainRecords(d)
	if d.Status != apitypes.EmailDomainPending {
		fmt.Fprintln(w, emailDomainSays(d))
		return
	}
	if len(records) == 0 {
		fmt.Fprintf(w, "%s has no records to publish; run whisk email domains verify %s.\n", d.Domain, d.Domain)
		return
	}
	fmt.Fprintf(w, "Create these DNS records for %s, then run whisk email domains verify %s:\n", d.Domain, d.Domain)
	rows := make([][]string, len(records))
	for i, r := range records {
		rows[i] = []string{r["type"], orDash(r["host"]), orDash(r["name"]), orDash(r["value"])}
	}
	p.Table(w, []string{"TYPE", "HOST", "NAME", "VALUE"}, rows)
}

func emailDomainNotFound(org, name, fix string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a sending domain of %s.", name, org), fix, map[string]any{"domain": name})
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
	return &cobra.Command{
		Use:   "list",
		Short: "List the business's sending domains and where each stands",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := client.EmailDomains(s.ctx, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "domains": all}, func(w io.Writer) {
				if len(all) == 0 {
					fmt.Fprintf(w, "%s has no sending domains; add one with whisk email domains add <domain>.\n", org)
					return
				}
				rows := make([][]string, len(all))
				for i, d := range all {
					verified := "-"
					if !d.VerifiedAt.IsZero() {
						verified = d.VerifiedAt.Local().Format(time.DateTime)
					}
					rows[i] = []string{d.Domain, string(d.Status), orDash(d.App), verified}
				}
				s.printer.Table(w, []string{"DOMAIN", "STATUS", "APP", "VERIFIED"}, rows)
			})
			return nil
		},
	}
}

func emailDomainsAddCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "add <domain>",
		Short: "Send the business's mail from a domain of its own and print the DNS records it needs",
		Long: `Registers the domain for sending and prints the DNS records to create at its DNS host: DKIM,
SPF and the return path's MX, each with its host as a DNS provider's form takes it and its full
name. Use a subdomain such as mail.yourbusiness.com, so the records leave the domain's own mail
alone. Run whisk email domains verify <domain> once they are published.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			d, err := api.Send(s.ctx, client, endpoints.AddEmailDomain, apitypes.AddEmailDomainRequest{Domain: emailDomainName(args[0])}, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "domain": d, "records": emailDomainRecords(d)}, func(w io.Writer) { printEmailDomain(s.printer, w, d) })
			return nil
		},
	}
}

func emailDomainsVerifyCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "verify <domain>",
		Short: "Check a sending domain's DNS records; it is verified once they are published",
		Long: `Asks the mail provider whether the domain's records are in place. Until they are, it answers
DOMAIN_UNVERIFIED with the records in details; DNS can take up to an hour to appear.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			name := emailDomainName(args[0])
			d, err := s.emailDomainNamed(client, org, name, "Run whisk email domains add "+name+" first; whisk email domains list shows the sending domains.")
			if err != nil {
				return err
			}
			d, err = api.Call(s.ctx, client, endpoints.VerifyEmailDomain, org, d.ID)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "domain": d, "records": emailDomainRecords(d)}, func(w io.Writer) { printEmailDomain(s.printer, w, d) })
			return nil
		},
	}
}

func emailDomainUse(app string, everyApp bool, from string, noDefault, appGiven, fromGiven bool) (apitypes.PatchEmailDomainRequest, bool) {
	var none string
	in := apitypes.PatchEmailDomainRequest{}
	switch {
	case everyApp:
		in.App = &none
	case appGiven:
		in.App = &app
	}
	switch {
	case noDefault:
		in.DefaultFrom = &none
	case fromGiven:
		in.DefaultFrom = &from
	}
	return in, in.App != nil || in.DefaultFrom != nil
}

func emailDomainsSetCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "set <domain>",
		Short: "Choose which app sends from a domain, and the address mail comes from when an app names none",
		Long: `--only-app limits the domain to one app; --every-app gives it back to the whole business. Limiting
it is refused with CONFLICT while other apps still send from it. --default-from names the sender
of mail whose app names none: on a domain of the whole business it is every app's, and on one app's
domain it is that app's and wins there. --no-default clears it. DNS records and verification stay.`,
		Example: `  whisk email domains set acme.com --default-from "Acme <hello@acme.com>"
  whisk email domains set clinic.com --only-app clinic`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func emailDomainsRemoveCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <domain>",
		Short: "Stop sending from a domain; apps naming a from address at it are refused",
		Long: `Removes the sending domain with exactly the name given. Mail whose from address is at it is
refused from then on, so change the apps first. It cannot be undone, so only a person may do it:
an agent identity is refused with AGENT_CATEGORY. The DNS records can be deleted afterwards.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
				fmt.Fprintf(w, "Removed %s. Nothing is sent from it now; its DNS records can be deleted.\n", d.Domain)
			})
			return nil
		},
	}
}
