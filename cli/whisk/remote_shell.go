//purity:shell

package whisk

import (
	"net/url"
	"strings"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) dashboard() string {
	if page, ok := namedDashboard(s.env.Getenv("WHISK_DASHBOARD"), s.cfg.Dashboard); ok {
		return page
	}
	cred, ok, err := s.credential()
	return dashboardFrom(dashboardAPI(cred, ok, err, s.env.Getenv("WHISK_API"), s.cfg.API))
}

func (s *session) org() (string, error) {
	if org, ok := given(s.orgFlag); ok {
		return org, nil
	}
	b, bound, _ := config.LoadBinding(s.env.Dir)
	if bound {
		return b.Org, nil
	}
	cred, ok, err := s.credential()
	if org, scoped := credentialOrg(cred, ok, err); scoped {
		return org, nil
	}
	return s.onlyOrg()
}

func (s *session) onlyOrg() (string, error) {
	client, _, err := s.client()
	if err != nil {
		return "", err
	}
	me, err := api.Call(s.ctx, client, endpoints.Whoami)
	if err != nil {
		return "", wrap(err)
	}
	return pickOrg(orgSlugs(me.Orgs))
}

func (s *session) appIfBound() string {
	if app, ok := given(s.appFlag); ok {
		return app
	}
	b, bound, _ := config.LoadBinding(s.env.Dir)
	if bound {
		return b.App
	}
	return ""
}

func dashboardFrom(apiBase string) string {
	u, err := url.Parse(strings.TrimRight(apiBase, "/"))
	return dashboardAt(apiBase, u, err)
}
