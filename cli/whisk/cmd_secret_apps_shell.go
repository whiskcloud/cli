//purity:shell

package whisk

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func secretAppsCmd(s *session) *cobra.Command {
	return secretAppsCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		all, err := api.All(s.ctx, client, endpoints.ListOrgSecrets, org)
		if err != nil {
			return wrap(err)
		}
		apps, err := api.All(s.ctx, client, endpoints.ListApps, org)
		if err != nil {
			return wrap(err)
		}
		url := keyURL(orgPage(s.dashboard(), org, "/keys"), args[0])
		sec, ok := businessSecret(all, args[0])
		if !ok {
			return noBusinessSecret(args[0])
		}
		slugs := appSlugs(sec.Apps, apps)
		s.printer.Result(map[string]any{"org": org, "name": sec.Name, "apps": slugs, "url": url}, func(w io.Writer) { s.printBlocks(w, secretAppsBlocks(sec.Name, slugs, url)) })
		return nil
	})
}
