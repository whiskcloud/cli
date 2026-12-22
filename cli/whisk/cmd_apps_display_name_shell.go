//purity:shell

package whisk

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

func displayNameCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "display-name <name>",
		Short: "Set the name the app is shown by, on its sign-in pages and emails too; its address stays",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := strings.TrimSpace(args[0])
			if refused := displayNameRefusal(name); refused != nil {
				return refused
			}
			org, ref, err := s.target()
			if err != nil {
				return err
			}
			client, _, err := s.client()
			if err != nil {
				return err
			}
			app, err := client.PatchApp(s.ctx, org, ref, name)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app}, func(w io.Writer) {
				fmt.Fprintf(w, "%s/%s is shown as %q: https://%s\n", org, app.Slug, app.Name, app.Hostname)
			})
			return nil
		},
	}
}
