//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/whisk-run/cli/internal/api"
)

func (s *session) forkUpdated(client *api.Client, org, app string, u api.ForkUpdate, noWait bool) error {
	result, lines, follow := forkUpdateOutcome(org, u, noWait)
	if follow {
		s.printer.Progress("%s", lines[0])
		s.forkUpdate = result
		return s.waitForDeploy(client, org, app, *u.Deploy)
	}
	s.printer.Result(result, func(w io.Writer) {
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	})
	return nil
}
