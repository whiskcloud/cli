package whisk

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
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
	plan := map[string]any{}
	if rep.Plan != "" {
		plan = map[string]any{"plan": rep.Plan}
	}
	others := map[string]any{}
	if rep.OtherApps != nil {
		others = map[string]any{"other_apps": rep.OtherApps}
	}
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

func doctorPlatformErr(err error) error {
	var u *api.Unavailable
	if errors.As(err, &u) {
		if e := apiTLSUntrusted(u.Err, runtime.GOOS, os.Getenv); e != nil {
			return fmt.Errorf("%s: %s %s", e.Code, e.Message, e.Fix)
		}
	}
	return err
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

func printReport(p output.Printer, w io.Writer, rep doctor.Report) {
	for _, n := range rep.Fixed {
		fmt.Fprintln(w, p.Good("fixed")+"  "+n)
	}
	for _, f := range rep.Findings {
		level := p.Warn("warning")
		if f.Level == rules.Error {
			level = p.Bad("error")
		}
		where := ""
		if f.File != "" {
			where = f.File
			if f.Line > 0 {
				where += ":" + strconv.Itoa(f.Line)
			}
			where = "  " + p.Dim(where)
		}
		fmt.Fprintf(w, "%s %s%s\n    %s\n    %s\n", p.Bold(f.Rule), level, where, f.Message, p.Dim("fix: "+f.Fix))
	}
	for _, sk := range rep.Skipped {
		fmt.Fprintln(w, p.Dim(sk))
	}
	if o := rep.OtherApps; o != nil {
		fmt.Fprintf(w, "%s %s\n    %s\n    %s\n", p.Bold("other apps"), p.Warn("security"), o.Sentence(), p.Dim("fix: "+o.Fix))
	}
	switch {
	case rep.Errors == 0 && rep.Warnings == 0 && rep.OtherApps != nil:
		fmt.Fprintln(w, p.Good("Doctor found nothing to fix in this app."))
	case rep.Errors == 0 && rep.Warnings == 0:
		fmt.Fprintln(w, p.Good("Doctor found nothing to fix."))
	default:
		fmt.Fprintf(w, "%d error(s), %d warning(s).\n", rep.Errors, rep.Warnings)
	}
}
