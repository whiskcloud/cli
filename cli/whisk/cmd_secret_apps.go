package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func secretAppsCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "apps NAME",
		Short: "The apps a business secret reaches; an owner or admin adds or removes them in the dashboard",
		Long: `A secret the business shares reaches only the apps on its list. A production deploy of an app
that names it and is not on the list waits for an owner or admin to approve it; a preview starts
without it. This lists the apps and prints where an owner or admin changes the list.`,
		Args: cobra.ExactArgs(1),
		RunE: run,
	}
}

func businessSecret(all []api.Secret, name string) (api.Secret, bool) {
	for _, sec := range all {
		if sec.Name == name && sec.Scope == apitypes.ScopeOrg {
			return sec, true
		}
	}
	return api.Secret{}, false
}

func appSlugs(ids []string, apps []api.App) []string {
	bySlug := lo.SliceToMap(apps, func(a api.App) (string, string) { return a.ID, a.Slug })
	return lo.Map(ids, func(id string, _ int) string {
		if slug, ok := bySlug[id]; ok {
			return slug
		}
		return id
	})
}

func noBusinessSecret(name string) error {
	return output.New("NOT_FOUND", fmt.Sprintf("The business shares no secret named %s.", name),
		"Only a business secret has a list of apps; an app's own secret reaches only that app. Run whisk secrets list --scope org to see the business's.", map[string]any{"name": name})
}

func secretAppsBlocks(name string, slugs []string, url string) []reportBlock {
	return []reportBlock{{Text: secretAppsSentence(name, slugs)}, {Text: "An owner or admin adds or removes apps at " + url}}
}

func secretAppsSentence(name string, slugs []string) string {
	if len(slugs) == 0 {
		return name + " reaches no app yet."
	}
	return name + " reaches " + strings.Join(slugs, ", ") + "."
}
