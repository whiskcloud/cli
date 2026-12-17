package whisk

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
)

func deleteDiscardingCommand(old *cobra.Command, run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   old.Use,
		Short: "Delete apps you created that never had code pushed; ask a person for the rest",
		Long: `Names the apps to delete, as <app> in the current org or <org>/<app>. An app your person
created, by you or another of their agents, that has never had code pushed to it is deleted at
once. For the rest it prints one link where a person signed in confirms them all. Each name is
looked up first, and the link names the apps by ID, so it deletes exactly the apps listed here.
Deleted apps can be restored for 7 days with whisk apps restore <id>.`,
		Args: old.Args,
		RunE: run,
	}
}

type discardTry struct {
	target deleteTarget
	err    error
	code   string
	status int
}

type discardOut struct {
	result map[string]any
	text   string
}

var discardRefusals = []string{"CONFLICT", "FORBIDDEN_ROLE", "AGENT_CATEGORY", "TOKEN_SCOPE", "NOT_FOUND"}

func humanDeleteTargets(e *output.Error) []deleteTarget {
	if e == nil || e.Code != "NEEDS_HUMAN" || e.Details["reason"] != "delete_apps" {
		return []deleteTarget{}
	}
	apps, _ := e.Details["apps"].([]map[string]any)
	return lo.Map(apps, func(a map[string]any, _ int) deleteTarget {
		org, _ := a["org"].(string)
		id, _ := a["id"].(string)
		slug, _ := a["app"].(string)
		name, _ := a["name"].(string)
		return deleteTarget{org: org, id: id, slug: slug, name: name}
	})
}

func discardRefused(t discardTry) bool {
	return t.err != nil && (slices.Contains(discardRefusals, t.code) || t.status == 404 || t.status == 405)
}

func discardFailed(t discardTry) bool {
	return t.err != nil && !discardRefused(t)
}

func targetsOf(tries []discardTry) []deleteTarget {
	return lo.Map(tries, func(t discardTry, _ int) deleteTarget { return t.target })
}

func discardOutcome(asked error, tries []discardTry, dash string) (discardOut, error) {
	if len(tries) == 0 {
		return discardOut{}, asked
	}
	if failed, ok := lo.Find(tries, discardFailed); ok {
		return discardOut{}, failed.err
	}
	gone := targetsOf(lo.Filter(tries, func(t discardTry, _ int) bool { return t.err == nil }))
	left := targetsOf(lo.Filter(tries, func(t discardTry, _ int) bool { return t.err != nil }))
	if len(left) > 0 {
		return discardOut{}, withDiscarded(needsHumanDelete(dash, left), gone)
	}
	return discardOut{result: discardResult(gone), text: discardText(gone)}, nil
}

func discardText(ts []deleteTarget) string {
	return strings.Join(lo.Map(ts, func(t deleteTarget, _ int) string {
		return fmt.Sprintf("Deleted %s/%s. whisk apps restore %s brings it back within 7 days.\n", t.org, t.slug, t.id)
	}), "")
}

func discardResult(ts []deleteTarget) map[string]any {
	return map[string]any{"deleted": lo.Map(ts, func(t deleteTarget, _ int) map[string]any {
		return map[string]any{"org": t.org, "app": t.slug, "id": t.id}
	})}
}

func withDiscarded(e *output.Error, ts []deleteTarget) *output.Error {
	if len(ts) == 0 {
		return e
	}
	return &output.Error{Code: e.Code, Message: e.Message, Fix: e.Fix, Docs: e.Docs, Status: e.Status, Exit: e.Exit,
		Details: lo.Assign(e.Details, discardResult(ts))}
}
