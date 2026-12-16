package whisk

import (
	"reflect"
	"testing"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/contract/apitypes"
)

var githubSynced = time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)

func githubBranches() []apitypes.GitHubBranch {
	return []apitypes.GitHubBranch{
		{Name: "main", Whisk: "abc1234abc", GitHub: "abc1234abc", State: "in_sync"},
		{Name: "feature-x", Whisk: "def5678def", GitHub: "0123456789", State: "waiting"},
		{Name: "spike", Whisk: "def5678def", GitHub: "", State: "refused"},
	}
}

func TestGitHubUnlinked(t *testing.T) {
	result, text := githubUnlinked("acme", "crm", "https://whisk.run/o/acme/apps/crm/settings")
	want := map[string]any{"org": "acme", "app": "crm", "linked": false, "settings_url": "https://whisk.run/o/acme/apps/crm/settings"}
	if !reflect.DeepEqual(result, want) {
		t.Errorf("result = %v", result)
	}
	wantText := "crm is not linked to GitHub. Its code lives only in Whisk.\n" +
		"A person links it under GitHub at https://whisk.run/o/acme/apps/crm/settings, or runs whisk github link owner/name while signed in as themselves.\n"
	if text != wantText {
		t.Errorf("text = %q", text)
	}
}

func TestRenderGitHubLink(t *testing.T) {
	head := "crm is copied to GitHub at acme-co/crm (https://github.com/acme-co/crm).\nStatus: copying both ways\nLast in step: 2026-10-01 09:00\n"
	header := []string{"BRANCH", "WHISK", "GITHUB", "STATE"}
	rows := [][]string{{"main", "abc1234", "abc1234", "in step"}, {"feature-x", "def5678", "0123456", "catching up"}, {"spike", "def5678", "-", "refused"}}
	base := api.GitHubLink{Repo: "acme-co/crm", HTMLURL: "https://github.com/acme-co/crm", Status: "active", SyncedAt: &githubSynced}
	with := func(l api.GitHubLink, f func(*api.GitHubLink)) api.GitHubLink { f(&l); return l }
	cases := []struct {
		name string
		link api.GitHubLink
		want tabledText
	}{
		{"no branches", base, tabledText{Before: head + "No branches have been compared yet.\n"}},
		{"never in step", with(base, func(l *api.GitHubLink) { l.SyncedAt = nil }),
			tabledText{Before: "crm is copied to GitHub at acme-co/crm (https://github.com/acme-co/crm).\nStatus: copying both ways\nLast in step: -\nNo branches have been compared yet.\n"}},
		{"branches with a refused one", with(base, func(l *api.GitHubLink) { l.Branches = githubBranches() }),
			tabledText{Before: head, Header: header, Rows: rows, After: "A refused commit was not taken into Whisk; its commit status on GitHub says why. The next commit on that branch is tried.\n"}},
		{"no refused branch", with(base, func(l *api.GitHubLink) { l.Branches = githubBranches()[:2] }),
			tabledText{Before: head, Header: header, Rows: rows[:2]}},
		{"broken", with(base, func(l *api.GitHubLink) {
			l.Status = "broken"
			l.Problem = "GitHub no longer lets Whisk reach acme-co/crm."
		}),
			tabledText{Before: "crm is copied to GitHub at acme-co/crm (https://github.com/acme-co/crm).\nStatus: broken: GitHub no longer lets Whisk reach acme-co/crm.\nLast in step: 2026-10-01 09:00\n" +
				"Nothing is copied while the link is broken. A person mends it by linking the repository again.\nNo branches have been compared yet.\n"}},
	}
	for _, c := range cases {
		if got := renderGitHubLink(time.UTC, "crm", c.link); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
	linked := renderGitHubLinked(time.UTC, "crm", with(base, func(l *api.GitHubLink) { l.Branches = githubBranches()[:1] }))
	if want := "Linked crm to acme-co/crm. The first copy is under way; whisk github shows how it is going.\n" + head; linked.Before != want || len(linked.Rows) != 1 {
		t.Errorf("linked = %+v", linked)
	}
}

func TestRenderGitHubOverview(t *testing.T) {
	header := []string{"REPOSITORY", "VISIBILITY", "LINKED TO"}
	repos := []apitypes.GitHubRepo{{FullName: "acme-co/crm", Private: true, LinkedApp: "crm"}, {FullName: "acme-co/site"}}
	cases := []struct {
		name string
		ov   api.GitHubOverview
		want []tabledText
	}{
		{"not set up", api.GitHubOverview{}, []tabledText{{Before: "Copying to GitHub is not available on this platform yet.\n"}}},
		{"no installations", api.GitHubOverview{SetUp: true},
			[]tabledText{{Before: "Whisk is not installed on any GitHub account for acme. A person runs whisk github install, or installs it from the org's settings in the dashboard.\n"}}},
		{"installation with repositories", api.GitHubOverview{SetUp: true, Installations: []apitypes.GitHubInstallation{
			{Account: "acme-co", AccountType: "Organization", SettingsURL: "https://github.com/settings/7", Repositories: repos}}},
			[]tabledText{{Before: "GitHub account acme-co (organization)\n", Header: header,
				Rows:  [][]string{{"acme-co/crm", "private", "crm"}, {"acme-co/site", "public", "-"}},
				After: "Choose which repositories Whisk reaches at https://github.com/settings/7\n"}}},
		{"problem and no repositories, then a second account", api.GitHubOverview{SetUp: true, Installations: []apitypes.GitHubInstallation{
			{Account: "ana", Problem: "Whisk's access was suspended."}, {Account: "acme-co", Repositories: repos[1:]}}},
			[]tabledText{{Before: "GitHub account ana (-)\nProblem: Whisk's access was suspended.\nWhisk reaches no repositories on this account yet.\n"},
				{Before: "\nGitHub account acme-co (-)\n", Header: header, Rows: [][]string{{"acme-co/site", "public", "-"}}}}},
	}
	for _, c := range cases {
		if got := renderGitHubOverview("acme", c.ov); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestOpensBrowser(t *testing.T) {
	for _, c := range []struct{ noBrowser, terminal, want bool }{{false, true, true}, {true, true, false}, {false, false, false}, {true, false, false}} {
		if got := opensBrowser(c.noBrowser, c.terminal); got != c.want {
			t.Errorf("%+v: got %v", c, got)
		}
	}
}

func TestGitHubWords(t *testing.T) {
	cases := []struct {
		link api.GitHubLink
		want string
	}{
		{api.GitHubLink{Status: "active"}, "copying both ways"},
		{api.GitHubLink{Status: "broken", Problem: "GitHub no longer lets Whisk reach acme-co/crm."}, "broken: GitHub no longer lets Whisk reach acme-co/crm."},
		{api.GitHubLink{Status: "broken"}, "broken"},
	}
	for _, c := range cases {
		if got := githubStatusText(c.link); got != c.want {
			t.Errorf("githubStatusText(%+v) = %q, want %q", c.link, got, c.want)
		}
	}
	for state, want := range map[string]string{"in_sync": "in step", "waiting": "catching up", "refused": "refused", "": "-"} {
		if got := githubBranchText(state); got != want {
			t.Errorf("githubBranchText(%q) = %q, want %q", state, got, want)
		}
	}
	repos := map[string]string{
		"acme-co/crm":                        "acme-co/crm",
		"https://github.com/acme-co/crm":     "acme-co/crm",
		"https://github.com/acme-co/crm.git": "acme-co/crm",
		"git@github.com:acme-co/crm.git":     "acme-co/crm",
		"github.com/acme-co/crm/":            "acme-co/crm",
		"crm":                                "",
		"acme-co/crm/tree/main":              "",
		"/crm":                               "",
	}
	for in, want := range repos {
		got, ok := normalizeRepo(in)
		if ok != (want != "") || got != want {
			t.Errorf("normalizeRepo(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
