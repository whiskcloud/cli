//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func tracesCmd(s *session) *cobra.Command {
	c := tracesCommand(func(cmd *cobra.Command, args []string) error {
		return s.listTraces(cmd.Flags())
	})
	f := c.Flags()
	f.String("since", "1h", "how far back to read: 30m, 6h, 7d, or an RFC 3339 time")
	f.String("until", "", "the end of the window: a duration ago or an RFC 3339 time")
	f.String("env", "", "one environment: production or preview:<branch>")
	f.Bool("slowest", false, "the slowest traces first, instead of the most recent")
	f.String("min", "", "only traces at least this long: 500ms, 2s")
	f.String("q", "", "text the request's name or path contains")
	f.Int("limit", 50, "how many traces to show, at most 200")
	c.AddCommand(traceShowCmd(s))
	return c
}

func traceFiltersOf(flags *pflag.FlagSet) (traceFilters, error) {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	slowest, _ := flags.GetBool("slowest")
	limit, _ := flags.GetInt("limit")
	minMS, err := parseMinMS(text("min"))
	return traceFilters{env: text("env"), since: text("since"), until: text("until"), q: text("q"), minMS: minMS, slowest: slowest, limit: limit}, err
}

func (s *session) listTraces(flags *pflag.FlagSet) error {
	filters, err := traceFiltersOf(flags)
	if err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	list, err := client.Traces(s.ctx, org, app, filters.query())
	if err != nil {
		return wrap(err)
	}
	items := orEmpty(list.Items)
	s.printer.Result(map[string]any{"org": org, "app": app, "traces": items, "retention_days": list.RetentionDays, "usage": list.Usage}, func(w io.Writer) {
		s.printTabled(w, tracesView(localZone(), items))
		s.printUsageNote(w, usageNote(list.Usage))
	})
	return nil
}

func (s *session) printUsageNote(w io.Writer, line string) {
	if line != "" {
		fmt.Fprintln(w, s.printer.Warn(line))
	}
}

func traceShowCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "show <trace-id-or-request-id>",
		Short: "One trace as a waterfall of its spans",
		Long: `Prints every span of one trace, indented under its parent, with when it started from the
trace's start, how long it took and a bar to scale. A failed span is marked x and followed by its
status message and the message of any exception it recorded. The id is the 32 hex character trace
id or the request's 26 character X-Whisk-Request-Id, as a log line's request_id prints it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := normalizeTraceID(args[0])
			if err != nil {
				return err
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			t, err := api.Call(s.ctx, client, endpoints.GetTrace, org, app, id)
			if err != nil {
				return wrap(err)
			}
			if t.Spans == nil {
				t.Spans = []api.Span{}
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "trace": t}, func(w io.Writer) {
				for _, line := range renderTrace(localZone(), t, waterfallWidth) {
					fmt.Fprintln(w, line)
				}
			})
			return nil
		},
	}
}
