//purity:shell

package whisk

import (
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/api"
)

func auditCmd(s *session) *cobra.Command {
	c := auditCommand(func(cmd *cobra.Command, _ []string) error { return s.audit(auditOptionsOf(cmd.Flags())) })
	c.Flags().String("since", "", "a time (RFC 3339) or an age such as 24h or 7d")
	c.Flags().String("actor", "", "only what this actor did")
	c.Flags().String("action", "", "only this action, such as deploy.created")
	c.Flags().String("cursor", "", "the next page, from the line a page ends with")
	c.Flags().Int("limit", 50, "entries in one page, 1 to 500")
	return c
}

func auditOptionsOf(flags *pflag.FlagSet) auditOptions {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	limit, _ := flags.GetInt("limit")
	return auditOptions{Since: text("since"), Actor: text("actor"), Action: text("action"), Cursor: text("cursor"), Limit: limit}
}

func (s *session) audit(o auditOptions) error {
	since, sinceErr := parseSince(localZone(), o.Since, time.Now())
	q, refused := auditQueryOf(o, since, sinceErr)
	if refused != nil {
		return refused
	}
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	page, err := api.Send(s.ctx, client, endpoints.ListAudit, q, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "events": page.Items, "next_cursor": page.NextCursor}, func(w io.Writer) {
		s.printBlocks(w, auditBlocks(page.Items, page.NextCursor, time.Local))
	})
	return nil
}
