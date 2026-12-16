//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/endpoints"

	"github.com/whisk-run/cli/internal/api"
)

type runsListOptions struct {
	Event, Function, Status, Since string
	Limit                          uint
}

func runsListOptionsOf(flags *pflag.FlagSet) runsListOptions {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	limit, _ := flags.GetUint("limit")
	return runsListOptions{Event: text("event"), Function: text("function"), Status: text("status"), Since: text("since"), Limit: limit}
}

func runsCmd(s *session) *cobra.Command {
	list := runsListCommand(func(cmd *cobra.Command, args []string) error { return s.runsList(runsListOptionsOf(cmd.Flags()), args) })
	list.Flags().String("event", "", "only the runs this event started")
	list.Flags().String("function", "", "only runs of this function")
	list.Flags().String("status", "", "only runs in this status: running, failed, parked, completed, cancelled")
	list.Flags().Uint("limit", 0, "at most this many runs, the newest; every match when left out")
	list.Flags().String("since", "", "only runs started in the last duration (30m, 6h, 30d) or since an RFC 3339 time; the last 7 days when left out")

	show := &cobra.Command{
		Use:   "show <id>",
		Short: "Show one run: its steps, timing and output",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return s.runShow(args[0]) },
	}
	replay := &cobra.Command{
		Use:   "replay <id>",
		Short: "Run a failed or parked run again; prints the new run",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return s.runReplay(args[0]) },
	}
	cancel := &cobra.Command{
		Use:   "cancel <id>",
		Short: "Stop a running or parked run",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return s.runCancel(args[0]) },
	}
	runs := &cobra.Command{Use: "runs", Short: "Runs of the app's functions"}
	runs.AddCommand(list, show, replay, cancel)
	return runs
}

func (s *session) runsFetched(byEvent bool, client *api.Client, org, app string, o runsListOptions, function string) ([]api.Run, error) {
	if byEvent {
		list, err := client.RunsOfEvent(s.ctx, org, app, o.Event)
		if err != nil {
			return nil, wrap(err)
		}
		return runsOfFunction(list, function), nil
	}
	since, sinceErr := parseSince(o.Since, time.Now())
	filter, refused := runFilterOf(function, o.Status, o.Since, since, sinceErr)
	if refused != nil {
		return nil, refused
	}
	list, err := client.ListRuns(s.ctx, org, app, filter)
	if err != nil {
		return nil, wrap(err)
	}
	return list, nil
}

func (s *session) runsList(o runsListOptions, args []string) error {
	function, refused := runsFilter(args, o.Function)
	if refused != nil {
		return refused
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	byEvent := o.Event != ""
	list, err := s.runsFetched(byEvent, client, org, app, o, function)
	if err != nil {
		return err
	}
	shown := newestRuns(list, o.Limit)
	s.printer.Result(runsResult(org, app, o.Event, shown), func(w io.Writer) { s.printBlocks(w, runsBlocks(shown, o.Event, time.Local)) })
	return nil
}

func (s *session) runShow(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	r, err := api.Call(s.ctx, client, endpoints.GetRun, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"run": r}, func(w io.Writer) {
		for _, line := range runShowLines(r) {
			fmt.Fprintln(w, line)
		}
	})
	return nil
}

func (s *session) runReplay(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	r, err := api.Call(s.ctx, client, endpoints.ReplayRun, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"replayed": id, "run": r}, func(w io.Writer) { fmt.Fprintln(w, replayLine(id, r)) })
	return nil
}

func (s *session) runCancel(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	r, err := api.Call(s.ctx, client, endpoints.CancelRun, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"run": r}, func(w io.Writer) { fmt.Fprintln(w, cancelLine(r)) })
	return nil
}
