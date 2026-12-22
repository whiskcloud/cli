package doctor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
)

type OtherApp struct {
	Org      string               `json:"org"`
	App      string               `json:"app"`
	Findings []api.PackageFinding `json:"findings"`
}

type OtherApps struct {
	Apps     int            `json:"apps"`
	Packages int            `json:"packages"`
	List     []OtherAppLine `json:"list"`
	Fix      string         `json:"fix"`
}

type OtherAppLine struct {
	Org      string `json:"org"`
	App      string `json:"app"`
	Packages int    `json:"packages"`
	Critical int    `json:"critical"`
}

const OtherAppsFix = "Run whisk scan --all to list each package and the version that fixes it, then upgrade them in each app's own repository."

func SummariseOtherApps(apps []OtherApp, org, app string) *OtherApps {
	lines := lo.FilterMap(apps, func(a OtherApp, _ int) (OtherAppLine, bool) {
		if a.Org == org && a.App == app {
			return OtherAppLine{}, false
		}
		groups := toFix(a.Findings)
		critical := lo.CountBy(groups, func(g packageGroup) bool { return g.Severity == "critical" })
		return OtherAppLine{Org: a.Org, App: a.App, Packages: len(groups), Critical: critical}, len(groups) > 0
	})
	if len(lines) == 0 {
		return nil
	}
	return &OtherApps{
		Apps:     len(lines),
		Packages: lo.SumBy(lines, func(l OtherAppLine) int { return l.Packages }),
		List: slices.SortedStableFunc(slices.Values(lines), func(a, b OtherAppLine) int {
			return cmp.Or(cmp.Compare(b.Critical, a.Critical), cmp.Compare(b.Packages, a.Packages), strings.Compare(a.Org+"/"+a.App, b.Org+"/"+b.App))
		}),
		Fix: OtherAppsFix,
	}
}

const otherAppsShown = 5

func (o OtherApps) Sentence() string {
	critical := lo.SumBy(o.List, func(l OtherAppLine) int { return l.Critical })
	return fmt.Sprintf("%d other app%s you work on %s %d package%s to upgrade%s: %s.",
		o.Apps, plural(o.Apps, "", "s"), plural(o.Apps, "has", "have"), o.Packages, plural(o.Packages, "", "s"), criticalNote(critical), strings.Join(shownApps(o.List), ", "))
}

func shownApps(list []OtherAppLine) []string {
	names := lo.Map(list[:min(len(list), otherAppsShown)], func(l OtherAppLine, _ int) string {
		return fmt.Sprintf("%s/%s %d", l.Org, l.App, l.Packages)
	})
	if more := len(list) - otherAppsShown; more > 0 {
		return slices.Concat(names, []string{fmt.Sprintf("%d more", more)})
	}
	return names
}

func criticalNote(critical int) string {
	if critical > 0 {
		return fmt.Sprintf(" (%d critical)", critical)
	}
	return ""
}
