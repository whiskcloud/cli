package whisk

import (
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func TestCrawlerView(t *testing.T) {
	g := api.CrawlerSummary{Name: "Googlebot"}
	o := api.CrawlerSummary{Name: "GPTBot"}
	page := []api.CrawlerPage{{Path: "/x"}}
	cases := []struct {
		name           string
		in             api.AppCrawlers
		rows           int
		heading, empty string
	}{
		{"no crawlers", api.AppCrawlers{}, 0, "", "No crawlers in that period."},
		{"every crawler", api.AppCrawlers{Crawlers: []api.CrawlerSummary{g, o}, Pages: page}, 2, "", ""},
		{"one crawler", api.AppCrawlers{Crawler: "GPTBot", Crawlers: []api.CrawlerSummary{g, o}, Pages: page}, 1, "Pages, answers and journeys of GPTBot:", ""},
		{"one crawler past the top", api.AppCrawlers{Crawler: "Rare", Crawlers: []api.CrawlerSummary{g}, Pages: page}, 0, "Pages, answers and journeys of Rare:", ""},
		{"one crawler that asked nothing", api.AppCrawlers{Crawler: "Rare", Crawlers: []api.CrawlerSummary{g}}, 0, "",
			"Rare asked for nothing in that period. whisk analytics crawlers lists the crawlers that did; the name is as it lists it."},
		{"a status", api.AppCrawlers{Status: "404", Crawlers: []api.CrawlerSummary{g, o}, Pages: page}, 2, "Crawler requests answered 404:", ""},
		{"a status and a crawler", api.AppCrawlers{Status: "5xx", Crawler: "Googlebot", Crawlers: []api.CrawlerSummary{g, o}, Pages: page}, 1, "Googlebot's requests answered 5xx:", ""},
		{"a status nothing got", api.AppCrawlers{Status: "5xx", Crawlers: []api.CrawlerSummary{g}}, 0, "", "No crawler request in that period was answered 5xx."},
		{"a crawler's status nothing got", api.AppCrawlers{Status: "5xx", Crawler: "Googlebot", Crawlers: []api.CrawlerSummary{g}}, 0, "",
			"No request from Googlebot in that period was answered 5xx."},
	}
	for _, c := range cases {
		rows, heading, empty := crawlerView(c.in)
		if len(rows) != c.rows || heading != c.heading || empty != c.empty {
			t.Errorf("%s: %d %q %q, want %d %q %q", c.name, len(rows), heading, empty, c.rows, c.heading, c.empty)
		}
	}
}

func TestPlaceWords(t *testing.T) {
	for _, c := range [][3]string{{"US", "Google LLC", "US, Google LLC"}, {"", "Google LLC", "Google LLC"}, {"US", "", "US"}, {"", "", ""}} {
		if got := placeWords(c[0], c[1]); got != c[2] {
			t.Errorf("placeWords(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestSpan(t *testing.T) {
	for in, want := range map[time.Duration]string{0: "0s", 42 * time.Second: "42s", 12 * time.Minute: "12m", 2 * time.Hour: "2h", 125 * time.Minute: "2h 5m"} {
		if got := span(in); got != want {
			t.Errorf("span(%s) = %q, want %q", in, got, want)
		}
	}
}
