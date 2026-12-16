package whisk

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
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
	words := []string{string(a.Status)}
	if f := a.Fork; f != nil {
		words = append(words, "fork")
		if f.Behind > 0 {
			words = append(words, fmt.Sprintf("%d behind", f.Behind))
		}
	}
	if a.PausedAt != nil {
		words = append(words, "paused")
	}
	return strings.Join(words, ", ")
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
	code := "as Whisk made it"
	if f.Changed {
		code = "with changes of its own"
	}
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
	out := []string{
		fmt.Sprintf("follows %s (%s): %s", f.Name, f.Product, forkText(f)),
		fmt.Sprintf("its releases arrive on the branch %s, which only Whisk moves", f.Branch),
	}
	if next := forkNext(a.Slug, f); next != "" {
		out = append(out, next)
	}
	return out
}

func forkRow(a api.App) []string {
	f := a.Fork
	if f == nil {
		return []string{a.Slug, "-", "-", "-", "-", "-", appStatusText(a)}
	}
	release, code := held(f), "as released"
	switch {
	case forkEmpty(f):
		release, code = "-", "-"
	case f.Release == 0:
		release, code = "-", "changed"
	case f.Changed:
		code = "changed"
	}
	return []string{a.Slug, f.Product, release, newest(f), code, orDash(f.Channel), appStatusText(a)}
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
	var out []string
	if slices.ContainsFunc(products, func(p api.ManagedProduct) bool { return p.Kind != api.ProductForks }) {
		out = append(out, "Add one with: whisk managed add <product> --link <role>=<app> [--variant v] [--set NAME=value]")
	}
	if forksOffered(products) {
		out = append(out, "Add one that is your own code with: whisk managed add <product>")
	}
	return out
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
	name := product
	if a.Fork != nil {
		name = a.Fork.Name
	}
	line := fmt.Sprintf("Added %s to %s as %s", name, org, a.Slug)
	out := []string{line + ".", fmt.Sprintf("It is deploying the newest release now; whisk status --app %s shows when it is live.", a.Slug)}
	if f := a.Fork; f != nil {
		out = append(out,
			fmt.Sprintf("Its code is the business's own: whisk clone %s/%s brings it here, and whisk deploy puts a change live.", org, a.Slug),
			fmt.Sprintf("New releases of %s arrive on its branch %s, which only Whisk moves; whisk managed update %s takes one while the code is unchanged, and whisk managed merge brings one into changed code.", f.Name, f.Branch, a.Slug))
	}
	if a.Hostname != "" {
		out = append(out, "https://"+a.Hostname)
	}
	return out
}

func managedUpdateCmd(s *session) *cobra.Command {
	var noWait bool
	update := &cobra.Command{
		Use:   "update [<app>]",
		Short: "Move a fork's unchanged code to its product's newest release and deploy it",
		Long: `For an app that follows one of Whisk's products as the business's own code (default: the app
this directory is bound to). When its code is a release as Whisk made it, the code moves to the
product's newest release and that deploys. Code the business has changed is never moved: the
command answers FORK_CHANGED, and whisk managed merge in a checkout brings the release in. When the
code already holds the newest release, the command follows the deploy that carries it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				s.appFlag = args[0]
			}
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			u, err := api.Call(s.ctx, client, endpoints.UpdateFork, org, app)
			if err != nil {
				return wrap(err)
			}
			return s.forkUpdated(client, org, app, u, noWait)
		},
	}
	update.Flags().BoolVar(&noWait, "no-wait", false, "print the deploy id and exit")
	return update
}

func managedChannelCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "channel <app> <instant|fast|standard>",
		Short: "Choose how a fork takes its product's releases",
		Long: `instant applies every release as soon as Whisk makes it, including one that changes the data
people entered, which only a person chooses, signed in at the dashboard. fast offers every release
as an update for you to apply with whisk managed update. standard offers only the releases Whisk
marks stable, and applies them by itself while the code is a release as Whisk made it.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			s.appFlag = args[0]
			client, org, app, err := s.appClient()
			if err != nil {
				return err
			}
			a, err := api.Send(s.ctx, client, endpoints.SetForkChannel, api.ForkChannelRequest{Channel: args[1]}, org, app)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": a}, func(w io.Writer) {
				channel := "-"
				if a.Fork != nil && a.Fork.Channel != "" {
					channel = a.Fork.Channel
				}
				fmt.Fprintf(w, "%s takes its releases on the %s channel.\n", a.Slug, channel)
			})
			return nil
		},
	}
}

func managedCmd(s *session) *cobra.Command {
	listRun := func(*cobra.Command, []string) error { return s.managedList() }

	managed := &cobra.Command{
		Use:     "managed",
		Aliases: []string{"products"},
		Short:   "Whisk's apps for the business: add, update, list",
		Args:    cobra.NoArgs,
		RunE:    listRun,
	}
	list := &cobra.Command{
		Use:   "list",
		Short: "The products the business may add, with their price, and the copies it has",
		Args:  cobra.NoArgs,
		RunE:  listRun,
	}

	var channel string
	add := &cobra.Command{
		Use:   "add <product>",
		Short: "Add a copy of a product as an app of the business's own",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, org, err := s.orgClient()
			if err != nil {
				return err
			}
			req := api.ManagedAddRequest{Product: args[0], Channel: channel}
			a, err := api.Send(s.ctx, client, endpoints.AddManaged, req, org)
			if err != nil {
				return wrap(err)
			}
			s.printer.Result(map[string]any{"org": org, "app": a}, func(w io.Writer) {
				for _, line := range addedLines(org, args[0], a) {
					fmt.Fprintln(w, line)
				}
			})
			return nil
		},
	}
	add.Flags().StringVar(&channel, "channel", "", "fast or standard (instant is chosen by a person, at the dashboard)")

	managed.AddCommand(list, add, managedUpdateCmd(s), managedChannelCmd(s), managedMergeCmd(s))
	return managed
}

func (s *session) managedList() error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	m, err := api.Call(s.ctx, client, endpoints.ListManaged, org)
	if err != nil {
		return wrap(err)
	}
	if m.Products == nil {
		m.Products = []api.ManagedProduct{}
	}
	if m.Forks == nil {
		m.Forks = []api.App{}
	}
	s.printer.Result(map[string]any{"org": org, "products": m.Products, "forks": m.Forks}, func(w io.Writer) { s.managedTables(w, m) })
	return nil
}

func productsTable(products []api.ManagedProduct) (header []string, rows [][]string) {
	kinds := forksOffered(products)
	header = []string{"PRODUCT", "NAME", "PRICE", "AVAILABLE"}
	if kinds {
		header = slices.Insert(header, 2, "KIND")
	}
	rows = make([][]string, len(products))
	for i, p := range products {
		rows[i] = []string{p.Slug, p.Name, monthText(p.MonthCents), unavailableText(p)}
		if kinds {
			rows[i] = slices.Insert(rows[i], 2, kindText(p))
		}
	}
	return header, rows
}

func (s *session) managedTables(w io.Writer, m api.Managed) {
	if len(m.Products) == 0 {
		fmt.Fprintln(w, "Whisk offers no managed apps to this business yet.")
	} else {
		header, rows := productsTable(m.Products)
		s.printer.Table(w, header, rows)
	}
	fmt.Fprintln(w)
	if len(m.Forks) == 0 {
		fmt.Fprintln(w, "No copies yet.")
	}
	if len(m.Forks) > 0 {
		rows := make([][]string, len(m.Forks))
		for i, a := range m.Forks {
			rows[i] = forkRow(a)
		}
		s.printer.Table(w, []string{"APP", "PRODUCT", "RELEASE", "NEWEST", "CODE", "CHANNEL", "STATUS"}, rows)
	}
	for _, hint := range addHints(m.Products) {
		fmt.Fprintln(w, hint)
	}
}
