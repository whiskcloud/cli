//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func linkCmds(s *session) []*cobra.Command {
	link := &cobra.Command{
		Use:   "link <caller> <target> [why]",
		Short: "Let one of the business's apps call another, with no deploy; why is shown to the person who approves it",
		Args:  cobra.RangeArgs(2, 3),
		RunE:  func(_ *cobra.Command, args []string) error { return s.link(args[0], args[1], linkReason(args)) },
	}
	links := &cobra.Command{
		Use:   "links",
		Short: "List the links between the business's apps",
		Args:  cobra.NoArgs,
		RunE:  func(*cobra.Command, []string) error { return s.listLinks() },
	}
	links.AddCommand(&cobra.Command{
		Use:   "approve <id>",
		Short: "Approve a proposed link, so its calls pass",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return s.approveLink(args[0]) },
	})
	unlink := &cobra.Command{
		Use:   "unlink <id>",
		Short: "Remove a link; its calls are refused at once",
		Args:  cobra.ExactArgs(1),
		RunE:  func(_ *cobra.Command, args []string) error { return s.unlink(args[0]) },
	}
	return []*cobra.Command{link, links, unlink}
}

func (s *session) link(caller, target, reason string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	l, err := api.Send(s.ctx, client, endpoints.PutAppLink, apitypes.PutAppLinkRequest{Caller: caller, Target: target, Reason: reason}, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "link": l}, func(w io.Writer) { fmt.Fprint(w, linkedText(l)) })
	return nil
}

func (s *session) listLinks() error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	out, err := api.Call(s.ctx, client, endpoints.ListAppLinks, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "links": out.Items}, func(w io.Writer) { fmt.Fprint(w, linksText(out.Items)) })
	return nil
}

func (s *session) approveLink(id string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	l, err := api.Call(s.ctx, client, endpoints.ApproveAppLink, org, id)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "link": l}, func(w io.Writer) { fmt.Fprint(w, linkedText(l)) })
	return nil
}

func (s *session) unlink(id string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteAppLink, org, id); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "removed": id}, func(w io.Writer) {
		fmt.Fprintf(w, "Removed link %s; its calls are refused from now on.\n", id)
	})
	return nil
}
