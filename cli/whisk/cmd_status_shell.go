//purity:shell

package whisk

import (
	"fmt"
	"io"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/endpoints"
)

func statusCmd(s *session) *cobra.Command {
	return statusCommand(s.status)
}

func (s *session) currentDeploy(client *api.Client, org, app string, id string, wanted bool) (*api.Deploy, error) {
	if !wanted {
		return nil, nil
	}
	return shownDeploy(api.Call(s.ctx, client, endpoints.GetDeploy, org, app, id))
}

func shownDeploy(d api.Deploy, err error) (*api.Deploy, error) {
	switch idLookupOf(err) {
	case idFound:
		return &d, nil
	case idUnlisted:
		return nil, nil
	case idFailed:
	}
	return nil, wrap(err)
}

func (s *session) includedPackages(client *api.Client, org, app string) api.Packages {
	pk, err := api.Call(s.ctx, client, endpoints.GetPackages, org, app)
	return packagesIfIncluded(pk, err)
}

func (s *session) status(*cobra.Command, []string) error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return wrap(err)
	}
	current, err := s.currentDeploy(client, org, app, a.CurrentDeployID, hasDeployID(a))
	if err != nil {
		return err
	}
	view := statusReport(statusInputs{Org: org, App: a, Current: current, Packages: s.includedPackages(client, org, app), Page: secretsURL(s.dashboard(), org, app), Now: time.Now()},
		s.printer.Bold, s.printer.Bad, time.Local)
	s.printer.Result(view.Result, func(w io.Writer) {
		for _, line := range view.Lines {
			fmt.Fprintln(w, line)
		}
		for _, block := range lo.Compact([]*output.Error{view.Block}) {
			s.printer.Block(w, block)
		}
	})
	return nil
}

func openCmd(s *session) *cobra.Command {
	c := openCommand(func(cmd *cobra.Command, args []string) error {
		noBrowser, _ := cmd.Flags().GetBool("no-browser")
		return s.open(args, noBrowser)
	})
	c.Flags().Bool("no-browser", false, "print the URL only")
	return c
}

func (s *session) appURL(org, app string, wanted bool) (string, error) {
	if !wanted {
		return "", nil
	}
	client, _, err := s.client()
	if err != nil {
		return "", err
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		return "", wrap(err)
	}
	return a.URL, nil
}

func (s *session) open(args []string, noBrowser bool) error {
	plan, refused := openTarget(args)
	if refused != nil {
		return refused
	}
	org, app, err := s.target()
	if err != nil {
		return err
	}
	appURL, err := s.appURL(org, app, plan.App)
	if err != nil {
		return err
	}
	url := openURL(plan, appURL, appPage(s.dashboard(), org, app, plan.Page))
	if !noBrowser && s.env.IsTerminal {
		openBrowser(url)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "target": plan.Target, "url": url}, func(w io.Writer) {
		fmt.Fprintln(w, url)
	})
	return nil
}
