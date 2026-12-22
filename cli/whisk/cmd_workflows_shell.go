//purity:shell

package whisk

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func functionsCmd(s *session) *cobra.Command {
	functions := functionsCommand()

	list := functionsListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		fns, err := client.ListFunctions(s.ctx, org, app)
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "functions": fns}, func(w io.Writer) { s.printBlocks(w, functionBlocks(fns, triggerZones(functionTriggers(fns)))) })
		return nil
	})

	graph := functionsGraphCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		f, err := client.FunctionGraph(s.ctx, org, app, args[0])
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"function": f}, func(w io.Writer) { s.printBlocks(w, graphBlocks(f, triggerZones(f.Triggers))) })
		return nil
	})

	functions.AddCommand(list, graph)
	return functions
}

func eventsCmd(s *session) *cobra.Command {
	events := eventsCommand()

	send := eventsSendCommand(func(cmd *cobra.Command, args []string) error {
		payload, err := eventData(flagText(cmd, "data"), flagText(cmd, "data-file"), s.readInput)
		if err != nil {
			return err
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		id, err := client.SendEvent(s.ctx, org, app, args[0], payload, flagText(cmd, "dedupe"))
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"id": id, "name": args[0]}, func(w io.Writer) {
			s.printBlocks(w, []reportBlock{{Text: fmt.Sprintf("Sent %s as %s. See what it started with whisk runs list --event %s.", args[0], id, id)}})
		})
		return nil
	})
	send.Flags().String("data", "", "the event's data as JSON, or @file to read it from a file")
	send.Flags().String("data-file", "", "a file holding the event's data as JSON; - reads stdin")
	send.Flags().String("dedupe", "", "a key that suppresses a repeat for 24 hours")

	events.AddCommand(send)
	return events
}

func approvalsCmd(s *session) *cobra.Command {
	approvals := approvalsCommand()

	list := approvalsListCommand(func(cmd *cobra.Command, args []string) error {
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		list, err := client.ListApprovals(s.ctx, org, app, flagText(cmd, "status"))
		if err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "app": app, "approvals": list}, func(w io.Writer) { s.printBlocks(w, approvalBlocks(list)) })
		return nil
	})
	list.Flags().String("status", "pending", "pending, approved, rejected or expired; empty for all")

	approvals.AddCommand(list)
	return approvals
}

func (s *session) readInput(path string) ([]byte, error) {
	stdin := path == "-"
	if stdin {
		return io.ReadAll(s.env.Stdin)
	}
	return os.ReadFile(inputPath(s.env.Dir, path))
}

func triggerZones(triggers []api.Trigger) map[string]*time.Location {
	return lo.FromEntries(lo.FilterMap(triggers, func(t api.Trigger, _ int) (lo.Entry[string, *time.Location], bool) {
		loc, err := time.LoadLocation(zoneName(t))
		return lo.Entry[string, *time.Location]{Key: zoneName(t), Value: loc}, err == nil
	}))
}
