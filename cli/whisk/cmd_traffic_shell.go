//purity:shell

package whisk

import (
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func trafficCmd(s *session) *cobra.Command {
	c := trafficCommand(func(cmd *cobra.Command, args []string) error {
		text := func(name string) string { v, _ := cmd.Flags().GetString(name); return v }
		status, _ := cmd.Flags().GetInt("status")
		limit, _ := cmd.Flags().GetInt("limit")
		list, _ := cmd.Flags().GetBool("list")
		q := api.TrafficQuery{
			Reading: analyticsQueryOf(cmd.Flags()), By: text("by"), Cached: text("cached"), Status: status, Limit: limit,
			Filters: trafficFilterValues(lo.Map(trafficFilters, func(f trafficFilter, _ int) string { return text(f.flag) })),
		}
		return s.traffic(list, q)
	})
	addReadingFlags(c)
	c.Flags().String("by", "day", "group by any of day, hour, path, query, status, cached, edge_cache, source, method, host, agent, kind, user_agent, referer, user_id, address, country and network, as a comma list in order")
	c.Flags().Bool("list", false, "list the latest requests one by one instead of counting them")
	for _, f := range trafficFilters {
		c.Flags().String(f.flag, "", f.usage)
	}
	c.Flags().Int("status", 0, "only requests answered with this status, such as 404")
	c.Flags().String("cached", "", "true for only what the CDN answered from its copy, false for the rest")
	c.Flags().Int("limit", 0, "how many rows or requests to list (default 100, at most 1000)")
	return c
}

func (s *session) traffic(list bool, q api.TrafficQuery) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	if list {
		return s.trafficRequests(client, org, app, q)
	}
	t, err := client.Traffic(s.ctx, org, app, q)
	if err != nil {
		return wrap(err)
	}
	shown := shownTraffic(t)
	s.printer.Result(map[string]any{"org": org, "app": app, "traffic": shown}, func(w io.Writer) { s.printBlocks(w, trafficBlocks(shown)) })
	return nil
}

func (s *session) trafficRequests(client *api.Client, org, app string, q api.TrafficQuery) error {
	t, err := client.TrafficRequests(s.ctx, org, app, q)
	if err != nil {
		return wrap(err)
	}
	shown := shownTrafficRequests(t)
	s.printer.Result(map[string]any{"org": org, "app": app, "traffic": shown}, func(w io.Writer) { s.printBlocks(w, trafficRequestBlocks(shown)) })
	return nil
}
