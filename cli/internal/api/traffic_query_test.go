package api

import (
	"testing"

	"github.com/whisk-run/contract/endpoints"
)

func TestTrafficQueryDeclared(t *testing.T) {
	cases := []struct {
		name string
		q    TrafficQuery
		list bool
		want endpoints.TrafficQuery
	}{
		{"nothing set reads seven days", TrafficQuery{By: "day"}, false, endpoints.TrafficQuery{Period: "7d", By: "day"}},
		{"a period is kept", TrafficQuery{Reading: AnalyticsQuery{Period: "30d"}}, false, endpoints.TrafficQuery{Period: "30d"}},
		{"a from date replaces the default period", TrafficQuery{Reading: AnalyticsQuery{From: "2026-11-01"}}, false, endpoints.TrafficQuery{From: "2026-11-01"}},
		{"a to date replaces the default period", TrafficQuery{Reading: AnalyticsQuery{To: "2026-11-02", TZ: "America/New_York"}}, false, endpoints.TrafficQuery{To: "2026-11-02", Tz: "America/New_York"}},
		{"status, cached and limit", TrafficQuery{Status: 404, Cached: "true", Limit: 50}, false, endpoints.TrafficQuery{Period: "7d", Status: 404, Cached: "true", Limit: 50}},
		{"a negative limit is left out", TrafficQuery{Limit: -3}, false, endpoints.TrafficQuery{Period: "7d"}},
		{"every filter reaches its own parameter", TrafficQuery{Filters: map[string]string{
			"address": "203.0.113.9", "agent": "Googlebot", "country": "US", "edge_cache": "hit", "host": "shop.example.com", "kind": "search",
			"method": "POST", "network": "GOOGLE", "path": "/pricing", "query": "page=2", "referer": "https://www.google.com/", "source": "cdn",
			"user_agent": "curl/8.4.0", "user_id": "usr_42"}}, false,
			endpoints.TrafficQuery{Period: "7d", Address: "203.0.113.9", Agent: "Googlebot", Country: "US", EdgeCache: "hit", Host: "shop.example.com", Kind: "search",
				Method: "POST", Network: "GOOGLE", Path: "/pricing", Query: "page=2", Referer: "https://www.google.com/", Source: "cdn", UserAgent: "curl/8.4.0", UserId: "usr_42"}},
		{"an unknown filter is ignored", TrafficQuery{Filters: map[string]string{"nope": "x", "path": "/"}}, false, endpoints.TrafficQuery{Period: "7d", Path: "/"}},
		{"counting keeps the grouping", TrafficQuery{By: "path,agent"}, false, endpoints.TrafficQuery{Period: "7d", By: "path,agent"}},
		{"listing drops the grouping", TrafficQuery{By: "path,agent", Filters: map[string]string{"path": "/pricing"}}, true, endpoints.TrafficQuery{Period: "7d", Path: "/pricing"}},
	}
	for _, c := range cases {
		if got := c.q.declared(c.list); got != c.want {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
}
