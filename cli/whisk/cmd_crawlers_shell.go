//purity:shell

package whisk

import (
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func crawlersCmd(s *session) *cobra.Command {
	c := crawlersCommand(func(cmd *cobra.Command, args []string) error {
		text := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
		return s.crawlers(text("period"), text("crawler"), text("status"))
	})
	c.Flags().String("period", "7d", "the period: 24h, 7d, 30d or 90d")
	c.Flags().String("crawler", "", "one crawler's pages, answers and journeys, by its name: Googlebot, GPTBot…")
	c.Flags().String("status", "", "only the requests answered with this status or class: 404, 4xx, 5xx")
	return c
}

func journeyCmd(s *session) *cobra.Command {
	return journeyCommand(func(cmd *cobra.Command, args []string) error {
		return s.journey(args[0])
	})
}

func (s *session) crawlers(period, crawler, status string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	a, err := client.Crawlers(s.ctx, org, app, period, crawler, status)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "crawlers": a}, func(w io.Writer) { s.printBlocks(w, appCrawlerBlocks(a, time.Local)) })
	return nil
}

func (s *session) journey(id string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := api.Call(s.ctx, client, endpoints.GetCrawlerJourney, org, app, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "journey": d}, func(w io.Writer) { s.printBlocks(w, journeyBlocks(d, time.Local)) })
	return nil
}
