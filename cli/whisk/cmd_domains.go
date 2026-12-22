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
	"github.com/whisk-run/contract/apitypes"
)

func domainsCommand() *cobra.Command {
	return &cobra.Command{Use: "domains", Short: "Custom hostnames of the app"}
}

func domainsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's hostnames and their verification state",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func domainsAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <hostname>",
		Short: "Attach a custom hostname and print the DNS records it needs",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func domainsVerifyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "verify <hostname>",
		Short: "Check the DNS records and issue the certificate",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func domainsRemoveCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <hostname>",
		Short: "Detach a custom hostname",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func domainsRedirectCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "redirect <hostname> [<to>]",
		Short: "Send every request to a custom domain on to another hostname of the app",
		Long: `The custom domain answers every request with a permanent redirect (301 for GET and HEAD, 308 for
anything else) to the same path and query on <to>, another hostname of the app: its address or
another verified custom domain. A path the app's redirects name goes straight to the rule's
target on <to>, in one hop. Use it for the old domain after a site moves, and to send
www.example.com to example.com. --off serves the app on the domain again.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: run,
	}
}

func domainsMainCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "main [<hostname>]",
		Short: "Make one address the app's main address, which every other one sends visitors to",
		Long: `Makes <hostname>, one of the app's verified custom domains, its main address. Once its
certificate is issued, a browser opening the app's Whisk address or any other of its domains is
sent to the same path and query there with a 301. Any other request, such as a webhook's POST,
is still answered where it arrives, so integrations set up with an old address keep working.
Previews keep their own addresses. --whisk makes the app's Whisk address the main one again.
With no argument, it prints the main address.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func envsCommand() *cobra.Command {
	return &cobra.Command{Use: "envs", Aliases: []string{"env", "previews", "preview"}, Short: "Environments: production and the previews"}
}

func envsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List environments with their URLs and expiry",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func envsDeleteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "delete preview:<branch>",
		Short: "Delete a preview environment and its database",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func envsStartCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "start <branch>",
		Short: "Start the preview of a branch already pushed to the app",
		Long: "A push of a branch only stores it. This starts the branch's preview at its own URL, with its own empty database, " +
			"and follows the deploy; from then on every push to the branch updates the preview.",
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func findDomain(domains []api.Domain, hostname string) (api.Domain, bool) {
	for _, d := range domains {
		if strings.EqualFold(d.Hostname, hostname) {
			return d, true
		}
	}
	return api.Domain{}, false
}

func dnsBlocks(d api.Domain) []reportBlock {
	if d.Verified {
		verified := reportBlock{Text: fmt.Sprintf("%s is verified; certificate %s.", d.Hostname, orDash(string(d.CertStatus)))}
		if d.CertError != "" {
			return []reportBlock{verified, {Text: "The CDN could not get its certificate and will try again: " + d.CertError}}
		}
		return []reportBlock{verified}
	}
	records := dnsRecords(d)
	rows := lo.Map(records, func(r map[string]string, _ int) []string {
		return []string{r["type"], orDash(r["host"]), orDash(r["name"]), orDash(r["value"])}
	})
	return slices.Concat(
		[]reportBlock{
			{Text: fmt.Sprintf("Create these DNS records for %s, then run whisk domains verify %s:", d.Hostname, d.Hostname)},
			{Header: []string{"TYPE", "HOST", "NAME", "VALUE"}, Rows: rows},
		},
		lo.Map(apexAdvice(d, records), func(line string, _ int) reportBlock { return reportBlock{Text: line} }),
	)
}

func apexAdvice(d api.Domain, records []map[string]string) []string {
	flatten := func(lead string) []string {
		if d.ApexTarget == "" {
			return nil
		}
		return []string{lead + " its DNS host offers an ALIAS or ANAME record, or CNAME flattening, at the domain itself, pointing it at " + d.ApexTarget + " that way is better: it follows the app's address, through its CDN while that is on."}
	}
	switch {
	case pointsByAddress(records):
		return flatten("If")
	case len(d.Addresses) > 0:
		return slices.Concat([]string{"A bare domain such as example.com cannot have a CNAME: point it with A (IPv4) or AAAA (IPv6) records to " + strings.Join(d.Addresses, ", ") + " instead."}, flatten("Where"))
	}
	return nil
}

func domainBlocks(all []api.Domain) []reportBlock {
	rows := lo.Map(all, func(d api.Domain, _ int) []string {
		return []string{d.Hostname, string(d.Kind), lo.Ternary(d.Verified, "verified", "pending"), orDash(string(d.CertStatus)), orDash(string(d.AddedBy)), orDash(d.RedirectTo)}
	})
	errors := lo.FilterMap(all, func(d api.Domain, _ int) (reportBlock, bool) {
		return reportBlock{Text: fmt.Sprintf("%s: the CDN could not get its certificate and will try again: %s", d.Hostname, d.CertError)}, d.CertError != ""
	})
	return slices.Concat([]reportBlock{{Header: []string{"HOSTNAME", "KIND", "DNS", "CERTIFICATE", "ADDED BY", "REDIRECTS TO"}, Rows: rows}}, errors)
}

func domainNotAdded(org, app, hostname string) *output.Error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a hostname of %s/%s.", hostname, org, app), "Run whisk domains add "+hostname+" first; whisk domains list shows the hostnames.", map[string]any{"hostname": hostname})
}

func domainNotAttached(org, app, hostname string) *output.Error {
	return output.New("NOT_FOUND", fmt.Sprintf("%s is not a hostname of %s/%s.", hostname, org, app), "whisk domains list shows the hostnames.", map[string]any{"hostname": hostname})
}

func redirectTarget(off bool, args []string) (string, error) {
	switch {
	case off && len(args) == 2:
		return "", output.New("INVALID_REQUEST", "--off takes no target.", "Run whisk domains redirect "+args[0]+" --off, or name the target without --off.", nil)
	case !off && len(args) == 1:
		return "", output.New("INVALID_REQUEST", "Name the hostname to redirect to.", "Run whisk domains redirect "+args[0]+" <to>, such as example.com, or --off to stop.", nil)
	case !off:
		return strings.ToLower(strings.TrimSpace(args[1])), nil
	}
	return "", nil
}

func redirectText(d api.Domain) string {
	if d.RedirectTo == "" {
		return d.Hostname + " serves the app."
	}
	return fmt.Sprintf("%s redirects every request to the same path on %s.", d.Hostname, d.RedirectTo)
}

func mainChange(whisk bool, args []string) (change bool, to string, err error) {
	switch {
	case whisk && len(args) == 1:
		return false, "", output.New("INVALID_REQUEST", "--whisk takes no hostname.", "Run whisk domains main --whisk, or name the hostname without --whisk.", nil)
	case whisk:
		return true, "", nil
	case len(args) == 1:
		return true, strings.ToLower(strings.TrimSpace(args[0])), nil
	}
	return false, "", nil
}

func mainText(main string, live bool) string {
	switch {
	case main == "":
		return "The app's Whisk address is its main address."
	case live:
		return fmt.Sprintf("%s is the main address: the app's other addresses send browsers there.", main)
	}
	return fmt.Sprintf("%s is the main address once its certificate is issued; until then the app's addresses serve it as before.", main)
}

func mainDomain(all []api.Domain) (string, bool) {
	for _, d := range all {
		if d.Main {
			return d.Hostname, d.Status == apitypes.DomainActive
		}
	}
	return "", false
}

func dnsRecords(d api.Domain) []map[string]string {
	if d.Verified || d.Kind != apitypes.DomainCustom {
		return []map[string]string{}
	}
	if len(d.Records) > 0 {
		return lo.Map(d.Records, func(r apitypes.DNSRecord, _ int) map[string]string {
			if r.Host != "" {
				return map[string]string{"type": r.Type, "name": r.Name, "value": r.Value, "host": r.Host}
			}
			return map[string]string{"type": r.Type, "name": r.Name, "value": r.Value}
		})
	}
	return []map[string]string{
		{"type": "TXT", "name": d.TXTRecord, "value": d.TXTValue},
		{"type": "CNAME", "name": d.Hostname, "value": d.CNAMETarget},
	}
}

func pointsByAddress(records []map[string]string) bool {
	for _, r := range records {
		if r["type"] == "A" || r["type"] == "AAAA" {
			return true
		}
	}
	return false
}

func envState(status apitypes.EnvironmentStatus) string {
	if status == apitypes.EnvironmentSleeping {
		return "asleep"
	}
	return "awake"
}

func environmentRows(all []api.Environment, loc *time.Location) [][]string {
	return lo.Map(all, func(e api.Environment, _ int) []string {
		return []string{e.Name, e.URL, envState(e.Status), orDash(e.CurrentDeployID), lo.Ternary(e.HasDatabase, "yes", "-"), inZone(loc, e.ExpiresAt)}
	})
}

func deletableEnvironment(name string) error {
	if name == "production" {
		return output.New("INVALID_REQUEST", "production cannot be deleted.", "Delete the app with whisk apps delete if that is what you mean.", nil)
	}
	return nil
}
