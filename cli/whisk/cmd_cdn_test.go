package whisk

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func TestCDNBlocks(t *testing.T) {
	since := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	hosts := []api.CDNHostname{{Hostname: "crm.acme.whisk.page", ThroughCDN: true}, {Hostname: "acme.com", Reason: "bare"}}
	hostRows := [][]string{{"crm.acme.whisk.page", "yes"}, {"acme.com", "no, its DNS points straight at Whisk"}}
	traffic := cdnTrafficText(api.CDN{TrafficBytes: 3 << 30, OrgTrafficBytes: 12 << 30, AllowanceBytes: 100 << 30})
	texts := func(blocks []reportBlock) []string {
		var out []string
		for _, b := range blocks {
			if b.Header == nil {
				out = append(out, b.Text)
			}
		}
		return out
	}
	cases := []struct {
		name    string
		c       api.CDN
		address string
		want    []string
		table   [][]string
	}{
		{"not included", api.CDN{Status: "off"}, "", []string{
			"CDN for crm: off: visitors are served from Whisk's servers",
			"The business's plan does not include the CDN; an owner chooses a plan under billing in the dashboard.",
			"Traffic this month: 0 bytes for this app, 0 bytes for the business."}, nil},
		{"not available", api.CDN{Included: true, Status: "off"}, "", []string{
			"CDN for crm: off: visitors are served from Whisk's servers",
			"The CDN isn't set up on this platform yet. Visitors are served from Whisk's servers.",
			"Traffic this month: 0 bytes for this app, 0 bytes for the business."}, nil},
		{"off", api.CDN{Included: true, Available: true, Status: "off", Error: "no certificate"}, "", []string{
			"CDN for crm: off: visitors are served from Whisk's servers",
			"Last problem, still being retried: no certificate",
			"Turn it on with whisk cdn on. It helps public pages, websites and downloads.",
			"Traffic this month: 0 bytes for this app, 0 bytes for the business."}, nil},
		{"live with a bare hostname", api.CDN{Included: true, Available: true, On: true, Status: "live", Since: &since, Hostnames: hosts,
			TrafficBytes: 3 << 30, OrgTrafficBytes: 12 << 30, AllowanceBytes: 100 << 30}, "crm.acme.whisk.page", []string{
			"CDN for crm: live: visitors are served from the CDN, close to where they are",
			"Since: 2026-10-01 09:00",
			cdnBareText(hosts, "crm.acme.whisk.page"),
			traffic}, hostRows},
		{"no hostnames", api.CDN{Included: true, Available: true, On: true, Status: "live"}, "", []string{
			"CDN for crm: live: visitors are served from the CDN, close to where they are",
			"Traffic this month: 0 bytes for this app, 0 bytes for the business."}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			blocks := cdnBlocks("crm", c.c, c.address, time.UTC)
			if got := texts(blocks); !slices.Equal(got, c.want) {
				t.Errorf("text\n got %q\nwant %q", got, c.want)
			}
			var table [][]string
			for _, b := range blocks {
				if b.Header != nil {
					table = b.Rows
				}
			}
			if !reflect.DeepEqual(table, c.table) {
				t.Errorf("table %v, want %v", table, c.table)
			}
		})
	}
	if got := cdnTurningText(true, "crm"); !strings.HasPrefix(got, "Turning the CDN on for crm.") {
		t.Errorf("on: %q", got)
	}
	if got := cdnTurningText(false, "crm"); !strings.HasPrefix(got, "Turning the CDN off for crm.") {
		t.Errorf("off: %q", got)
	}
}

func TestCDNWords(t *testing.T) {
	routes := map[api.CDNHostname]string{
		{Hostname: "a", ThroughCDN: true}:   "yes",
		{Hostname: "b", Reason: "bare"}:     "no, its DNS points straight at Whisk",
		{Hostname: "c", Reason: "business"}: "no, an address on the business's own domain",
		{Hostname: "d", Reason: "preview"}:  "no, a preview",
		{Hostname: "e"}:                     "no",
	}
	for h, want := range routes {
		if got := cdnHostnameText(h); got != want {
			t.Errorf("cdnHostnameText(%+v) = %q, want %q", h, got, want)
		}
	}
	for _, status := range []string{"off", "starting", "switching", "live", "stopping"} {
		if got := cdnStatusText(status); !strings.HasPrefix(got, status+":") {
			t.Errorf("cdnStatusText(%q) = %q", status, got)
		}
	}
	traffic := []struct {
		c    api.CDN
		want string
	}{
		{api.CDN{TrafficBytes: 1 << 30, OrgTrafficBytes: 2 << 30, AllowanceBytes: 100 << 30}, "the business has used 2.0 GB of 100.0 GB included."},
		{api.CDN{TrafficBytes: 1 << 30, OrgTrafficBytes: 120 << 30, AllowanceBytes: 100 << 30}, "charged per started gigabyte"},
		{api.CDN{TrafficBytes: 0, OrgTrafficBytes: 0}, "0 bytes for this app, 0 bytes for the business."},
	}
	for _, c := range traffic {
		if got := cdnTrafficText(c.c); !strings.Contains(got, c.want) {
			t.Errorf("cdnTrafficText(%+v) = %q, want it to contain %q", c.c, got, c.want)
		}
	}
}
