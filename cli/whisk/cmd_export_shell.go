//purity:shell
package whisk

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func exportCmd(s *session) *cobra.Command {
	c := exportCommand(func(cmd *cobra.Command, _ []string) error {
		wait, _ := cmd.Flags().GetBool("wait")
		return s.export(wait)
	})
	c.Flags().Bool("wait", false, "follow the export, or the one already running, and print its link when it is ready")
	c.AddCommand(exportShowCmd(s))
	return c
}

func (s *session) export(wait bool) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	started, startErr := api.Call(s.ctx, client, endpoints.StartExport, org)
	plan := exportStart(wait, started, startErr)
	refuse := plan.Refuse
	if refuse {
		return wrap(startErr)
	}
	resumed := plan.Resumed
	if resumed {
		fmt.Fprintln(s.env.Stderr, exportResumedLine(plan.Export.ID))
	}
	if !wait {
		s.printer.Result(exportResult(org, plan.Export), func(w io.Writer) { fmt.Fprintln(w, exportStartedLine(plan.Export.ID)) })
		return nil
	}
	final, err := followExport(s.ctx, client, org, plan.Export.ID, s.env.Stderr, exportPoll)
	if err != nil {
		return wrap(err)
	}
	result, outcomeErr := exportOutcome(org, final)
	if outcomeErr != nil {
		return outcomeErr
	}
	s.printer.Result(result, func(w io.Writer) { s.printBlocks(w, textBlocks(exportLines(final, time.Local))) })
	return nil
}

func exportShowCmd(s *session) *cobra.Command {
	return exportShowCommand(func(cmd *cobra.Command, args []string) error { return s.exportShow(args[0]) })
}

func (s *session) exportShow(id string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	e, err := api.Call(s.ctx, client, endpoints.GetExport, org, id)
	if err != nil {
		return wrap(err)
	}
	result, outcomeErr := exportShowOutcome(org, e)
	if outcomeErr != nil {
		return outcomeErr
	}
	s.printer.Result(result, func(w io.Writer) { s.printBlocks(w, textBlocks(exportLines(e, time.Local))) })
	return nil
}

func followExport(ctx context.Context, client *api.Client, org, id string, log io.Writer, every time.Duration) (api.Export, error) {
	return follow(ctx, every, "", log,
		func(c context.Context) (api.Export, error) { return api.Call(c, client, endpoints.GetExport, org, id) },
		func(e api.Export) string { return exportFollowLine(id, e.Status) },
		func(e api.Export) bool { return exportEnded(e.Status) })
}

func followRestore(ctx context.Context, client *api.Client, org, app, id string, log io.Writer, every time.Duration) (api.Restore, error) {
	return follow(ctx, every, "", log,
		func(c context.Context) (api.Restore, error) { return client.GetRestore(c, org, app, id) },
		func(r api.Restore) string { return restoreFollowLine(id, r.Status) },
		func(r api.Restore) bool { return restoreEnded(r.Status) })
}

func followMove(ctx context.Context, client *api.Client, org, appID string, log io.Writer, every time.Duration) (api.AppMove, error) {
	return follow(ctx, every, "", log,
		func(c context.Context) (api.AppMove, error) {
			return api.Call(c, client, endpoints.GetMove, org, appID)
		},
		followLine,
		func(m api.AppMove) bool { return moveEnded(m.Status) })
}

func follow[T any](ctx context.Context, every time.Duration, last string, log io.Writer, fetch func(context.Context) (T, error), line func(T) string, ended func(T) bool) (T, error) {
	v, err := fetch(ctx)
	if err != nil {
		return v, err
	}
	now := line(v)
	step := followNext(last, now, ended(v))
	say := step.Say
	if say {
		fmt.Fprintln(log, now)
	}
	done := step.Done
	if done {
		return v, nil
	}
	select {
	case <-ctx.Done():
		return v, ctx.Err()
	case <-time.After(every):
	}
	return follow(ctx, every, now, log, fetch, line, ended)
}
