package whisk

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func TestTrafficFiltersNameDeclaredParameters(t *testing.T) {
	want := []string{"path", "query", "method", "host", "agent", "kind", "user_agent", "referer", "user_id", "address", "country", "network", "source", "edge_cache"}
	got := make([]string, len(trafficFilters))
	for i, f := range trafficFilters {
		got[i] = f.param
	}
	if !slices.Equal(got, want) {
		t.Errorf("filter parameters = %v", got)
	}
}

func TestTrafficTable(t *testing.T) {
	head, rows := trafficTable([]string{"day", "kind", "user_agent", "referer"}, []api.TrafficRow{
		{Group: map[string]string{"day": "2026-11-06", "kind": "search", "user_agent": "Googlebot/2.1", "referer": ""}, Requests: 3, Addresses: 1}})
	if strings.Join(head, "|") != "DAY|KIND|USER AGENT|REFERER|REQUESTS|ADDRESSES" || strings.Join(rows[0], "|") != "2026-11-06|search engine|Googlebot/2.1|-|3|1" {
		t.Errorf("trafficTable = %v %v", head, rows)
	}
}

func TestRequestRows(t *testing.T) {
	at := time.Date(2026, 11, 6, 21, 4, 5, 0, time.UTC)
	woke := 2100
	got := requestRows([]api.TrafficRequest{
		{At: at, Method: "POST", Path: "/api", Query: "page=2", Status: 500, Millis: 30, Agent: "curl", Address: "198.51.100.1"},
		{At: at, Method: "GET", Path: "/", Status: 200, Millis: 2200, WakeMillis: &woke, Agent: "Chrome", Address: "198.51.100.2", Country: "NZ"},
	})
	if strings.Join(got[0], "|") != "2026-11-06 21:04:05|POST|/api?page=2|500|30|app|curl|198.51.100.1|-|-" ||
		strings.Join(got[1], "|") != "2026-11-06 21:04:05|GET|/|200|2200|app, woken|Chrome|198.51.100.2|NZ|-" {
		t.Errorf("requestRows = %v", got)
	}
}
