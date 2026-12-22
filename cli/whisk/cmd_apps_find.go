package whisk

import (
	"errors"
	"fmt"
	"slices"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/appmatch"
)

type businessApps struct {
	Org   string         `json:"org"`
	Apps  []apitypes.App `json:"apps"`
	Error *output.Error  `json:"error,omitempty"`
}

type foundApp struct {
	Org  string `json:"org"`
	App  string `json:"app"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Code string `json:"code"`
	Logs string `json:"logs"`
}

func listsEverywhere(all bool, orgErr error) bool {
	var e *output.Error
	if all || !errors.As(orgErr, &e) {
		return all
	}
	_, named := e.Details["orgs"]
	return e.Code == "INVALID_REQUEST" && named
}

func orgSlugs(orgs []apitypes.Org) []string {
	return lo.Map(orgs, func(o apitypes.Org, _ int) string { return o.Slug })
}

func businessOf(org string, apps []apitypes.App, err error) businessApps {
	var e *output.Error
	switch {
	case err == nil:
		return businessApps{Org: org, Apps: apps}
	case errors.As(err, &e):
		return businessApps{Org: org, Apps: []apitypes.App{}, Error: e}
	}
	return businessApps{Org: org, Apps: []apitypes.App{}, Error: output.New("PLATFORM_UNAVAILABLE", err.Error(), "Run the command again in a minute.", nil)}
}

func everywhereRows(businesses []businessApps) [][]string {
	return lo.FlatMap(businesses, func(b businessApps, _ int) [][]string {
		rows := lo.Map(b.Apps, func(a apitypes.App, _ int) []string {
			return []string{b.Org, a.Slug, appStatusText(a), "https://" + a.Hostname}
		})
		if b.Error == nil {
			return rows
		}
		return slices.Concat(rows, [][]string{{b.Org, "-", b.Error.Message, ""}})
	})
}

type ownedApp struct {
	org string
	app apitypes.App
}

func foundApps(name string, businesses []businessApps) []foundApp {
	owned := lo.FlatMap(businesses, func(b businessApps, _ int) []ownedApp {
		return lo.Map(b.Apps, func(a apitypes.App, _ int) ownedApp { return ownedApp{org: b.Org, app: a} })
	})
	byKey := lo.SliceToMap(owned, func(o ownedApp) (string, apitypes.App) { return o.org + "/" + o.app.Slug, o.app })
	candidates := lo.Map(owned, func(o ownedApp, _ int) appmatch.App {
		return appmatch.App{Org: o.org, Slug: o.app.Slug, Name: o.app.Name}
	})
	return lo.Map(appmatch.Find(name, candidates), func(m appmatch.Match, _ int) foundApp {
		ref := m.App.Org + "/" + m.App.Slug
		return foundApp{Org: m.App.Org, App: m.App.Slug, Name: m.App.Name, URL: "https://" + byKey[ref].Hostname, Code: "whisk clone " + ref, Logs: "whisk logs --org " + m.App.Org + " --app " + m.App.Slug}
	})
}

func foundRows(found []foundApp) [][]string {
	return lo.Map(found, func(f foundApp, _ int) []string { return []string{f.Org + "/" + f.App, f.URL, f.Code} })
}

func noneFound(name string, found []foundApp, businesses int) error {
	if len(found) > 0 {
		return nil
	}
	return output.New("NOT_FOUND", fmt.Sprintf("No app matches %q in %d businesses.", name, businesses), "Run whisk apps list --all to see every app.", map[string]any{"query": name})
}

func listCommand(run func(cmd *cobra.Command, args []string) error) *cobra.Command {
	return &cobra.Command{Use: "list", Short: "List the org's apps, or with --all every business's", Args: cobra.NoArgs, RunE: run}
}

func findCommand(run func(cmd *cobra.Command, args []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "find <name>",
		Short: "Find an app by name in every business you belong to",
		Long:  "Finds apps whose name or address matches, misspellings included, in every business you belong to, and says how to get each one's code and logs.",
		Args:  cobra.MinimumNArgs(1),
		RunE:  run,
	}
}
