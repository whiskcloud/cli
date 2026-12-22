package whisk

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/output"
	rules "github.com/whisk-run/contract/doctor"
)

func doctorCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the repository against the conventions before pushing",
		Long: `Runs every rule from doctor-rules.md locally. When the directory is bound to an app and a token is
available, the platform is asked what only it knows: plan limits and, on plans that include package scanning, a
check of the local lockfiles before they are deployed and the live image's package findings.
Exit 3 when any error remains.
--fix applies the safe fixes and reports what changed.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func doctorTarget(boundOrg, boundApp, orgFlag, appFlag string) (string, string) {
	if orgFlag != "" && appFlag != "" {
		return orgFlag, appFlag
	}
	return boundOrg, boundApp
}

func doctorAsksPlatform(bound bool, orgFlag, appFlag string) bool {
	return bound || (orgFlag != "" && appFlag != "")
}

func doctorResult(rep doctor.Report) map[string]any {
	result := map[string]any{"ok": rep.OK(), "errors": rep.Errors, "warnings": rep.Warnings, "findings": nonNil(rep.Findings), "fixed": nonNilStrings(rep.Fixed), "skipped": nonNilStrings(rep.Skipped)}
	plan := lo.Ternary(rep.Plan != "", map[string]any{"plan": rep.Plan}, map[string]any{})
	others := lo.Ternary(rep.OtherApps != nil, map[string]any{"other_apps": rep.OtherApps}, map[string]any{})
	return lo.Assign(result, plan, others)
}

type doctorVerdict struct {
	Result      map[string]any
	Passed      bool
	PrintReport bool
	Err         *output.Error
}

func doctorOutcome(rep doctor.Report, json bool) doctorVerdict {
	result := doctorResult(rep)
	if rep.OK() {
		return doctorVerdict{Result: result, Passed: true}
	}
	e := output.New("DOCTOR_FAILED", strconv.Itoa(rep.Errors)+" error(s) must be fixed before deploying.",
		"Fix each finding (details.findings, or the list above; the fix says how); whisk doctor --fix applies the safe ones.", result)
	failure := &output.Error{Code: e.Code, Message: e.Message, Fix: e.Fix, Docs: e.Docs, Details: e.Details, Status: e.Status, Exit: output.ExitValidation}
	return doctorVerdict{Result: result, PrintReport: !json, Err: failure}
}

func nonNil(f []doctor.Finding) []doctor.Finding {
	if f == nil {
		return []doctor.Finding{}
	}
	return f
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func reportText(p output.Printer, rep doctor.Report) string {
	fixed := lo.Map(rep.Fixed, func(n string, _ int) string { return p.Good("fixed") + "  " + n })
	findings := lo.Map(rep.Findings, func(f doctor.Finding, _ int) string { return findingText(p, f) })
	skipped := lo.Map(rep.Skipped, func(sk string, _ int) string { return p.Dim(sk) })
	all := slices.Concat(fixed, findings, skipped, otherAppsText(p, rep.OtherApps), []string{reportVerdict(p, rep)})
	return strings.Join(all, "\n") + "\n"
}

func findingText(p output.Printer, f doctor.Finding) string {
	level := lo.Ternary(f.Level == rules.Error, p.Bad("error"), p.Warn("warning"))
	return fmt.Sprintf("%s %s%s\n    %s\n    %s", p.Bold(f.Rule), level, findingPlace(p, f), f.Message, p.Dim("fix: "+f.Fix))
}

func findingPlace(p output.Printer, f doctor.Finding) string {
	if f.File == "" {
		return ""
	}
	line := lo.Ternary(f.Line > 0, ":"+strconv.Itoa(f.Line), "")
	return "  " + p.Dim(f.File+line)
}

func otherAppsText(p output.Printer, o *doctor.OtherApps) []string {
	if o == nil {
		return nil
	}
	return []string{fmt.Sprintf("%s %s\n    %s\n    %s", p.Bold("other apps"), p.Warn("security"), o.Sentence(), p.Dim("fix: "+o.Fix))}
}

func reportVerdict(p output.Printer, rep doctor.Report) string {
	clean := rep.Errors == 0 && rep.Warnings == 0
	switch {
	case clean && rep.OtherApps != nil:
		return p.Good("Doctor found nothing to fix in this app.")
	case clean:
		return p.Good("Doctor found nothing to fix.")
	}
	return fmt.Sprintf("%d error(s), %d warning(s).", rep.Errors, rep.Warnings)
}
