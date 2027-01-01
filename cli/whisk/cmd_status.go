package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	werrors "github.com/whisk-run/contract/errors"
)

func statusCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "The app's state, memory, current deploy, URL and anything waiting on a human",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

var openTargets = map[string]string{
	"dashboard": "", "app": "", "deploys": "/deploys", "logs": "/logs", "runs": "/runs",
	"secrets": "/secrets", "domains": "/domains", "access": "/access", "errors": "/errors",
	"analytics": "/analytics",
}

func openCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "open [dashboard|app|deploys|logs|runs|secrets|domains|access|errors|analytics]",
		Short: "Print the dashboard page or the app's URL and open it in a browser when one exists",
		Args:  cobra.MaximumNArgs(1),
		RunE:  run,
	}
}

func hasDeployID(a api.App) bool {
	return a.CurrentDeployID != ""
}

func packagesIfIncluded(pk api.Packages, err error) api.Packages {
	return lo.Ternary(err == nil && pk.Included, pk, api.Packages{})
}

func packagesSummary(pk api.Packages) map[string]any {
	summary := map[string]any{"checked_at": nil, "counts": nil, "pending": pk.Pending != nil}
	if pk.Scan != nil {
		return lo.Assign(summary, map[string]any{"checked_at": pk.Scan.FinishedAt, "counts": pk.Scan.Counts, "commit_sha": pk.Scan.CommitSHA})
	}
	return summary
}

type statusInputs struct {
	Org      string
	App      api.App
	Current  *api.Deploy
	Packages api.Packages
	Page     string
	Now      time.Time
}

type statusView struct {
	Result map[string]any
	Lines  []string
	Block  *output.Error
}

func statusReport(in statusInputs, bold, bad func(string) string, loc *time.Location) statusView {
	a := in.App
	unset := nonNilStrings(a.UnsetSecrets)
	block := secretsBlockFor(unset, in.Page)
	result := lo.Assign(
		map[string]any{"org": in.Org, "app": a, "state": a.State, "url": a.URL, "deploy": in.Current, "unset_secrets": unset, "last_deploy_at": a.LastDeployAt, "problem": a.Problem},
		entry("packages", in.Packages.Included, packagesSummary(in.Packages)),
		entry("needs_human", block != nil, blockBody(block)),
	)
	return statusView{Result: result, Lines: slices.Concat(statusLines(in.Org, a, in.Current, packagesLine(in.Packages), bold, bad, loc), indented(memoryLines(a.Memory, in.Now))), Block: block}
}

func statusLines(org string, a api.App, current *api.Deploy, packages string, bold, bad func(string) string, loc *time.Location) []string {
	head := fmt.Sprintf("%s/%s  %s  %s", org, a.Slug, bold(orDash(string(a.State))), a.URL)
	return slices.Concat([]string{head}, deployLines(current, bad, loc), problemLines(a, bad, loc), lo.Compact([]string{lo.Ternary(packages != "", "  "+packages, "")}))
}

func indented(lines []string) []string {
	return lo.Map(lines, func(l string, _ int) string { return "  " + l })
}

func deployLines(current *api.Deploy, bad func(string) string, loc *time.Location) []string {
	if current == nil {
		return []string{"  no deploy yet; run whisk deploy"}
	}
	return slices.Concat(
		[]string{fmt.Sprintf("  deploy %s  %s  %s%s  %s  by %s", current.ID, current.Status, short(current.CommitSHA), branchSuffix(current.Branch), whenIn(current.CreatedAt, loc), orDash(current.TriggeredByLabel))},
		lo.Compact([]string{lo.Ternary(current.Message != "", "  "+current.Message, "")}),
		failureLine(current.Error, bad))
}

func failureLine(e *werrors.Detail, bad func(string) string) []string {
	if e == nil {
		return nil
	}
	return []string{fmt.Sprintf("  %s: %s", bad(e.Code), e.Message)}
}

func problemLines(a api.App, bad func(string) string, loc *time.Location) []string {
	if a.Problem == nil {
		return nil
	}
	head := fmt.Sprintf("  %s %s (%s)", bad(a.Problem.Code+":"), a.Problem.Message, whenIn(a.Problem.At, loc))
	return append([]string{head}, lo.Map(a.Problem.Log, func(l string, _ int) string { return "    " + l })...)
}

func openTarget(args []string) (openPlan, *output.Error) {
	target := openWord(args)
	page, ok := openTargets[target]
	if !ok {
		return openPlan{}, output.New("INVALID_REQUEST", fmt.Sprintf("%q is not something whisk open knows.", args[0]), "Pass one of: "+strings.Join(output.SortedKeys(openTargets), ", ")+".", nil)
	}
	return openPlan{Target: target, Page: page, App: target == "app"}, nil
}

func openWord(args []string) string {
	if len(args) == 1 {
		return strings.ToLower(args[0])
	}
	return "dashboard"
}

func openURL(p openPlan, appURL, pageURL string) string {
	return lo.Ternary(p.App, appURL, pageURL)
}

type openPlan struct {
	Target, Page string
	App          bool
}
