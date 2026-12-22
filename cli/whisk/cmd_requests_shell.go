//purity:shell

package whisk

import (
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

var requestPoll = 3 * time.Second

func (s *session) waitRequest(client *api.Client, org, id string) (api.PersonRequest, error) {
	for {
		p, err := api.Call(s.ctx, client, endpoints.GetPersonRequest, org, id)
		if err != nil {
			return p, wrap(err)
		}
		settled := p.Status != apitypes.PersonRequestPending
		if settled {
			return p, requestOutcome(p)
		}
		select {
		case <-s.ctx.Done():
			return p, s.ctx.Err()
		case <-time.After(requestPoll):
		}
	}
}

func (s *session) awaitPerson(client *api.Client, org string, p *api.PersonRequest) (api.PersonRequest, error) {
	waits := waitsForPerson(s.env.IsTerminal, p.AskedOf)
	if !waits {
		return *p, askedPerson(*p)
	}
	s.waiting("A person approves this first: %s. Open %s to approve it. Waiting; if this is interrupted, run whisk requests show %s --wait.",
		strings.Join(p.Summary, "; "), p.URL, p.ID)
	return s.waitRequest(client, org, p.ID)
}

func (s *session) requestNow(client *api.Client, org, id string, wait bool) (api.PersonRequest, error) {
	if wait {
		return s.waitRequest(client, org, id)
	}
	p, err := api.Call(s.ctx, client, endpoints.GetPersonRequest, org, id)
	if err != nil {
		return p, wrap(err)
	}
	return p, requestOutcome(p)
}

func requestsCmd(s *session) *cobra.Command {
	requests := requestsCommand()
	show := requestsShowCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		wait, _ := cmd.Flags().GetBool("wait")
		p, err := s.requestNow(client, org, args[0], wait)
		if err != nil {
			return err
		}
		s.printer.Result(map[string]any{"org": org, "request": p}, func(w io.Writer) {
			var m api.Member
			unread := json.Unmarshal(p.Result, &m)
			_, _ = io.WriteString(w, approvedText(p, m, unread))
		})
		return nil
	})
	show.Flags().Bool("wait", false, "wait until a person approves or declines it")
	requests.AddCommand(show)
	return requests
}

func resultInto(p api.PersonRequest, out any) error {
	if len(p.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(p.Result, out); err != nil {
		return output.New("PLATFORM_UNAVAILABLE", "The approved change's answer could not be read.", "Run whisk requests show "+p.ID+" --json for it.", map[string]any{"request_id": p.ID})
	}
	return nil
}
