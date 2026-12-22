package whisk

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/output"
)

const maxDeleteApps = 50

type appRef struct{ org, app string }

type deleteTarget struct{ org, id, slug, name string }

func parseAppRefs(args []string, org func() (string, error)) ([]appRef, error) {
	parsed := lo.Map(args, func(a string, _ int) parsedRef { return parseAppRef(a) })
	bad := slices.IndexFunc(parsed, func(p parsedRef) bool { return !p.ok })
	usable := parsed[:lo.Ternary(bad < 0, len(parsed), bad)]
	current, err := orgIfNeeded(slices.ContainsFunc(usable, func(p parsedRef) bool { return !p.scoped }), org)
	if err != nil {
		return nil, err
	}
	if bad >= 0 {
		return nil, output.New("INVALID_REQUEST", fmt.Sprintf("%q is not an app.", args[bad]), "Name each app as <app> or <org>/<app>.", map[string]any{"app": args[bad]})
	}
	return lo.Map(parsed, func(p parsedRef, _ int) appRef {
		return appRef{org: lo.Ternary(p.scoped, p.ref.org, current), app: p.ref.app}
	}), nil
}

type parsedRef struct {
	ref        appRef
	scoped, ok bool
}

func parseAppRef(a string) parsedRef {
	before, after, scoped := strings.Cut(strings.TrimSpace(a), "/")
	o, app := lo.Ternary(scoped, before, ""), lo.Ternary(scoped, after, before)
	ok := app != "" && !(scoped && o == "") && !strings.Contains(app, "/")
	return parsedRef{ref: appRef{org: o, app: app}, scoped: scoped, ok: ok}
}

func orgIfNeeded(needed bool, org func() (string, error)) (string, error) {
	if !needed {
		return "", nil
	}
	return org()
}

func uniqueTargets(ts []deleteTarget) []deleteTarget {
	return lo.UniqBy(ts, func(t deleteTarget) string { return t.id })
}

func deleteURL(dash string, ts []deleteTarget) string {
	parts := lo.Map(ts, func(t deleteTarget, _ int) string { return url.QueryEscape(t.org) + ":" + url.QueryEscape(t.id) })
	return dash + "/delete-apps?apps=" + strings.Join(parts, ",")
}

func needsHumanDelete(dash string, ts []deleteTarget) *output.Error {
	link := deleteURL(dash, ts)
	names := lo.Map(ts, func(t deleteTarget, _ int) string { return t.org + "/" + t.slug })
	apps := lo.Map(ts, func(t deleteTarget, _ int) map[string]any {
		return map[string]any{"org": t.org, "app": t.slug, "id": t.id, "name": t.name}
	})
	what := lo.Ternary(len(ts) == 1, "1 app", fmt.Sprintf("%d apps", len(ts)))
	return &output.Error{
		Code:    "NEEDS_HUMAN",
		Message: fmt.Sprintf("Deleting %s (%s) needs a person to confirm. Deleted apps stop at once and can be restored for 7 days.", what, strings.Join(names, ", ")),
		Fix:     "Ask an owner or admin to open " + link + " and confirm. whisk apps deleted lists them afterwards, and whisk apps restore <id> brings one back.",
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": link, "reason": "delete_apps", "apps": apps},
	}
}
