package whisk

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

func dashboardAt(apiBase string, u *url.URL, err error) string {
	if err != nil || u.Host == "" {
		return strings.TrimRight(apiBase, "/")
	}
	return u.Scheme + "://" + dashboardHost(u.Host)
}

func dashboardHost(host string) string {
	if rest, ok := strings.CutPrefix(host, "api."); ok && strings.Contains(rest, ".") {
		return rest
	}
	return host
}

func orgPage(dash, org, page string) string {
	return dash + "/o/" + url.PathEscape(org) + page
}

func appPage(dash, org, app, page string) string {
	return dash + "/o/" + url.PathEscape(org) + "/apps/" + url.PathEscape(app) + page
}

func secretsURL(dash, org, app string) string {
	if app == "" {
		return orgPage(dash, org, "/secrets")
	}
	return appPage(dash, org, app, "/secrets")
}

func keyURL(page, name string) string {
	return page + "?key=" + url.QueryEscape(name)
}

func pasteURL(page string, names []string) string {
	if len(names) == 0 {
		return page
	}
	escaped := lo.Map(names, func(n string, _ int) string { return url.QueryEscape(n) })
	return page + "?set=" + strings.Join(escaped, ",")
}

func needsHumanSecrets(names []string, page string) *output.Error {
	url := pasteURL(page, names)
	return &output.Error{
		Code:    "NEEDS_HUMAN",
		Message: fmt.Sprintf("%d secret(s) need a value before the app can use them: %s.", len(names), strings.Join(names, ", ")),
		Fix:     "Set each one you have with whisk secrets set NAME, the value piped in on stdin. For the rest, ask an owner, admin or developer to open " + url + " and paste the values there. The app restarts automatically when they are set.",
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": url, "names": names},
	}
}

func pickOrg(names []string) (string, error) {
	switch len(names) {
	case 0:
		return "", output.New("FORBIDDEN_ROLE", "You belong to no org yet.", "Run whisk login and choose a new business when you approve the code.", nil)
	case 1:
		return names[0], nil
	}
	return "", output.New("INVALID_REQUEST", "You belong to several orgs: "+strings.Join(names, ", ")+". Name the one to act on.",
		"Pass --org <slug>, or run from a directory bound with whisk use <org>/<app>.", map[string]any{"orgs": names})
}

func when(loc *time.Location, t *time.Time) string {
	if t == nil || t.IsZero() {
		return "-"
	}
	return t.In(loc).Format("2006-01-02 15:04")
}

func at(loc *time.Location, t time.Time) string { return when(loc, &t) }

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func parseSince(loc *time.Location, given string, now time.Time) (time.Time, error) {
	v := strings.TrimSpace(given)
	if v == "" {
		return time.Time{}, fmt.Errorf("empty")
	}
	if t, err := time.ParseInLocation(time.RFC3339, v, loc); err == nil {
		return t, nil
	}
	if strings.HasSuffix(v, "d") {
		return daysAgo(strings.TrimSuffix(v, "d"), now)
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return time.Time{}, err
	}
	if d < 0 {
		return time.Time{}, fmt.Errorf("%s is not a duration ago", v)
	}
	return now.Add(-d), nil
}

func daysAgo(number string, now time.Time) (time.Time, error) {
	days, err := strconv.Atoi(number)
	if err != nil {
		return time.Time{}, err
	}
	if days < 0 || int64(days) > int64(math.MaxInt64/(24*time.Hour)) {
		return time.Time{}, fmt.Errorf("%d days is not a duration ago", days)
	}
	return now.Add(-time.Duration(days) * 24 * time.Hour), nil
}

func sinceFlagError(v string) error {
	return output.New("INVALID_REQUEST", fmt.Sprintf("--since %q is not a duration or a time.", v), "Pass a duration like 30m, 6h or 7d, or an RFC 3339 time like 2026-09-07T10:00:00Z.", nil)
}

func given(v string) (string, bool) {
	return v, v != ""
}

func namedDashboard(env, configured string) (string, bool) {
	page, ok := given(cmp.Or(env, configured))
	return strings.TrimRight(page, "/"), ok
}

func dashboardAPI(cred config.Credential, found bool, err error, envAPI, cfgAPI string) string {
	if err == nil && found && cred.API != "" && envAPI == "" {
		return cred.API
	}
	return cfgAPI
}

func credentialOrg(cred config.Credential, found bool, err error) (string, bool) {
	return cred.Org, err == nil && found && cred.Org != ""
}
