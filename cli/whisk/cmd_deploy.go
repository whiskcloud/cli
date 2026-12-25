package whisk

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"runtime"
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
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/note"
	"github.com/whisk-run/contract/status"
)

type deployOptions struct {
	Env       string
	Branch    string
	NoWait    bool
	Force     bool
	Commit    bool
	CommitSet bool
	Message   string
	Build     string
}

func deployCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "deploy",
		Short: "Push the repository to Whisk and follow the deploy until it is live",
		Long: `Runs doctor (errors abort; --force skips it), makes sure the directory is a git repository with
everything committed (--commit commits what is not ignored as "whisk deploy"; it is the default for
a directory that is not a repository yet). -m commits it with a note the business reads instead: the
first -m is the title, at most 72 characters, and each further -m one thing that changed, at most
160 characters, such as -m "Invoices can be paid by card" -m "The invoice page has a Pay button".
A note that does not fit is refused with CHANGE_NOTE_INVALID before anything is pushed.
points the remote "whisk" at the app's repository, pushes
with the token as the credential (never written to .git/config), and streams the deploy's phases
until it is live or failed. With --json every event is one JSON line, then one summary object.
In a folder not bound to an app yet, it first creates the app whisk.yaml names and binds the folder.
Not signed in, it builds the app as a private draft instead: a link opens it for seven days, and
the person signs up at claim_url to keep it.

--build <id> deploys that build as it is, with no push and no doctor: any earlier build.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

func deployRunner(opts deployOptions) func(*session, deployOptions) error {
	if opts.Build != "" {
		return runDeployBuild
	}
	return runFirstDeploy
}

func observeLine(findings []doctor.Finding) string {
	missing := lo.FilterMap(findings, func(f doctor.Finding, _ int) (string, bool) {
		what := unsentBy(f.Rule)
		return what, what != ""
	})
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("Not set up: %s. The app does not send them yet; SKILL.md §3 \"Errors and traces\" shows how for this stack.", strings.Join(missing, " and "))
}

func unsentBy(rule string) string {
	switch rule {
	case "W140":
		return "errors"
	case "W141":
		return "traces"
	}
	return ""
}

func staffLine(findings []doctor.Finding) string {
	where := lo.FilterMap(findings, func(f doctor.Finding, _ int) (string, bool) { return f.File, f.Rule == "W180" })
	if len(where) == 0 {
		return ""
	}
	return fmt.Sprintf("Open to signed-in customers: routes named for staff in %s never check who the caller is (W180). whisk doctor says how to close them.", strings.Join(where, ", "))
}

func (s *session) goos() string {
	if s.env.GOOS != "" {
		return s.env.GOOS
	}
	return runtime.GOOS
}

func gitFailed(what string, res gitcmd.Result) error {
	msg := lo.CoalesceOrEmpty(strings.TrimSpace(res.Stderr), strings.TrimSpace(res.Stdout))
	return fmt.Errorf("%s failed (exit %d): %s", what, res.ExitCode, msg)
}

type repoState struct {
	Fresh     bool
	Committed int
	SHA       string
	Branch    string
}

var stagePathspec = []string{"--", ":(top)", ":(top,exclude,glob)**/.whisk/dev/**"}

func splitLocal(paths []string) (commit, local []string) {
	held := lo.Filter(paths, func(p string, _ int) bool { return localOnly(p) })
	rest := lo.Reject(paths, func(p string, _ int) bool { return localOnly(p) })
	return slices.Concat(rest), slices.Concat(held)
}

func localOnly(p string) bool {
	return slices.ContainsFunc(strings.Split(p, " -> "), func(part string) bool {
		return strings.Contains("/"+strings.Trim(strings.TrimSpace(part), `"`), "/.whisk/dev/")
	})
}

func commitMessage(given string) string {
	if strings.TrimSpace(given) != "" {
		return note.Message(note.Read(given))
	}
	return "whisk deploy"
}

func messageRefused(given string) error {
	if strings.TrimSpace(given) == "" {
		return nil
	}
	problems := note.Problems(note.Read(given))
	if len(problems) == 0 {
		return nil
	}
	return output.New(note.Code, strings.Join(problems, " "), note.Fix+` With whisk deploy the first -m is the title and each further -m is one line under it: whisk deploy -m "Invoices can be paid by card" -m "The invoice page has a Pay button".`, map[string]any{"problems": problems})
}

func listPreview(items []string, n int) string {
	if len(items) <= n {
		return strings.Join(items, ", ")
	}
	return strings.Join(items[:n], ", ") + fmt.Sprintf(" and %d more", len(items)-n)
}

type pushPlan struct {
	Src         string
	Dst         string
	Environment string
}

func planPush(envFlag, branchFlag, current string) (pushPlan, error) {
	branch := lo.CoalesceOrEmpty(branchFlag, current)
	if branch != "" && !branchOK(branch) {
		return pushPlan{}, output.New("INVALID_REQUEST", fmt.Sprintf("%q is not a branch name git accepts.", branch), "Pass --branch with a branch that exists (git branch lists them).", map[string]any{"branch": branch})
	}
	mainline := branch == "" || branch == "main" || branch == "master"
	switch lo.CoalesceOrEmpty(envFlag, lo.Ternary(mainline, "production", "preview")) {
	case "production":
		return productionPlan(branch, mainline)
	case "preview":
		return previewPlan(branch, mainline)
	}
	return pushPlan{}, output.New("INVALID_REQUEST", fmt.Sprintf("--env %q is not an environment.", envFlag), "Pass --env production or --env preview.", nil)
}

func productionPlan(branch string, mainline bool) (pushPlan, error) {
	if !mainline {
		return pushPlan{}, output.New("PRODUCTION_NEEDS_MAIN", fmt.Sprintf("Only main goes live; %s is a branch.", branch), fmt.Sprintf("Merge %s into main, then run whisk deploy from main. To show it without putting it live, run whisk deploy from %s for a preview.", branch, branch), map[string]any{"branch": branch})
	}
	return pushPlan{Src: lo.CoalesceOrEmpty(branch, "HEAD"), Dst: "main", Environment: "production"}, nil
}

func previewPlan(branch string, mainline bool) (pushPlan, error) {
	if branch == "" {
		return pushPlan{}, output.New("INVALID_REQUEST", "A preview needs a branch and HEAD is detached.", "Check out a branch or pass --branch <name>.", nil)
	}
	if mainline {
		return pushPlan{}, output.New("INVALID_REQUEST", fmt.Sprintf("A preview cannot be made from %s; that branch is production.", branch), "Pass --branch <name> with a feature branch, or drop --env preview to deploy production.", map[string]any{"branch": branch})
	}
	return pushPlan{Src: branch, Dst: branch, Environment: "preview:" + branch}, nil
}

func branchOK(b string) bool {
	switch {
	case b == "@", strings.HasPrefix(b, "-"), strings.HasPrefix(b, "/"), strings.HasSuffix(b, "/"),
		strings.HasSuffix(b, "."), strings.HasSuffix(b, ".lock"), strings.Contains(b, ".."),
		strings.Contains(b, "@{"), strings.Contains(b, "//"), strings.ContainsAny(b, " ~^:?*[\\"),
		strings.ContainsFunc(b, func(r rune) bool { return r < 0x20 || r == 0x7f }):
		return false
	}
	return !slices.ContainsFunc(strings.Split(b, "/"), func(seg string) bool { return strings.HasPrefix(seg, ".") })
}

func previewNote(environment string) string {
	branch, ok := strings.CutPrefix(environment, "preview:")
	if !ok {
		return ""
	}
	return fmt.Sprintf("This is a preview of branch %s; production is unchanged. To put it live, merge %s into main and run whisk deploy from main.", branch, branch)
}

func bindingVerdict(remoteURL, shownRemote string, remoteOK bool, gitURL, ref string) *output.Error {
	if !remoteOK || !gitcmd.RemoteDisagrees(remoteURL, gitURL) {
		return nil
	}
	return output.New("INVALID_REQUEST",
		fmt.Sprintf("This directory is bound to %s in .whisk/app.json, but its git remote whisk points at %s, which is not that app's repository.", ref, shownRemote),
		fmt.Sprintf("If %s is the app this code belongs to, run whisk use %s to confirm it (that points the remote at it) and deploy again; otherwise run whisk use <org>/<app> with the right app. A .whisk/app.json that came with the repository is not trusted on its own.", ref, ref),
		map[string]any{"reason": "binding_mismatch", "bound": ref, "remote": shownRemote, "git_url": gitURL})
}

func pushFailed(res gitcmd.Result, outcome gitcmd.PushOutcome, summary string, tail []string, details map[string]any, host, goos string, retried bool, took time.Duration) error {
	switch gitcmd.Failure(res.Stderr, outcome) {
	case "tls":
		return tlsUntrusted(host, goos, retried, details)
	case "network":
		return pushUnreachable(lastLine(tail), took, details)
	case "auth":
		return output.New("AUTH_REQUIRED", "The platform refused the token for git push.", "Run whisk login again and approve the code for this app (or the whole org), then retry.", details)
	case "refused":
		return pushRefused(gitcmd.Refusal(res.Stderr), lastLine(tail), details)
	case "rejected":
		return &output.Error{Code: "INVALID_REQUEST", Message: "The platform rejected the push: " + orDash(summary) + ".", Fix: "Read the server's lines in details.git, fix the cause, and run whisk deploy again.", Docs: werrors.DocsBase + "INVALID_REQUEST", Details: details, Exit: output.ExitValidation}
	}
	return fmt.Errorf("git push failed (exit %d): %s", res.ExitCode, lastLine(tail))
}

func pushRefused(said, line string, details map[string]any) *output.Error {
	return &output.Error{Code: "INVALID_REQUEST", Message: endedSentence("The platform refused the push: " + cmp.Or(said, line)), Fix: "Do what the platform's answer says, then run whisk deploy again. Retrying alone will not help.",
		Docs: werrors.DocsBase + "INVALID_REQUEST", Details: details, Exit: output.ExitValidation}
}

func withRequestID(err error, id string) error {
	var e *output.Error
	if id == "" {
		return err
	}
	if !errors.As(err, &e) {
		return fmt.Errorf("%w (request %s)", err, id)
	}
	return &output.Error{Code: e.Code, Message: endedSentence(e.Message) + " Request ID: " + id + ".", Fix: e.Fix, Docs: e.Docs,
		Details: lo.Assign(e.Details, map[string]any{"request_id": id}), Status: e.Status, Exit: e.Exit}
}

func endedSentence(message string) string {
	msg := strings.TrimSpace(message)
	if strings.HasSuffix(msg, ".") {
		return msg
	}
	return msg + "."
}

var pushRetries = []time.Duration{2 * time.Second, 5 * time.Second}

func pushRetry(stderr string, outcome gitcmd.PushOutcome, took time.Duration, attempt int) (time.Duration, bool) {
	if attempt > len(pushRetries) || took >= slowPush || gitcmd.Failure(stderr, outcome) != "network" {
		return 0, false
	}
	return pushRetries[attempt-1], true
}

const slowPush = 2 * time.Minute

func pushUnreachable(line string, took time.Duration, details map[string]any) *output.Error {
	if took < slowPush {
		return output.New("PLATFORM_UNAVAILABLE", "git push could not reach the platform: "+line, "Retry with backoff. Check WHISK_API if you meant another endpoint.", details)
	}
	return output.New("PLATFORM_UNAVAILABLE", "git push lost its connection after "+spanWords(took)+" of uploading: "+line,
		"An upload this long is a large repository on a slow link, and a dropped connection or a platform release ends it part-way. Run whisk deploy again, from a faster connection if you have one, and keep large files such as video out of git (whisk uploads add stores them) so the push is small.",
		lo.Assign(details, map[string]any{"push_seconds": int(took.Seconds())}))
}

func tlsUntrusted(host, goos string, triedSchannel bool, details map[string]any) *output.Error {
	msg, fix := tlsWords(host, goos, triedSchannel)
	return output.New("GIT_TLS_UNTRUSTED", msg, fix, lo.Assign(details, map[string]any{"host": host}))
}

func tlsWords(host, goos string, triedSchannel bool) (string, string) {
	msg := "git does not trust the certificate of " + host + "."
	switch {
	case goos == "windows" && !triedSchannel:
		return msg, "Run git config --global http.sslBackend schannel so git verifies with the Windows certificate store, then run whisk deploy again."
	case goos == "windows":
		return "Neither git's OpenSSL nor the Windows certificate store trusts the certificate of " + host + ".",
			"Something on this machine or network (an HTTPS-inspecting proxy or antivirus) is presenting its own certificate. Add its root certificate to the Windows store or point git's http.sslCAInfo at it, then run whisk deploy again."
	}
	return msg, "Update the system CA certificates. If an HTTPS-inspecting proxy or antivirus is in the path, point git's http.sslCAInfo at a bundle that includes its root certificate, then run whisk deploy again."
}

func hostOf(raw string, u *url.URL, err error) string {
	if err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

func lastLine(lines []string) string {
	if len(lines) == 0 {
		return "no output"
	}
	return lines[len(lines)-1]
}

func hookError(d *werrors.Detail) *output.Error {
	plain := hookAs(d, 0)
	if output.ExitCode(plain) != output.ExitError {
		return plain
	}
	return hookAs(d, output.ExitValidation)
}

func hookAs(d *werrors.Detail, exit int) *output.Error {
	return &output.Error{Code: d.Code, Message: d.Message, Fix: d.Fix, Docs: lo.CoalesceOrEmpty(d.Docs, werrors.DocsBase+d.Code), Details: d.Details, Exit: exit}
}

func latestForCommit(deploys []api.Deploy, sha, environment string) (api.Deploy, bool) {
	return lo.Find(deploys, func(d api.Deploy) bool {
		return d.CommitSHA == sha && (environment == "" || d.Environment == environment)
	})
}

func phaseLine(p api.Phase, at time.Time) (string, bool) {
	if p.Phase == string(status.DeployQueued) {
		return "", false
	}
	return "  " + at.Format("15:04:05") + "  " + p.Phase + detailSuffix(p.Detail), true
}

func detailSuffix(detail string) string {
	if detail == "" {
		return ""
	}
	return "  " + detail
}

func rehearsalLines(loc *time.Location, r *apitypes.Rehearsal) []string {
	if r == nil {
		return nil
	}
	from := lo.Ternary(r.FromRelease > 0, fmt.Sprintf(" from %d", r.FromRelease), "")
	size := lo.Ternary(r.Tables > 0, fmt.Sprintf(", a copy of %d tables and %d rows", r.Tables, r.Rows), "")
	head := fmt.Sprintf("rehearsal %s: release %d", r.Status, r.Release) + from + size
	changes := lo.Map(r.Changes, func(c string, _ int) string { return "  " + c })
	return slices.Concat([]string{head}, changes, rehearsalCopyLines(loc, r))
}

func rehearsalCopyLines(loc *time.Location, r *apitypes.Rehearsal) []string {
	if r.Copy == "" {
		return nil
	}
	return []string{fmt.Sprintf("  read the copy with whisk db query --database %s until %s", r.Copy, when(loc, r.KeptUntil))}
}

func deployWhy(e *werrors.Detail) string {
	if e == nil {
		return ""
	}
	return e.Code
}

func branchSuffix(branch string) string {
	if branch == "" {
		return ""
	}
	return " (" + branch + ")"
}

func dataRollbackNamed(id string) error {
	return &output.Error{Code: "INVALID_REQUEST", Message: "whisk rollback --data goes back to the version before the live one, so it takes no deploy id (" + id + ").",
		Fix: "Run whisk rollback --data alone, or whisk rollback " + id + " without --data.", Docs: werrors.DocsBase + "INVALID_REQUEST", Exit: output.ExitValidation}
}

func dataLines(loc *time.Location, r *api.DataRollback) []string {
	if r == nil {
		return nil
	}
	head := dataHead(r, at(loc, r.PointAt)+", just before deploy "+r.FromDeploy+"'s migration")
	if r.Aside == "" {
		return []string{head}
	}
	until := lo.Ternary(r.KeptUntil != nil, " until "+when(loc, r.KeptUntil), "")
	return []string{head, "  the database it replaced is kept as " + r.Aside + until + ": whisk db query --database " + r.Aside + " reads it"}
}

func dataHead(r *api.DataRollback, point string) string {
	switch r.State {
	case apitypes.DataRollbackWaiting:
		return "data: going back to " + point
	case apitypes.DataRollbackHeld:
		return "data: going back to " + point + "; the app's requests wait meanwhile"
	case apitypes.DataRollbackRestored:
		return "data: as it was at " + point + lo.Ternary(r.Instant, ", from the instant copy taken then", "")
	case apitypes.DataRollbackGivenBack:
		return "data: given back, as the rollback did not go live: the database is the one that was live"
	case apitypes.DataRollbackUnchanged:
		return "data: unchanged, as the rollback ended before it put anything back"
	}
	return "data: " + string(r.State)
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func errorLines(details map[string]any) []string {
	return lo.FilterMap(logValues(details), func(l any, _ int) (string, bool) {
		s, ok := l.(string)
		return s, ok
	})
}

func logValues(details map[string]any) []any {
	if raw, ok := details["log"].([]any); ok {
		return raw
	}
	raw, _ := details["log_tail"].([]any)
	return raw
}

func latestDeployID(recent []api.Deploy) (string, error) {
	if len(recent) == 0 {
		return "", output.New("NOT_FOUND", "This app has no deploys yet, so there is no log to print.", "Deploy it with whisk deploy, then run whisk deploys log.", nil)
	}
	return recent[0].ID, nil
}

func promotionBlock(deployID string, d *werrors.Detail) *output.Error {
	if d == nil || d.Code != "PROMOTED_APP_REQUIRED" {
		return nil
	}
	return &output.Error{
		Exit:    output.ExitNeedsHuman,
		Code:    "NEEDS_HUMAN",
		Message: fmt.Sprintf("Deploy %s is blocked: %s", deployID, d.Message),
		Fix:     d.Fix,
		Docs:    "https://skill.whisk.run/errors/PROMOTED_APP_REQUIRED",
		Details: lo.Assign(map[string]any{"deploy_id": deployID, "blocked_on": d.Code}, d.Details),
	}
}

func blockedSets(ev api.DeployEvent) ([]api.GrantNeeded, []string) {
	grants, unset := blockedDetail(ev.Error)
	return grants, lo.Ternary(len(ev.Unset) > 0, ev.Unset, unset)
}

func needsGrantFetch(grants []api.GrantNeeded) bool {
	return len(grants) == 0
}

func mergedGrants(fromError, fetched []api.GrantNeeded) []api.GrantNeeded {
	return lo.Ternary(len(fromError) == 0, fetched, fromError)
}

func needsAppUnset(grants []api.GrantNeeded, unset []string) bool {
	return len(grants) == 0 && len(unset) == 0
}

func hasDataGrant(grants []api.GrantNeeded) bool {
	return slices.ContainsFunc(grants, func(g api.GrantNeeded) bool { return g.Kind == apitypes.GrantData })
}

func secretsBlock(ev api.DeployEvent, unset []string, secretsPage string) *output.Error {
	page := keysPage(ev.Error, secretsPage, unset)
	base := needsHumanSecrets(unset, secretsPage)
	changed := page != base.Details["url"]
	fix := lo.Ternary(changed, "Ask an owner or admin to open "+page+" and paste the values there. The deploy goes on by itself once they are added.", base.Fix)
	return &output.Error{
		Exit:    base.Exit,
		Code:    base.Code,
		Message: fmt.Sprintf("Deploy %s is blocked until %d secret(s) have a value: %s.", ev.DeployID, len(unset), strings.Join(unset, ", ")),
		Fix:     fix,
		Docs:    base.Docs,
		Details: lo.Assign(base.Details, map[string]any{"url": lo.Ternary(changed, any(page), base.Details["url"]), "deploy_id": ev.DeployID}),
	}
}

func deployBlockVerdict(ev api.DeployEvent, fetched []api.GrantNeeded, appUnset []string, rehearsal *apitypes.Rehearsal, dashboard, org, app string, loc *time.Location) *output.Error {
	fromError, unset := blockedSets(ev)
	grants := mergedGrants(fromError, fetched)
	if len(grants) > 0 {
		return grantsBlock(ev.DeployID, grants, unset, allowPage(dashboard, org, app, ev.DeployID), rehearsal, loc)
	}
	return secretsBlock(ev, lo.Ternary(len(unset) == 0, appUnset, unset), secretsURL(dashboard, org, app))
}

func rehearsedError(e *output.Error, r *apitypes.Rehearsal, loc *time.Location) *output.Error {
	if r == nil {
		return e
	}
	until := lo.Ternary(r.KeptUntil != nil, " until "+whenIn(valueOf(r.KeptUntil), loc), "")
	fix := lo.Ternary(r.Copy != "", e.Fix+" To look first, read the data as the update left it with whisk db query --database "+r.Copy+until+".", e.Fix)
	return &output.Error{Exit: e.Exit, Code: e.Code, Message: e.Message, Fix: fix, Docs: e.Docs, Status: e.Status,
		Details: lo.Assign(e.Details, map[string]any{"rehearsal": r})}
}

func grantsBlock(deployID string, grants []api.GrantNeeded, unset []string, page string, rehearsal *apitypes.Rehearsal, loc *time.Location) *output.Error {
	e := grantsNeededBlock(deployID, grants, slices.Clone(unset), page)
	return lo.Ternary(hasDataGrant(grants), rehearsedError(e, rehearsal, loc), e)
}

func needsSchannel(res gitcmd.Result, goos string) bool {
	return !res.OK() && goos == "windows" && gitcmd.Failure(res.Stderr, gitcmd.PushUnknown) == "tls"
}

func retryWait(res gitcmd.Result, took time.Duration, attempt int) (time.Duration, bool) {
	if res.OK() {
		return 0, false
	}
	outcome, _ := gitcmd.ParsePush(res.Stdout)
	return pushRetry(res.Stderr, outcome, took, attempt)
}

func relayedLines(lines []string) []string {
	return lo.Reject(lines, func(line string, _ int) bool {
		return strings.HasPrefix(line, "deploy ") || strings.HasPrefix(line, "{")
	})
}

func pushSettled(res gitcmd.Result, sb gitcmd.Sideband, outcome gitcmd.PushOutcome, summary string, plan pushPlan) (error, bool) {
	if res.OK() && outcome != gitcmd.PushRejected {
		return nil, true
	}
	if sb.Error != nil {
		return hookError(sb.Error), true
	}
	if outcome == gitcmd.PushRejected && gitcmd.Behind(summary) {
		return pushBehind(behind{Branch: plan.Dst, Src: plan.Src, Reason: "raced", Git: gitcmd.LastLines(res.Stderr, 10)}), true
	}
	return nil, false
}

func credentialRefused(err error, gitURL string) *output.Error {
	return output.New("PLATFORM_UNAVAILABLE", err.Error()+".", "Check WHISK_API points at the Whisk platform you meant, then retry.", map[string]any{"git_url": gitURL})
}

func noRepository(gitURL, org, app string) *output.Error {
	if gitURL != "" {
		return nil
	}
	return output.New("PLATFORM_UNAVAILABLE", fmt.Sprintf("The platform returned no repository URL for %s/%s.", org, app), "The app's repository is not ready yet; retry in a moment. whisk apps info shows git_url once it exists.", nil)
}

func noLocalBranch(branch string) *output.Error {
	return output.New("INVALID_REQUEST", fmt.Sprintf("There is no local branch named %s.", branch), "Pass --branch with a branch that exists (git branch lists them).", map[string]any{"branch": branch})
}

func headPushed(src, branch string) bool { return src == "HEAD" || src == branch }

func queuedDeploy(d api.Deploy, sha string, plan pushPlan, caughtUp map[string]any) (map[string]any, string) {
	note := previewNote(plan.Environment)
	result := lo.Assign(
		map[string]any{"deploy_id": d.ID, "status": d.Status, "commit_sha": sha, "branch": plan.Src, "environment": plan.Environment},
		lo.Ternary(note != "", map[string]any{"note": note}, nil),
		lo.Ternary(caughtUp != nil, map[string]any{"caught_up": caughtUp}, nil),
	)
	text := fmt.Sprintf("Deploy %s queued for %s (%s). Follow it with: whisk deploys info %s\n", d.ID, plan.Environment, short(sha), d.ID)
	return result, text + lo.Ternary(note != "", note+"\n", "")
}

func createdDeploy(d api.Deploy) map[string]any {
	return map[string]any{"deploy_id": d.ID, "status": d.Status, "commit_sha": d.CommitSHA, "environment": d.Environment}
}

func hooksExpected(m manifest.Manifest, err error) bool {
	return err == nil && (len(m.Webhooks) > 0 || m.Inbox != nil)
}

func hookRows(sources []api.Source) []map[string]string {
	return lo.Map(sources, func(src api.Source, _ int) map[string]string {
		return map[string]string{"name": src.Name, "url": src.URL}
	})
}

func eventOf(d api.Deploy, now time.Time) api.DeployEvent {
	return api.DeployEvent{DeployID: d.ID, Status: d.Status, Error: d.Error, Done: true, Phase: lastPhase(d, now)}
}

func lastPhase(d api.Deploy, now time.Time) api.Phase {
	if n := len(d.Phases); n > 0 {
		return d.Phases[n-1]
	}
	return api.Phase{Phase: string(d.Status), At: now}
}

func namedEnvironment(environment string) bool {
	return environment != "" && environment != "production"
}

func liveEvent(ev api.DeployEvent, a api.App, d api.Deploy, envs []api.Environment) api.DeployEvent {
	own, _, found := lo.FindLastIndexOf(envs, func(e api.Environment) bool { return e.Name == d.Environment && e.URL != "" })
	return api.DeployEvent{DeployID: ev.DeployID, Status: ev.Status, Error: ev.Error, Done: ev.Done, Phase: ev.Phase,
		URL: lo.Ternary(found, own.URL, a.URL), Unset: a.UnsetSecrets, StartMS: d.StartMS}
}

func phaseKey(ev api.DeployEvent) string {
	return ev.Phase.Phase + "|" + ev.Phase.At.UTC().Format(time.RFC3339Nano)
}

type following struct {
	last        api.DeployEvent
	unavailable int
	stopped     bool
	err         error
}

func (f following) going() bool { return !f.stopped }

func (f following) seeing(ev api.DeployEvent, got bool) following {
	if !got {
		return f
	}
	return following{last: ev, unavailable: f.unavailable}
}

func (f following) stop(err error) following {
	return following{last: f.last, unavailable: f.unavailable, stopped: true, err: err}
}

func (f following) ending(ev api.DeployEvent) following {
	return following{last: ev, unavailable: f.unavailable, stopped: true}
}

func (f following) dropped(away, got bool, wrapped error) following {
	if !away {
		return f.stop(wrapped)
	}
	count := lo.Ternary(got, 0, f.unavailable) + 1
	next := following{last: f.last, unavailable: count}
	if count >= 5 {
		return next.stop(wrapped)
	}
	return next
}

func renderDeploy(loc *time.Location, p output.Printer, d api.Deploy) string {
	head := fmt.Sprintf("%s  %s  %s\n  commit %s%s  by %s  created %s\n", p.Bold(d.ID), d.Status, d.Environment, short(d.CommitSHA), branchSuffix(d.Branch), orDash(d.TriggeredByLabel), at(loc, d.CreatedAt))
	message := lo.Ternary(d.Message != "", "  "+d.Message+"\n", "")
	phases := lo.Map(d.Phases, func(ph api.Phase, _ int) string {
		return fmt.Sprintf("  %s  %s%s\n", ph.At.In(loc).Format("15:04:05"), ph.Phase, detailSuffix(ph.Detail))
	})
	notes := lo.Map(slices.Concat(rehearsalLines(loc, d.Rehearsal), dataLines(loc, d.Data), holdLines(loc, d.Hold)), func(line string, _ int) string { return "  " + line + "\n" })
	return head + message + strings.Join(phases, "") + strings.Join(notes, "") + deployFault(p, d.Error)
}

func deployFault(p output.Printer, e *werrors.Detail) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("  %s: %s\n    %s\n", p.Bad(e.Code), e.Message, p.Dim("fix: "+e.Fix))
}

func deployRows(loc *time.Location, all []api.Deploy) [][]string {
	return lo.Map(all, func(d api.Deploy, _ int) []string {
		return []string{d.ID, string(d.Status), d.Environment, short(d.CommitSHA), orDash(d.Branch), orDash(clip(d.Message, 50)), orDash(d.TriggeredByLabel), at(loc, d.CreatedAt), deployWhy(d.Error)}
	})
}

func noDeploys(environment string) string {
	if environment != "" {
		return fmt.Sprintf("No deploys to %s yet.\n", environment)
	}
	return "No deploys yet. Run whisk deploy.\n"
}

func appLogLines(e *werrors.Detail) []string {
	if e == nil {
		return []string{}
	}
	return errorLines(e.Details)
}

func appLogBlock(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return fmt.Sprintf("--- the app's last %d line(s) ---\n%s\n", len(lines), strings.Join(lines, "\n"))
}

func blankStart(printed bool, p []byte) bool {
	return len(p) == 0 || (!printed && strings.TrimSpace(string(p)) == "")
}

func logEnd(printed, open bool) string {
	switch {
	case !printed:
		return "No build log is kept for this deploy.\n"
	case open:
		return "\n"
	}
	return ""
}

func traceEnv(trace string) []string {
	if trace == "" {
		return nil
	}
	return gitcmd.TraceEnv(trace)
}

type pushedDeploy struct {
	sha     string
	sb      gitcmd.Sideband
	outcome gitcmd.PushOutcome
	err     error
}

func hookRefusal(kind locateKind, d *werrors.Detail) error {
	if kind != locateHookError {
		return nil
	}
	return hookError(d)
}

func branchSHA(branch string, res gitcmd.Result) (string, error) {
	if !res.OK() {
		return "", noLocalBranch(branch)
	}
	return res.Out(), nil
}

func appNamed(orgFlag, appFlag string) bool { return orgFlag != "" || appFlag != "" }
