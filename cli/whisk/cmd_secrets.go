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
)

func secretsCommand() *cobra.Command {
	return &cobra.Command{Use: "secrets", Short: "Set secret values; list names, versions and reads, never values"}
}

func secretsListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List secrets: name, scope, whether set, version, consumers, last read",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func secretsDeclareCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "declare NAME",
		Short: "Create the slot for a secret without a value; whisk secrets set gives it one",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func secretsLinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "link NAME",
		Short: "Print the dashboard URL where a person sets the value",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func secretsVersionsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "versions NAME",
		Short: "List the stored versions of a secret (lengths and authors, never values)",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func secretsRollbackCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "rollback NAME --to N",
		Short: "Make an earlier version current; consumers restart",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func secretsShareCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "share NAME --from <app>",
		Short: "Make the value another app already has under NAME the business's",
		Long: `Moves the value an app already has under NAME to the business. The app it came from keeps
reading it; any other app that names NAME reads it once it is on its list (whisk secrets apps
NAME), which the one approval of its production deploy adds. One key per service is simplest for
a business, so share an existing key rather than asking for a new one. No value is sent or shown. An app with its own value keeps it.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func secretsDeleteCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "delete NAME",
		Short: "Delete a secret and every version of it",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func secretsReadsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "reads NAME [--since 7d]",
		Short: "When and by which container the value was delivered",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func appScope(scope, org, app string) (string, string, error) {
	if app == "" && scope == "app" {
		return "", "", output.New("INVALID_REQUEST", "No app for --scope app.", "Run from a bound directory or pass --app <slug>.", nil)
	}
	return org, app, nil
}

func unknownScope(scope string) error {
	return output.New("INVALID_REQUEST", fmt.Sprintf("--scope %q is not a scope.", scope), "Pass --scope org or --scope app.", nil)
}

func declaration(name, app string) api.DeclareSecret {
	if app != "" {
		return api.DeclareSecret{Name: name, Scope: "app", AppID: app}
	}
	return api.DeclareSecret{Name: name, Scope: "org"}
}

func declaredSentence(sec api.Secret, url string) string {
	return fmt.Sprintf("Declared %s (%s scope); it %s", sec.Name, sec.Scope, valueState(sec, url))
}

func valueState(sec api.Secret, url string) string {
	if sec.Set {
		return "already has a value"
	}
	return "has no value yet; set it with whisk secrets set " + sec.Name + " or at " + url
}

func versionBlocks(name string, all []api.SecretVersion, loc *time.Location) []reportBlock {
	if len(all) == 0 {
		return []reportBlock{{Text: name + " has no value yet."}}
	}
	return []reportBlock{{Header: []string{"VERSION", "LENGTH", "BY", "CREATED", "NOTE"}, Rows: lo.Map(all, func(v api.SecretVersion, _ int) []string {
		return []string{fmt.Sprint(v.Version), fmt.Sprint(v.Length), orDash(v.CreatedBy), atIn(loc, v.CreatedAt), v.Note}
	})}}
}

func versionNamed(to int, name string) error {
	if to <= 0 {
		return output.New("INVALID_REQUEST", "--to names the version to make current.", "Run whisk secrets versions "+name+" and pass --to <version>.", nil)
	}
	return nil
}

func sourceNamed(from, name string) error {
	if from == "" {
		return output.New("INVALID_REQUEST", "--from names the app that has the value.", "Run whisk secrets list --scope org to see which app has "+name+", then pass --from <app>.", nil)
	}
	return nil
}

func sharedBlocks(name, from string, apps []string) []reportBlock {
	shared := reportBlock{Text: fmt.Sprintf("%s from %s is now the business's; %s keeps reading it.", name, from, from)}
	if len(apps) > 0 {
		return []reportBlock{shared, {Text: "Waiting for an owner or admin to add them to its apps: " + strings.Join(apps, ", ")}}
	}
	return []reportBlock{shared}
}

func readBlocks(name string, since time.Time, all []api.SecretRead, loc *time.Location) []reportBlock {
	if len(all) == 0 {
		return []reportBlock{{Text: fmt.Sprintf("%s was not read since %s.", name, atIn(loc, since))}}
	}
	return []reportBlock{{Header: []string{"READ AT", "VERSION", "BY", "ID"}, Rows: lo.Map(all, func(r api.SecretRead, _ int) []string {
		return []string{atIn(loc, r.ReadAt), fmt.Sprint(r.Version), string(r.ReadByKind), r.ReadByID}
	})}}
}

func holderLabel(appID string, slugs map[string]string) string {
	if appID == "" {
		return "business"
	}
	if slug, ok := slugs[appID]; ok {
		return slug
	}
	return appID
}

func secretBlocks(all []api.Secret, app, page string, slugs map[string]string, loc *time.Location) []reportBlock {
	if len(all) == 0 {
		return []reportBlock{{Text: "No secrets declared. Declare one with whisk secrets declare NAME."}}
	}
	business := app == ""
	rows := lo.Map(all, func(sec api.Secret, _ int) []string {
		row := []string{sec.Name, string(sec.Scope), lo.Ternary(sec.Set, "set", "unset"), fmt.Sprint(sec.Version), fmt.Sprint(len(sec.Consumers)), inZone(loc, sec.LastReadAt)}
		if business {
			return slices.Concat(row, []string{holderLabel(sec.AppID, slugs)})
		}
		return row
	})
	head := []string{"NAME", "SCOPE", "VALUE", "VERSION", "CONSUMERS", "LAST READ"}
	note := []reportBlock{{Text: "Values are set at " + page}}
	if business {
		return slices.Concat([]reportBlock{{Header: slices.Concat(head, []string{"HELD BY"}), Rows: rows}}, note,
			[]reportBlock{{Text: "An app that needs one of these keys names it exactly as listed and uses the same value (whisk secrets share NAME --from <app>)."}})
	}
	return slices.Concat([]reportBlock{{Header: head, Rows: rows}}, note)
}

func heldByApps(all []api.Secret) bool {
	return slices.ContainsFunc(all, func(sec api.Secret) bool { return sec.AppID != "" })
}

func orgListing(app string) bool {
	return app == ""
}

func needsHolders(app string, all []api.Secret) bool {
	return orgListing(app) && heldByApps(all)
}
