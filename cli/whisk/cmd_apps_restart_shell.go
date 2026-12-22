//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
)

func restartCmd(s *session) *cobra.Command {
	c := restartCommand(func(cmd *cobra.Command, args []string) error {
		for _, slug := range args {
			s.appFlag = slug
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		if err := client.RestartApp(s.ctx, org, app); err != nil {
			return wrap(err)
		}
		recent, err := client.ListDeploys(s.ctx, org, app, 5)
		if err != nil {
			return wrap(err)
		}
		d, ok := restartDeploy(recent)
		if !ok {
			return output.New("PLATFORM_UNAVAILABLE", "Whisk restarted the app but did not list the restart's deploy.", "Follow it with whisk deploys.", nil)
		}
		s.printer.Progress("Restarting %s/%s (deploy %s).", org, app, d.ID)
		noWait, _ := cmd.Flags().GetBool("no-wait")
		if noWait {
			s.printer.Result(map[string]any{"deploy_id": d.ID, "status": d.Status, "commit_sha": d.CommitSHA, "environment": d.Environment}, func(w io.Writer) {
				fmt.Fprintf(w, "Restart queued as deploy %s. Follow it with: whisk deploys info %s\n", d.ID, d.ID)
			})
			return nil
		}
		return s.waitForDeploy(client, org, app, d)
	})
	c.Flags().Bool("no-wait", false, "print the deploy id and exit")
	return c
}
