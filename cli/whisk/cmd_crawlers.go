package whisk

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func crawlersCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "crawlers",
		Short: "What crawlers asked the app for: each crawler, its pages, the answers and its journeys",
		Long: `Prints the crawlers that asked for the app's pages over a period (--period 24h, 7d, 30d or 90d):
each crawler's requests, pages, journeys, errors (an answer of 400 or more) and requests the CDN
answered from its copy; then the pages asked for most, the answers the app gave, and the latest
journeys. A journey is one crawler's requests from one network with no long pause; open one with
whisk analytics journey <id>.

--crawler prints only that crawler's row and narrows the pages, answers and journeys to it.
--status narrows them to the requests answered with one status (404) or a class (4xx, 5xx): the
pages that got those answers, how often and the last of them, and the journeys that met one.
Single requests are kept as long as the plan keeps analytics, at most 90 days.`,
		Example: `  whisk analytics crawlers --status 5xx
  whisk analytics crawlers --crawler Googlebot --status 404 --period 30d`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func journeyCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "journey <id>",
		Short: "One crawler's journey through the app, request by request",
		Long: `Prints one crawler's journey, its id from whisk analytics crawlers: its address, country, network
and user agent, then every request in order, with the time, the page, the answer, its size, how
long the app took and whether the CDN answered from its copy. --json adds each request's user
agent, address, host and referrer.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func crawlerView(a api.AppCrawlers) (crawlers []api.CrawlerSummary, heading, empty string) {
	if len(a.Crawlers) == 0 {
		return nil, "", "No crawlers in that period."
	}
	shown := shownCrawlers(a)
	nothing := len(a.Pages) == 0 && len(a.Statuses) == 0 && len(a.Journeys) == 0
	switch {
	case nothing && a.Status != "" && a.Crawler != "":
		return nil, "", fmt.Sprintf("No request from %s in that period was answered %s.", a.Crawler, a.Status)
	case nothing && a.Status != "":
		return nil, "", fmt.Sprintf("No crawler request in that period was answered %s.", a.Status)
	case nothing && len(shown) == 0:
		return nil, "", fmt.Sprintf("%s asked for nothing in that period. whisk analytics crawlers lists the crawlers that did; the name is as it lists it.", a.Crawler)
	}
	return shown, crawlerHeading(a), ""
}

func shownCrawlers(a api.AppCrawlers) []api.CrawlerSummary {
	if a.Crawler == "" {
		return a.Crawlers
	}
	return lo.Filter(a.Crawlers, func(c api.CrawlerSummary, _ int) bool { return c.Name == a.Crawler })
}

func crawlerHeading(a api.AppCrawlers) string {
	switch {
	case a.Status != "" && a.Crawler != "":
		return fmt.Sprintf("%s's requests answered %s:", a.Crawler, a.Status)
	case a.Status != "":
		return fmt.Sprintf("Crawler requests answered %s:", a.Status)
	case a.Crawler != "":
		return fmt.Sprintf("Pages, answers and journeys of %s:", a.Crawler)
	}
	return ""
}

func appCrawlerBlocks(a api.AppCrawlers, loc *time.Location) []reportBlock {
	crawlers, heading, empty := crawlerView(a)
	if empty != "" {
		return []reportBlock{{Text: empty}}
	}
	return slices.Concat(
		crawlerSummaryBlocks(crawlers, loc),
		lo.Ternary(heading != "", []reportBlock{{}, {Text: heading}}, nil),
		crawlerPageBlocks(a.Pages, loc),
		crawlerStatusBlocks(a.Statuses),
		crawlerJourneyBlocks(a.Journeys, loc),
	)
}

func crawlerSummaryBlocks(crawlers []api.CrawlerSummary, loc *time.Location) []reportBlock {
	if len(crawlers) == 0 {
		return nil
	}
	return []reportBlock{{Header: []string{"CRAWLER", "KIND", "REQUESTS", "PAGES", "JOURNEYS", "ERRORS", "FROM CDN", "LAST"}, Rows: lo.Map(crawlers, func(c api.CrawlerSummary, _ int) []string {
		return []string{c.Name, crawlerKind(c.Kind), strconv.Itoa(c.Requests), strconv.Itoa(c.Pages), strconv.Itoa(c.Journeys),
			strconv.Itoa(c.Errors), strconv.Itoa(c.Cached), atIn(loc, c.Last)}
	})}}
}

func crawlerPageBlocks(pages []api.CrawlerPage, loc *time.Location) []reportBlock {
	if len(pages) == 0 {
		return nil
	}
	return []reportBlock{{}, {Header: []string{"PAGE", "REQUESTS", "CRAWLERS", "LAST", "LAST ANSWER"}, Rows: lo.Map(pages, func(p api.CrawlerPage, _ int) []string {
		return []string{p.Path, strconv.Itoa(p.Requests), strconv.Itoa(p.Crawlers), atIn(loc, p.LastAt), strconv.Itoa(p.LastStatus)}
	})}}
}

func crawlerStatusBlocks(statuses []apitypes.CrawlerStatus) []reportBlock {
	if len(statuses) == 0 {
		return nil
	}
	return []reportBlock{{}, {Header: []string{"ANSWER", "REQUESTS"}, Rows: lo.Map(statuses, func(st apitypes.CrawlerStatus, _ int) []string {
		return []string{strconv.Itoa(st.Status), strconv.Itoa(st.Requests)}
	})}}
}

func crawlerJourneyBlocks(journeys []api.CrawlerJourney, loc *time.Location) []reportBlock {
	if len(journeys) == 0 {
		return nil
	}
	return []reportBlock{{}, {Header: []string{"JOURNEY", "CRAWLER", "ADDRESS", "COUNTRY", "STARTED", "LASTED", "REQUESTS", "PAGES", "FIRST → LAST"}, Rows: lo.Map(journeys, func(j api.CrawlerJourney, _ int) []string {
		return []string{j.ID, j.Name, firstOf(j.Address, j.Network), firstOf(j.Country, "-"), atIn(loc, j.Start), span(j.End.Sub(j.Start)),
			strconv.Itoa(j.Requests), strconv.Itoa(j.Pages), j.FirstPath + " → " + j.LastPath}
	})}}
}

func journeyBlocks(d api.CrawlerJourneyDetail, loc *time.Location) []reportBlock {
	j := d.Journey
	place := placeWords(j.Country, j.ASN)
	return slices.Concat(
		[]reportBlock{{Text: fmt.Sprintf("%s (%s) from %s: %d requests to %d pages over %s, from %s", j.Name, crawlerKind(j.Kind), firstOf(j.Address, j.Network),
			j.Requests, j.Pages, span(j.End.Sub(j.Start)), atIn(loc, j.Start))}},
		lo.Ternary(place != "", []reportBlock{{Text: "Network: " + place}}, nil),
		lo.Ternary(j.UserAgent != "", []reportBlock{{Text: "User agent: " + j.UserAgent}}, nil),
		[]reportBlock{{}, {Header: []string{"TIME", "METHOD", "PAGE", "ANSWER", "BYTES", "MS", "ANSWERED BY"}, Rows: lo.Map(d.Requests, func(r apitypes.CrawlerRequest, _ int) []string {
			return []string{r.At.In(loc).Format("15:04:05"), r.Method, r.Path, strconv.Itoa(r.Status), strconv.FormatInt(r.Bytes, 10),
				strconv.Itoa(r.Millis), lo.Ternary(r.Cached, "CDN", "app")}
		})}},
		lo.Ternary(d.More, []reportBlock{{}, {Text: fmt.Sprintf("The first %d requests are listed; the journey has more.", len(d.Requests))}}, nil),
	)
}

func placeWords(country, asn string) string {
	switch {
	case country == "":
		return asn
	case asn == "":
		return country
	default:
		return country + ", " + asn
	}
}

func crawlerKind(kind string) string {
	if k := crawlerKinds[kind]; k != "" {
		return k
	}
	return kind
}

func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(max(d, 0)/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d%time.Hour < time.Minute:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	default:
		return fmt.Sprintf("%dh %dm", int(d/time.Hour), int(d%time.Hour/time.Minute))
	}
}
