package whisk

import (
	"testing"

	"github.com/whisk-run/cli/internal/api"
)

func TestCDNPurgeText(t *testing.T) {
	cases := []struct {
		name string
		p    api.CDNPurge
		want string
	}{
		{"CDN off", api.CDNPurge{}, "crm is not served through the CDN, so nothing was cached there to drop."},
		{"CDN off with paths", api.CDNPurge{Urls: []string{"https://a/x"}}, "crm is not served through the CDN, so nothing was cached there to drop."},
		{"all", api.CDNPurge{On: true, All: true}, "Dropped everything the CDN held for crm. The next visit to each page fetches it from the app."},
		{"two paths", api.CDNPurge{On: true, Urls: []string{"https://crm.acme.whisk.page/entries/42", "https://crm.acme.whisk.page/entries/*"}},
			"Dropped 2 address(es) from the CDN for crm:\n  https://crm.acme.whisk.page/entries/42\n  https://crm.acme.whisk.page/entries/*\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := cdnPurgeText("crm", c.p); got != c.want {
				t.Errorf("cdnPurgeText = %q, want %q", got, c.want)
			}
		})
	}
}

func TestPurgeArgsProblem(t *testing.T) {
	cases := []struct {
		name  string
		all   bool
		paths []string
		ok    bool
	}{
		{"paths", false, []string{"/entries/42", "/entries/*"}, true},
		{"all", true, nil, true},
		{"nothing", false, nil, false},
		{"all with paths", true, []string{"/x"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := purgeArgsProblem(c.all, c.paths)
			if c.ok != (e == nil) || e != nil && e.Code != "INVALID_REQUEST" {
				t.Errorf("purgeArgsProblem = %+v", e)
			}
		})
	}
}
