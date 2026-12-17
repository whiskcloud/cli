//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func logForwardingCmd(s *session) *cobra.Command {
	c := &cobra.Command{
		Use:   "forwarding",
		Short: "Where the org's logs are also sent, and how sending is going",
		Long: `Lists the org's own log services that every line of every app is also sent to (any HTTPS
endpoint, Datadog or an OpenTelemetry collector), with how sending is going. An owner adds and
removes them in the dashboard, on plans that include log forwarding.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			list, err := api.Call(s.ctx, client, endpoints.ListLogDestinations, org)
			if err != nil {
				return wrap(err)
			}
			page := s.dashboard() + "/o/" + org + "/settings#logs"
			view := renderLogDestinations(localZone(), list, page)
			s.printer.Result(map[string]any{"org": org, "included": list.Included, "destinations": list.Items, "dashboard": page}, func(w io.Writer) {
				s.printTabled(w, view)
			})
			return nil
		},
	}
	test := &cobra.Command{
		Use:   "test <id>",
		Short: "Send one destination a test line now",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			if err := client.TestLogDestination(s.ctx, org, args[0]); err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "id": args[0], "sent": true}, func(w io.Writer) {
				fmt.Fprintln(w, "The destination took the test line.")
			})
			return nil
		},
	}
	c.AddCommand(test)
	return c
}
