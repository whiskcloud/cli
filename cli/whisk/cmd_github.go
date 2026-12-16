package whisk

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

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
	r := strings.TrimSpace(v)
	r = strings.TrimSuffix(strings.TrimSuffix(r, "/"), ".git")
	for _, prefix := range []string{"https://github.com/", "http://github.com/", "git@github.com:", "github.com/"} {
		r = strings.TrimPrefix(r, prefix)
	}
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
