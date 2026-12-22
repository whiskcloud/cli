//purity:shell

package whisk

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func orgDomainCmd(s *session) *cobra.Command {
	business := orgDomainBusinessCommand()

	show := orgDomainShowCommand(s.showOrgDomain)
	add := orgDomainAddCommand(s.addOrgDomain)
	verify := orgDomainVerifyCommand(s.verifyOrgDomain)
	remove := orgDomainRemoveCommand(s.removeOrgDomain)
	business.AddCommand(show, add, verify, remove)
	return business
}

func (s *session) showOrgDomain(cmd *cobra.Command, args []string) error {
	org, _, d, ok, err := s.currentOrgDomain()
	if err != nil {
		return err
	}
	if !ok {
		return noOrgDomain(org)
	}
	s.printer.Result(map[string]any{"org": org, "domain": d, "records": orgDomainRecords(d)}, func(w io.Writer) { s.printBlocks(w, orgDomainBlocks(d)) })
	return nil
}

func (s *session) addOrgDomain(cmd *cobra.Command, args []string) error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	d, err := api.Send(s.ctx, client, endpoints.AddOrgDomain, apitypes.OrgDomainRequest{Domain: strings.ToLower(strings.TrimSpace(args[0]))}, org)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "domain": d, "records": orgDomainRecords(d)}, func(w io.Writer) { s.printBlocks(w, orgDomainBlocks(d)) })
	return nil
}

func (s *session) verifyOrgDomain(cmd *cobra.Command, args []string) error {
	org, client, d, ok, err := s.currentOrgDomain()
	if err != nil {
		return err
	}
	if !ok {
		return noOrgDomain(org)
	}
	verified, err := api.Call(s.ctx, client, endpoints.VerifyOrgDomain, org, d.ID)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "domain": verified}, func(w io.Writer) { s.printBlocks(w, orgDomainBlocks(verified)) })
	return nil
}

func (s *session) removeOrgDomain(cmd *cobra.Command, args []string) error {
	org, client, d, ok, err := s.currentOrgDomain()
	if err != nil {
		return err
	}
	if !ok {
		return noOrgDomain(org)
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteOrgDomain, org, d.ID); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "domain": d.Domain, "removed": true}, func(w io.Writer) {
		fmt.Fprintf(w, "Removed %s.\n", d.Domain)
	})
	return nil
}

func (s *session) currentOrgDomain() (string, *api.Client, api.OrgDomain, bool, error) {
	org, err := s.org()
	if err != nil {
		return "", nil, api.OrgDomain{}, false, err
	}
	client, _, err := s.client()
	if err != nil {
		return "", nil, api.OrgDomain{}, false, err
	}
	all, err := api.All(s.ctx, client, endpoints.ListOrgDomains, org)
	if err != nil {
		return "", nil, api.OrgDomain{}, false, wrap(err)
	}
	d, ok := firstOrgDomain(all)
	return org, client, d, ok, nil
}
