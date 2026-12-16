//purity:shell

package whisk

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

func cdnPurgeCmd(s *session) *cobra.Command {
	c := cdnPurgeCommand(func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		return s.purgeCDN(all, args)
	})
	c.Flags().Bool("all", false, "drop everything the CDN holds for the app")
	return c
}

func (s *session) purgeCDN(all bool, paths []string) error {
	if refused := purgeArgsProblem(all, paths); refused != nil {
		return refused
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	p, err := client.PurgeCDN(s.ctx, org, app, paths)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "purge": p}, func(w io.Writer) { fmt.Fprintln(w, strings.TrimRight(cdnPurgeText(app, p), "\n")) })
	return nil
}
