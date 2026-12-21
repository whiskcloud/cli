package whisk

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/doctor"
	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
	werrors "github.com/whisk-run/contract/errors"
	"github.com/whisk-run/contract/status"
)

func liveLabel(note string) string {
	if note != "" {
		return "Preview live:"
	}
	return "Live:"
}

func startedLine(startMS *int64) string {
	if startMS == nil {
		return ""
	}
	return "Started in " + output.Seconds(*startMS)
}

func supersededResult(ev api.DeployEvent, environment string) map[string]any {
	result := map[string]any{"deploy_id": ev.DeployID, "status": ev.Status, "note": "A newer deploy of this environment replaced this one. Follow it with whisk deploys."}
	if environment != "" {
		result["environment"] = environment
	}
	return result
}

func wantsBuildLog(code, buildID string) bool {
	return (code == "BUILD_FAILED" || code == "BUILD_TIMEOUT") && buildID != ""
}

func excerptFrom(code, buildID, buildLog string, details map[string]any) []string {
	if wantsBuildLog(code, buildID) && strings.TrimSpace(buildLog) != "" {
		return gitcmd.LastLines(buildLog, 40)
	}
	lines := errorLines(details)
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return lines
}

func rollbackRefusal(withData bool, args []string) error {
	if withData && len(args) == 1 {
		return dataRollbackNamed(args[0])
	}
	return nil
}

func rollbackRequest(env string, args []string) api.CreateDeployRequest {
	req := api.CreateDeployRequest{Environment: env}
	if len(args) == 1 {
		req.DeployID = args[0]
	}
	return req
}

func rollbackProgress(d api.Deploy, loc *time.Location) string {
	if d.Data != nil {
		return fmt.Sprintf("Rolling back to %s (deploy %s) with the data as it was at %s, just before deploy %s's migration.", short(d.CommitSHA), d.ID, whenIn(d.Data.PointAt, loc), d.Data.FromDeploy)
	}
	return fmt.Sprintf("Rolling back to %s (deploy %s).", short(d.CommitSHA), d.ID)
}

type commitPlan struct {
	Commit  bool
	Message string
	Block   *output.Error
	Notes   []string
}

func planCommit(fresh bool, given string, commitSet, commitFlag bool, dirty []string) commitPlan {
	want := lo.Ternary(commitSet, commitFlag, fresh || strings.TrimSpace(given) != "")
	message := commitMessage(given)
	switch {
	case len(dirty) > 0 && !want:
		return commitPlan{Message: message, Block: output.New("INVALID_REQUEST",
			fmt.Sprintf("%d file(s) have uncommitted changes: %s.", len(dirty), listPreview(dirty, 5)),
			"Commit them, or run whisk deploy -m \"<what changed, for the people who use the app>\" to commit everything not ignored with that message.",
			map[string]any{"uncommitted": dirty})}
	case len(dirty) > 0:
		return commitPlan{Commit: true, Message: message, Notes: []string{fmt.Sprintf("Committed %d file(s) as \"%s\".", len(dirty), message)}}
	case strings.TrimSpace(given) != "":
		return commitPlan{Message: message, Notes: []string{"Nothing to commit, so the deploy shows the last commit's message, not --message."}}
	}
	return commitPlan{Message: message}
}

func localNotes(local []string) []string {
	if len(local) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("Leaving %d file(s) under .whisk/dev/ out of the commit: %s. They are whisk dev's local files (secrets.env holds values); whisk doctor --fix adds .whisk/dev/ to .gitignore, and git rm -r --cached .whisk/dev takes files already committed out of the repository.", len(local), listPreview(local, 5))}
}

func gitCheck(what string, res gitcmd.Result) error {
	if res.OK() {
		return nil
	}
	return gitFailed(what, res)
}

func notARepo(top gitcmd.Result) bool {
	return !top.OK()
}

func commitArgs(identity []string, message string) []string {
	return slices.Concat(identity, []string{"commit", "--quiet", "-m", message})
}

func emailKnown(email gitcmd.Result, err error) bool {
	return err == nil && email.OK() && email.Out() != ""
}

func identityFlags(haveEmail bool) []string {
	return lo.Ternary(haveEmail, []string(nil), []string{"-c", "user.name=whisk", "-c", "user.email=whisk@localhost"})
}

func stageArgs() []string {
	return slices.Concat([]string{"add", "--all"}, stagePathspec)
}

func committedCount(plan commitPlan, dirty []string) int {
	return lo.Ternary(plan.Commit, len(dirty), 0)
}

func headCheck(head gitcmd.Result) error {
	if head.OK() {
		return nil
	}
	return output.New("INVALID_REQUEST", "The repository has no commits and nothing to commit.", "Add the app's files to this directory and run whisk deploy again.", nil)
}

func branchOf(br gitcmd.Result, err error) string {
	return lo.Ternary(err == nil && br.OK(), br.Out(), "")
}

func remoteCommands(exists bool, current, want string) [][]string {
	switch {
	case !exists:
		return [][]string{{"remote", "add", "whisk", want}}
	case current != want:
		return [][]string{{"remote", "set-url", "whisk", want}}
	}
	return nil
}

type doctorGateResult struct {
	Notes []string
	Block *output.Error
}

func unknownKeyIn(f doctor.Finding) (string, bool) {
	_, after, found := strings.Cut(f.Message, ": unknown key ")
	key, _, _ := strings.Cut(after, ";")
	return strings.TrimSpace(key), found && f.Rule == "W002" && f.Level == "error"
}

func unknownKey(f doctor.Finding) bool {
	_, ok := unknownKeyIn(f)
	return ok
}

func unknownKeys(fs []doctor.Finding) []string {
	return lo.FilterMap(fs, func(f doctor.Finding, _ int) (string, bool) { return unknownKeyIn(f) })
}

func gateDoctor(rep doctor.Report) doctorGateResult {
	keys := unknownKeys(rep.Findings)
	if len(keys) > 0 && len(keys) == rep.Errors {
		rest := gateDoctor(doctor.Report{Warnings: rep.Warnings, Findings: lo.Reject(rep.Findings, func(f doctor.Finding, _ int) bool { return unknownKey(f) })})
		newer := fmt.Sprintf("This CLI does not know %s in whisk.yaml, so the platform checks %s instead. Run whisk update to get a CLI that knows every key.", strings.Join(lo.Uniq(keys), ", "), lo.Ternary(len(lo.Uniq(keys)) == 1, "it", "them"))
		return doctorGateResult{Notes: append([]string{newer}, rest.Notes...)}
	}
	if !rep.OK() {
		return doctorGateResult{Block: &output.Error{Code: "DOCTOR_FAILED", Message: fmt.Sprintf("%d error(s) must be fixed before deploying.", rep.Errors), Fix: "Fix each finding (whisk doctor shows them; --fix applies the safe ones), or pass --force to push anyway.", Exit: output.ExitValidation, Details: map[string]any{"errors": rep.Errors, "warnings": rep.Warnings, "findings": nonNil(rep.Findings)}}}
	}
	warned := lo.Ternary(rep.Warnings > 0, fmt.Sprintf("Doctor: %d warning(s); whisk doctor lists them.", rep.Warnings), "")
	return doctorGateResult{Notes: lo.Compact([]string{warned, observeLine(rep.Findings), staffLine(rep.Findings)})}
}

type liveInputs struct {
	Ev          api.DeployEvent
	Environment string
	Page        string
	CaughtUp    map[string]any
	Fork        map[string]any
	Followed    map[string]any
	Hooks       []map[string]string
	Setup       map[string]any
}

type liveView struct {
	Result   map[string]any
	Label    string
	Started  string
	Note     string
	Warnings []api.Warning
	Block    *output.Error
}

func entry(key string, include bool, value any) map[string]any {
	return lo.Ternary(include, map[string]any{key: value}, map[string]any{})
}

func secretsBlockFor(unset []string, page string) *output.Error {
	return lo.Ternary(len(unset) > 0, needsHumanSecrets(unset, page), (*output.Error)(nil))
}

func liveReport(in liveInputs) liveView {
	ev := in.Ev
	unset := nonNilStrings(ev.Unset)
	note := previewNote(in.Environment)
	block := secretsBlockFor(unset, in.Page)
	warnings := lo.Ternary(ev.Warnings == nil, []api.Warning{}, ev.Warnings)
	result := lo.Assign(
		map[string]any{"deploy_id": ev.DeployID, "status": "live", "url": ev.URL, "unset_secrets": unset},
		entry("environment", in.Environment != "", in.Environment),
		entry("start_ms", ev.StartMS != nil, lo.FromPtr(ev.StartMS)),
		entry("caught_up", in.CaughtUp != nil, in.CaughtUp),
		in.Fork,
		in.Followed,
		entry("note", note != "", note),
		entry("needs_human", block != nil, blockBody(block)),
		map[string]any{"warnings": warnings},
		entry("webhooks", len(in.Hooks) > 0, in.Hooks),
		entry("setup", in.Setup != nil, in.Setup),
	)
	return liveView{Result: result, Label: liveLabel(note), Started: startedLine(ev.StartMS), Note: note, Warnings: warnings, Block: block}
}

func blockBody(block *output.Error) any {
	if block == nil {
		return nil
	}
	return block.Body()["error"]
}

func failureError(evDetail, deployDetail *werrors.Detail, id string, st status.Deploy) *output.Error {
	detail := lo.Ternary(evDetail != nil, evDetail, deployDetail)
	if detail == nil {
		return &output.Error{Exit: output.ExitDeploy, Code: "DEPLOY_FAILED",
			Message: fmt.Sprintf("Deploy %s ended with status %s and no error was recorded.", id, st),
			Fix:     "Run whisk deploys info " + id + " for the phases, fix the cause, and run whisk deploy again.",
			Details: map[string]any{"deploy_id": id, "status": st}}
	}
	return &output.Error{Exit: lo.Ternary(api.Platform(detail), output.ExitUnavailable, output.ExitDeploy),
		Code: detail.Code, Message: detail.Message, Fix: detail.Fix, Docs: detail.Docs,
		Details: lo.Assign(detail.Details, map[string]any{"deploy_id": id, "status": st})}
}

func failureReport(e *output.Error, data *apitypes.DataRollback, dataText []string, hold *apitypes.UpdateHold, holdText, excerpt []string, json bool) (*output.Error, []string) {
	text := slices.Concat(
		lo.Ternary(!json, dataText, nil),
		lo.Ternary(!json, holdText, nil),
		lo.Ternary(len(excerpt) > 0 && !json, slices.Concat([]string{fmt.Sprintf("--- last %d line(s) of the log ---", len(excerpt))}, excerpt, []string{"---"}), nil))
	details := lo.Assign(e.Details, entry("data", data != nil, data), entry("hold", hold != nil, hold), entry("log", len(excerpt) > 0, excerpt))
	return &output.Error{Code: e.Code, Message: e.Message, Fix: e.Fix, Docs: e.Docs, Status: e.Status, Exit: e.Exit, Details: details}, text
}

func rollbackCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "rollback [<deploy-id>]",
		Short: "Make an earlier deploy live again (default: the previous live one)",
		Long: `Makes an earlier deploy live again: the one named, or the one before the live version.

--data rolls production back to the version before the live one with the database as it was
just before the live version's migration, for a migration that went wrong after it went live.
The app's requests wait while the two databases change places and that version starts, and the
database it replaces is kept: the summary names it, and whisk db query --database <name> reads
it. A rollback that does not go live puts that database back and the live version runs on as
before.`,
		Args: cobra.MaximumNArgs(1),
		RunE: run,
	}
}
