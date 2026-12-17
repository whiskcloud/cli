package whisk

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

type scanFlags struct{ now, all, fix bool }

var scanEvery = 3 * time.Second

const scanNotIncluded = "The business's plan does not include package scanning."

func scanFlagsRefusal(f scanFlags) *output.Error {
	switch {
	case f.all && f.now:
		return output.New("INVALID_REQUEST", "--all and --now cannot be used together.",
			"Run whisk scan --now in one app's directory, or whisk scan --all to list every app's findings.", nil)
	case f.all && f.fix:
		return output.New("INVALID_REQUEST", "--all and --fix cannot be used together.",
			"Run whisk scan --fix in one app's directory, the repository its code comes from.", nil)
	}
	return nil
}

func scanTerminal(status apitypes.ScanStatus) bool {
	return slices.Contains([]apitypes.ScanStatus{"done", "failed", "skipped"}, status)
}

func scanTimeout(id string, status apitypes.ScanStatus) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", "The package check "+id+" has not finished.",
		"Run whisk scan in a few minutes for its result.", map[string]any{"id": id, "status": status})
}

func scanOutcome(done api.PackageScan) *output.Error {
	if done.Status == "done" {
		return nil
	}
	return output.New("PLATFORM_UNAVAILABLE", "The package check "+done.ID+" ended "+string(done.Status)+": "+orDash(done.Error),
		"Run whisk scan --now again later; whisk scan shows the newest check that finished.", map[string]any{"id": done.ID, "status": done.Status})
}

func scanResult(org, app string, p api.Packages) map[string]any {
	base := map[string]any{"org": org, "app": app, "included": p.Included, "scan": p.Scan, "pending": p.Pending}
	return lo.Assign(base, lo.Ternary(p.Included, map[string]any{}, map[string]any{"note": scanNotIncluded}))
}

func scanSummary(c api.PackageCounts) string {
	aside := ""
	if c.NotCalled > 0 {
		aside = fmt.Sprintf("%d not called by your code", c.NotCalled)
	}
	switch {
	case c.Total() == 0 && aside == "":
		return "no known vulnerabilities"
	case c.Total() == 0:
		return "no known vulnerabilities your code calls; " + aside
	case aside != "":
		aside = "; " + aside
	}
	parts := []string{}
	for _, p := range []struct {
		n    int
		word string
	}{{c.Critical, "critical"}, {c.High, "high"}, {c.Medium, "medium"}, {c.Low, "low"}, {c.Unknown, "unknown"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.word))
		}
	}
	return fmt.Sprintf("%d to fix now, %d in all (%s)%s", c.Attention, c.Total(), strings.Join(parts, ", "), aside)
}

func splitByReach(fs []api.PackageFinding) (called, notCalled []api.PackageFinding) {
	for _, f := range fs {
		if f.Reach.NotCalled() {
			notCalled = append(notCalled, f)
		} else {
			called = append(called, f)
		}
	}
	return called, notCalled
}

func findingRows(fs []api.PackageFinding) [][]string {
	rows := make([][]string, len(fs))
	for i, f := range fs {
		where := f.Path
		if where == "" {
			where = string(f.Where)
		}
		rows[i] = []string{string(f.Severity), f.Package, f.Version, orDash(f.Fixed), f.ID, where}
	}
	return rows
}

var findingHeader = []string{"SEVERITY", "PACKAGE", "INSTALLED", "FIXED IN", "ID", "FOUND IN"}

func renderPackages(loc *time.Location, app string, pk api.Packages) []tabledText {
	if !pk.Included {
		return []tabledText{{Before: scanNotIncluded + "\n"}}
	}
	pending := lo.Ternary(pk.Pending != nil, fmt.Sprintf("A check is %s (%s).\n", pendingStatus(pk.Pending), pendingID(pk.Pending)), "")
	if pk.Scan == nil {
		return []tabledText{{Before: pending + fmt.Sprintf("No check of %s has finished yet. It runs after each production deploy and daily.\n", app)}}
	}
	sc := pk.Scan
	head := pending + fmt.Sprintf("%s: %s. Checked %s on %s.\n", app, scanSummary(sc.Counts), inZone(loc, &sc.FinishedAt), short(sc.CommitSHA))
	called, notCalled := splitByReach(sc.Findings)
	first := lo.Ternary(len(called) > 0, tabledText{
		Before: head, Header: findingHeader, Rows: findingRows(called),
		After: lo.Ternary(sc.Counts.Total() > len(called), fmt.Sprintf("The %d most serious of %d are shown.\n", len(called), sc.Counts.Total()), "") +
			"Update each package to its FIXED IN version or newer (a base image package by moving to a newer base image), deploy, then run whisk scan --now.\n",
	}, tabledText{Before: head})
	apart := lo.Ternary(len(notCalled) > 0, []tabledText{{
		Before: "\nNot called by your code: call analysis found no call to the vulnerable part, so these need no action now. Update them when convenient.\n",
		Header: findingHeader, Rows: findingRows(notCalled),
		After: lo.Ternary(sc.Counts.NotCalled > len(notCalled), fmt.Sprintf("%d of %d are shown.\n", len(notCalled), sc.Counts.NotCalled), ""),
	}}, []tabledText{})
	return slices.Concat([]tabledText{first}, apart)
}

func pendingStatus(s *api.PackageScan) apitypes.ScanStatus {
	if s == nil {
		return ""
	}
	return s.Status
}

func pendingID(s *api.PackageScan) string {
	if s == nil {
		return ""
	}
	return s.ID
}

func packagesLine(pk api.Packages) string {
	if !pk.Included || pk.Scan == nil {
		return ""
	}
	if pk.Scan.Counts.Attention == 0 {
		return "packages: nothing to fix now (whisk scan lists all)"
	}
	return fmt.Sprintf("packages: %d known vulnerabilit%s to fix now; run whisk scan", pk.Scan.Counts.Attention, map[bool]string{true: "y", false: "ies"}[pk.Scan.Counts.Attention == 1])
}

func scanFixApp(s *session, org, app string, p api.Packages) error {
	if !p.Included || p.Scan == nil {
		return output.New("SCAN_FIX_FAILED", "There is no finished check of "+app+"'s packages to fix from.",
			"Run whisk scan --now --fix once the app's plan includes package scanning.", map[string]any{"included": p.Included})
	}
	steps, skipped := planScanFix(p.Scan.Findings)
	r, err := scanFix(s.ctx, s.env.Dir, steps, skipped, s.printer.Progress)
	if err != nil {
		return err
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "scan": p.Scan.ID, "fix": r}, func(w io.Writer) { printScanFix(w, r) })
	return nil
}
