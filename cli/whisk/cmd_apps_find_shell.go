//purity:shell

package whisk

import (
	"io"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/endpoints"
)

func appsWithFind(s *session) *cobra.Command {
	apps := appsCmd(s)
	one, _, err := apps.Find([]string{"list"})
	if err != nil {
		return apps
	}
	apps.RemoveCommand(one)
	apps.AddCommand(listEverywhereCmd(s, one), findCmd(s))
	return appsWithDiscard(s, apps)
}

func listEverywhereCmd(s *session, one *cobra.Command) *cobra.Command {
	c := listCommand(func(cmd *cobra.Command, args []string) error {
		all, _ := cmd.Flags().GetBool("all")
		return s.listApps(all, one, args)
	})
	c.Flags().Bool("all", false, "list the apps of every business you belong to")
	return c
}

func (s *session) listApps(all bool, one *cobra.Command, args []string) error {
	_, err := s.org()
	everywhere := listsEverywhere(all, err)
	if !everywhere {
		return one.RunE(one, args)
	}
	businesses, err := s.appsEverywhere()
	if err != nil {
		return err
	}
	rows := everywhereRows(businesses)
	s.printer.Result(map[string]any{"businesses": businesses}, func(w io.Writer) {
		s.printer.Table(w, []string{"BUSINESS", "APP", "STATUS", "URL"}, rows)
	})
	return nil
}

func findCmd(s *session) *cobra.Command {
	return findCommand(func(_ *cobra.Command, args []string) error { return s.findApps(strings.Join(args, " ")) })
}

func (s *session) findApps(name string) error {
	businesses, err := s.appsEverywhere()
	if err != nil {
		return err
	}
	found := foundApps(name, businesses)
	if err := noneFound(name, found, len(businesses)); err != nil {
		return err
	}
	rows := foundRows(found)
	s.printer.Result(map[string]any{"query": name, "matches": found}, func(w io.Writer) {
		s.printer.Table(w, []string{"APP", "URL", "CODE"}, rows)
	})
	return nil
}

func (s *session) appsEverywhere() ([]businessApps, error) {
	client, _, err := s.client()
	if err != nil {
		return nil, err
	}
	me, err := api.Call(s.ctx, client, endpoints.Whoami)
	if err != nil {
		return nil, wrap(err)
	}
	return lo.Map(orgSlugs(me.Orgs), func(org string, _ int) businessApps {
		all, err := api.All(s.ctx, client, endpoints.ListApps, org)
		return businessOf(org, all, wrap(err))
	}), nil
}
