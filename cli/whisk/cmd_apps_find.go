package whisk

import (
	"errors"
	"fmt"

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
	out := make([]string, 0, len(orgs))
	for _, o := range orgs {
		out = append(out, o.Slug)
	}
	return out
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
	rows := [][]string{}
	for _, b := range businesses {
		for _, a := range b.Apps {
			rows = append(rows, []string{b.Org, a.Slug, appStatusText(a), "https://" + a.Hostname})
		}
		if b.Error != nil {
			rows = append(rows, []string{b.Org, "-", b.Error.Message, ""})
		}
	}
	return rows
}

func foundApps(name string, businesses []businessApps) []foundApp {
	byKey := map[string]apitypes.App{}
	candidates := []appmatch.App{}
	for _, b := range businesses {
		for _, a := range b.Apps {
			byKey[b.Org+"/"+a.Slug] = a
			candidates = append(candidates, appmatch.App{Org: b.Org, Slug: a.Slug, Name: a.Name})
		}
	}
	out := []foundApp{}
	for _, m := range appmatch.Find(name, candidates) {
		ref := m.App.Org + "/" + m.App.Slug
		out = append(out, foundApp{Org: m.App.Org, App: m.App.Slug, Name: m.App.Name, URL: "https://" + byKey[ref].Hostname, Code: "whisk clone " + ref, Logs: "whisk logs --org " + m.App.Org + " --app " + m.App.Slug})
	}
	return out
}

func foundRows(found []foundApp) [][]string {
	rows := make([][]string, 0, len(found))
	for _, f := range found {
		rows = append(rows, []string{f.Org + "/" + f.App, f.URL, f.Code})
	}
	return rows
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
