package whisk

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func orgDomainBusinessCommand() *cobra.Command {
	return &cobra.Command{Use: "business", Short: "The business's own domain: every app at <app>.<domain>"}
}

func orgDomainShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show the business's domain and where each app answers on it",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func orgDomainAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <domain>",
		Short: "Use a domain for every app and print the DNS records it needs",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func orgDomainVerifyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "verify",
		Short: "Check the DNS records; every app then answers on the domain",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func orgDomainRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove",
		Short: "Stop using the domain; the apps keep their Whisk addresses",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func orgDomainBlocks(d api.OrgDomain) []reportBlock {
	if d.Verified {
		return slices.Concat(
			[]reportBlock{{Text: fmt.Sprintf("%s is verified. Every app answers at <app>.%s:", d.Domain, d.Domain)}},
			lo.Map(d.Apps, func(a apitypes.OrgDomainApp, _ int) reportBlock { return reportBlock{Text: "  " + a.URL} }),
		)
	}
	records := []reportBlock{
		{Text: "Create these DNS records, then run whisk domains business verify:"},
		{Header: []string{"TYPE", "NAME", "VALUE"}, Rows: [][]string{
			{"TXT", orDash(d.TXTRecord), orDash(d.TXTValue)},
			{"CNAME", orDash(d.CNAMERecord), orDash(d.CNAMETarget)},
		}},
	}
	if len(d.Addresses) > 0 {
		return slices.Concat(records, []reportBlock{{Text: fmt.Sprintf("If the DNS provider cannot make a wildcard CNAME, use A (IPv4) or AAAA (IPv6) records for %s to %s instead. On Cloudflare, leave the proxy off.", d.CNAMERecord, strings.Join(d.Addresses, ", "))}})
	}
	return records
}

func orgDomainRecords(d api.OrgDomain) []map[string]string {
	if d.Verified {
		return []map[string]string{}
	}
	return []map[string]string{
		{"type": "TXT", "name": d.TXTRecord, "value": d.TXTValue},
		{"type": "CNAME", "name": d.CNAMERecord, "value": d.CNAMETarget},
	}
}

func firstOrgDomain(all []api.OrgDomain) (api.OrgDomain, bool) {
	if len(all) == 0 {
		return api.OrgDomain{}, false
	}
	return all[0], true
}

func noOrgDomain(org string) error {
	return output.New("NOT_FOUND", org+" has no domain of its own.", "Run whisk domains business add <domain> first.", nil)
}
