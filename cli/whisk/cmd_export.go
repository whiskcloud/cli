package whisk

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

var exportPoll = 3 * time.Second

func exportCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "export",
		Short: "Export the whole org as one archive: repositories, databases and audit log",
		Long: `Starts an export of the whole org and prints its id: every app's repository as a git bundle,
every database as a pg_dump, the secrets' names (never their values), the audit log and the
manifest history, in one archive in the org's own bucket. It works in every state the org can
be in, frozen included.

With --wait it follows the export, or the one already running, and prints a download link. The
archive is kept for seven days after it finishes; each link works for five minutes, and
whisk export show <id> signs a new one while the archive is kept and you are still an owner or
admin. Owners and admins.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func exportShowCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "show <id>",
		Short: "Show one export and, once it is ready, a fresh download link that works for five minutes",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

type exportStartPlan struct {
	Refuse  bool
	Resumed bool
	Export  api.Export
}

func exportStart(wait bool, e api.Export, startErr error) exportStartPlan {
	id, running := runningExport(startErr)
	refuse := startErr != nil && !(wait && running)
	resumed := startErr != nil && !refuse
	return exportStartPlan{Refuse: refuse, Resumed: resumed, Export: lo.Ternary(resumed, api.Export{ID: id}, e)}
}

func exportStartedLine(id string) string {
	return "Export " + id + " started. Run whisk export --wait to follow it to its link."
}

func exportResumedLine(id string) string {
	return "export: following the export already running, " + id
}

func exportOutcome(org string, e api.Export) (map[string]any, error) {
	return exportResult(org, e), lo.Ternary(e.Status != apitypes.ExportDone, exportFailed(e), nil)
}

func exportShowOutcome(org string, e api.Export) (map[string]any, error) {
	return exportResult(org, e), lo.Ternary(e.Status == apitypes.ExportFailed, exportFailed(e), nil)
}

func exportEnded(s apitypes.ExportStatus) bool {
	return lo.Contains([]apitypes.ExportStatus{apitypes.ExportDone, apitypes.ExportFailed, apitypes.ExportExpired}, s)
}

func exportFollowLine(id string, s apitypes.ExportStatus) string {
	return fmt.Sprintf("export: %s is %s", id, s)
}

func restoreFollowLine(id, status string) string {
	return fmt.Sprintf("restore: %s is %s", id, status)
}

type followStep struct {
	Say  bool
	Done bool
}

func followNext(last, line string, ended bool) followStep {
	return followStep{Say: line != last, Done: ended}
}

func exportLines(e api.Export, loc *time.Location) []string {
	until := lo.Ternary(e.ExpiresAt.IsZero(), "", ", kept until "+e.ExpiresAt.In(loc).Format("2 Jan 2006 15:04"))
	ready := []string{fmt.Sprintf("Export %s is ready: %s%s.", e.ID, exportSize(e.Bytes), until), e.URL}
	link := lo.Ternary(e.URLExpiresAt.IsZero(), []string{},
		[]string{fmt.Sprintf("The link works until %s; whisk export show %s signs a new one.", e.URLExpiresAt.In(loc).Format("15:04"), e.ID)})
	return lo.Ternary(e.Status != apitypes.ExportDone,
		[]string{fmt.Sprintf("Export %s is %s.", e.ID, e.Status)},
		slices.Concat(ready, link))
}

func exportResult(org string, e api.Export) map[string]any {
	out := map[string]any{"org": org, "id": e.ID, "status": e.Status}
	if e.URL != "" {
		out["url"] = e.URL
	}
	if !e.URLExpiresAt.IsZero() {
		out["url_expires_at"] = e.URLExpiresAt
	}
	if !e.ExpiresAt.IsZero() {
		out["expires_at"] = e.ExpiresAt
	}
	if e.Bytes > 0 {
		out["bytes"] = e.Bytes
	}
	if len(e.Contents) > 0 {
		out["contents"] = e.Contents
	}
	return out
}

func runningExport(err error) (string, bool) {
	var e *api.Error
	if !errors.As(err, &e) || e.Code != "EXPORT_IN_PROGRESS" {
		return "", false
	}
	id, _ := e.Details["job_id"].(string)
	return id, id != ""
}

func exportFailed(e api.Export) error {
	if e.Error == nil {
		return output.New("EXPORT_FAILED", "Export "+e.ID+" ended "+string(e.Status)+" without a link.",
			"Start the export again with whisk export --wait.", map[string]any{"id": e.ID, "status": e.Status})
	}
	details := map[string]any{"id": e.ID}
	for k, v := range e.Error.Details {
		details[k] = v
	}
	return &output.Error{Code: e.Error.Code, Message: e.Error.Message, Fix: e.Error.Fix, Docs: e.Error.Docs, Details: details}
}

func exportSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func textBlocks(lines []string) []reportBlock {
	return lo.Map(lines, func(l string, _ int) reportBlock { return reportBlock{Text: l} })
}
