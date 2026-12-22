package whisk

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func emailDomainsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "domains",
		Short: "The business's own domains its apps send mail from",
		Long: `A sending domain lets the business's apps send from an address of its own, such as
orders@mail.yourbusiness.com, instead of the business's address on Whisk's domain. Add it, create
the DNS records it prints at the domain's DNS host, then verify it; an app's mail then names a
from address at it, or whisk email domains set makes one address the sender of mail that names none.
Adding, verifying, changing and removing need an owner or admin.`,
	}
}

func emailDomainsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the business's sending domains and where each stands",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func emailDomainsAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <domain>",
		Short: "Send the business's mail from a domain of its own and print the DNS records it needs",
		Long: `Registers the domain for sending and prints the DNS records to create at its DNS host: DKIM,
SPF and the return path's MX, each with its host as a DNS provider's form takes it and its full
name. Use a subdomain such as mail.yourbusiness.com, so the records leave the domain's own mail
alone. Run whisk email domains verify <domain> once they are published.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func emailDomainsVerifyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "verify <domain>",
		Short: "Check a sending domain's DNS records; it is verified once they are published",
		Long: `Asks the mail provider whether the domain's records are in place. Until they are, it answers
DOMAIN_UNVERIFIED with the records in details; DNS can take up to an hour to appear.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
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

func emailDomainsRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <domain>",
		Short: "Stop sending from a domain; apps naming a from address at it are refused",
		Long: `Removes the sending domain with exactly the name given. Mail whose from address is at it is
refused from then on, so change the apps first. It cannot be undone, so only a person may do it:
an agent identity is refused with AGENT_CATEGORY. The DNS records can be deleted afterwards.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func emailDomainName(raw string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(raw), "@"), ".")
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
	return lo.Map(d.DNSRecords, func(r apitypes.DNSRecord, _ int) map[string]string {
		if r.Host != "" {
			return map[string]string{"type": r.Type, "name": r.Name, "value": r.Value, "host": r.Host}
		}
		return map[string]string{"type": r.Type, "name": r.Name, "value": r.Value}
	})
}

func emailDomainSenders(app string) string {
	if app != "" {
		return app + " alone sends"
	}
	return "the business's apps send"
}

func emailDomainSays(d api.EmailDomain) string {
	switch d.Status {
	case apitypes.EmailDomainVerified:
		if d.DefaultFrom != "" {
			return fmt.Sprintf("%s is verified: %s from any address at it, and as %s when a message names no sender.", d.Domain, emailDomainSenders(d.App), d.DefaultFrom)
		}
		return fmt.Sprintf("%s is verified: %s from any address at it.", d.Domain, emailDomainSenders(d.App))
	case apitypes.EmailDomainPending:
		return fmt.Sprintf("%s is pending: its DNS records are not verified yet.", d.Domain)
	case apitypes.EmailDomainPaused:
		return fmt.Sprintf("%s is paused: nothing is sent from it (bounce rate %.1f%%, complaint rate %.2f%%). An owner resumes it in the dashboard under Settings, Email, once the cause is fixed.",
			d.Domain, d.BounceRate*100, d.ComplaintRate*100)
	}
	return fmt.Sprintf("%s is %s.", d.Domain, d.Status)
}

func emailDomainBlocks(d api.EmailDomain) []reportBlock {
	records := emailDomainRecords(d)
	if d.Status != apitypes.EmailDomainPending {
		return []reportBlock{{Text: emailDomainSays(d)}}
	}
	if len(records) == 0 {
		return []reportBlock{{Text: fmt.Sprintf("%s has no records to publish; run whisk email domains verify %s.", d.Domain, d.Domain)}}
	}
	return []reportBlock{
		{Text: fmt.Sprintf("Create these DNS records for %s, then run whisk email domains verify %s:", d.Domain, d.Domain)},
		{Header: []string{"TYPE", "HOST", "NAME", "VALUE"}, Rows: lo.Map(records, func(r map[string]string, _ int) []string {
			return []string{r["type"], orDash(r["host"]), orDash(r["name"]), orDash(r["value"])}
		})},
	}
}

func emailDomainListBlocks(org string, all []api.EmailDomain, loc *time.Location) []reportBlock {
	if len(all) == 0 {
		return []reportBlock{{Text: fmt.Sprintf("%s has no sending domains; add one with whisk email domains add <domain>.", org)}}
	}
	return []reportBlock{{Header: []string{"DOMAIN", "STATUS", "APP", "VERIFIED"}, Rows: lo.Map(all, func(d api.EmailDomain, _ int) []string {
		return []string{d.Domain, string(d.Status), orDash(d.App), verifiedAt(d.VerifiedAt, loc)}
	})}}
}

func verifiedAt(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(loc).Format(time.DateTime)
}

func emailDomainNotFound(org, name, fix string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a sending domain of %s.", name, org), fix, map[string]any{"domain": name})
}
