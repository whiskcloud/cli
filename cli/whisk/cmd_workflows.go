package whisk

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/textenc"
)

func functionsCommand() *cobra.Command {
	return &cobra.Command{Use: "functions", Short: "Workflow functions the app declares"}
}

func functionsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the app's functions with their triggers and drift",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func functionsGraphCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "graph <name>",
		Short: "Show a function's declared steps beside the ones its runs took",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func eventsCommand() *cobra.Command {
	return &cobra.Command{Use: "events", Short: "The app's queue"}
}

func eventsSendCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "send <name>",
		Short: "Send an event into the app's queue",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func approvalsCommand() *cobra.Command {
	return &cobra.Command{Use: "approvals", Short: "Decisions the app's workflows are waiting on"}
}

func approvalsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List approvals, pending by default",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func newestRuns(runs []api.Run, n uint) []api.Run {
	if n == 0 || n >= uint(len(runs)) {
		return runs
	}
	return runs[:n]
}

func runTrigger(r api.Run) string {
	switch {
	case r.Manual:
		return "by hand (whisk cron run), as its schedule would"
	case r.Trigger == "cron":
		return "on its schedule"
	case r.Trigger == "replay":
		return "by a replay"
	case r.Trigger != "":
		return "on the event " + r.Trigger
	}
	return ""
}

func runWhy(r api.Run) string {
	if r.Error == nil {
		switch {
		case r.RerunOf != "":
			return "re-run of " + r.RerunOf
		case r.Manual:
			return "started by hand"
		}
		return ""
	}
	why := r.Error.Code + lo.Ternary(api.Platform(r.Error), " (Whisk's side)", "")
	if r.RerunRunID != "" {
		return why + ", re-run as " + r.RerunRunID
	}
	return why
}

func runsOfFunction(runs []api.Run, function string) []api.Run {
	if function == "" {
		return runs
	}
	return lo.Filter(runs, func(r api.Run, _ int) bool { return r.Function == function })
}

func eventData(data, file string, read func(path string) ([]byte, error)) (map[string]any, error) {
	path, fromFile := strings.CutPrefix(data, "@")
	switch {
	case fromFile && file != "":
		return nil, output.New("INVALID_REQUEST", "--data @file and --data-file both name a file.", "Pass one of them.", nil)
	case fromFile:
		return eventPayload("", path, read)
	}
	return eventPayload(data, file, read)
}

func eventPayload(data, file string, read func(path string) ([]byte, error)) (map[string]any, error) {
	switch {
	case data != "" && file != "":
		return nil, output.New("INVALID_REQUEST", "--data and --data-file were both given.", "Pass the JSON inline with --data or in a file with --data-file, not both.", nil)
	case file != "":
		raw, err := read(file)
		if err != nil {
			return nil, output.New("INVALID_REQUEST", "Could not read "+file+": "+err.Error()+".", "Pass the path of a readable file with --data-file, or - for stdin.", map[string]any{"file": file})
		}
		payload, err := jsonObject(decodeText(raw))
		if err != nil {
			return nil, output.New("INVALID_REQUEST", file+" is not a JSON object: "+err.Error()+".", `Write one object to the file, for example {"id":42}.`, map[string]any{"file": file})
		}
		return payload, nil
	case data != "":
		payload, err := jsonObject([]byte(data))
		if err != nil {
			return nil, output.New("INVALID_REQUEST", "--data is not valid JSON.", `Pass an object, for example --data '{"id":42}'. In PowerShell, write it to a file and pass --data-file data.json.`, nil)
		}
		return payload, nil
	}
	return map[string]any{}, nil
}

func jsonObject(raw []byte) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func decodeText(b []byte) []byte { return textenc.Decode(b) }

func functionTriggers(fns []api.Function) []api.Trigger {
	return lo.FlatMap(fns, func(f api.Function, _ int) []api.Trigger { return f.Triggers })
}

func functionBlocks(fns []api.Function, zones map[string]*time.Location) []reportBlock {
	if len(fns) == 0 {
		return []reportBlock{{Text: "This app declares no functions. Add one under functions: in whisk.yaml."}}
	}
	return []reportBlock{{Header: []string{"FUNCTION", "TRIGGER", "RUNS", "DRIFT"}, Rows: lo.Map(fns, func(f api.Function, _ int) []string {
		return []string{f.Name, triggerText(f.Triggers, zones), ranText(f), driftText(f.Drift)}
	})}}
}

func graphBlocks(f api.Function, zones map[string]*time.Location) []reportBlock {
	lines := slices.Concat(
		[]string{
			fmt.Sprintf("%s: %s", f.Name, triggerText(f.Triggers, zones)),
			"declared: " + orNone(strings.Join(f.Declared, " → ")),
			"observed: " + orNone(strings.Join(f.Observed, " → ")),
		},
		lo.Ternary(len(f.Drift.Unexpected) > 0, []string{"ran but not declared: " + strings.Join(f.Drift.Unexpected, ", ")}, nil),
		lo.Ternary(len(f.Drift.NeverRan) > 0, []string{"declared but never ran: " + strings.Join(f.Drift.NeverRan, ", ")}, nil),
		lo.Ternary(!api.Drifted(f.Drift), []string{"No drift: every declared step has run and nothing else has."}, nil),
	)
	return lo.Map(lines, func(line string, _ int) reportBlock { return reportBlock{Text: line} })
}

func approvalBlocks(list []api.Approval) []reportBlock {
	if len(list) == 0 {
		return []reportBlock{{Text: "Nothing is waiting for a decision."}}
	}
	return []reportBlock{
		{Header: []string{"WAITING FOR", "WHO DECIDES", "STATUS", "OPEN"}, Rows: lo.Map(list, func(a api.Approval, _ int) []string {
			return []string{a.Title, a.To, string(a.Status), a.URL}
		})},
		{Text: "\nA person decides an approval; open the link and choose."},
	}
}

func triggerText(triggers []api.Trigger, zones map[string]*time.Location) string {
	return orNone(strings.Join(lo.FilterMap(triggers, func(t api.Trigger, _ int) (string, bool) {
		switch {
		case t.Event != "":
			return "on " + t.Event, true
		case t.Cron != "":
			return cronText(t, zones), true
		}
		return "", false
	}), ", "))
}

func zoneName(t api.Trigger) string {
	return lo.CoalesceOrEmpty(t.TZ, "UTC")
}

func cronText(t api.Trigger, zones map[string]*time.Location) string {
	zone := zoneName(t)
	text := t.Cron + " " + zone + lo.Ternary(t.RunsAs != "", " (runs as "+t.RunsAs+" on this plan)", "")
	if t.NextRun == nil {
		return text
	}
	loc, known := zones[zone]
	if !known {
		return text + " (next " + t.NextRun.UTC().Format("2006-01-02 15:04Z") + ")"
	}
	return text + " (next " + t.NextRun.In(loc).Format("2006-01-02 15:04 MST") + ")"
}

func ranText(f api.Function) string {
	if f.Ran {
		return "yes"
	}
	return "never"
}

func driftText(d api.Drift) string {
	switch {
	case len(d.Unexpected) > 0 && len(d.NeverRan) > 0:
		return fmt.Sprintf("%d extra, %d unrun", len(d.Unexpected), len(d.NeverRan))
	case len(d.Unexpected) > 0:
		return fmt.Sprintf("%d not declared", len(d.Unexpected))
	case len(d.NeverRan) > 0:
		return fmt.Sprintf("%d never ran", len(d.NeverRan))
	default:
		return "none"
	}
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func runsFilter(args []string, functionFlag string) (string, *output.Error) {
	if len(args) == 1 && functionFlag != "" && functionFlag != args[0] {
		return "", output.New("INVALID_REQUEST", fmt.Sprintf("Two functions given: %s and --function %s.", args[0], functionFlag), "Name the function once, as whisk runs list <function>.", nil)
	}
	return lo.Ternary(len(args) == 1, firstOr(args, ""), functionFlag), nil
}

func firstOr(items []string, fallback string) string {
	first, found := lo.First(items)
	return lo.Ternary(found, first, fallback)
}

func runFilterOf(function, status, sinceRaw string, since time.Time, sinceErr error) (api.RunFilter, error) {
	if sinceRaw != "" && sinceErr != nil {
		return api.RunFilter{}, sinceFlagError(sinceRaw)
	}
	return api.RunFilter{Function: function, Status: status, Since: lo.Ternary(sinceRaw != "", since, time.Time{})}, nil
}

func runsResult(org, app, event string, runs []api.Run) map[string]any {
	base := map[string]any{"org": org, "app": app, "runs": runs}
	return lo.Ternary(event != "", lo.Assign(base, map[string]any{"event": event}), base)
}

func whenPtrIn(t *time.Time, loc *time.Location) string {
	return lo.Ternary(t == nil, "-", whenIn(valueOf(t), loc))
}

func runsBlocks(runs []api.Run, event string, loc *time.Location) []reportBlock {
	if len(runs) == 0 {
		return []reportBlock{{Text: lo.Ternary(event != "", "No run started for that event. A function triggers on the event name it declares.", "No runs match. A function runs when its event is sent or its cron fires.")}}
	}
	return []reportBlock{{Header: []string{"RUN", "FUNCTION", "STATUS", "STARTED", "STEPS", "WHY"}, Rows: lo.Map(runs, func(r api.Run, _ int) []string {
		return []string{r.ID, r.Function, r.Status, whenPtrIn(r.StartedAt, loc), strings.Join(r.Steps, " → "), runWhy(r)}
	})}}
}

func runShowLines(r api.Run) []string {
	side := lo.Ternary(api.Platform(r.Error), "Whisk's side, not your code", "the app's side")
	failed := lo.Ternary(r.Error != nil, []string{
		fmt.Sprintf("failed: %s (%s): %s", valueOf(r.Error).Code, side, valueOf(r.Error).Message),
		fmt.Sprintf("fix: %s", valueOf(r.Error).Fix),
	}, nil)
	output, marshalErr := json.Marshal(r.Output)
	return lo.Compact(slices.Concat(
		[]string{fmt.Sprintf("%s %s (%s)", r.ID, r.Function, r.Status)},
		[]string{lo.Ternary(runTrigger(r) != "", "started: "+runTrigger(r), "")},
		[]string{"steps: " + orNone(strings.Join(r.Steps, " → "))},
		[]string{lo.Ternary(r.StartedAt != nil && r.EndedAt != nil, "took: "+tookText(r), "")},
		failed,
		[]string{lo.Ternary(r.RerunRunID != "", fmt.Sprintf("Whisk ran it again as %s. Follow it with whisk runs show %s.", r.RerunRunID, r.RerunRunID), "")},
		[]string{lo.Ternary(r.RerunOf != "", fmt.Sprintf("Whisk started this run again after it interrupted %s.", r.RerunOf), "")},
		[]string{lo.Ternary(r.Output != nil && r.Error == nil && marshalErr == nil, "output: "+truncate(string(output), 400), "")},
	))
}

func tookText(r api.Run) string {
	return valueOf(r.EndedAt).Sub(valueOf(r.StartedAt)).Round(time.Millisecond).String()
}

func replayLine(id string, r api.Run) string {
	return fmt.Sprintf("Replayed %s as %s (%s). Follow it with whisk runs show %s.", id, r.ID, r.Status, r.ID)
}

func cancelLine(r api.Run) string {
	return fmt.Sprintf("Cancelled %s (%s).", r.ID, r.Status)
}

func runsCommand() *cobra.Command {
	return &cobra.Command{Use: "runs", Short: "Runs of the app's functions"}
}

func runsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list [<function>] [--status failed|running|parked] [--since 1h] [--event id]",
		Short: "List the app's runs, newest first: all, one function's, or the runs one event started",
		Example: `  whisk runs list nightly-margin          the latest runs of one function, cron ones included
  whisk runs list --status failed --since 1d
  whisk runs list --event 01J8Z…          what one sent event started`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func inputPath(dir, path string) string {
	if !filepath.IsAbs(path) {
		return filepath.Join(dir, path)
	}
	return path
}
