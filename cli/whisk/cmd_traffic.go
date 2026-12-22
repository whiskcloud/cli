package whisk

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

type trafficFilter struct{ flag, param, usage string }

var trafficFilters = []trafficFilter{
	{"path", "path", "only requests for this page, such as /pricing"},
	{"query", "query", "only requests with exactly this query, without its ?, such as page=2"},
	{"method", "method", "only requests with this method, such as POST"},
	{"host", "host", "only requests to this hostname"},
	{"agent", "agent", "only requests from this agent, such as Googlebot, Chrome or curl"},
	{"kind", "kind", "only requests from this kind of agent: search, ai_assistant, ai_crawler, preview, seo, other, browser, tool or unknown"},
	{"user-agent", "user_agent", "only requests with exactly this user agent"},
	{"referer", "referer", "only requests with this referer, such as https://www.google.com/"},
	{"user-id", "user_id", "only requests from this signed-in person, by the user id the app knows them by"},
	{"address", "address", "only requests from this client address"},
	{"country", "country", "only requests from this country, two letters, such as NZ"},
	{"network", "network", "only requests from this network, such as GOOGLE"},
	{"source", "source", "edge for what Whisk's edge answered, cdn for what the CDN answered from its copy"},
	{"edge-cache", "edge_cache", "hit for what the edge's own cache answered, miss for what it was asked and passed on"},
}

func trafficCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "traffic",
		Short: "Every request to the app: pages, answers, the CDN's copy, who asked and from where",
		Long: `Prints every request Whisk's edge or the app's CDN answered for the app over a period (--period
24h, 7d, 30d or 90d, or --from and --to): people, crawlers and scripts alike, including what the
CDN answered from its copy, which never reaches the app. whisk analytics counts only the visits
whose browser ran the analytics script.

Each request is kept whole: its time, method, host, page and query (a token, key, code, password
or signature in it reads REDACTED), answer, bytes sent and received, how long the edge took in all,
how long the app took and how long a wake took, whether the CDN or the edge's own cache answered,
the user agent as sent and who it names, the referer, the signed-in person's user id, the
client's address, and the country and network that address is in.

--by groups the counts, in the order given, by any of:
  day, hour   the day or hour, UTC
  path        the page
  query       the query, secrets masked
  status      the answer, 200, 404…
  cached      whether the CDN answered from its copy
  source      edge or cdn
  method      GET, POST…
  host        the hostname asked for
  agent       a crawler's name (Googlebot, GPTBot…), a browser's (Chrome, Safari…), a tool's
              (curl, Python…), "Other bots", "Other" or "(none)"
  kind        the crawler's kind (search, ai_assistant, ai_crawler, preview, seo, other),
              browser, tool or unknown
  user_agent  the user agent as sent
  referer     the referer
  user_id     the signed-in person's user id, "-" for nobody
  address     the client's address
  country     the client's country, two letters
  network     the client's network
  edge_cache  hit or miss when the edge's own cache was asked
Each group counts its requests and the distinct addresses that made them.
--list prints the latest requests one by one instead; --json has every field of each.
The flags below narrow either. Requests are kept as long as the plan keeps analytics, at most 90
days, and the newest come in a few minutes late.`,
		Example: `  whisk analytics traffic --by day,kind
  whisk analytics traffic --by path,agent --status 404 --period 30d
  whisk analytics traffic --by country,network --kind unknown
  whisk analytics traffic --list --path /pricing --json`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func trafficBlocks(t api.AppTraffic) []reportBlock {
	if t.Requests == 0 {
		return []reportBlock{{Text: "No requests in that period match."}}
	}
	total := reportBlock{Text: fmt.Sprintf("%d requests in all, from %d addresses.", t.Requests, t.Addresses)}
	if len(t.By) == 0 {
		return []reportBlock{total}
	}
	head, rows := trafficTable(t.By, t.Rows)
	return []reportBlock{{Header: head, Rows: rows}, total}
}

func trafficTable(by []string, rows []api.TrafficRow) ([]string, [][]string) {
	head := slices.Concat(lo.Map(by, func(b string, _ int) string { return strings.ToUpper(strings.ReplaceAll(b, "_", " ")) }), []string{"REQUESTS", "ADDRESSES"})
	return head, lo.Map(rows, func(r api.TrafficRow, _ int) []string {
		return slices.Concat(lo.Map(by, func(b string, _ int) string { return trafficValue(b, r.Group[b]) }), []string{strconv.Itoa(r.Requests), strconv.Itoa(r.Addresses)})
	})
}

func shownTraffic(t api.AppTraffic) api.AppTraffic {
	return api.AppTraffic{Period: t.Period, From: t.From, To: t.To, By: t.By, Filters: t.Filters, Requests: t.Requests, Addresses: t.Addresses, Rows: orEmpty(t.Rows), KeptDays: t.KeptDays}
}

func shownTrafficRequests(t api.AppTrafficRequests) api.AppTrafficRequests {
	return api.AppTrafficRequests{From: t.From, To: t.To, Filters: t.Filters, Requests: orEmpty(t.Requests)}
}

func trafficFilterValues(values []string) map[string]string {
	return lo.SliceToMap(lo.Filter(lo.Range(len(values)), func(i, _ int) bool { return values[i] != "" }), func(i int) (string, string) {
		return trafficFilters[i].param, values[i]
	})
}

func trafficValue(by, v string) string {
	switch {
	case by == "cached" && v == "true":
		return "CDN copy"
	case by == "cached":
		return "app"
	case by == "kind":
		return crawlerKind(v)
	case v == "":
		return "-"
	}
	return v
}

func trafficRequestBlocks(t api.AppTrafficRequests) []reportBlock {
	if len(t.Requests) == 0 {
		return []reportBlock{{Text: "No requests in that period match."}}
	}
	return []reportBlock{{Header: []string{"AT (UTC)", "METHOD", "PATH", "STATUS", "MS", "FROM", "AGENT", "ADDRESS", "COUNTRY", "NETWORK"}, Rows: requestRows(t.Requests)}}
}

func requestRows(reqs []api.TrafficRequest) [][]string {
	return lo.Map(reqs, func(r api.TrafficRequest, _ int) []string {
		return []string{r.At.UTC().Format("2006-01-02 15:04:05"), r.Method, requestPage(r), strconv.Itoa(r.Status), strconv.Itoa(r.Millis), requestServedBy(r),
			r.Agent, r.Address, trafficValue("country", r.Country), trafficValue("network", r.Network)}
	})
}

func requestServedBy(r api.TrafficRequest) string {
	switch {
	case r.Cached:
		return "CDN copy"
	case r.EdgeCache == "hit":
		return "edge cache"
	case r.WakeMillis != nil:
		return "app, woken"
	}
	return "app"
}

func requestPage(r api.TrafficRequest) string {
	if r.Query != "" {
		return r.Path + "?" + r.Query
	}
	return r.Path
}
