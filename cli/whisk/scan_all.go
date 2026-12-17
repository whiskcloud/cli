package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/status"
)

type orgPackages struct {
	Org      string                 `json:"org"`
	Included bool                   `json:"included"`
	Apps     []apitypes.AppPackages `json:"apps"`
}

var deployRoles = map[apitypes.Role]bool{apitypes.RoleOwner: true, apitypes.RoleAdmin: true, apitypes.RoleDeveloper: true}

func fixingOrgs(orgs []apitypes.Org) []string {
	out := []string{}
	for _, o := range orgs {
		if deployRoles[o.Role] && o.Status == status.OrgActive {
			out = append(out, o.Slug)
		}
	}
	return out
}

const elsewhereLimit = 15 * time.Second

const elsewhereAtOnce = 4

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
	out := []doctor.OtherApp{}
	for _, o := range orgs {
		for _, a := range o.Apps {
			out = append(out, doctor.OtherApp{Org: o.Org, App: a.App, Findings: a.Scan.Findings})
		}
	}
	return out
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
	out := scanAllResult{Apps: []scanAllApp{}, NotIncluded: []string{}}
	for _, o := range orgs {
		if !o.Included {
			out.NotIncluded = append(out.NotIncluded, o.Org)
			continue
		}
		for _, a := range o.Apps {
			if len(a.Scan.Findings) == 0 {
				out.Clean++
				continue
			}
			out.Apps = append(out.Apps, scanAllApp{Org: o.Org, App: a.App, Name: a.Name, Counts: a.Scan.Counts, Checked: a.Scan.FinishedAt, Findings: a.Scan.Findings})
		}
	}
	return out
}

func printScanAll(p output.Printer, w io.Writer, v scanAllResult, loc *time.Location) {
	for _, a := range v.Apps {
		fmt.Fprintf(w, "%s/%s: %s. Checked %s.\n", a.Org, a.App, scanSummary(a.Counts), whenIn(a.Checked, loc))
		p.Table(w, findingHeader, findingRows(a.Findings))
		fmt.Fprintln(w)
	}
	switch {
	case len(v.Apps) > 0:
		fmt.Fprintln(w, "Upgrade each package to its FIXED IN version or newer in that app's repository (a base image package by moving to a newer base image), deploy, then run whisk scan --now there.")
	case v.Clean > 0:
		fmt.Fprintf(w, "Nothing to fix now in the %d app%s checked.\n", v.Clean, map[bool]string{true: "", false: "s"}[v.Clean == 1])
	default:
		fmt.Fprintln(w, "No app you can deploy has a finished check yet.")
	}
	if len(v.Apps) > 0 && v.Clean > 0 {
		fmt.Fprintf(w, "%d other app%s checked %s nothing to fix now.\n", v.Clean, map[bool]string{true: "", false: "s"}[v.Clean == 1], map[bool]string{true: "has", false: "have"}[v.Clean == 1])
	}
	if len(v.NotIncluded) > 0 {
		fmt.Fprintf(w, "Not checked, because the business's plan does not include package scanning: %s.\n", strings.Join(v.NotIncluded, ", "))
	}
}
