package whisk

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func restoreCmd(s *session) *cobra.Command {
	var atFlag, beforeFlag, environment string
	var swap, wait bool
	c := &cobra.Command{
		Use:   "restore (--at <RFC 3339 time> | --before <deploy-id>) [--swap] [--env name] [--wait]",
		Short: "Restore the database to a point in time, beside the live one or swapped in",
		Long: `Restores the environment's database to the moment given by --at into a fresh database
beside the live one, named in the result, so the data can be inspected first; that copy is kept
for 30 days unless whisk restore discard drops it sooner. With --swap the restored database
becomes the live one and the previous one is kept for 7 days. Both are audited. Paid plans; the time must be inside the plan's retention window.

--before <deploy-id> restores to the restore point that deploy took just before its migration
instead. When the app's server kept the copy of the database it took then, the restore is made
from that copy in a moment; otherwise it is recovered from the backups like any other.

A restore runs in the background and prints its id. --wait follows it until it is done or failed,
with progress on stderr; whisk restore show <id> reads it later and whisk restore list lists the
app's restores.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			at, err := restoreTo(atFlag, beforeFlag, time.Now())
			if err != nil {
				return err
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			r, err := startRestore(s.ctx, client, org, app, environment, at, beforeFlag, swap)
			if err != nil {
				return wrap(err)
			}
			if wait && !restoreEnded(r.Status) {
				if r, err = followRestore(s.ctx, client, org, app, r.ID, s.env.Stderr, restorePoll); err != nil {
					return wrap(err)
				}
			}
			if r.Status == "failed" {
				return restoreFailed(r)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "restore": r}, func(w io.Writer) {
				printRestore(w, r)
				if !restoreEnded(r.Status) {
					fmt.Fprintf(w, "It runs in the background; follow it with whisk restore show %s --wait.\n", r.ID)
				}
			})
			return nil
		},
	}
	c.Flags().StringVar(&atFlag, "at", "", "the moment to restore to: RFC 3339, or a duration ago (2h, 3d)")
	c.Flags().StringVar(&beforeFlag, "before", "", "a deploy: restore to just before its migration")
	c.Flags().BoolVar(&swap, "swap", false, "make the restored database the live one")
	c.Flags().StringVar(&environment, "env", "", "the environment; production when omitted")
	c.Flags().BoolVar(&wait, "wait", false, "follow the restore until it is done or failed")

	var showWait bool
	show := &cobra.Command{
		Use:   "show <id> [--wait]",
		Short: "Show one restore: its status, the database it restored into, and its error",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			var r api.Restore
			if showWait {
				r, err = followRestore(s.ctx, client, org, app, args[0], s.env.Stderr, restorePoll)
			} else {
				r, err = client.GetRestore(s.ctx, org, app, args[0])
			}
			if err != nil {
				return wrap(err)
			}
			if r.Status == "failed" {
				return restoreFailed(r)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "restore": r}, func(w io.Writer) { printRestore(w, r) })
			return nil
		},
	}
	show.Flags().BoolVar(&showWait, "wait", false, "follow the restore until it is done or failed")

	list := &cobra.Command{
		Use:   "list",
		Short: "List the app's restores, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			rs, err := client.ListRestores(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			if rs == nil {
				rs = []api.Restore{}
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "restores": rs}, func(w io.Writer) {
				if len(rs) == 0 {
					fmt.Fprintln(w, "No restores yet.")
					return
				}
				for _, r := range rs {
					fmt.Fprintln(w, restoreRow(r))
				}
			})
			return nil
		},
	}
	c.AddCommand(show, list, restoreDiscardCmd(s), restoreFilesCmd(s))
	return c
}

func restoreDiscardCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "discard <id>",
		Short: "Drop the copy a restore made beside the live database",
		Long: `Drop the copy a restore made beside the live database, by the restore's id from whisk restore
list. Only that copy goes: the live database is never touched, and a restore that swapped its copy
in has nothing to discard. The backups the copy came from stay, so whisk restore can make it again
while the plan's restore window reaches back that far.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			r, err := client.DiscardRestore(s.ctx, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "restore": r}, func(w io.Writer) {
				fmt.Fprintf(w, "Discarded %s, the copy restore %s made. The live database is untouched.\n", r.TargetDatabase, r.ID)
			})
			return nil
		},
	}
}

func restoreFilesCmd(s *session) *cobra.Command {
	var since, prefix string
	c := &cobra.Command{
		Use:   "files --since <RFC 3339 time | duration ago> [--prefix path/]",
		Short: "Put back the app's files deleted since a moment in the last week",
		Long: `Puts back the app's production files deleted at or after --since, a moment in the last week:
every file the app or the business deletes is kept that long, on every plan. --prefix narrows it to
the keys under a path, as the app names them. A file whose name a newer file has taken since is
left as it is, and counted. Nothing else changes, and the restore is audited.

One run puts back up to 2000 files; when more remain it says so, and running it again carries on.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if since == "" {
				return output.New("INVALID_REQUEST", "Say from when to put deleted files back with --since.", "Pass --since with a duration ago like 2h, or an RFC 3339 time like 2026-09-07T14:13:00Z, from just before the delete.", nil)
			}
			at, err := parseSince(since, time.Now())
			if err != nil {
				return output.New("INVALID_REQUEST", fmt.Sprintf("--since %q is not a time or a duration.", since), "Pass an RFC 3339 time like 2026-09-07T14:13:00Z, or a duration ago like 2h or 3d.", nil)
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			r, err := client.RestoreFiles(s.ctx, org, app, at, prefix)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "files": r}, func(w io.Writer) { fmt.Fprintln(w, filesRestoredLine(r)) })
			return nil
		},
	}
	c.Flags().StringVar(&since, "since", "", "put back what was deleted at or after this: RFC 3339, or a duration ago (2h, 3d)")
	c.Flags().StringVar(&prefix, "prefix", "", "only the keys under this path, as the app names them")
	return c
}

func filesRestoredLine(r api.FilesRestored) string {
	line := fmt.Sprintf("Put back %d deleted file%s.", r.Restored, plural(r.Restored))
	if r.Restored == 0 {
		line = "No deleted file to put back since then."
	}
	if r.Newer > 0 {
		line += fmt.Sprintf(" Left %d kept: a newer file has that name now.", r.Newer)
	}
	if r.More {
		line += " More remain: run it again to carry on."
	}
	return line
}

func restoreTo(atFlag, beforeFlag string, now time.Time) (time.Time, error) {
	if (atFlag == "") == (beforeFlag == "") {
		return time.Time{}, output.New("INVALID_REQUEST", "Name what to restore to with --at or with --before, one of them.", "Pass --at with an RFC 3339 time, for example --at 2026-09-07T14:13:00Z, or a duration ago like 2h; or --before with a deploy id from whisk deploys list.", nil)
	}
	if atFlag == "" {
		return time.Time{}, nil
	}
	at, err := parseSince(atFlag, now)
	if err != nil {
		return time.Time{}, output.New("INVALID_REQUEST", fmt.Sprintf("--at %q is not a time or a duration.", atFlag), "Pass an RFC 3339 time like 2026-09-07T14:13:00Z, or a duration ago like 2h or 3d.", nil)
	}
	return at, nil
}

func startRestore(ctx context.Context, client *api.Client, org, app, environment string, at time.Time, before string, swap bool) (api.Restore, error) {
	if before != "" {
		return client.RestoreBefore(ctx, org, app, environment, before, swap)
	}
	return client.RestoreDatabase(ctx, org, app, environment, at, swap)
}

var restorePoll = 3 * time.Second

func restoreEnded(status string) bool { return status == "done" || status == "failed" }

func restoreFailed(r api.Restore) error {
	e := api.RestoreError(r)
	if e == nil {
		return output.New("RESTORE_FAILED", "Restore "+r.ID+" failed without saying why.",
			"Run whisk restore show "+r.ID+" again; if it still says nothing, report it with whisk feedback --kind bug --code RESTORE_FAILED.", map[string]any{"restore": r.ID})
	}
	details := map[string]any{"restore": r.ID}
	for k, v := range e.Details {
		details[k] = v
	}
	return &output.Error{Code: e.Code, Message: e.Message, Fix: e.Fix, Details: details}
}

func restoreSource(r api.Restore) string {
	switch {
	case r.Import != "":
		return "from import " + r.Import
	case r.At == nil:
		return "to a point it does not name"
	case r.Before != "":
		return "to before deploy " + r.Before + " (" + r.At.UTC().Format(time.RFC3339) + ")"
	}
	return "to " + r.At.UTC().Format(time.RFC3339)
}

func restoreRow(r api.Restore) string {
	line := fmt.Sprintf("%s  %-8s %s %s", r.ID, r.Status, r.Environment, restoreSource(r))
	if r.TargetDatabase != "" {
		line += " into " + r.TargetDatabase
	}
	if r.DiscardedAt != nil {
		line += " (discarded)"
	}
	if e := api.RestoreError(r); e != nil {
		line += "  " + e.Code
	}
	return line
}

func printRestore(w io.Writer, r api.Restore) {
	fmt.Fprintf(w, "Restore %s %s: %s %s", r.ID, r.Status, r.Environment, restoreSource(r))
	if r.TargetDatabase != "" {
		fmt.Fprintf(w, " into %s", r.TargetDatabase)
	}
	fmt.Fprintln(w, ".")
	switch {
	case r.DiscardedAt != nil:
		fmt.Fprintf(w, "Its copy was discarded at %s.\n", r.DiscardedAt.UTC().Format(time.RFC3339))
	case r.Swap && r.Status == "done":
		fmt.Fprintln(w, "The restored database is the live one; the previous one is kept for 7 days.")
	case r.Swap:
		fmt.Fprintln(w, "The restored database becomes the live one when the restore finishes; the previous one is kept for 7 days.")
	default:
		fmt.Fprintln(w, "The live database is untouched. Inspect the restored one with whisk db query --database <name>, then run again with --swap to switch to it, or drop it with whisk restore discard "+r.ID+".")
	}
	if r.KeptUntil != nil {
		fmt.Fprintf(w, "The copy is dropped on its own at %s.\n", r.KeptUntil.UTC().Format(time.RFC3339))
	}
}

func undoLine(snap api.Snapshot) string {
	if !snap.Restorable {
		return "This plan has no self-service restore, so this point cannot be returned to with whisk restore; copy rows you may need first with whisk db query \"select ...\" --json."
	}
	return "Return to it with: whisk restore --at " + snap.CreatedAt.UTC().Format(time.RFC3339)
}

func dbUrlCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "url [--env production|preview:<branch>] [--private]",
		Short: "Print the connection string where it works from here; audited",
		Long: `Prints the environment's connection string, to be used within 15 minutes. Where the platform
runs no public database proxy, the string's address is inside the app's network and does not
answer from outside, so this refuses with DB_URL_PRIVATE and names whisk db query and whisk db
schema, which run on the platform. --private prints the inside address anyway.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func dbSnapshotCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "snapshot [--env name]",
		Short: "Record a restore point now, to restore to with whisk restore --at",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func dbUrlGate(private bool, u api.DBURL) *output.Error {
	if !api.PrivateURL(u) || private {
		return nil
	}
	return output.New("DB_URL_PRIVATE", "The "+u.Environment+" database's address is inside the platform, so it does not answer from this machine.",
		"Use whisk db query \"<sql>\" for rows as JSON or whisk db schema for the tables; both run on the platform.",
		map[string]any{"environment": u.Environment})
}

func dbUrlResult(org, app string, u api.DBURL) map[string]any {
	return map[string]any{"org": org, "app": app, "environment": u.Environment, "url": u.URL, "reachable": u.Reachable, "expires_at": u.ExpiresAt.UTC().Format(time.RFC3339)}
}

func dbUrlValidLine(u api.DBURL, loc *time.Location) string {
	return fmt.Sprintf("valid until %s; every use of this string is audited", whenIn(u.ExpiresAt, loc))
}

func snapshotLines(snap api.Snapshot) []string {
	return []string{
		fmt.Sprintf("Restore point %s recorded at %s (%s).", snap.ID, snap.CreatedAt.UTC().Format(time.RFC3339), snap.Environment),
		undoLine(snap),
	}
}
