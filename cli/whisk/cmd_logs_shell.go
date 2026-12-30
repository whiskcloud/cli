//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func logForwardingCmd(s *session) *cobra.Command {
	c := logForwardingCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		list, err := api.Call(s.ctx, client, endpoints.ListLogDestinations, org)
		if err != nil {
			return wrap(err)
		}
		page := s.dashboard() + "/o/" + org + "/settings#logs"
		view := renderLogDestinations(localZone(), list, page)
		s.printer.Result(map[string]any{"org": org, "included": list.Included, "destinations": list.Items, "dashboard": page}, func(w io.Writer) {
			s.printTabled(w, view)
		})
		return nil
	})
	test := logForwardingTestCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		if err := client.TestLogDestination(s.ctx, org, args[0]); err != nil {
			return wrap(err)
		}
		s.printer.Result(map[string]any{"org": org, "id": args[0], "sent": true}, func(w io.Writer) {
			fmt.Fprintln(w, "The destination took the test line.")
		})
		return nil
	})
	c.AddCommand(test)
	return c
}

func logsCmd(s *session) *cobra.Command {
	c := logsCommand(func(cmd *cobra.Command, args []string) error {
		return s.readLogs(cmd.Flags())
	})
	f := c.Flags()
	f.BoolP("follow", "f", false, "keep the stream open and print lines as they arrive")
	f.Bool("raw", false, "print each JSON line as the object the app wrote (for a person piping into jq; --json gives every line with its time and stream)")
	f.String("since", "1h", "how far back to read: 30m, 6h, 7d, or an RFC 3339 time")
	f.String("until", "", "only lines before this: 30m, 6h, 7d ago, or an RFC 3339 time")
	f.String("env", "", "one environment: production or preview:<branch>")
	f.String("grep", "", "free text, or field=value for a field of a JSON line")
	f.Int("limit", 200, "how many lines to read when not following")
	c.AddCommand(logForwardingCmd(s))
	return c
}

func (s *session) readLogs(flags *pflag.FlagSet) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	follow, _ := flags.GetBool("follow")
	raw, _ := flags.GetBool("raw")
	limit, _ := flags.GetInt("limit")
	q := api.LogQuery{Env: text("env"), Grep: text("grep"), Since: text("since"), Until: text("until"), Limit: limit}
	if follow {
		return s.followLogs(client, org, app, q, raw)
	}
	found, err := client.Logs(s.ctx, org, app, q)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(logsResult(org, app, found), func(w io.Writer) {
		_, _ = io.WriteString(w, logsView(localZone(), found, raw))
	})
	return nil
}

func (s *session) followLogs(client *api.Client, org, app string, q api.LogQuery, raw bool) error {
	ctx, stop := signal.NotifyContext(s.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := client.TailLogs(ctx, org, app, q, func(batch []api.LogLine) error {
		for _, l := range batch {
			s.printer.Line(l, formatLine(localZone(), l, raw))
		}
		return nil
	})
	return unlessStopped(ctx, err)
}

func unlessStopped(ctx context.Context, err error) error {
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return wrap(err)
	}
	return nil
}

func errorGroupsCmd(s *session, explain *cobra.Command) *cobra.Command {
	c := errorGroupsCommand(func(cmd *cobra.Command, args []string) error {
		named := len(args) == 1
		if named {
			return explainError(explain, args)
		}
		return s.listErrorGroups(cmd.Flags())
	})
	f := c.Flags()
	f.String("since", "", "only groups seen since: 24h, 7d")
	f.String("query", "", "only groups whose error says these words")
	f.Int("limit", 25, "how many groups to show")
	f.String("resolve", "", "mark a group resolved by id")
	f.String("ignore", "", "mark a group ignored by id")
	c.AddCommand(errorShowCmd(s))
	return c
}

func explainError(explain *cobra.Command, args []string) error {
	if errorsArgOf(args[0]) == errorsArgGroup {
		return notAnErrorCode(args[0])
	}
	return explain.RunE(explain, args)
}

func (s *session) listErrorGroups(flags *pflag.FlagSet) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	resolve, ignore := text("resolve"), text("ignore")
	limit, _ := flags.GetInt("limit")
	id, status, marking := errorMark(resolve, ignore)
	if marking {
		return s.markError(client, org, app, id, status)
	}
	groups, err := client.ErrorGroups(s.ctx, org, app, text("query"), text("since"), limit)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "errors": groups}, func(w io.Writer) {
		s.printTabled(w, errorGroupsView(groups, time.Now()))
	})
	return nil
}

func (s *session) markError(client *api.Client, org, app, id, status string) error {
	if err := client.SetErrorStatus(s.ctx, org, app, id, status); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"id": id, "status": status}, func(w io.Writer) {
		fmt.Fprintf(w, "%s is %s.\n", id, status)
	})
	return nil
}
