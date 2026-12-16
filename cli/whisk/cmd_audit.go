package whisk

import (
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/output"
)

func auditCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "audit [--since 7d] [--actor <id>] [--action deploy.created] [--limit 50] [--cursor <next>]",
		Short: "The org's audit log, newest first: who did what, to what, and when",
		Long: `Lists the org's audit log, newest first: when, who acted (and for whom), the action and what
it acted on. --since takes a time (RFC 3339) or an age such as 24h or 7d; --actor and --action
narrow it. One page of --limit entries prints at a time; pass the cursor it ends with to read
on. --json prints {org, events, next_cursor}. Owners and admins.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

type auditOptions struct {
	Since, Actor, Action, Cursor string
	Limit                        int
}

func auditQueryOf(o auditOptions, since time.Time, sinceErr error) (endpoints.ListAuditQuery, *output.Error) {
	q := endpoints.ListAuditQuery{Actor: o.Actor, Action: o.Action, Cursor: o.Cursor, Limit: o.Limit}
	if o.Limit < 1 || o.Limit > 500 {
		return q, output.New("INVALID_REQUEST", "--limit must be 1 to 500.", "Pass --limit 50, or fewer.", map[string]any{"limit": o.Limit})
	}
	if o.Since == "" {
		return q, nil
	}
	if sinceErr != nil {
		return q, output.New("INVALID_REQUEST", "--since must be a time or an age: "+o.Since+".", "Pass an RFC 3339 time, or an age such as 24h or 7d.", map[string]any{"since": o.Since})
	}
	return endpoints.ListAuditQuery{Actor: o.Actor, Action: o.Action, Cursor: o.Cursor, Limit: o.Limit, Since: since.UTC().Format(time.RFC3339)}, nil
}

func auditRows(items []apitypes.AuditEvent, loc *time.Location) [][]string {
	return lo.Map(items, func(e apitypes.AuditEvent, _ int) []string {
		who := orDash(e.ActorLabel) + lo.Ternary(e.OnBehalfOf != "", " for "+e.OnBehalfOf, "")
		return []string{whenIn(e.At, loc), who, e.Action, orDash(e.TargetKind + " " + e.TargetID)}
	})
}

func auditMore(cursor string) string {
	return lo.Ternary(cursor != "", "More: whisk audit --cursor "+cursor, "")
}

func auditBlocks(items []apitypes.AuditEvent, cursor string, loc *time.Location) []reportBlock {
	if len(items) == 0 {
		return []reportBlock{{Text: "Nothing in the audit log matches."}}
	}
	return slices.Concat(
		[]reportBlock{{Header: []string{"AT", "WHO", "ACTION", "TARGET"}, Rows: auditRows(items, loc)}},
		lo.Ternary(cursor != "", []reportBlock{{Text: auditMore(cursor)}}, nil))
}
