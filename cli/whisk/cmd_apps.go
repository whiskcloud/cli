package whisk

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/scaffold"
)

func initCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Write whisk.yaml for this directory, or copy a template into an empty one",
		Long: `Detects the stack (package.json, pyproject.toml, go.mod, Dockerfile), writes a commented
whisk.yaml, adds .whisk/dev/ and .env* to .gitignore, writes a .gitattributes that keeps line
endings the same on Windows, Mac and Linux when there is none and, when --template is given into
an empty directory, copies the template. An app moving from another host keeps what its Procfile, app.json,
render.yaml, railway.json, railway.toml or fly.toml says: migrate step, workers, health path,
Dockerfile, secret names and settings, with what is left to do listed in whisk.yaml. It only
writes files: the first whisk deploy creates the app on the platform and binds the directory, and
--create does that now. Safe to run again: existing files are kept.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

type initFlags struct {
	template, name     string
	noTemplate, create bool
}

type initAction int

const (
	initKeep initAction = iota
	initWriteTemplate
	initRefuseTemplate
)

func initStep(template string, noTemplate, empty, hasManifest bool) initAction {
	wanted := template != "" && !noTemplate
	switch {
	case wanted && empty:
		return initWriteTemplate
	case wanted && !hasManifest:
		return initRefuseTemplate
	}
	return initKeep
}

func initSlug(name, base string) (string, *output.Error) {
	if name == "" {
		slug, err := scaffold.Slug(base)
		if err != nil {
			return "", output.New("INVALID_REQUEST", err.Error(), "Pass --name <slug>.", nil)
		}
		return slug, nil
	}
	if err := scaffold.CheckSlug(name); err != nil {
		return "", output.New("INVALID_REQUEST", err.Error(), "Choose 3 to 40 characters of a-z, 0-9 and single hyphens.", nil)
	}
	return name, nil
}

func templateRefusal(template string, code []string) *output.Error {
	return output.New("INVALID_REQUEST", "A template is only copied into a folder with no code, and this one holds "+namesList(code)+".",
		"If that is the app's code, run whisk init without --template to write whisk.yaml for it. Otherwise move those files out, or run whisk init --template "+template+" in a new folder. Dot-files and CLAUDE.md or AGENTS.md may stay.",
		map[string]any{"files": code})
}

func templateError(err error, names []string) error {
	var oe *output.Error
	if errors.As(err, &oe) {
		return err
	}
	return output.New("INVALID_REQUEST", err.Error(), templateFix(err), map[string]any{"templates": names})
}

func manifestPresent(hasManifest bool, step initAction) bool {
	return hasManifest || step == initWriteTemplate
}

func keptManifest(present, wroteManifest bool, templated []string) []string {
	if present && !wroteManifest && !contains(templated, "whisk.yaml") {
		return []string{"whisk.yaml"}
	}
	return []string{}
}

func initNameMismatch(manifestName, slug, name string) *output.Error {
	if manifestName != slug && name != "" {
		return output.New("INVALID_REQUEST", fmt.Sprintf("whisk.yaml names the app %q but --name says %q.", manifestName, slug), "Change name in whisk.yaml or drop --name.", nil)
	}
	return nil
}

func gitignorePlan(existing string) (string, string, bool) {
	merged, added := scaffold.MergeGitignore(existing)
	return merged, ".gitignore (" + strings.Join(added, ", ") + ")", len(added) > 0
}

func initWrote(templated []string, wroteManifest bool, gitignore string, wroteGitignore bool, graphs []string) []string {
	return lo.Flatten([][]string{templated, lineIf("whisk.yaml", wroteManifest), lineIf(gitignore, wroteGitignore), graphs})
}

func initResult(slug string, wrote, kept []string, host hostfiles.Found) map[string]any {
	result := map[string]any{"name": slug, "wrote": wrote, "kept": kept}
	if host.Empty() {
		return result
	}
	return lo.Assign(result, map[string]any{"from": host.Files, "todo": host.Notes})
}

func wroteWithBinding(wrote []string) []string {
	return slices.Concat(wrote, []string{config.BindingPath})
}

func shouldCreate(create, bound bool) bool {
	return create && !bound
}

func wroteLine(wrote []string, slug string) string {
	return fmt.Sprintf("Wrote %s for %s.\n", strings.Join(wrote, ", "), slug)
}

func initCreatedResult(result map[string]any, wrote []string, created createdApp) map[string]any {
	return lo.Assign(result, map[string]any{"wrote": wrote, "app": created.App, "hostname": created.Hostname})
}

func initFinalResult(result map[string]any, created, bound bool, binding config.Binding) map[string]any {
	boundKeys := lo.Ternary(bound, map[string]any{"org": binding.Org, "binding": binding}, map[string]any{})
	return lo.Assign(result, map[string]any{"created": created}, boundKeys, map[string]any{"next": "whisk doctor, then whisk deploy"})
}

func initReport(wrote, kept []string, host hostfiles.Found, app *createdApp, bound bool, binding config.Binding, slug string) string {
	lines := slices.Concat(
		lineIf("Wrote "+strings.Join(wrote, ", ")+".", len(wrote) > 0),
		lineIf("Kept "+strings.Join(kept, ", ")+".", len(kept) > 0),
		hostLines(host),
		boundLines(app, bound, binding, slug),
		[]string{"Next: whisk doctor, then whisk deploy."})
	return strings.Join(lo.Compact(lines), "\n") + "\n"
}

func hostLines(host hostfiles.Found) []string {
	if host.Empty() {
		return nil
	}
	return slices.Concat([]string{fmt.Sprintf("Read %s.", strings.Join(host.Files, ", "))}, lo.Map(host.Notes, func(n string, _ int) string { return "To do: " + n }))
}

func boundLines(app *createdApp, bound bool, binding config.Binding, slug string) []string {
	switch {
	case app != nil:
		return []string{fmt.Sprintf("Created app %s/%s: https://%s", app.OrgSlug, app.Slug, app.Hostname), publishWarningsText(app.Warnings)}
	case bound:
		return []string{fmt.Sprintf("Bound to %s/%s.", binding.Org, binding.App)}
	}
	return []string{"No app on the platform yet: the first whisk deploy creates " + slug + "."}
}

func publishWarningsText(warnings []api.Warning) string {
	return strings.Join(lo.Map(warnings, func(x api.Warning, _ int) string {
		return fmt.Sprintf("%s: %s\n  %s", x.Code, x.Message, x.Fix)
	}), "\n")
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

func withInitResult(err error, result map[string]any) error {
	var e *output.Error
	ok := errors.As(err, &e)
	cause := lo.TernaryF(ok, func() *output.Error { return e }, func() *output.Error {
		return &output.Error{Code: "CLI_ERROR", Message: err.Error(), Fix: "The files are written; fix what the message names and run whisk init again, which keeps them."}
	})
	return &output.Error{Code: cause.Code, Message: cause.Message, Fix: cause.Fix, Docs: cause.Docs, Status: cause.Status, Exit: cause.Exit,
		Details: lo.Assign(cause.Details, map[string]any{"init": result})}
}

func exampleGraph(name string) string {
	return fmt.Sprintf(`# Declared graph for %s. One entry per step the code runs, in order; a decision is an id
# ending in ? with branches instead of next. whisk doctor checks it against the code.
steps:
  - id: prepare
    label: Gather what the step needs
    next: record
  - id: record
    label: Write the result
`, name)
}

type createdApp struct {
	api.App
	OrgSlug string
}

func appCreatedText(created createdApp) string {
	warnings := publishWarningsText(created.Warnings)
	head := fmt.Sprintf("Created %s/%s: https://%s\nBind a directory with: whisk use %s/%s\n", created.OrgSlug, created.Slug, created.Hostname, created.OrgSlug, created.Slug)
	if len(created.Warnings) == 0 {
		return head
	}
	return head + warnings + "\n"
}

func appRows(all []api.App) [][]string {
	return lo.Map(all, func(a api.App, _ int) []string {
		return []string{a.Slug, appStatusText(a), a.Region, "https://" + a.Hostname}
	})
}

func deletedRows(all []api.DeletedApp, loc *time.Location) [][]string {
	return lo.Map(all, func(a api.DeletedApp, _ int) []string {
		return []string{a.Slug, a.ID, a.DeletedAt.In(loc).Format("2006-01-02 15:04"), a.ReleaseAt.In(loc).Format("2006-01-02 15:04")}
	})
}

func appInfoText(org string, a api.App, now time.Time, loc *time.Location) string {
	head := fmt.Sprintf("%s/%s  %s  %s\n  https://%s\n  git %s\n  created %s\n", org, a.Slug, a.Status, a.Region, a.Hostname, a.GitURL, a.CreatedAt.In(loc).Format("2006-01-02 15:04"))
	lines := lo.Map(slices.Concat(memoryLines(a.Memory, now), forkLines(a)), func(line string, _ int) string { return "  " + line + "\n" })
	return head + strings.Join(lines, "")
}

func memoryLines(m *api.AppMemory, now time.Time) []string {
	if m == nil || m.LimitBytes <= 0 {
		return nil
	}
	pct := m.PeakBytes * 100 / m.LimitBytes
	head := fmt.Sprintf("memory %d MiB now, peak %d MiB of %d MiB (%d%%); /tmp counts", mib(m.UsedBytes), mib(m.PeakBytes), mib(m.LimitBytes), pct)
	return slices.Concat([]string{head}, memoryWarning(m.LastOutOfMemoryAt, pct, now))
}

func mib(b int64) int64 { return b >> 20 }

func memoryWarning(killed *time.Time, pct int64, now time.Time) []string {
	if killed != nil && now.Sub(*killed) < 7*24*time.Hour {
		return []string{fmt.Sprintf("killed for memory %s ago (APP_OUT_OF_MEMORY): reduce peak memory or keep less in /tmp", now.Sub(*killed).Round(time.Minute))}
	}
	if pct >= 80 {
		return []string{"near the memory limit: over it the app is killed without SIGTERM; reduce peak memory or keep less in /tmp"}
	}
	return nil
}

func templateFix(err error) string {
	if strings.Contains(err.Error(), " exists;") {
		return "Move that file aside (the template writes its own), run whisk init --template again, then merge anything you need back."
	}
	return "Use --template ts, py, go, next, astro, shop or site."
}

const templateFetch = 2 * time.Minute

func templateUnavailable(name, url, why string) *output.Error {
	return output.New("TEMPLATE_UNAVAILABLE", "The "+name+" template could not be downloaded from "+url+": "+why+".",
		"Check the connection and run whisk init --template "+name+" again. WHISK_TEMPLATES_URL overrides where templates come from.", map[string]any{"url": url})
}

func templateAnswerRefusal(name, url string, status int) *output.Error {
	if status == http.StatusOK {
		return nil
	}
	return templateUnavailable(name, url, fmt.Sprintf("it answered HTTP %d", status))
}

func namesList(names []string) string {
	if len(names) <= 5 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), len(names)-5)
}

func appsCommand() *cobra.Command {
	return &cobra.Command{Use: "apps", Short: "Apps in the org"}
}

func appsDeleteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <app> [<app>...]",
		Short: "Ask a person to delete one or more apps, with one link to confirm them all",
		Long: `Names the apps to delete, as <app> in the current org or <org>/<app>, and prints one link
where a person signed in confirms them all at once. Each name is looked up first, and the link
names the apps by ID, so it deletes exactly the apps listed here. Deleted apps can be restored
for 7 days with whisk apps restore <id>.`,
		Args: cobra.RangeArgs(1, maxDeleteApps),
		RunE: run,
	}
}
