//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) forkUpdated(client *api.Client, org, app string, u api.ForkUpdate, noWait bool) error {
	result, lines, follow := forkUpdateOutcome(org, u, noWait)
	if follow {
		s.printer.Progress("%s", lines[0])
		s.forkUpdate = result
		return s.waitForDeploy(client, org, app, *u.Deploy)
	}
	s.printer.Result(result, func(w io.Writer) {
		for _, l := range lines {
			fmt.Fprintln(w, l)
		}
	})
	return nil
}

func managedUpdateCmd(s *session) *cobra.Command {
	update := managedUpdateCommand(func(cmd *cobra.Command, args []string) error {
		for _, slug := range args {
			s.appFlag = slug
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		u, err := api.Call(s.ctx, client, endpoints.UpdateFork, org, app)
		if err != nil {
			return wrap(err)
		}
		noWait, _ := cmd.Flags().GetBool("no-wait")
		return s.forkUpdated(client, org, app, u, noWait)
	})
	update.Flags().Bool("no-wait", false, "print the deploy id and exit")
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
				fmt.Fprintf(w, "%s takes its releases on the %s channel.\n", a.Slug, channelText(a))
			})
			return nil
		},
	}
}

func managedCmd(s *session) *cobra.Command {
	listRun := func(*cobra.Command, []string) error { return s.managedList() }

	managed := managedCommand(listRun)
	list := managedListCommand(listRun)

	managed.AddCommand(list, managedAddCmd(s), managedUpdateCmd(s), managedChannelCmd(s), managedMergeCmd(s))
	return managed
}

func managedAddCmd(s *session) *cobra.Command {
	add := managedAddCommand(func(cmd *cobra.Command, args []string) error {
		client, org, err := s.orgClient()
		if err != nil {
			return err
		}
		channel, _ := cmd.Flags().GetString("channel")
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
	})
	add.Flags().String("channel", "", "fast or standard (instant is chosen by a person, at the dashboard)")
	return add
}

func (s *session) managedList() error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	got, err := api.Call(s.ctx, client, endpoints.ListManaged, org)
	if err != nil {
		return wrap(err)
	}
	m := listedManaged(got)
	s.printer.Result(map[string]any{"org": org, "products": m.Products, "forks": m.Forks}, func(w io.Writer) { s.managedTables(w, m) })
	return nil
}

func (s *session) managedTables(w io.Writer, m api.Managed) {
	s.productsOffered(w, m.Products)
	fmt.Fprintln(w)
	s.copiesHeld(w, m.Forks)
	for _, hint := range addHints(m.Products) {
		fmt.Fprintln(w, hint)
	}
}

func (s *session) productsOffered(w io.Writer, products []api.ManagedProduct) {
	if len(products) == 0 {
		fmt.Fprintln(w, "Whisk offers no managed apps to this business yet.")
		return
	}
	header, rows := productsTable(products)
	s.printer.Table(w, header, rows)
}

func (s *session) copiesHeld(w io.Writer, forks []api.App) {
	if len(forks) == 0 {
		fmt.Fprintln(w, "No copies yet.")
		return
	}
	rows := lo.Map(forks, func(a api.App, _ int) []string { return forkRow(a) })
	s.printer.Table(w, []string{"APP", "PRODUCT", "RELEASE", "NEWEST", "CODE", "CHANNEL", "STATUS"}, rows)
}
