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

	github := &cobra.Command{
		Use:   "github",
		Short: "The app's optional two-way copy on GitHub",
		Long: `An app may keep a two-way copy of its code in a GitHub repository the business owns.
Whisk's repository stays the source: deploys are built from it, and changes made on either side
reach the other. Installing Whisk on GitHub and linking a repository are done by a person,
because a link lets whoever can push to that repository deploy the app.

With no subcommand, whisk github prints the link's status.`,
		Args: cobra.NoArgs,
		RunE: statusRun,
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "The link, whether it works, and each branch's state",
		Args:  cobra.NoArgs,
		RunE:  statusRun,
	}

	repos := &cobra.Command{
		Use:   "repos",
		Short: "GitHub accounts Whisk is installed on and the repositories it reaches",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.githubRepos() },
	}

	link := &cobra.Command{
		Use:   "link <owner/name>",
		Short: "Link the app to a GitHub repository (a person, signed in)",
		Long: `Links the app to a repository an installation of Whisk reaches. The repository must be
empty or hold this app's history. Only a person signed in as themselves can link, because a
link lets whoever can push to the repository deploy the app; an agent gets NEEDS_HUMAN with the
page where a person does it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error { return s.githubLink(args[0]) },
	}

	sync := &cobra.Command{
		Use:   "sync",
		Short: "Compare the app with its GitHub copy now",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.githubSync() },
	}

	unlink := &cobra.Command{
		Use:   "unlink",
		Short: "Stop copying the app to GitHub",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.githubUnlink() },
	}

	install := &cobra.Command{
		Use:   "install",
		Short: "Print the page where a person installs Whisk on their GitHub account",
		Long: `Answers the GitHub page where a person installs Whisk's GitHub App and chooses which
repositories it may reach. GitHub then returns them to the app's settings, or the org's when the
directory is not bound to an app. Only a person signed in as themselves can install; an agent
gets NEEDS_HUMAN with the page where a person does it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			noBrowser, _ := cmd.Flags().GetBool("no-browser")
			return s.githubInstall(noBrowser)
		},
	}
	github.AddCommand(status, repos, link, sync, unlink, withNoBrowserFlag(install))
	return github
}

func withNoBrowserFlag(cmd *cobra.Command) *cobra.Command {
	cmd.Flags().Bool("no-browser", false, "print the URL only")
	return cmd
}
