package whisk

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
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

func functionsCmd(s *session) *cobra.Command {
	functions := &cobra.Command{Use: "functions", Short: "Workflow functions the app declares"}

	list := &cobra.Command{
		Use:   "list",
		Short: "List the app's functions with their triggers and drift",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			fns, err := client.ListFunctions(s.ctx, org, app)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "functions": fns}, func(w io.Writer) {
				if len(fns) == 0 {
					fmt.Fprintln(w, "This app declares no functions. Add one under functions: in whisk.yaml.")
					return
				}
				rows := make([][]string, len(fns))
				for i, f := range fns {
					rows[i] = []string{f.Name, triggerText(f.Triggers), ranText(f), driftText(f.Drift)}
				}
				s.printer.Table(w, []string{"FUNCTION", "TRIGGER", "RUNS", "DRIFT"}, rows)
			})
			return nil
		},
	}

	graph := &cobra.Command{
		Use:   "graph <name>",
		Short: "Show a function's declared steps beside the ones its runs took",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			f, err := client.FunctionGraph(s.ctx, org, app, args[0])
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"function": f}, func(w io.Writer) {
				fmt.Fprintf(w, "%s: %s\n", f.Name, triggerText(f.Triggers))
				fmt.Fprintf(w, "declared: %s\n", orNone(strings.Join(f.Declared, " → ")))
				fmt.Fprintf(w, "observed: %s\n", orNone(strings.Join(f.Observed, " → ")))
				if len(f.Drift.Unexpected) > 0 {
					fmt.Fprintf(w, "ran but not declared: %s\n", strings.Join(f.Drift.Unexpected, ", "))
				}
				if len(f.Drift.NeverRan) > 0 {
					fmt.Fprintf(w, "declared but never ran: %s\n", strings.Join(f.Drift.NeverRan, ", "))
				}
				if !api.Drifted(f.Drift) {
					fmt.Fprintln(w, "No drift: every declared step has run and nothing else has.")
				}
			})
			return nil
		},
	}

	functions.AddCommand(list, graph)
	return functions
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
	why := r.Error.Code
	if api.Platform(r.Error) {
		why += " (Whisk's side)"
	}
	if r.RerunRunID != "" {
		why += ", re-run as " + r.RerunRunID
	}
	return why
}

func runsOfFunction(runs []api.Run, function string) []api.Run {
	if function == "" {
		return runs
	}
	out := make([]api.Run, 0, len(runs))
	for _, r := range runs {
		if r.Function == function {
			out = append(out, r)
		}
	}
	return out
}

func eventsCmd(s *session) *cobra.Command {
	events := &cobra.Command{Use: "events", Short: "The app's queue"}

	var data, dataFile, dedupe string
	send := &cobra.Command{
		Use:   "send <name>",
		Short: "Send an event into the app's queue",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			payload, err := eventData(data, dataFile, s.readInput)
			if err != nil {
				return err
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			id, err := client.SendEvent(s.ctx, org, app, args[0], payload, dedupe)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"id": id, "name": args[0]}, func(w io.Writer) {
				fmt.Fprintf(w, "Sent %s as %s. See what it started with whisk runs list --event %s.\n", args[0], id, id)
			})
			return nil
		},
	}
	send.Flags().StringVar(&data, "data", "", "the event's data as JSON, or @file to read it from a file")
	send.Flags().StringVar(&dataFile, "data-file", "", "a file holding the event's data as JSON; - reads stdin")
	send.Flags().StringVar(&dedupe, "dedupe", "", "a key that suppresses a repeat for 24 hours")

	events.AddCommand(send)
	return events
}

func eventData(data, file string, read func(path string) ([]byte, error)) (map[string]any, error) {
	if path, ok := strings.CutPrefix(data, "@"); ok {
		if file != "" {
			return nil, output.New("INVALID_REQUEST", "--data @file and --data-file both name a file.", "Pass one of them.", nil)
		}
		data, file = "", path
	}
	payload := map[string]any{}
	switch {
	case data != "" && file != "":
		return nil, output.New("INVALID_REQUEST", "--data and --data-file were both given.", "Pass the JSON inline with --data or in a file with --data-file, not both.", nil)
	case file != "":
		raw, err := read(file)
		if err != nil {
			return nil, output.New("INVALID_REQUEST", "Could not read "+file+": "+err.Error()+".", "Pass the path of a readable file with --data-file, or - for stdin.", map[string]any{"file": file})
		}
		if err := json.Unmarshal(decodeText(raw), &payload); err != nil {
			return nil, output.New("INVALID_REQUEST", file+" is not a JSON object: "+err.Error()+".", `Write one object to the file, for example {"id":42}.`, map[string]any{"file": file})
		}
	case data != "":
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			return nil, output.New("INVALID_REQUEST", "--data is not valid JSON.", `Pass an object, for example --data '{"id":42}'. In PowerShell, write it to a file and pass --data-file data.json.`, nil)
		}
	}
	return payload, nil
}

func decodeText(b []byte) []byte { return textenc.Decode(b) }

func (s *session) readInput(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(s.env.Stdin)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.env.Dir, path)
	}
	return os.ReadFile(path)
}

func approvalsCmd(s *session) *cobra.Command {
	approvals := &cobra.Command{Use: "approvals", Short: "Decisions the app's workflows are waiting on"}

	var status string
	list := &cobra.Command{
		Use:   "list",
		Short: "List approvals, pending by default",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			list, err := client.ListApprovals(s.ctx, org, app, status)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "approvals": list}, func(w io.Writer) {
				if len(list) == 0 {
					fmt.Fprintln(w, "Nothing is waiting for a decision.")
					return
				}
				rows := make([][]string, len(list))
				for i, a := range list {
					rows[i] = []string{a.Title, a.To, string(a.Status), a.URL}
				}
				s.printer.Table(w, []string{"WAITING FOR", "WHO DECIDES", "STATUS", "OPEN"}, rows)
				fmt.Fprintln(w, "\nA person decides an approval; open the link and choose.")
			})
			return nil
		},
	}
	list.Flags().StringVar(&status, "status", "pending", "pending, approved, rejected or expired; empty for all")

	approvals.AddCommand(list)
	return approvals
}

func triggerText(triggers []api.Trigger) string {
	var out []string
	for _, t := range triggers {
		switch {
		case t.Event != "":
			out = append(out, "on "+t.Event)
		case t.Cron != "":
			out = append(out, cronText(t))
		}
	}
	return orNone(strings.Join(out, ", "))
}

func cronText(t api.Trigger) string {
	zone := t.TZ
	if zone == "" {
		zone = "UTC"
	}
	text := t.Cron + " " + zone
	if t.RunsAs != "" {
		text += " (runs as " + t.RunsAs + " on this plan)"
	}
	if t.NextRun == nil {
		return text
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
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
