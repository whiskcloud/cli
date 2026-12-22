//purity:shell

package whisk

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func domainsCmd(s *session) *cobra.Command {
	domains := domainsCommand()

	list := domainsListCommand(s.listDomains)
	add := domainsAddCommand(s.addDomain)
	verify := domainsVerifyCommand(s.verifyDomain)
	remove := domainsRemoveCommand(s.removeDomain)
	redirect := domainsRedirectSub(s)
	main := domainsMainCmd(s)
	domains.AddCommand(list, add, verify, remove, redirect, main, orgDomainCmd(s))
	return domains
}

func (s *session) listDomains(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListDomains, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domains": all}, func(w io.Writer) { s.printBlocks(w, domainBlocks(all)) })
	return nil
}

func (s *session) addDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	d, err := api.Send(s.ctx, client, endpoints.AddDomain, apitypes.DomainRequest{Hostname: strings.ToLower(strings.TrimSpace(args[0]))}, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domain": d, "records": dnsRecords(d)}, func(w io.Writer) { s.printBlocks(w, dnsBlocks(d)) })
	return nil
}

func (s *session) verifyDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListDomains, org, app)
	if err != nil {
		return wrap(err)
	}
	found, ok := findDomain(all, args[0])
	if !ok {
		return domainNotAdded(org, app, args[0])
	}
	d, err := api.Call(s.ctx, client, endpoints.VerifyDomain, org, app, found.ID)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domain": d}, func(w io.Writer) { s.printBlocks(w, dnsBlocks(d)) })
	return nil
}

func (s *session) removeDomain(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListDomains, org, app)
	if err != nil {
		return wrap(err)
	}
	d, ok := findDomain(all, args[0])
	if !ok {
		return domainNotAttached(org, app, args[0])
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteDomain, org, app, d.ID); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "hostname": d.Hostname, "removed": true}, func(w io.Writer) {
		fmt.Fprintf(w, "Removed %s.\n", d.Hostname)
	})
	return nil
}

func domainsRedirectSub(s *session) *cobra.Command {
	redirect := domainsRedirectCommand(s.redirectDomain)
	redirect.Flags().Bool("off", false, "serve the app on the domain again")
	return redirect
}

func (s *session) redirectDomain(cmd *cobra.Command, args []string) error {
	off, _ := cmd.Flags().GetBool("off")
	to, err := redirectTarget(off, args)
	if err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListDomains, org, app)
	if err != nil {
		return wrap(err)
	}
	found, ok := findDomain(all, args[0])
	if !ok {
		return domainNotAdded(org, app, args[0])
	}
	d, err := api.Send(s.ctx, client, endpoints.SetDomainRedirect, apitypes.DomainRedirectRequest{To: to}, org, app, found.ID)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "domain": d}, func(w io.Writer) {
		s.printBlocks(w, []reportBlock{{Text: redirectText(d)}})
	})
	return nil
}

func domainsMainCmd(s *session) *cobra.Command {
	main := domainsMainCommand(func(cmd *cobra.Command, args []string) error {
		whisk, _ := cmd.Flags().GetBool("whisk")
		change, to, err := mainChange(whisk, args)
		if err != nil {
			return err
		}
		client, org, app, err := s.appClient()
		if err != nil {
			return err
		}
		all, err := s.mainAddresses(client, org, app, change, to)
		if err != nil {
			return wrap(err)
		}
		main, live := mainDomain(all)
		s.printer.Result(map[string]any{"org": org, "app": app, "main": main, "domains": all}, func(w io.Writer) {
			s.printBlocks(w, []reportBlock{{Text: mainText(main, live)}})
		})
		return nil
	})
	main.Flags().Bool("whisk", false, "make the app's Whisk address the main one again")
	return main
}

func envsCmd(s *session) *cobra.Command {
	envs := envsCommand()

	list := envsListCommand(s.listEnvironments)
	del := envsDeleteSub(s)
	start := envsStartSub(s)
	envs.AddCommand(list, start, del)
	return envs
}

func (s *session) listEnvironments(cmd *cobra.Command, args []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	all, err := api.All(s.ctx, client, endpoints.ListEnvironments, org, app)
	if err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "environments": all}, func(w io.Writer) {
		s.printer.Table(w, []string{"ENVIRONMENT", "URL", "STATE", "DEPLOY", "DATABASE", "EXPIRES"}, environmentRows(all, time.Local))
	})
	return nil
}

func envsDeleteSub(s *session) *cobra.Command {
	del := envsDeleteCommand(s.deleteEnvironment)
	del.Flags().Bool("yes", false, "accepted for scripts; the delete never asks")
	_ = del.Flags().MarkHidden("yes")
	return del
}

func (s *session) deleteEnvironment(cmd *cobra.Command, args []string) error {
	name := args[0]
	if err := deletableEnvironment(name); err != nil {
		return err
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	if err := api.Exec(s.ctx, client, endpoints.DeleteEnvironment, org, app, name); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "environment": name, "deleted": true}, func(w io.Writer) {
		fmt.Fprintf(w, "Deleted %s.\n", name)
	})
	return nil
}

func envsStartSub(s *session) *cobra.Command {
	start := envsStartCommand(s.startPreview)
	start.Flags().Bool("no-wait", false, "print the deploy id and exit once the preview is queued")
	return start
}

func (s *session) startPreview(cmd *cobra.Command, args []string) error {
	branch := strings.TrimPrefix(args[0], "preview:")
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	started, err := api.Send(s.ctx, client, endpoints.StartPreview, apitypes.StartPreviewRequest{Branch: branch}, org, app)
	if err != nil {
		return wrap(err)
	}
	d := started.Deploy
	noWait, _ := cmd.Flags().GetBool("no-wait")
	if noWait {
		s.printer.Result(map[string]any{"deploy_id": d.ID, "status": d.Status, "environment": started.Environment.Name, "url": started.Environment.URL}, func(w io.Writer) {
			fmt.Fprintf(w, "Deploy %s queued for %s. It will be at %s. Follow it with: whisk deploys info %s\n", d.ID, started.Environment.Name, started.Environment.URL, d.ID)
		})
		return nil
	}
	return s.waitForDeploy(client, org, app, d)
}

func (s *session) mainAddresses(client *api.Client, org, app string, change bool, to string) ([]api.Domain, error) {
	if change {
		return client.SetMainAddress(s.ctx, org, app, to)
	}
	return api.All(s.ctx, client, endpoints.ListDomains, org, app)
}
