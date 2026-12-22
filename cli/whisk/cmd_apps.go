package whisk

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/scaffold"
	"github.com/whisk-run/cli/templates"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/run/runhttp"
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
	manifestFile := []string{}
	if wroteManifest {
		manifestFile = []string{"whisk.yaml"}
	}
	gitignoreFile := []string{}
	if wroteGitignore {
		gitignoreFile = []string{gitignore}
	}
	return lo.Flatten([][]string{templated, manifestFile, gitignoreFile, graphs})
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
	boundKeys := map[string]any{}
	if bound {
		boundKeys = map[string]any{"org": binding.Org, "binding": binding}
	}
	return lo.Assign(result, map[string]any{"created": created}, boundKeys, map[string]any{"next": "whisk doctor, then whisk deploy"})
}

func initReport(wrote, kept []string, host hostfiles.Found, app *createdApp, bound bool, binding config.Binding, slug string) string {
	lines := []string{}
	if len(wrote) > 0 {
		lines = append(lines, fmt.Sprintf("Wrote %s.", strings.Join(wrote, ", ")))
	}
	if len(kept) > 0 {
		lines = append(lines, fmt.Sprintf("Kept %s.", strings.Join(kept, ", ")))
	}
	if !host.Empty() {
		lines = append(lines, fmt.Sprintf("Read %s.", strings.Join(host.Files, ", ")))
		lines = append(lines, lo.Map(host.Notes, func(n string, _ int) string { return "To do: " + n })...)
	}
	switch {
	case app != nil:
		lines = append(lines, fmt.Sprintf("Created app %s/%s: https://%s", app.OrgSlug, app.Slug, app.Hostname), publishWarningsText(app.Warnings))
	case bound:
		lines = append(lines, fmt.Sprintf("Bound to %s/%s.", binding.Org, binding.App))
	default:
		lines = append(lines, "No app on the platform yet: the first whisk deploy creates "+slug+".")
	}
	lines = append(lines, "Next: whisk doctor, then whisk deploy.")
	return strings.Join(lo.Compact(lines), "\n") + "\n"
}

func publishWarningsText(warnings []api.Warning) string {
	return strings.Join(lo.Map(warnings, func(x api.Warning, _ int) string {
		return fmt.Sprintf("%s: %s\n  %s", x.Code, x.Message, x.Fix)
	}), "\n")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func withInitResult(err error, result map[string]any) error {
	e, ok := errors.AsType[*output.Error](err)
	if !ok {
		e = &output.Error{Code: "CLI_ERROR", Message: err.Error(), Fix: "The files are written; fix what the message names and run whisk init again, which keeps them."}
	}
	out := *e
	out.Details = map[string]any{}
	for k, v := range e.Details {
		out.Details[k] = v
	}
	out.Details["init"] = result
	return &out
}

func writeExampleGraph(dir string, fn manifest.Function) error {
	src := fmt.Sprintf(`# Declared graph for %s. One entry per step the code runs, in order; a decision is an id
# ending in ? with branches instead of next. whisk doctor checks it against the code.
steps:
  - id: prepare
    label: Gather what the step needs
    next: record
  - id: record
    label: Write the result
`, fn.Name)
	return safefile.Write(dir, fn.Graph, []byte(src), 0o644)
}

type createdApp struct {
	api.App
	OrgSlug string
}

func createApp(s *session, slug string) (createdApp, error) {
	client, _, err := s.client()
	if err != nil {
		return createdApp{}, err
	}
	org, err := s.org()
	if err != nil {
		return createdApp{}, err
	}
	app, err := api.Send(s.ctx, client, endpoints.CreateApp, api.CreateAppRequest{Slug: slug, Name: slug}, org)
	if err != nil {
		return createdApp{}, wrap(err)
	}
	return createdApp{App: app, OrgSlug: org}, nil
}

func printPublishWarnings(w io.Writer, warnings []api.Warning) {
	for _, x := range warnings {
		fmt.Fprintf(w, "%s: %s\n  %s\n", x.Code, x.Message, x.Fix)
	}
}

func appsCmd(s *session) *cobra.Command {
	apps := &cobra.Command{Use: "apps", Short: "Apps in the org"}
	create := &cobra.Command{
		Use:   "create <slug>",
		Short: "Create an app: its repository and hostname come back",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := scaffold.CheckSlug(args[0]); err != nil {
				return output.New("INVALID_REQUEST", err.Error(), "Choose 3 to 40 characters of a-z, 0-9 and single hyphens.", nil)
			}
			created, err := createApp(s, args[0])
			if err != nil {
				return err
			}
			s.printer.Result(map[string]any{"app": created.App, "org": created.OrgSlug}, func(w io.Writer) {
				fmt.Fprintf(w, "Created %s/%s: https://%s\nBind a directory with: whisk use %s/%s\n", created.OrgSlug, created.Slug, created.Hostname, created.OrgSlug, created.Slug)
				printPublishWarnings(w, created.Warnings)
			})
			return nil
		},
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List the org's apps",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := api.All(s.ctx, client, endpoints.ListApps, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "apps": all}, func(w io.Writer) {
				rows := make([][]string, len(all))
				for i, a := range all {
					rows[i] = []string{a.Slug, appStatusText(a), a.Region, "https://" + a.Hostname}
				}
				s.printer.Table(w, []string{"APP", "STATUS", "REGION", "URL"}, rows)
			})
			return nil
		},
	}

	info := &cobra.Command{
		Use:   "info [<slug>]",
		Short: "Show one app",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				s.appFlag = args[0]
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": a}, func(w io.Writer) {
				fmt.Fprintf(w, "%s/%s  %s  %s\n  https://%s\n  git %s\n  created %s\n", org, a.Slug, a.Status, a.Region, a.Hostname, a.GitURL, a.CreatedAt.Local().Format("2006-01-02 15:04"))
				for _, line := range memoryLines(a.Memory, time.Now()) {
					fmt.Fprintln(w, "  "+line)
				}
				for _, line := range forkLines(a) {
					fmt.Fprintln(w, "  "+line)
				}
			})
			return nil
		},
	}

	var yes bool
	del := &cobra.Command{
		Use:   "delete <app> [<app>...]",
		Short: "Ask a person to delete one or more apps, with one link to confirm them all",
		Long: `Names the apps to delete, as <app> in the current org or <org>/<app>, and prints one link
where a person signed in confirms them all at once. Each name is looked up first, and the link
names the apps by ID, so it deletes exactly the apps listed here. Deleted apps can be restored
for 7 days with whisk apps restore <id>.`,
		Args: cobra.RangeArgs(1, maxDeleteApps),
		RunE: func(cmd *cobra.Command, args []string) error {
			refs, err := parseAppRefs(args, s.org)
			if err != nil {
				return err
			}
			client, _, err := s.client()
			if err != nil {
				return err
			}
			found := make([]deleteTarget, 0, len(refs))
			for _, r := range refs {
				a, err := api.Call(s.ctx, client, endpoints.GetApp, r.org, r.app)
				if err != nil {
					return wrap(err)
				}
				found = append(found, deleteTarget{org: r.org, id: a.ID, slug: a.Slug, name: a.Name})
			}
			return needsHumanDelete(s.dashboard(), uniqueTargets(found))
		},
	}
	del.Flags().BoolVar(&yes, "yes", false, "kept for older scripts; the link is printed either way")
	_ = del.Flags().MarkHidden("yes")
	deleted := &cobra.Command{
		Use:   "deleted",
		Short: "List deleted apps that can still be restored",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			all, err := api.All(s.ctx, client, endpoints.ListDeletedApps, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "apps": all}, func(w io.Writer) {
				if len(all) == 0 {
					fmt.Fprintln(w, "No deleted apps to restore.")
					return
				}
				rows := make([][]string, len(all))
				for i, a := range all {
					rows[i] = []string{a.Slug, a.ID, a.DeletedAt.Local().Format("2006-01-02 15:04"), a.ReleaseAt.Local().Format("2006-01-02 15:04")}
				}
				s.printer.Table(w, []string{"APP", "ID", "DELETED", "GONE AFTER"}, rows)
			})
			return nil
		},
	}
	restore := &cobra.Command{
		Use:   "restore <id>",
		Short: "Bring back a deleted app, stopped, until its 7 days are up",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			a, asked, err := client.RestoreDeletedApp(s.ctx, org, args[0])
			if err != nil {
				return wrap(err)
			}
			if asked != nil {
				return askedPerson(*asked)
			}
			s.printer.Result(map[string]any{"org": org, "app": a, "restored": true}, func(w io.Writer) {
				fmt.Fprintf(w, "Restored %s/%s. It is stopped: run whisk deploy to start it.\n", org, a.Slug)
			})
			return nil
		},
	}
	apps.AddCommand(create, list, info, del, deleted, restore)
	apps.AddCommand(renameCmd(s), displayNameCmd(s), moveCmd(s), restartCmd(s))
	return apps
}

func memoryLines(m *api.AppMemory, now time.Time) []string {
	if m == nil || m.LimitBytes <= 0 {
		return nil
	}
	mib := func(b int64) int64 { return b >> 20 }
	pct := m.PeakBytes * 100 / m.LimitBytes
	out := []string{fmt.Sprintf("memory %d MiB now, peak %d MiB of %d MiB (%d%%); /tmp counts", mib(m.UsedBytes), mib(m.PeakBytes), mib(m.LimitBytes), pct)}
	if m.LastOutOfMemoryAt != nil && now.Sub(*m.LastOutOfMemoryAt) < 7*24*time.Hour {
		out = append(out, fmt.Sprintf("killed for memory %s ago (APP_OUT_OF_MEMORY): reduce peak memory or keep less in /tmp", now.Sub(*m.LastOutOfMemoryAt).Round(time.Minute)))
	} else if pct >= 80 {
		out = append(out, "near the memory limit: over it the app is killed without SIGTERM; reduce peak memory or keep less in /tmp")
	}
	return out
}

func templateFix(err error) string {
	if strings.Contains(err.Error(), " exists;") {
		return "Move that file aside (the template writes its own), run whisk init --template again, then merge anything you need back."
	}
	return "Use --template ts, py, go, next, astro, shop or site."
}

const templateFetch = 2 * time.Minute

func (s *session) writeTemplate(dir, name, slug string) ([]string, error) {
	repo, remote := templates.Remote[templates.Names[name]]
	if !remote {
		return templates.Write(dir, name, slug)
	}
	base := templates.RemoteBase
	if v := s.env.Getenv("WHISK_TEMPLATES_URL"); v != "" {
		base = v
	}
	url := templates.ArchiveURL(base, repo, Version)
	unavailable := func(why string) error {
		return output.New("TEMPLATE_UNAVAILABLE", "The "+name+" template could not be downloaded from "+url+": "+why+".",
			"Check the connection and run whisk init --template "+name+" again. WHISK_TEMPLATES_URL overrides where templates come from.", map[string]any{"url": url})
	}
	if !strings.HasPrefix(url, "https://") {
		return nil, unavailable("templates are downloaded only over https")
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	req.Header.Set("User-Agent", "whisk-cli/"+Version+" ("+runtime.GOOS+")")
	client := runhttp.Client(templateFetch)
	client.CheckRedirect = api.SafeRedirect
	resp, err := client.Do(req)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, unavailable(fmt.Sprintf("it answered HTTP %d", resp.StatusCode))
	}
	tf, err := templates.FromArchive(resp.Body)
	if err != nil {
		return nil, unavailable(err.Error())
	}
	return templates.WriteFiles(dir, tf, slug)
}

func namesList(names []string) string {
	if len(names) <= 5 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), len(names)-5)
}
