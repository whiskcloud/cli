//purity:shell

package whisk

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
)

func (s *session) githubStatus() error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	link, err := api.Call(s.ctx, client, endpoints.GithubLink, org, app)
	missing := isNotFound(err)
	if missing {
		result, text := githubUnlinked(org, app, appPage(s.dashboard(), org, app, "/settings"))
		s.printer.Result(result, func(w io.Writer) { _, _ = io.WriteString(w, text) })
		return nil
	}
	if err != nil {
		return wrap(err)
	}
	view := renderGitHubLink(localZone(), app, link)
	s.printer.Result(map[string]any{"org": org, "app": app, "linked": true, "github": link}, func(w io.Writer) { s.printTabled(w, view) })
	return nil
}

func (s *session) githubRepos() error {
	client, org, err := s.orgClient()
	if err != nil {
		return err
	}
	ov, err := api.Call(s.ctx, client, endpoints.GithubOverview, org)
	if err != nil {
		return wrap(err)
	}
	views := renderGitHubOverview(org, ov)
	s.printer.Result(map[string]any{"org": org, "set_up": ov.SetUp, "installations": ov.Installations}, func(w io.Writer) {
		for _, v := range views {
			s.printTabled(w, v)
		}
	})
	return nil
}

func (s *session) githubLink(arg string) error {
	repo, ok := normalizeRepo(arg)
	if !ok {
		return output.New("INVALID_REQUEST", fmt.Sprintf("%q is not a GitHub repository.", arg),
			"Pass it as owner/name, for example acme/crm. whisk github repos lists the ones Whisk reaches.", map[string]any{"repo": arg})
	}
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	l, err := api.Send(s.ctx, client, endpoints.GithubLinkApp, apitypes.GithubLinkAppRequest{Repo: repo}, org, app)
	if err != nil {
		return wrap(err)
	}
	view := renderGitHubLinked(localZone(), app, l)
	s.printer.Result(map[string]any{"org": org, "app": app, "linked": true, "github": l}, func(w io.Writer) { s.printTabled(w, view) })
	return nil
}

func (s *session) githubSync() error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	if err := client.SyncGitHub(s.ctx, org, app); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "queued": true}, func(w io.Writer) {
		fmt.Fprintln(w, "Queued a sync with GitHub. whisk github shows each branch once it has run.")
	})
	return nil
}

func (s *session) githubUnlink() error {
	client, org, app, err := s.appClient()
	if err != nil {
		return err
	}
	if err := api.Exec(s.ctx, client, endpoints.GithubUnlink, org, app); err != nil {
		return wrap(err)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "unlinked": true}, func(w io.Writer) {
		fmt.Fprintf(w, "Unlinked %s from GitHub. Nothing changed on GitHub or in the app's code: the repository keeps what it has, and Whisk stops copying to it.\n", app)
	})
	return nil
}

func (s *session) githubInstall(noBrowser bool) error {
	org, err := s.org()
	if err != nil {
		return err
	}
	app := s.appIfBound()
	client, _, err := s.client()
	if err != nil {
		return err
	}
	u, err := client.GitHubInstallURL(s.ctx, org, app)
	if err != nil {
		return wrap(err)
	}
	open := opensBrowser(noBrowser, s.env.IsTerminal)
	if open {
		openBrowser(u)
	}
	s.printer.Result(map[string]any{"org": org, "app": app, "install_url": u}, func(w io.Writer) {
		fmt.Fprintln(w, "Open this page to install Whisk on GitHub and choose the repositories it may reach:")
		fmt.Fprintln(w, u)
	})
	return nil
}

func githubCmd(s *session) *cobra.Command {
	statusRun := func(cmd *cobra.Command, args []string) error { return s.githubStatus() }

	github := githubCommand(statusRun)

	status := githubStatusCommand(statusRun)

	repos := githubReposCommand(func(cmd *cobra.Command, args []string) error { return s.githubRepos() })

	link := githubLinkCommand(func(cmd *cobra.Command, args []string) error { return s.githubLink(args[0]) })

	sync := githubSyncCommand(func(cmd *cobra.Command, args []string) error { return s.githubSync() })

	unlink := githubUnlinkCommand(func(cmd *cobra.Command, args []string) error { return s.githubUnlink() })

	install := githubInstallCommand(func(cmd *cobra.Command, args []string) error {
		noBrowser, _ := cmd.Flags().GetBool("no-browser")
		return s.githubInstall(noBrowser)
	})
	github.AddCommand(status, repos, link, sync, unlink, withNoBrowserFlag(install))
	return github
}

func withNoBrowserFlag(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().Bool("no-browser", false, "print the URL only")
	return cmd
}
