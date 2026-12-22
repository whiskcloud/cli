package whisk

import (
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func TestStepRowsNumberVisits(t *testing.T) {
	at := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	rows := stepRows([]api.AnalyticsStep{{At: at, Kind: "view", Path: "/", Visit: "b"}, {At: at, Kind: "view", Path: "/x", Visit: "a"}, {At: at, Kind: "event", Event: "e", Visit: "b"}}, time.UTC)
	if rows[0][1] != "1" || rows[1][1] != "2" || rows[2][1] != "1" || rows[2][2] != "sent e" || rows[0][4] != "-" && rows[0][4] != "—" {
		t.Errorf("stepRows = %v", rows)
	}
}

func TestBreakdownTable(t *testing.T) {
	head, rows := breakdownTable("event-property", []api.AnalyticsRow{{Name: "target=https://a.example", Count: 3}})
	if head[0] != "EVENT PROPERTY" || rows[0][0] != "target=https://a.example" || rows[0][1] != "3" {
		t.Errorf("event-property: %v %v", head, rows)
	}
	if _, rows := breakdownTable("source", []api.AnalyticsRow{{Name: "", Count: 1}}); rows[0][0] != "(direct or own pages)" {
		t.Errorf("no source is direct: %v", rows)
	}
}

func TestAnalyticsBlocks(t *testing.T) {
	crawlers := []api.AnalyticsCrawler{{Name: "Googlebot", Kind: "search", Requests: 7}}
	cases := []struct {
		name string
		a    api.AppAnalytics
		want []reportBlock
	}{
		{"no visits", api.AppAnalytics{}, []reportBlock{{Text: noVisits(api.AnalyticsFilters{})}}},
		{"no visits for a filter", api.AppAnalytics{Filters: api.AnalyticsFilters{Source: "google.com"}}, []reportBlock{{Text: "No visits in that period match the filters."}}},
		{"no visits still lists crawlers", api.AppAnalytics{Crawlers: crawlers}, []reportBlock{
			{Text: noVisits(api.AnalyticsFilters{})},
			{Gap: true, Header: []string{"CRAWLER", "KIND", "REQUESTS"}, Rows: [][]string{{"Googlebot", "search engine", "7"}}},
		}},
		{"default top lists", api.AppAnalytics{Views: 1240, Visitors: 310, Visits: 420, BounceRate: 0.255, AverageSeconds: 95,
			Pages: []api.AnalyticsCount{{Name: "/pricing", Count: 380}}, Sources: []api.AnalyticsCount{{Name: "", Count: 90}}, Events: []api.AnalyticsCount{{Name: "", Count: 2}}}, []reportBlock{
			{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{"1240", "310", "420", "26%", "1m 35s"}}},
			{Gap: true, Header: []string{"PAGE", "COUNT"}, Rows: [][]string{{"/pricing", "380"}}},
			{Gap: true, Header: []string{"SOURCE", "COUNT"}, Rows: [][]string{{"(direct or own pages)", "90"}}},
			{Gap: true, Header: []string{"EVENT", "COUNT"}, Rows: [][]string{{"(none)", "2"}}},
		}},
		{"by day", api.AppAnalytics{Views: 32, Visitors: 9, Visits: 11, BounceRate: 0.5, AverageSeconds: 61, By: "day", Crawlers: crawlers,
			Breakdown: []api.AnalyticsRow{{Name: "2026-11-05", Views: 30, Visitors: 9}, {Name: "2026-11-06"}}}, []reportBlock{
			{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{"32", "9", "11", "50%", "1m 1s"}}},
			{Gap: true, Header: []string{"DAY", "VIEWS", "VISITORS"}, Rows: [][]string{{"2026-11-05", "30", "9"}, {"2026-11-06", "0", "0"}}},
		}},
		{"by entry names a missing page", api.AppAnalytics{Views: 32, By: "entry", Breakdown: []api.AnalyticsRow{{Name: "/pricing", Count: 14}, {Count: 2}}}, []reportBlock{
			{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{"32", "0", "0", "0%", "0s"}}},
			{Gap: true, Header: []string{"ENTRY", "COUNT"}, Rows: [][]string{{"/pricing", "14"}, {"(none)", "2"}}},
		}},
		{"empty breakdown", api.AppAnalytics{Views: 32, By: "event-property"}, []reportBlock{
			{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{"32", "0", "0", "0%", "0s"}}},
			{Gap: true, Text: "Analytics recorded no event property for these visits."},
		}},
		{"breakdown with no views", api.AppAnalytics{By: "source", Breakdown: []api.AnalyticsRow{{Count: 1}}}, []reportBlock{
			{Header: []string{"VIEWS", "VISITORS", "VISITS", "BOUNCE RATE", "AVERAGE VISIT"}, Rows: [][]string{{"0", "0", "0", "0%", "0s"}}},
			{Gap: true, Header: []string{"SOURCE", "COUNT"}, Rows: [][]string{{"(direct or own pages)", "1"}}},
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := analyticsBlocks(c.a); !reflect.DeepEqual(got, c.want) {
				t.Errorf("blocks\n got %+v\nwant %+v", got, c.want)
			}
		})
	}
	n := normalizedAnalytics(api.AppAnalytics{By: "day", Views: 3})
	if n.Pages == nil || n.Sources == nil || n.Events == nil || n.Crawlers == nil || n.Breakdown == nil || n.Views != 3 {
		t.Errorf("normalized %+v", n)
	}
	if v := normalizedVisitors(api.AppVisitors{Total: 2}); v.Visitors == nil || v.Total != 2 {
		t.Errorf("normalized visitors %+v", v)
	}
}

func TestVisitorsBlocks(t *testing.T) {
	last := time.Date(2026, 11, 6, 2, 0, 0, 0, time.UTC)
	v := api.AppVisitors{Total: 51, NextCursor: "2", Visitors: []api.AnalyticsVisitor{
		{ID: "11111111", LastAt: last, Visits: 2, Views: 5, Events: 1, Country: "US", City: "Austin", Browser: "chrome", OS: "Windows 10", Device: "desktop"},
		{ID: "22222222"},
	}}
	got := visitorsBlocks(v, time.UTC)
	wantRows := [][]string{
		{"11111111", "2026-11-06 02:00", "2", "5", "1", "Austin, US", "chrome Windows 10", "desktop"},
		{"22222222", "-", "0", "0", "0", "-", "-", "-"},
	}
	if len(got) != 2 || !reflect.DeepEqual(got[0].Rows, wantRows) || got[1].Text != "51 visitors in all. More with --cursor 2." {
		t.Errorf("blocks %+v", got)
	}
	if got := visitorsFooter(5, ""); got != "5 visitors in all." {
		t.Errorf("footer without a cursor: %q", got)
	}
	empty := visitorsBlocks(api.AppVisitors{Filters: api.AnalyticsFilters{Page: "/x"}}, time.UTC)
	if len(empty) != 1 || empty[0].Text != "No visits in that period match the filters." {
		t.Errorf("empty list: %+v", empty)
	}
	if got := place("US", ""); got != "US" {
		t.Errorf("place without a city: %q", got)
	}
	if got := place("", "Austin"); got != "Austin" {
		t.Errorf("place without a country: %q", got)
	}
}
