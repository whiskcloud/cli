package whisk

import (
	"fmt"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

func deployCreates(appFlag string, bound bool, loadErr error) bool {
	return appFlag == "" && !bound && loadErr == nil
}

func appTakenError(org, slug string) *output.Error {
	return output.New("CONFLICT", fmt.Sprintf("%s already has an app called %s, and this folder is not bound to it.", org, slug),
		fmt.Sprintf("If this folder is that app's code, run whisk use %s/%s, then whisk deploy. Otherwise change name in whisk.yaml.", org, slug),
		map[string]any{"org": org, "app": slug})
}

func createdLine(app createdApp) string {
	return fmt.Sprintf("Created app %s/%s: https://%s", app.OrgSlug, app.Slug, app.Hostname)
}

func createdText(app createdApp) string {
	return strings.Join(lo.Compact([]string{createdLine(app), publishWarningsText(app.Warnings)}), "\n")
}

func deployBinding(app createdApp, api string) config.Binding {
	return config.Binding{Org: app.OrgSlug, App: app.Slug, API: api}
}
