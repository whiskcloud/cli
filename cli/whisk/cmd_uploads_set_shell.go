//purity:shell

package whisk

import (
	"io"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"

	"github.com/spf13/cobra"
)

func uploadsSetCmd(s *session) *cobra.Command {
	c := uploadsSetCommand(func(cmd *cobra.Command, args []string) error {
		flags := cmd.Flags()
		public, _ := flags.GetBool("public")
		private, _ := flags.GetBool("private")
		canonical, _ := flags.GetString("canonical")
		sitePath, _ := flags.GetString("path")
		req, refusal := patchUploadRequest(public, private,
			changedString(flags.Changed("canonical"), canonical), changedString(flags.Changed("path"), sitePath), args[0])
		if refusal != nil {
			return refusal
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		u, err := api.Send(s.ctx, client, endpoints.PatchUpload, req, org, app, args[0])
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "upload": u}, func(w io.Writer) {
			_, _ = io.WriteString(w, setText(u))
		})
		return nil
	})
	c.Flags().Bool("public", false, "anyone may open it, and other websites may link or embed it")
	c.Flags().Bool("private", false, "only people signed in to the app, or a signed link")
	c.Flags().String("path", "", `the path on the site it answers at, such as /posters/install.jpg; "" for none`)
	c.Flags().String("canonical", "", `the address its file address names as canonical; "" for none`)
	c.MarkFlagsMutuallyExclusive("public", "private")
	return c
}
