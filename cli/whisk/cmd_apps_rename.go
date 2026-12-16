package whisk

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/scaffold"
)

const manifestPath = "whisk.yaml"

var manifestName = regexp.MustCompile(`(?m)^name:([ \t]*)("[^"\n]*"|'[^'\n]*'|[^#\n]*?)([ \t]*(?:#[^\n]*)?)$`)

func renameManifest(src []byte, slug, next string) ([]byte, bool) {
	loc := manifestName.FindSubmatchIndex(src)
	if loc == nil {
		return src, false
	}
	value := strings.Trim(string(src[loc[4]:loc[5]]), `"'`)
	if value != slug {
		return src, false
	}
	out := append([]byte{}, src[:loc[4]]...)
	out = append(out, scaffold.ManifestName(next)...)
	return append(out, src[loc[5]:]...), true
}

func renameCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "rename <new-slug>",
		Short: "Change the app's address by giving it a new slug; the old address sends visitors on",
		Args:  cobra.ExactArgs(1),
		RunE:  run,
	}
}

func slugVerdict(raw string) (string, *output.Error) {
	next := strings.ToLower(strings.TrimSpace(raw))
	if err := scaffold.CheckSlug(next); err != nil {
		return next, output.New("INVALID_REQUEST", err.Error(), "Choose 3 to 40 characters of a-z, 0-9 and single hyphens.", nil)
	}
	return next, nil
}

func rebindPlan(b config.Binding, bound bool, org, oldSlug, id, newSlug string) (config.Binding, bool) {
	if !bound || b.Org != org || (b.App != oldSlug && b.App != id) {
		return b, false
	}
	return config.Binding{Org: b.Org, App: newSlug, API: b.API}, true
}

func renameResult(org string, before, after api.App, rebound, named bool) map[string]any {
	return map[string]any{"org": org, "app": after, "from": before.Slug, "old_url": "https://" + before.Hostname,
		"renamed": after.Slug != before.Slug, "binding_updated": rebound, "manifest_updated": named}
}

func renameSummary(org string, before, after api.App, rebound, named bool) []string {
	if after.Slug == before.Slug {
		return []string{fmt.Sprintf("%s/%s already has that name: https://%s", org, after.Slug, after.Hostname)}
	}
	files := lo.Compact([]string{lo.Ternary(rebound, config.BindingPath, ""), lo.Ternary(named, manifestPath, "")})
	return slices.Concat([]string{
		fmt.Sprintf("Renamed %s/%s to %s/%s: https://%s", org, before.Slug, org, after.Slug, after.Hostname),
		fmt.Sprintf("https://%s now sends visitors there, and %s still finds the app until another app takes the name.", before.Hostname, before.Slug),
	}, lo.Ternary(len(files) > 0, []string{fmt.Sprintf("Updated %s here; commit them.", strings.Join(files, " and "))}, nil))
}
