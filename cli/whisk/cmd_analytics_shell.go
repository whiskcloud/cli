//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
)

func addReadingFlags(c *cobra.Command) {
	c.Flags().String("period", "", "the period: 24h, 7d, 30d or 90d (default 7d)")
	c.Flags().String("from", "", "start at a date, 2026-11-01, or a time, 2026-11-01T09:00:00Z, in place of --period")
	c.Flags().String("to", "", "end with a date (its whole day) or a time; default now")
	c.Flags().String("tz", "", "the time zone dates and days are in, such as America/New_York (default UTC)")
}

func addFilterFlags(c *cobra.Command) {
	c.Flags().String("source", "", "only visits from this site, such as google.com (a comma means any of)")
	c.Flags().String("page", "", "only visits that viewed this page, such as /pricing")
	c.Flags().String("event", "", "only visits that sent this event, such as signup")
	c.Flags().String("country", "", "only visits from this country, as its two-letter code such as US")
	c.Flags().String("region", "", "only visits from this region")
	c.Flags().String("city", "", "only visits from this city")
	c.Flags().String("browser", "", "only visits in this browser, such as Chrome")
	c.Flags().String("os", "", "only visits on this system, such as iOS")
	c.Flags().String("device", "", "only visits on this kind of device: desktop, mobile or tablet")
}

func analyticsQueryOf(flags *pflag.FlagSet) api.AnalyticsQuery {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	limit, _ := flags.GetInt("limit")
	return api.AnalyticsQuery{Period: text("period"), From: text("from"), To: text("to"), TZ: text("tz"), Source: text("source"), Page: text("page"), Event: text("event"), By: text("by"), Limit: limit,
		Country: text("country"), Region: text("region"), City: text("city"), Browser: text("browser"), OS: text("os"), Device: text("device")}
}

func analyticsCmd(s *session) *cobra.Command {
	c := analyticsCommand(func(cmd *cobra.Command, _ []string) error { return s.analytics(analyticsQueryOf(cmd.Flags())) })
	addReadingFlags(c)
	addFilterFlags(c)
	c.Flags().String("by", "", "break the reading down by hour, day, month, page, entry, exit, source, event, event-property, country, browser, os or device")
	c.Flags().Int("limit", 0, "how many rows a breakdown by name lists (default 10, at most 500)")
	c.AddCommand(crawlersCmd(s), journeyCmd(s), visitorsCmd(s), visitorCmd(s), trafficCmd(s))
	return c
}

func (s *session) analytics(q api.AnalyticsQuery) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	a, err := client.Analytics(s.ctx, org, app, q)
	if err != nil {
		return wrap(err)
	}
	shown := normalizedAnalytics(a)
	s.printer.Result(map[string]any{"org": org, "app": app, "analytics": shown}, func(w io.Writer) { s.printBlocks(w, analyticsBlocks(shown)) })
	return nil
}

func visitorsCmd(s *session) *cobra.Command {
	c := visitorsCommand(func(cmd *cobra.Command, _ []string) error {
		cursor, _ := cmd.Flags().GetString("cursor")
		return s.visitors(analyticsQueryOf(cmd.Flags()), cursor)
	})
	addReadingFlags(c)
	addFilterFlags(c)
	c.Flags().String("cursor", "", "the next page, as the last one named it")
	return c
}

func (s *session) visitors(q api.AnalyticsQuery, cursor string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	v, err := client.Visitors(s.ctx, org, app, q, cursor)
	if err != nil {
		return wrap(err)
	}
	shown := normalizedVisitors(v)
	s.printer.Result(map[string]any{"org": org, "app": app, "visitors": shown}, func(w io.Writer) { s.printBlocks(w, visitorsBlocks(shown, time.Local)) })
	return nil
}

func (s *session) printBlocks(w io.Writer, blocks []reportBlock) {
	printReportBlocks(s.printer, w, blocks)
}

func printReportBlocks(p output.Printer, w io.Writer, blocks []reportBlock) {
	for _, b := range blocks {
		if b.Gap {
			fmt.Fprintln(w)
		}
		if b.Header != nil {
			p.Table(w, b.Header, b.Rows)
		}
		if b.Header == nil {
			fmt.Fprintln(w, b.Text)
		}
	}
}

func visitorCmd(s *session) *cobra.Command {
	c := visitorCommand(func(cmd *cobra.Command, args []string) error {
		return s.visitor(args[0], analyticsQueryOf(cmd.Flags()))
	})
	addReadingFlags(c)
	return c
}

func (s *session) visitor(id string, q api.AnalyticsQuery) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := client.VisitorSteps(s.ctx, org, app, id, q)
	if err != nil {
		return wrap(err)
	}
	shown := normalizedSteps(d)
	s.printer.Result(map[string]any{"org": org, "app": app, "visitor": shown}, func(w io.Writer) { s.printBlocks(w, stepBlocks(shown.Steps, time.Local)) })
	return nil
}
