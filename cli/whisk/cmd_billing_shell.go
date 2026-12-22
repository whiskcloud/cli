//purity:shell

package whisk

import (
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func billingCmd(s *session) *cobra.Command {
	return billingCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		b, err := api.Call(s.ctx, client, endpoints.GetBilling, org)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(billingResult(org, b), func(w io.Writer) { s.printBlocks(w, billingBlocks(b)) })
		return nil
	})
}
