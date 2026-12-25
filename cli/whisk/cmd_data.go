package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func dbCommand() *cobra.Command {
	return &cobra.Command{Use: "db", Short: "The app's database: SQL, the schema, a read-only tunnel, a restore point"}
}

func restoreCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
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
		RunE: run,
	}
}

func restoreShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id> [--wait]",
		Short: "Show one restore: its status, the database it restored into, and its error",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func restoreListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's restores, newest first",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func restoreDiscardCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "discard <id>",
		Short: "Drop the copy a restore made beside the live database",
		Long: `Drop the copy a restore made beside the live database, by the restore's id from whisk restore
list. Only that copy goes: the live database is never touched, and a restore that swapped its copy
in has nothing to discard. The backups the copy came from stay, so whisk restore can make it again
while the plan's restore window reaches back that far.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func restoreFilesCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "files --since <RFC 3339 time | duration ago> [--prefix path/]",
		Short: "Put back the app's files deleted since a moment in the last week",
		Long: `Puts back the app's production files deleted at or after --since, a moment in the last week:
every file the app or the business deletes is kept that long, on every plan. --prefix narrows it to
the keys under a path, as the app names them. A file whose name a newer file has taken since is
left as it is, and counted. Nothing else changes, and the restore is audited.

One run puts back up to 2000 files; when more remain it says so, and running it again carries on.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func filesRestoredLine(r api.FilesRestored) string {
	return putBack(r.Restored) +
		lo.Ternary(r.Newer > 0, fmt.Sprintf(" Left %d kept: a newer file has that name now.", r.Newer), "") +
		lo.Ternary(r.More, " More remain: run it again to carry on.", "")
}

func putBack(restored int) string {
	if restored == 0 {
		return "No deleted file to put back since then."
	}
	return fmt.Sprintf("Put back %d deleted file%s.", restored, plural(restored))
}

func filesSince(since string, at time.Time, parseErr error) (time.Time, error) {
	if since == "" {
		return time.Time{}, output.New("INVALID_REQUEST", "Say from when to put deleted files back with --since.", "Pass --since with a duration ago like 2h, or an RFC 3339 time like 2026-09-07T14:13:00Z, from just before the delete.", nil)
	}
	if parseErr != nil {
		return time.Time{}, output.New("INVALID_REQUEST", fmt.Sprintf("--since %q is not a time or a duration.", since), "Pass an RFC 3339 time like 2026-09-07T14:13:00Z, or a duration ago like 2h or 3d.", nil)
	}
	return at, nil
}

type restoreOptions struct {
	At          string
	Before      string
	Environment string
	Swap        bool
	Wait        bool
}

func restoreTo(atFlag, beforeFlag string, at time.Time, parseErr error) (time.Time, error) {
	if (atFlag == "") == (beforeFlag == "") {
		return time.Time{}, output.New("INVALID_REQUEST", "Name what to restore to with --at or with --before, one of them.", "Pass --at with an RFC 3339 time, for example --at 2026-09-07T14:13:00Z, or a duration ago like 2h; or --before with a deploy id from whisk deploys list.", nil)
	}
	if atFlag == "" {
		return time.Time{}, nil
	}
	if parseErr != nil {
		return time.Time{}, output.New("INVALID_REQUEST", fmt.Sprintf("--at %q is not a time or a duration.", atFlag), "Pass an RFC 3339 time like 2026-09-07T14:13:00Z, or a duration ago like 2h or 3d.", nil)
	}
	return at, nil
}

var restorePoll = 3 * time.Second

func restoreEnded(status string) bool { return status == "done" || status == "failed" }

func restoreFollowed(wait bool, status string) bool { return wait && !restoreEnded(status) }

func restoreFailed(r api.Restore) error {
	e := api.RestoreError(r)
	if e == nil {
		return output.New("RESTORE_FAILED", "Restore "+r.ID+" failed without saying why.",
			"Run whisk restore show "+r.ID+" again; if it still says nothing, report it with whisk feedback --kind bug --code RESTORE_FAILED.", map[string]any{"restore": r.ID})
	}
	return &output.Error{Code: e.Code, Message: e.Message, Fix: e.Fix, Details: lo.Assign(map[string]any{"restore": r.ID}, e.Details)}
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
	return line + lo.Ternary(r.TargetDatabase != "", " into "+r.TargetDatabase, "") + lo.Ternary(r.DiscardedAt != nil, " (discarded)", "") + restoreCode(r)
}

func restoreCode(r api.Restore) string {
	if e := api.RestoreError(r); e != nil {
		return "  " + e.Code
	}
	return ""
}

func restoreText(r api.Restore) string {
	head := fmt.Sprintf("Restore %s %s: %s %s", r.ID, r.Status, r.Environment, restoreSource(r)) +
		lo.Ternary(r.TargetDatabase != "", " into "+r.TargetDatabase, "") + "."
	return strings.Join(slices.Concat([]string{head, restoreFate(r)}, keptLines(r.KeptUntil)), "\n")
}

func keptLines(until *time.Time) []string {
	if until == nil {
		return nil
	}
	return []string{fmt.Sprintf("The copy is dropped on its own at %s.", until.UTC().Format(time.RFC3339))}
}

func restoreFate(r api.Restore) string {
	switch {
	case r.DiscardedAt != nil:
		return fmt.Sprintf("Its copy was discarded at %s.", r.DiscardedAt.UTC().Format(time.RFC3339))
	case r.Swap && r.Status == "done":
		return "The restored database is the live one; the previous one is kept for 7 days."
	case r.Swap:
		return "The restored database becomes the live one when the restore finishes; the previous one is kept for 7 days."
	}
	return "The live database is untouched. Inspect the restored one with whisk db query --database <name>, then run again with --swap to switch to it, or drop it with whisk restore discard " + r.ID + "."
}

func restoreBlocks(r api.Restore) []reportBlock {
	if !restoreEnded(r.Status) {
		return []reportBlock{{Text: restoreText(r)}, {Text: fmt.Sprintf("It runs in the background; follow it with whisk restore show %s --wait.", r.ID)}}
	}
	return []reportBlock{{Text: restoreText(r)}}
}

func restoreListBlocks(rs []api.Restore) []reportBlock {
	if len(rs) == 0 {
		return []reportBlock{{Text: "No restores yet."}}
	}
	return lo.Map(rs, func(r api.Restore, _ int) reportBlock { return reportBlock{Text: restoreRow(r)} })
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
