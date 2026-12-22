package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func cdnPurgeText(app string, p api.CDNPurge) string {
	switch {
	case !p.On:
		return app + " is not served through the CDN, so nothing was cached there to drop."
	case p.All:
		return "Dropped everything the CDN held for " + app + ". The next visit to each page fetches it from the app."
	}
	lines := lo.Map(p.Urls, func(u string, _ int) string { return "  " + u + "\n" })
	return fmt.Sprintf("Dropped %d address(es) from the CDN for %s:\n", len(p.Urls), app) + strings.Join(lines, "")
}

func cdnPurgeCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "purge <path>... | --all",
		Short: "Drop pages from the CDN now, before their max-age runs out",
		Long: `Drops each path from the CDN on every name the CDN serves, so the next visit fetches it from
the app. End a path in * to drop everything under it (/entries/*), and give --all to drop
everything. At most 20 paths at a time.

An app can purge on its own when its data changes, with its WHISK_SERVICE_TOKEN: POST
/v1/orgs/<org>/apps/<app>/cdn/purge {"paths": ["/entries/42"]}. That lets a public page carry a
long max-age and still change straight away. An app the CDN does not serve answers "on": false.`,
		RunE: run,
	}
}

func purgeArgsProblem(all bool, paths []string) *output.Error {
	if all != (len(paths) > 0) {
		return nil
	}
	return output.New("INVALID_REQUEST", "Give the paths to drop, or --all, and not both.", "Run whisk cdn purge /entries/42 /entries/*, or whisk cdn purge --all.", nil)
}
