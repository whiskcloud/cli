package whisk

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
)

func skillFileName(arg string) string {
	if strings.HasSuffix(arg, ".md") {
		return arg
	}
	return arg + ".md"
}

func lineEnded(text string) string {
	if strings.HasSuffix(text, "\n") {
		return text
	}
	return text + "\n"
}

type cronEntry struct {
	Name   string   `json:"name"`
	Cron   string   `json:"cron"`
	TZ     string   `json:"tz"`
	RunsAs string   `json:"runs_as,omitempty"`
	Next   []string `json:"next"`
}

func deployedCrons(fns []api.Function) []cronEntry {
	return slices.Concat(lo.Map(fns, func(f api.Function, _ int) []cronEntry { return cronsOf(f) })...)
}

func cronsOf(f api.Function) []cronEntry {
	return lo.FilterMap(f.Triggers, func(t api.Trigger, _ int) (cronEntry, bool) {
		return cronEntry{Name: f.Name, Cron: t.Cron, TZ: cmp.Or(t.TZ, "UTC"), RunsAs: t.RunsAs, Next: scheduledRun(t.NextRun)}, t.Cron != ""
	})
}

func scheduledRun(at *time.Time) []string {
	if at == nil {
		return []string{}
	}
	return []string{at.UTC().Format(time.RFC3339)}
}

func declaredCrons(fns []manifest.Function) []cronEntry {
	return slices.Concat(lo.Map(fns, func(fn manifest.Function, _ int) []cronEntry {
		if fn.Cron == "" {
			return nil
		}
		return []cronEntry{{Name: fn.Name, Cron: fn.Cron, TZ: cmp.Or(fn.TZ, "UTC")}}
	})...)
}

const cronRunsShown = 3

type cronCursor struct {
	after time.Time
	shown int
}

func withRuns(e cronEntry, loc *time.Location, now time.Time) cronEntry {
	runs := over.Unfold(cronCursor{after: now}, func(c cronCursor) (string, cronCursor, bool) {
		if c.shown == cronRunsShown {
			return "", c, false
		}
		next, ok := manifest.NextCron(e.Cron, loc, c.after)
		return next.UTC().Format(time.RFC3339), cronCursor{after: next, shown: c.shown + 1}, ok
	})
	return cronEntry{Name: e.Name, Cron: e.Cron, TZ: e.TZ, RunsAs: e.RunsAs, Next: runs}
}

func withAllRuns(entries []cronEntry, zones map[string]*time.Location, now time.Time) []cronEntry {
	return slices.Concat(lo.Map(entries, func(e cronEntry, _ int) []cronEntry { return []cronEntry{withRuns(e, zones[e.TZ], now)} })...)
}

func cronRows(loc *time.Location, entries []cronEntry) [][]string {
	return lo.Map(entries, func(e cronEntry, _ int) []string {
		as := lo.Ternary(e.RunsAs != "" && e.RunsAs != e.Cron, " (runs as "+e.RunsAs+")", "")
		return []string{e.Name, e.Cron + as, e.TZ, nextRunText(loc, e.Next)}
	})
}

func nextRunText(loc *time.Location, next []string) string {
	if len(next) == 0 {
		return "never"
	}
	t, _ := time.ParseInLocation(time.RFC3339, next[0], loc)
	return t.In(loc).Format("2006-01-02 15:04 MST")
}

var cronHeader = []string{"FUNCTION", "CRON", "TZ", "NEXT RUN"}

func deployedCronsView(loc *time.Location, org, app string, entries []cronEntry) tabledText {
	if len(entries) == 0 {
		return tabledText{Before: fmt.Sprintf("%s/%s has no cron functions deployed.\n", org, app)}
	}
	return tabledText{Header: cronHeader, Rows: cronRows(loc, entries)}
}

func declaredCronsView(loc *time.Location, entries []cronEntry) tabledText {
	note := "From whisk.yaml in this directory, not what is deployed: bind the directory (whisk use <org>/<app>) and sign in to see the deployed schedules.\n"
	if len(entries) == 0 {
		return tabledText{Before: note + "No cron functions in whisk.yaml.\n"}
	}
	return tabledText{Before: note, Header: cronHeader, Rows: cronRows(loc, entries)}
}

func cronRunStarted(function string, r api.Run) string {
	if r.ID == "" {
		return fmt.Sprintf("Started %s by its event %s, as its schedule would; the engine has not listed the run yet. Find it with whisk runs list --event %s.", function, r.EventID, r.EventID)
	}
	return fmt.Sprintf("Started %s as %s (%s), as its schedule would. Follow it with whisk runs show %s, or whisk runs list %s.", function, r.ID, r.Status, r.ID, function)
}

func noManifestHere(dir string) error {
	return output.New("MANIFEST_INVALID", "whisk.yaml was not found in "+dir+".", "Run whisk init to write one, or run the command from the app directory.", nil)
}

func manifestRead(m manifest.Manifest, ps manifest.Problems, err error) (manifest.Manifest, error) {
	if err == nil {
		return m, nil
	}
	problems := lo.Map(ps, func(p manifest.Problem, _ int) map[string]string {
		return map[string]string{"path": p.Path, "message": p.Message, "code": p.Code}
	})
	return m, output.New(manifestCode(ps), err.Error(), "", map[string]any{"problems": problems})
}

func manifestCode(ps manifest.Problems) string {
	if len(ps) > 0 {
		return ps.Code()
	}
	return "MANIFEST_INVALID"
}

func unknownSkillFile(arg string, files []contract.SkillFile) error {
	known := lo.Map(files, func(f contract.SkillFile, _ int) string { return f.Name })
	return output.New("NOT_FOUND", arg+" is not one of the skill's files.", "Run whisk skill with one of the files in the table at the top of SKILL.md.", map[string]any{"known": known})
}

func sqlSchemaCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the whisk.yaml JSON schema (or the graph schema with --graph)",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func cronCommand() *cobra.Command {
	return &cobra.Command{Use: "cron", Short: "Scheduled functions"}
}

func cronListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's cron functions as deployed, or from whisk.yaml before a deploy, with their next run times",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}
