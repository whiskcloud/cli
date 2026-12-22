package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/status"
)

const elsewhereLimit = 15 * time.Second

const elsewhereAtOnce = 4

type orgPackages struct {
	Org      string                 `json:"org"`
	Included bool                   `json:"included"`
	Apps     []apitypes.AppPackages `json:"apps"`
}

var deployRoles = map[apitypes.Role]bool{apitypes.RoleOwner: true, apitypes.RoleAdmin: true, apitypes.RoleDeveloper: true}

func fixingOrgs(orgs []apitypes.Org) []string {
	return lo.FilterMap(orgs, func(o apitypes.Org, _ int) (string, bool) {
		return o.Slug, deployRoles[o.Role] && o.Status == status.OrgActive
	})
}

func packagesEverywhere(ctx context.Context, client *api.Client) ([]orgPackages, error) {
	ctx, cancel := context.WithTimeout(ctx, elsewhereLimit)
	defer cancel()
	page, err := api.Call(ctx, client, endpoints.ListOrgs)
	if err != nil {
		return nil, err
	}
	slugs := fixingOrgs(page.Items)
	got := make([]orgPackages, len(slugs))
	errs := make([]error, len(slugs))
	idx := make([]int, len(slugs))
	for i := range idx {
		idx[i] = i
	}
	_ = run.Each(ctx, elsewhereAtOnce, idx, func(ctx context.Context, i int) error {
		p, err := api.Call(ctx, client, endpoints.GetOrgPackages, slugs[i])
		if err != nil {
			errs[i] = fmt.Errorf("%s: %w", slugs[i], err)
			return nil
		}
		got[i] = orgPackages{Org: slugs[i], Included: p.Included, Apps: p.Apps}
		return nil
	})
	out := []orgPackages{}
	for i := range slugs {
		if errs[i] == nil {
			out = append(out, got[i])
		}
	}
	return out, errors.Join(errs...)
}

func otherApps(orgs []orgPackages) []doctor.OtherApp {
	return lo.FlatMap(orgs, func(o orgPackages, _ int) []doctor.OtherApp {
		return lo.Map(o.Apps, func(a apitypes.AppPackages, _ int) doctor.OtherApp {
			return doctor.OtherApp{Org: o.Org, App: a.App, Findings: a.Scan.Findings}
		})
	})
}

func nothingAsked(orgs []orgPackages, err error) bool {
	return err != nil && len(orgs) == 0
}

type scanAllApp struct {
	Org      string               `json:"org"`
	App      string               `json:"app"`
	Name     string               `json:"name"`
	Counts   api.PackageCounts    `json:"counts"`
	Checked  time.Time            `json:"checked_at"`
	Findings []api.PackageFinding `json:"findings"`
}

type scanAllResult struct {
	Apps        []scanAllApp `json:"apps"`
	Clean       int          `json:"clean"`
	NotIncluded []string     `json:"not_included"`
}

func scanAllView(orgs []orgPackages) scanAllResult {
	included := lo.Filter(orgs, func(o orgPackages, _ int) bool { return o.Included })
	without := lo.FilterMap(orgs, func(o orgPackages, _ int) (string, bool) { return o.Org, !o.Included })
	apps := lo.FlatMap(included, func(o orgPackages, _ int) []scanAllApp {
		return lo.FilterMap(o.Apps, func(a apitypes.AppPackages, _ int) (scanAllApp, bool) {
			return scanAllApp{Org: o.Org, App: a.App, Name: a.Name, Counts: a.Scan.Counts, Checked: a.Scan.FinishedAt, Findings: a.Scan.Findings}, len(a.Scan.Findings) > 0
		})
	})
	checked := lo.SumBy(included, func(o orgPackages) int { return len(o.Apps) })
	return scanAllResult{Apps: apps, Clean: checked - len(apps), NotIncluded: without}
}

func printScanAll(p output.Printer, w io.Writer, v scanAllResult, loc *time.Location) {
	for _, t := range scanAllTexts(v, loc) {
		_, _ = io.WriteString(w, t.Before)
		if t.Rows != nil {
			p.Table(w, t.Header, t.Rows)
		}
		_, _ = io.WriteString(w, t.After)
	}
}

func scanAllTexts(v scanAllResult, loc *time.Location) []tabledText {
	apps := lo.Map(v.Apps, func(a scanAllApp, _ int) tabledText {
		return tabledText{Before: fmt.Sprintf("%s/%s: %s. Checked %s.\n", a.Org, a.App, scanSummary(a.Counts), whenIn(a.Checked, loc)),
			Header: findingHeader, Rows: findingRows(a.Findings), After: "\n"}
	})
	return slices.Concat(apps, []tabledText{{Before: scanAllSummary(v)}})
}

func scanAllSummary(v scanAllResult) string {
	one := v.Clean == 1
	plural := lo.Ternary(one, "", "s")
	found := len(v.Apps) > 0
	others := lo.Ternary(found && v.Clean > 0, fmt.Sprintf("%d other app%s checked %s nothing to fix now.\n", v.Clean, plural, lo.Ternary(one, "has", "have")), "")
	without := lo.Ternary(len(v.NotIncluded) > 0, fmt.Sprintf("Not checked, because the business's plan does not include package scanning: %s.\n", strings.Join(v.NotIncluded, ", ")), "")
	return scanAllNextStep(found, v.Clean, plural) + others + without
}

func scanAllNextStep(found bool, clean int, plural string) string {
	switch {
	case found:
		return "Upgrade each package to its FIXED IN version or newer in that app's repository (a base image package by moving to a newer base image), deploy, then run whisk scan --now there.\n"
	case clean > 0:
		return fmt.Sprintf("Nothing to fix now in the %d app%s checked.\n", clean, plural)
	}
	return "No app you can deploy has a finished check yet.\n"
}
