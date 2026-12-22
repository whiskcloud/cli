package whisk

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

func githubCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "github",
		Short: "The app's optional two-way copy on GitHub",
		Long: `An app may keep a two-way copy of its code in a GitHub repository the business owns.
Whisk's repository stays the source: deploys are built from it, and changes made on either side
reach the other. Installing Whisk on GitHub and linking a repository are done by a person,
because a link lets whoever can push to that repository deploy the app.

With no subcommand, whisk github prints the link's status.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func githubStatusCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "The link, whether it works, and each branch's state",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func githubReposCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "repos",
		Short: "GitHub accounts Whisk is installed on and the repositories it reaches",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func githubLinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "link <owner/name>",
		Short: "Link the app to a GitHub repository (a person, signed in)",
		Long: `Links the app to a repository an installation of Whisk reaches. The repository must be
empty or hold this app's history. Only a person signed in as themselves can link, because a
link lets whoever can push to the repository deploy the app; an agent gets NEEDS_HUMAN with the
page where a person does it.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func githubSyncCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Compare the app with its GitHub copy now",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func githubUnlinkCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "unlink",
		Short: "Stop copying the app to GitHub",
		Args:  cobra.NoArgs,
		RunE:  run,
	}
}

func githubInstallCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Print the page where a person installs Whisk on their GitHub account",
		Long: `Answers the GitHub page where a person installs Whisk's GitHub App and chooses which
repositories it may reach. GitHub then returns them to the app's settings, or the org's when the
directory is not bound to an app. Only a person signed in as themselves can install; an agent
gets NEEDS_HUMAN with the page where a person does it.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func githubStatusText(l api.GitHubLink) string {
	if l.Status == "broken" {
		if l.Problem == "" {
			return "broken"
		}
		return "broken: " + l.Problem
	}
	return "copying both ways"
}

func githubBranchText(state string) string {
	switch state {
	case "in_sync":
		return "in step"
	case "waiting":
		return "catching up"
	case "refused":
		return "refused"
	}
	return orDash(state)
}

var (
	reGitHubOwner = regexp.MustCompile(`^[A-Za-z0-9-]{1,39}$`)
	reGitHubName  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
)

func normalizeRepo(v string) (string, bool) {
	trimmed := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(v), "/"), ".git")
	r := lo.Reduce([]string{"https://github.com/", "http://github.com/", "git@github.com:", "github.com/"}, func(rest, prefix string, _ int) string {
		return strings.TrimPrefix(rest, prefix)
	}, trimmed)
	owner, name, ok := strings.Cut(r, "/")
	if !ok || !reGitHubOwner.MatchString(owner) || !reGitHubName.MatchString(name) || name == "." || name == ".." {
		return "", false
	}
	return owner + "/" + name, true
}

func isNotFound(err error) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Code == "NOT_FOUND"
}

func githubUnlinked(org, app, settings string) (map[string]any, string) {
	return map[string]any{"org": org, "app": app, "linked": false, "settings_url": settings},
		fmt.Sprintf("%s is not linked to GitHub. Its code lives only in Whisk.\n", app) +
			fmt.Sprintf("A person links it under GitHub at %s, or runs whisk github link owner/name while signed in as themselves.\n", settings)
}

func renderGitHubLink(loc *time.Location, app string, l api.GitHubLink) tabledText {
	head := fmt.Sprintf("%s is copied to GitHub at %s (%s).\n", app, l.Repo, l.HTMLURL) +
		fmt.Sprintf("Status: %s\n", githubStatusText(l)) +
		fmt.Sprintf("Last in step: %s\n", inZone(loc, l.SyncedAt)) +
		lo.Ternary(l.Status == "broken", "Nothing is copied while the link is broken. A person mends it by linking the repository again.\n", "")
	if len(l.Branches) == 0 {
		return tabledText{Before: head + "No branches have been compared yet.\n"}
	}
	refused := lo.ContainsBy(l.Branches, func(b apitypes.GitHubBranch) bool { return b.State == "refused" })
	return tabledText{
		Before: head,
		Header: []string{"BRANCH", "WHISK", "GITHUB", "STATE"},
		Rows: lo.Map(l.Branches, func(b apitypes.GitHubBranch, _ int) []string {
			return []string{b.Name, orDash(short(b.Whisk)), orDash(short(b.GitHub)), githubBranchText(string(b.State))}
		}),
		After: lo.Ternary(refused, "A refused commit was not taken into Whisk; its commit status on GitHub says why. The next commit on that branch is tried.\n", ""),
	}
}

func renderGitHubLinked(loc *time.Location, app string, l api.GitHubLink) tabledText {
	v := renderGitHubLink(loc, app, l)
	return tabledText{Before: fmt.Sprintf("Linked %s to %s. The first copy is under way; whisk github shows how it is going.\n", app, l.Repo) + v.Before,
		Header: v.Header, Rows: v.Rows, After: v.After}
}

func renderGitHubOverview(org string, ov api.GitHubOverview) []tabledText {
	if !ov.SetUp {
		return []tabledText{{Before: "Copying to GitHub is not available on this platform yet.\n"}}
	}
	if len(ov.Installations) == 0 {
		return []tabledText{{Before: fmt.Sprintf("Whisk is not installed on any GitHub account for %s. A person runs whisk github install, or installs it from the org's settings in the dashboard.\n", org)}}
	}
	return lo.Map(ov.Installations, func(in apitypes.GitHubInstallation, i int) tabledText {
		head := lo.Ternary(i > 0, "\n", "") + fmt.Sprintf("GitHub account %s (%s)\n", in.Account, strings.ToLower(orDash(in.AccountType))) +
			lo.Ternary(in.Problem != "", fmt.Sprintf("Problem: %s\n", in.Problem), "")
		settings := lo.Ternary(in.SettingsURL != "", fmt.Sprintf("Choose which repositories Whisk reaches at %s\n", in.SettingsURL), "")
		if len(in.Repositories) == 0 {
			return tabledText{Before: head + "Whisk reaches no repositories on this account yet.\n" + settings}
		}
		return tabledText{Before: head, Header: []string{"REPOSITORY", "VISIBILITY", "LINKED TO"},
			Rows: lo.Map(in.Repositories, func(r apitypes.GitHubRepo, _ int) []string {
				return []string{r.FullName, lo.Ternary(r.Private, "private", "public"), orDash(r.LinkedApp)}
			}), After: settings}
	})
}

func opensBrowser(noBrowser, isTerminal bool) bool { return !noBrowser && isTerminal }
