package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func cdnStatusText(status string) string {
	switch status {
	case "off":
		return "off: visitors are served from Whisk's servers"
	case "starting":
		return "starting: getting certificates; visitors are still served from Whisk's servers"
	case "switching":
		return "switching: visitors move over to the CDN within fifteen minutes"
	case "live":
		return "live: visitors are served from the CDN, close to where they are"
	case "stopping":
		return "stopping: visitors move back to Whisk's servers within fifteen minutes"
	}
	return orDash(status)
}

func cdnReasonText(reason string) string {
	switch reason {
	case "bare":
		return "its DNS points straight at Whisk"
	case "business":
		return "an address on the business's own domain"
	case "preview":
		return "a preview"
	}
	return orDash(reason)
}

func cdnBareText(hostnames []api.CDNHostname, address string) string {
	var bare []string
	for _, h := range hostnames {
		if !h.ThroughCDN && h.Reason == "bare" {
			bare = append(bare, h.Hostname)
		}
	}
	if len(bare) == 0 {
		return ""
	}
	target := "the app's address"
	if address != "" {
		target = address
	}
	return strings.Join(bare, ", ") + " can't use the CDN while A records point straight at Whisk. To fix it, point each at " + target +
		" with an ALIAS or ANAME record, or a CNAME your DNS company flattens (Cloudflare does). If your DNS company can't do that, make the www address the main one."
}

func cdnAddress(s *session, client *api.Client, org, app string, c api.CDN) string {
	if cdnBareText(c.Hostnames, "") == "" {
		return ""
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return ""
	}
	return a.Hostname
}

func cdnHostnameText(h api.CDNHostname) string {
	if h.ThroughCDN {
		return "yes"
	}
	if h.Reason == "" {
		return "no"
	}
	return "no, " + cdnReasonText(string(h.Reason))
}

func cdnTrafficText(c api.CDN) string {
	if c.AllowanceBytes <= 0 {
		return fmt.Sprintf("Traffic this month: %s for this app, %s for the business.", billingSize(c.TrafficBytes), billingSize(c.OrgTrafficBytes))
	}
	line := fmt.Sprintf("Traffic this month: %s for this app; the business has used %s of %s included.",
		billingSize(c.TrafficBytes), billingSize(c.OrgTrafficBytes), billingSize(c.AllowanceBytes))
	if c.OrgTrafficBytes > c.AllowanceBytes {
		line += " Traffic past the allowance is charged per started gigabyte on the next invoice."
	}
	return line
}

func cdnNotice(c api.CDN) string {
	switch {
	case !c.Included:
		return "The CDN is included on the Team and Business plans; an owner upgrades under billing in the dashboard."
	case !c.Available:
		return "The CDN isn't set up on this platform yet. Visitors are served from Whisk's servers."
	case !c.On && c.Status == "off":
		return "Turn it on with whisk cdn on. It helps public pages, websites and downloads."
	}
	return ""
}

func cdnSinceLine(since *time.Time, loc *time.Location) string {
	if since == nil {
		return ""
	}
	return "Since: " + whenIn(*since, loc)
}

func cdnBlocks(app string, c api.CDN, address string, loc *time.Location) []reportBlock {
	lines := lo.Compact([]string{
		fmt.Sprintf("CDN for %s: %s", app, cdnStatusText(string(c.Status))),
		cdnSinceLine(c.Since, loc),
		lo.Ternary(c.Error != "", "Last problem, still being retried: "+c.Error, ""),
		cdnNotice(c),
	})
	hostnames := lo.Ternary(len(c.Hostnames) > 0, []reportBlock{{Header: []string{"HOSTNAME", "ON THE CDN"}, Rows: lo.Map(c.Hostnames, func(h api.CDNHostname, _ int) []string { return []string{h.Hostname, cdnHostnameText(h)} })}}, nil)
	bare := lo.Compact([]string{cdnBareText(c.Hostnames, address)})
	return slices.Concat(
		lo.Map(lines, func(l string, _ int) reportBlock { return reportBlock{Text: l} }),
		hostnames,
		lo.Map(slices.Concat(bare, []string{cdnTrafficText(c)}), func(l string, _ int) reportBlock { return reportBlock{Text: l} }))
}

func cdnTurningText(on bool, app string) string {
	if on {
		return fmt.Sprintf("Turning the CDN on for %s. Certificates come first, then visitors move over within fifteen minutes; nothing changes in your DNS.", app)
	}
	return fmt.Sprintf("Turning the CDN off for %s. Visitors move back to Whisk's servers within fifteen minutes.", app)
}

func cdnCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:     "cdn",
		Aliases: []string{"cache"},
		Short:   "Serve the app from near its visitors (Team and Business)",
		Long: `The CDN answers the app's address and its custom domains from the location nearest each
visitor. It helps public pages, websites and downloads; a signed-in tool gains little, since its
pages are private and pass through uncached. A public page is cached only for as long as the
app's Cache-Control says. Each address and query string is cached separately, and redirects and
responses that set a cookie are never cached.

With no subcommand, whisk cdn prints the CDN's status.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func cdnSubcommand(use, short string, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{Use: use, Short: short, Args: cobra.NoArgs, RunE: run}
}
