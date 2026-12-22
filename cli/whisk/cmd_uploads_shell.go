//purity:shell

package whisk

import (
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func uploadsCmd(s *session) *cobra.Command {
	uploads := uploadsCommand()
	uploads.AddCommand(uploadsAddCmd(s), uploadsListCmd(s), uploadsShowCmd(s), uploadsSetCmd(s), uploadsDeleteCmd(s), uploadsLinkCmd(s), uploadsRotateKeyCmd(s))
	return uploads
}

func uploadsLinkCmd(s *session) *cobra.Command {
	link := uploadsLinkCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		expires, _ := cmd.Flags().GetDuration("expires")
		out, err := api.Send(s.ctx, client, endpoints.LinkUploads, apitypes.LinkUploadsRequest{Paths: args, ExpiresIn: int64(expires / time.Second)}, org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "expires_at": out.ExpiresAt, "links": out.Links}, func(w io.Writer) {
			_, _ = io.WriteString(w, signedLinksText(out, time.Local))
		})
		return nil
	})
	link.Flags().Duration("expires", 0, "how long the links work, 1m to 12h (default 1h)")
	return link
}

func uploadsRotateKeyCmd(s *session) *cobra.Command {
	rotate := uploadsRotateKeyCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		now, _ := cmd.Flags().GetBool("now")
		k, err := api.Send(s.ctx, client, endpoints.RotateLinkKey, apitypes.RotateLinkKeyRequest{Immediately: now}, org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "key": k}, func(w io.Writer) {
			_, _ = io.WriteString(w, rotatedText(k, now, time.Local))
		})
		return nil
	})
	rotate.Flags().Bool("now", false, "stop every link already issued at once")
	return rotate
}

func uploadsDeleteCmd(s *session) *cobra.Command {
	remove := &cobra.Command{
		Use:   "delete <id>",
		Short: "Remove an upload: the file, its converted copies and its record",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			if err := api.Exec(s.ctx, client, endpoints.DeleteUpload, org, app, args[0]); err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "deleted": args[0]}, func(w io.Writer) {
				_, _ = io.WriteString(w, "Deleted upload "+args[0]+".\n")
			})
			return nil
		},
	}
	return remove
}
