package whisk

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func readingFlags(c *cobra.Command, q *api.AnalyticsQuery) {
	c.Flags().StringVar(&q.Period, "period", "", "the period: 24h, 7d, 30d or 90d (default 7d)")
	c.Flags().StringVar(&q.From, "from", "", "start at a date, 2026-11-01, or a time, 2026-11-01T09:00:00Z, in place of --period")
	c.Flags().StringVar(&q.To, "to", "", "end with a date (its whole day) or a time; default now")
	c.Flags().StringVar(&q.TZ, "tz", "", "the time zone dates and days are in, such as America/New_York (default UTC)")
}

const unreferred = "(direct or own pages)"

func noVisits(f api.AnalyticsFilters) string {
	if f.Source != "" || f.Page != "" || f.Event != "" {
		return "No visits in that period match the filters."
	}
	return "No visits in that period. Pages are counted once they load <script defer src=\"/.whisk/analytics.js\"></script>."
}

func breakdownTable(by string, rows []api.AnalyticsRow) ([]string, [][]string) {
	out := make([][]string, len(rows))
	if by == "hour" || by == "day" || by == "month" {
		for i, r := range rows {
			out[i] = []string{r.Name, strconv.Itoa(r.Views), strconv.Itoa(r.Visitors)}
		}
		return []string{strings.ToUpper(by), "VIEWS", "VISITORS"}, out
	}
	for i, r := range rows {
		name := r.Name
		if name == "" {
			name = "(none)"
			if by == "source" {
				name = unreferred
			}
		}
		out[i] = []string{name, strconv.Itoa(r.Count)}
	}
	return []string{strings.ToUpper(strings.ReplaceAll(by, "-", " ")), "COUNT"}, out
}

func place(country, city string) string {
	if city == "" {
		return country
	}
	if country == "" {
		return city
	}
	return city + ", " + country
}

func visitorCmd(s *session) *cobra.Command {
	var q api.AnalyticsQuery
	c := &cobra.Command{
		Use:   "visitor <id>",
		Short: "What one visitor did, page by page and event by event",
		Long: `Prints what one visitor did over a period, earliest first: each page they viewed and each event
the app sent, with the time, the site the visit came from and which visit it was. The id comes
from whisk analytics visitors. At most the latest 500 steps are listed.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			d, err := client.VisitorSteps(s.ctx, org, app, args[0], q)
			if err != nil {
				return wrap(err)
			}
			if d.Steps == nil {
				d.Steps = []api.AnalyticsStep{}
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "visitor": d}, func(w io.Writer) {
				if len(d.Steps) == 0 {
					fmt.Fprintln(w, "This visitor did nothing in that period. Try a longer --period or --from.")
					return
				}
				s.printer.Table(w, []string{"TIME", "VISIT", "DID", "PAGE", "FROM"}, stepRows(d.Steps))
			})
			return nil
		},
	}
	readingFlags(c, &q)
	return c
}

func stepRows(steps []api.AnalyticsStep) [][]string {
	visits := map[string]int{}
	rows := make([][]string, len(steps))
	for i, st := range steps {
		if _, ok := visits[st.Visit]; !ok {
			visits[st.Visit] = len(visits) + 1
		}
		did := "viewed"
		if st.Kind == "event" {
			did = "sent " + st.Event
		}
		page := st.Path
		if st.Query != "" {
			page += "?" + strings.TrimPrefix(st.Query, "?")
		}
		rows[i] = []string{st.At.Local().Format("2006-01-02 15:04:05"), strconv.Itoa(visits[st.Visit]), did, page, orDash(st.Source)}
	}
	return rows
}

var crawlerKinds = map[string]string{
	"search": "search engine", "ai_assistant": "AI assistant", "ai_crawler": "AI crawler",
	"preview": "link preview", "seo": "SEO tool", "other": "other",
}

func visitLength(seconds int) string {
	if seconds < 60 {
		return strconv.Itoa(max(seconds, 0)) + "s"
	}
	if seconds%60 == 0 {
		return strconv.Itoa(seconds/60) + "m"
	}
	return fmt.Sprintf("%dm %ds", seconds/60, seconds%60)
}

func analyticsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "analytics",
		Short: "The app's visits: views, visitors, top pages, sources, events and crawlers",
		Long: `Prints the app's visits over a period (--period 24h, 7d, 30d or 90d, or --from and --to): views,
visitors, visits, the bounce rate and the average visit, then the top pages, where visitors came
from and the events the app sent. A page is counted when it loads
<script defer src="/.whisk/analytics.js">. Last come the crawlers that asked for the app's pages
(search engines, AI assistants and crawlers, link previews and other bots), counted from Whisk's
request log; whisk analytics crawlers shows each one's pages and journeys.

--source, --page and --event narrow every number to the visits that came from a site, viewed a
page or sent an event. --by breaks the reading down instead of listing the top pages:
  hour, day, month   views and visitors for each, every one in the period (--tz sets the zone)
  page               views of each page
  entry, exit        visits that started or ended on each page
  source             visits from each site
  event              times each event was sent
  event-property     each property and value --event's events carried, such as target=https://…
  country, browser, os, device
--limit sets how many rows a breakdown by name lists (default 10, at most 500).

whisk analytics visitors lists the visitors themselves, and whisk analytics visitor <id> what one
of them did. whisk open analytics opens the full analytics in the dashboard.`,
		Example: `  whisk analytics --source google.com --by entry
  whisk analytics --from 2026-11-01 --to 2026-11-07 --by day --tz America/New_York
  whisk analytics --event outbound-click --by event-property --json`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func visitorsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "visitors",
		Short: "The app's visitors one by one, latest first",
		Long: `Lists the app's visitors over a period, latest first, 50 at a time: when each was first and last
seen, their visits, page views and events, and where and on what they visited. A visitor is one
browser on one device, told apart without cookies. --source, --page and --event narrow the list
as they do for whisk analytics. whisk analytics visitor <id> shows what one of them did.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

type reportBlock struct {
	Gap    bool
	Text   string
	Header []string
	Rows   [][]string
}

func orEmpty[T any](list []T) []T {
	return lo.Ternary(list == nil, []T{}, list)
}

func normalizedAnalytics(a api.AppAnalytics) api.AppAnalytics {
	return api.AppAnalytics{
		Opens: a.Opens, Period: a.Period, From: a.From, To: a.To, Filters: a.Filters,
		Views: a.Views, Visitors: a.Visitors, Visits: a.Visits, BounceRate: a.BounceRate, AverageSeconds: a.AverageSeconds,
		Pages: orEmpty(a.Pages), Sources: orEmpty(a.Sources), Events: orEmpty(a.Events), Crawlers: orEmpty(a.Crawlers),
		Shares: a.Shares, AI: a.AI, KeptDays: a.KeptDays, By: a.By,
		Breakdown: lo.Ternary(a.By != "" && a.Breakdown == nil, []api.AnalyticsRow{}, a.Breakdown),
		TZ:        a.TZ, Compare: a.Compare, Previous: a.Previous,
	}
}

func normalizedVisitors(v api.AppVisitors) api.AppVisitors {
	return api.AppVisitors{Period: v.Period, From: v.From, To: v.To, Filters: v.Filters, Total: v.Total, Visitors: orEmpty(v.Visitors), NextCursor: v.NextCursor}
}

func countRows(rows []api.AnalyticsCount, head string) [][]string {
	return lo.Map(rows, func(r api.AnalyticsCount, _ int) []string {
		name := r.Name
		switch {
		case name == "" && head == "SOURCE":
			name = unreferred
		case name == "":
			name = "(none)"
		}
		return []string{name, strconv.Itoa(r.Count)}
	})
}

func crawlerRows(crawlers []api.AnalyticsCrawler) [][]string {
	return lo.Map(crawlers, func(c api.AnalyticsCrawler, _ int) []string {
		return []string{c.Name, crawlerKind(c.Kind), strconv.Itoa(c.Requests)}
	})
}

func analyticsBlocks(a api.AppAnalytics) []reportBlock {
	crawlers := lo.Ternary(a.By == "" && len(a.Crawlers) > 0, []reportBlock{{Gap: true, Header: []string{"CRAWLER", "KIND", "REQUESTS"}, Rows: crawlerRows(a.Crawlers)}}, nil)
	if a.Views == 0 && len(a.Breakdown) == 0 {
		return slices.Concat([]reportBlock{{Text: noVisits(a.Filters)}}, crawlers)
	}
	summary := reportBlock{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{
		strconv.Itoa(a.Views), strconv.Itoa(a.Visitors), strconv.Itoa(a.Visits),
		strconv.Itoa(int(math.Round(a.BounceRate*100))) + "%", visitLength(a.AverageSeconds),
	}}}
	if a.By != "" {
		return []reportBlock{summary, breakdownBlock(a)}
	}
	parts := []struct {
		head string
		rows []api.AnalyticsCount
	}{{"PAGE", a.Pages}, {"SOURCE", a.Sources}, {"EVENT", a.Events}}
	tables := lo.FilterMap(parts, func(p struct {
		head string
		rows []api.AnalyticsCount
	}, _ int) (reportBlock, bool) {
		return reportBlock{Gap: true, Header: []string{p.head, "COUNT"}, Rows: countRows(p.rows, p.head)}, len(p.rows) > 0
	})
	return slices.Concat([]reportBlock{summary}, tables, crawlers)
}

func breakdownBlock(a api.AppAnalytics) reportBlock {
	if len(a.Breakdown) == 0 {
		return reportBlock{Gap: true, Text: fmt.Sprintf("Analytics recorded no %s for these visits.", strings.ReplaceAll(a.By, "-", " "))}
	}
	head, rows := breakdownTable(a.By, a.Breakdown)
	return reportBlock{Gap: true, Header: head, Rows: rows}
}

func whenIn(t time.Time, loc *time.Location) string {
	return lo.Ternary(t.IsZero(), "-", t.In(loc).Format("2006-01-02 15:04"))
}

func visitorRows(vs []api.AnalyticsVisitor, loc *time.Location) [][]string {
	return lo.Map(vs, func(x api.AnalyticsVisitor, _ int) []string {
		return []string{x.ID, whenIn(x.LastAt, loc), strconv.Itoa(x.Visits), strconv.Itoa(x.Views), strconv.Itoa(x.Events),
			orDash(place(x.Country, x.City)), orDash(strings.TrimSpace(x.Browser + " " + x.OS)), orDash(x.Device)}
	})
}

func visitorsFooter(total int, next string) string {
	return fmt.Sprintf("%d visitors in all.", total) + lo.Ternary(next != "", " More with --cursor "+next+".", "")
}

func visitorsBlocks(v api.AppVisitors, loc *time.Location) []reportBlock {
	if len(v.Visitors) == 0 {
		return []reportBlock{{Text: noVisits(v.Filters)}}
	}
	return []reportBlock{
		{Header: []string{"VISITOR", "LAST SEEN", "VISITS", "VIEWS", "EVENTS", "WHERE", "BROWSER", "DEVICE"}, Rows: visitorRows(v.Visitors, loc)},
		{Text: visitorsFooter(v.Total, v.NextCursor)},
	}
}
