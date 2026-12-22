//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func errorShowCmd(s *session) *cobra.Command {
	return errorShowCommand(func(cmd *cobra.Command, args []string) error { return s.errorShow(args[0]) })
}

func (s *session) errorShow(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	sample, err := api.Call(s.ctx, client, endpoints.GetError, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(errorShowJSON(org, app, id, sample), func(w io.Writer) {
		for _, line := range errorShowLines(id, sample, time.Now()) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}
