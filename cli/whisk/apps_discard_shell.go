//purity:shell

package whisk

import (
	"errors"
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func appsWithDiscard(s *session, apps *cobra.Command) *cobra.Command {
	old, _, err := apps.Find([]string{"delete"})
	if err != nil {
		return apps
	}
	apps.RemoveCommand(old)
	del := deleteDiscardingCommand(old, s.deleteDiscarding(old))
	del.Flags().Bool("yes", false, "kept for older scripts")
	_ = del.Flags().MarkHidden("yes")
	apps.AddCommand(del)
	return apps
}

func (s *session) deleteDiscarding(old *cobra.Command) func(*cobra.Command, []string) error {
	return func(_ *cobra.Command, args []string) error {
		asked := old.RunE(old, args)
		client, _, err := s.client()
		if err != nil {
			return err
		}
		var ask *output.Error
		_ = errors.As(asked, &ask)
		tries := lo.Map(humanDeleteTargets(ask), func(t deleteTarget, _ int) discardTry {
			_, err := api.Call(s.ctx, client, endpoints.DiscardApp, t.org, t.slug)
			var ae *api.Error
			if errors.As(err, &ae) {
				return discardTry{target: t, err: err, code: ae.Code, status: ae.Status}
			}
			return discardTry{target: t, err: err}
		})
		out, err := discardOutcome(asked, tries, s.dashboard())
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(out.result, func(w io.Writer) { _, _ = io.WriteString(w, out.text) })
		return nil
	}
}
