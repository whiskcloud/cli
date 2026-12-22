package whisk

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
)

func monthText(cents *int64) string {
	switch {
	case cents == nil:
		return "-"
	case *cents == 0:
		return "included"
	}
	return money(*cents, "usd") + " a month"
}

func unavailableText(p api.ManagedProduct) string {
	if p.Available {
		return "yes"
	}
	switch p.Unavailable {
	case "plan":
		return "no: not in this plan"
	case "trial":
		return "no: not during the free trial"
	case "no_release":
		return "no: no release ready yet"
	case "retired":
		return "no: no longer offered"
	case "":
		return "no"
	}
	return "no: " + p.Unavailable
}

func appStatusText(a api.App) string {
	behind := a.Fork != nil && a.Fork.Behind > 0
	words := slices.Concat([]string{string(a.Status)}, lineIf("fork", a.Fork != nil), behindWords(a.Fork, behind), lineIf("paused", a.PausedAt != nil))
	return strings.Join(words, ", ")
}

func behindWords(f *api.AppFork, behind bool) []string {
	if !behind {
		return nil
	}
	return []string{fmt.Sprintf("%d behind", f.Behind)}
}

func held(f *api.AppFork) string   { return releaseName(f.Release, f.Version) }
func newest(f *api.AppFork) string { return releaseName(f.Newest, f.NewestVersion) }

func releaseName(number int, version string) string {
	if version != "" {
		return version
	}
	return fmt.Sprint(number)
}

func forkEmpty(f *api.AppFork) bool { return f.Release == 0 && !f.Changed }

func forkText(f *api.AppFork) string {
	code := lo.Ternary(f.Changed, "with changes of its own", "as Whisk made it")
	switch {
	case forkEmpty(f):
		return "no code of its own yet"
	case f.Release == 0:
		return "code of its own that holds none of its releases"
	case f.Behind == 0:
		return fmt.Sprintf("release %s, the newest, %s", held(f), code)
	}
	return fmt.Sprintf("release %s %s, %d behind release %s", held(f), code, f.Behind, newest(f))
}

func forkNext(slug string, f *api.AppFork) string {
	switch {
	case f.Behind == 0:
		return ""
	case f.Changed && f.Release > 0:
		return fmt.Sprintf("whisk managed merge in a checkout of its code brings release %s in, naming each change of the business's it meets, and whisk deploy puts it live", newest(f))
	case f.Changed:
		return fmt.Sprintf("git fetch whisk, then git merge whisk/%s, brings release %s into its code, and whisk deploy puts it live", f.Branch, newest(f))
	}
	return fmt.Sprintf("whisk managed update %s moves it to release %s", slug, newest(f))
}

func forkLines(a api.App) []string {
	f := a.Fork
	if f == nil {
		return nil
	}
	next := forkNext(a.Slug, f)
	return slices.Concat([]string{
		fmt.Sprintf("follows %s (%s): %s", f.Name, f.Product, forkText(f)),
		fmt.Sprintf("its releases arrive on the branch %s, which only Whisk moves", f.Branch),
	}, lineIf(next, next != ""))
}

func forkRow(a api.App) []string {
	f := a.Fork
	if f == nil {
		return []string{a.Slug, "-", "-", "-", "-", "-", appStatusText(a)}
	}
	release, code := releaseCells(f)
	return []string{a.Slug, f.Product, release, newest(f), code, orDash(f.Channel), appStatusText(a)}
}

func releaseCells(f *api.AppFork) (release, code string) {
	switch {
	case forkEmpty(f):
		return "-", "-"
	case f.Release == 0:
		return "-", "changed"
	case f.Changed:
		return held(f), "changed"
	}
	return held(f), "as released"
}

func kindText(p api.ManagedProduct) string {
	if p.Kind == api.ProductForks {
		return "your own code"
	}
	return "run by Whisk"
}

func forksOffered(products []api.ManagedProduct) bool {
	return slices.ContainsFunc(products, func(p api.ManagedProduct) bool { return p.Kind == api.ProductForks })
}

func addHints(products []api.ManagedProduct) []string {
	run := slices.ContainsFunc(products, func(p api.ManagedProduct) bool { return p.Kind != api.ProductForks })
	return slices.Concat(
		lineIf("Add one with: whisk managed add <product> --link <role>=<app> [--variant v] [--set NAME=value]", run),
		lineIf("Add one that is your own code with: whisk managed add <product>", forksOffered(products)))
}

func updateLine(org string, u api.ForkUpdate) string {
	a, f := u.App, u.App.Fork
	switch {
	case f == nil && u.Updated:
		return fmt.Sprintf("Moved %s/%s to its product's newest release.", org, a.Slug)
	case f == nil:
		return fmt.Sprintf("%s/%s has nothing to take.", org, a.Slug)
	case u.Updated:
		return fmt.Sprintf("Moved %s/%s to %s release %s.", org, a.Slug, f.Name, held(f))
	case u.Deploy == nil:
		return fmt.Sprintf("%s/%s holds %s release %s, the newest, with changes of its own, so there is nothing to take.", org, a.Slug, f.Name, held(f))
	}
	return fmt.Sprintf("%s/%s already holds %s release %s, the newest.", org, a.Slug, f.Name, held(f))
}

func forkUpdateOutcome(org string, u api.ForkUpdate, noWait bool) (map[string]any, []string, bool) {
	line := updateLine(org, u)
	if u.Deploy == nil {
		return map[string]any{"org": org, "app": u.App, "updated": false}, []string{line}, false
	}
	d := *u.Deploy
	if noWait {
		return map[string]any{"org": org, "app": u.App, "updated": u.Updated, "deploy_id": d.ID, "status": d.Status, "commit_sha": d.CommitSHA, "environment": d.Environment},
			[]string{line, "Follow its deploy with: whisk deploys info " + d.ID}, false
	}
	return map[string]any{"updated": u.Updated, "fork": u.App.Fork}, []string{line}, true
}

func addedLines(org, product string, a api.App) []string {
	line := fmt.Sprintf("Added %s to %s as %s", addedName(product, a), org, a.Slug)
	head := []string{line + ".", fmt.Sprintf("It is deploying the newest release now; whisk status --app %s shows when it is live.", a.Slug)}
	return slices.Concat(head, ownCodeLines(org, a), lineIf("https://"+a.Hostname, a.Hostname != ""))
}

func addedName(product string, a api.App) string {
	if a.Fork != nil {
		return a.Fork.Name
	}
	return product
}

func ownCodeLines(org string, a api.App) []string {
	f := a.Fork
	if f == nil {
		return nil
	}
	return []string{
		fmt.Sprintf("Its code is the business's own: whisk clone %s/%s brings it here, and whisk deploy puts a change live.", org, a.Slug),
		fmt.Sprintf("New releases of %s arrive on its branch %s, which only Whisk moves; whisk managed update %s takes one while the code is unchanged, and whisk managed merge brings one into changed code.", f.Name, f.Branch, a.Slug),
	}
}

func productsTable(products []api.ManagedProduct) ([]string, [][]string) {
	kinds := forksOffered(products)
	rows := lo.Map(products, func(p api.ManagedProduct, _ int) []string {
		return slices.Concat([]string{p.Slug, p.Name}, lineIf(kindText(p), kinds), []string{monthText(p.MonthCents), unavailableText(p)})
	})
	return slices.Concat([]string{"PRODUCT", "NAME"}, lineIf("KIND", kinds), []string{"PRICE", "AVAILABLE"}), rows
}

func listedManaged(m api.Managed) api.Managed {
	return api.Managed{Products: listOrEmpty(m.Products), Forks: listOrEmpty(m.Forks)}
}

func listOrEmpty[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

func channelText(a api.App) string {
	if a.Fork == nil {
		return "-"
	}
	return lo.CoalesceOrEmpty(a.Fork.Channel, "-")
}

func managedUpdateCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "update [<app>]",
		Short: "Move a fork's unchanged code to its product's newest release and deploy it",
		Long: `For an app that follows one of Whisk's products as the business's own code (default: the app
this directory is bound to). When its code is a release as Whisk made it, the code moves to the
product's newest release and that deploys. Code the business has changed is never moved: the
command answers FORK_CHANGED, and whisk managed merge in a checkout brings the release in. When the
code already holds the newest release, the command follows the deploy that carries it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}

func managedCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:     "managed",
		Aliases: []string{"products"},
		Short:   "Whisk's apps for the business: add, update, list",
		Args:    cobra.NoArgs,
		RunE:    run,
	}
}

func managedListCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "The products the business may add, with their price, and the copies it has",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func managedAddCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "add <product>",
		Short: "Add a copy of a product as an app of the business's own",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}
