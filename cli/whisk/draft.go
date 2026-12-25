package whisk

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/status"
)

const (
	draftBytes = 10 << 20
	draftTitle = 72
	draftPolls = 40
)

type savedDraft struct{ Key, Commit string }

type draftProblem struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Fix     string         `json:"fix"`
	Docs    string         `json:"docs"`
	Details map[string]any `json:"details"`
}

type draftDeploy struct {
	ID     string        `json:"id"`
	Status status.Deploy `json:"status"`
	Error  *draftProblem `json:"error"`
}

type draftState struct {
	draftDeploy
	URL        string       `json:"url"`
	ClaimURL   string       `json:"claim_url"`
	Key        string       `json:"draft_key"`
	Commit     string       `json:"commit"`
	ExpiresAt  time.Time    `json:"expires_at"`
	BuildsLeft int          `json:"builds_left"`
	Changed    *bool        `json:"changed"`
	Log        string       `json:"log"`
	Deploy     *draftDeploy `json:"deploy"`
}

type draftReply struct {
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Result struct {
		Structured draftState `json:"structuredContent"`
		IsError    bool       `json:"isError"`
	} `json:"result"`
}

type draftFile struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Encoding string `json:"encoding,omitempty"`
}

func deployDrafts(opts deployOptions, orgFlag, appFlag string, bound, found bool, cred config.Credential, failed error) bool {
	signedIn := found && cred.Token != ""
	return failed == nil && !bound && !signedIn && !appNamed(orgFlag, appFlag) && opts.Env == "" && opts.Branch == ""
}

func draftCall(tool string, args map[string]any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}}
}

func draftKeyArgs(key string) map[string]any {
	return lo.Ternary(key != "", map[string]any{"draft_key": key}, map[string]any{})
}

func draftBuildArgs(app, key, message string, files []draftFile) map[string]any {
	title := string(lo.Slice([]rune(strings.TrimSpace(strings.SplitN(message, "\n", 2)[0])), 0, draftTitle))
	return lo.Assign(draftKeyArgs(key), map[string]any{"app": app, "files": files}, lo.Ternary(title != "", map[string]any{"title": title}, map[string]any{}))
}

func draftPaths(tree string) []string {
	return lo.FilterMap(strings.Split(tree, "\x00"), func(line string, _ int) (string, bool) {
		meta, path, ok := strings.Cut(line, "\t")
		return path, ok && strings.HasPrefix(meta, "100")
	})
}

func draftFileOf(path string, content []byte) draftFile {
	if utf8.Valid(content) {
		return draftFile{Path: path, Content: string(content)}
	}
	return draftFile{Path: path, Content: base64.StdEncoding.EncodeToString(content), Encoding: "base64"}
}

func draftFits(files []draftFile) error {
	size := lo.SumBy(files, func(f draftFile) int { return len(f.Content) })
	if size <= draftBytes {
		return nil
	}
	return output.New("INVALID_REQUEST", fmt.Sprintf("The app's files come to %d MB, and a draft built without signing in takes up to %d MB.", size>>20, draftBytes>>20),
		"Leave large files out of the repository, or run whisk login and then whisk deploy, which has no such limit.", nil)
}

func (p draftProblem) refusal() *output.Error {
	return &output.Error{Code: p.Code, Message: p.Message, Fix: p.Fix, Docs: p.Docs, Details: p.Details}
}

func draftAnswered(r draftReply) (draftState, error) {
	state := r.Result.Structured
	if r.Error != nil {
		return state, output.New("PLATFORM_UNAVAILABLE", "Whisk could not build the draft: "+r.Error.Message, "Run whisk update, then whisk deploy again.", nil)
	}
	if r.Result.IsError && state.Error != nil && state.Deploy == nil && state.ID == "" {
		return state, state.Error.refusal()
	}
	return state, nil
}

var draftWords = [][2]string{
	{"Call the tool again with the arguments its description names.", "Correct it and run whisk deploy again."},
	{"with build_draft", "with whisk deploy"},
	{"call deploy_app again", "run whisk deploy again"},
	{"Sign in to Whisk to open it in the business it went to.", "Run whisk login, then whisk deploy again."},
}

func draftFixed(e *output.Error) error {
	fix := lo.Reduce(draftWords, func(said string, w [2]string, _ int) string { return strings.ReplaceAll(said, w[0], w[1]) }, e.Fix)
	return &output.Error{Code: e.Code, Message: e.Message, Fix: fix, Docs: e.Docs, Details: e.Details}
}

func (d draftState) deploy() draftDeploy { return lo.FromPtrOr(d.Deploy, d.draftDeploy) }

func (d draftState) building() bool {
	at := d.deploy()
	return at.Status.Valid() && !at.Status.Finished()
}

func (d draftState) live() bool {
	return d.deploy().Status == status.DeployLive || (d.Changed != nil && !*d.Changed)
}

func (d draftState) onto(next draftState) draftState {
	return draftState{draftDeploy: next.deploy(), URL: lo.CoalesceOrEmpty(next.URL, d.URL), ClaimURL: lo.CoalesceOrEmpty(next.ClaimURL, d.ClaimURL),
		Key: d.Key, Commit: d.Commit, ExpiresAt: lo.CoalesceOrEmpty(next.ExpiresAt, d.ExpiresAt), BuildsLeft: next.BuildsLeft, Log: next.Log}
}

func draftFailure(d draftState) error {
	at := d.deploy()
	why := lo.FromPtr(at.Error)
	return &output.Error{Code: lo.CoalesceOrEmpty(why.Code, "DEPLOY_FAILED"), Message: lo.CoalesceOrEmpty(why.Message, "The draft did not go live."),
		Fix: lo.CoalesceOrEmpty(why.Fix, "Fix the app and run whisk deploy again."), Docs: why.Docs,
		Details: lo.OmitByValues(map[string]any{"deploy_id": at.ID, "status": string(at.Status), "log": d.Log}, []any{""})}
}

func draftOutcome(d draftState) map[string]any {
	return map[string]any{"draft": true, "status": "live", "url": d.URL, "claim_url": d.ClaimURL, "expires_at": d.ExpiresAt, "builds_left": d.BuildsLeft}
}

func draftText(d draftState, loc *time.Location) string {
	return strings.Join([]string{
		"Live at " + d.URL,
		"Private: only this link opens it, in up to 5 browsers.",
		"Runs until " + d.ExpiresAt.In(loc).Format("2 January 2006") + ". Sign up to keep it: " + d.ClaimURL,
	}, "\n")
}

func draftWaiting(d draftState) error {
	return &output.Error{Code: "NEEDS_HUMAN", Message: "This folder's app is a draft that nobody has signed up to keep yet.",
		Fix:  "Ask the person to open " + d.ClaimURL + " and choose the business it goes to, then run whisk deploy again.",
		Docs: "https://skill.whisk.run/errors/NEEDS_HUMAN", Details: map[string]any{"url": d.ClaimURL, "reason": "claim_draft"}}
}

func draftMoved(saved savedDraft, head, org, app string) error {
	if saved.Commit != "" && strings.HasPrefix(head, saved.Commit) {
		return nil
	}
	return output.New("CONFLICT", fmt.Sprintf("%s/%s changed after this folder last deployed it as a draft.", org, app),
		fmt.Sprintf("Run whisk clone %s/%s in another folder, bring this folder's changes into it, and deploy from there.", org, app), map[string]any{"org": org, "app": app})
}

func draftJoinArgs(identity []string, commit string) []string {
	return slices.Concat(identity, []string{"merge", "--quiet", "--strategy=ours", "--allow-unrelated-histories", "-m", "Continue from the draft", commit})
}

func draftSaved(d draftState) map[string]string {
	return lo.OmitByValues(map[string]string{"whisk.draftkey": d.Key, "whisk.draftcommit": d.Commit}, []string{""})
}

func draftPending(d draftState) bool {
	at := d.deploy()
	failedQuietly := at.Status.Finished() && !d.live() && at.Error == nil && d.Deploy != nil
	return d.building() || failedQuietly
}

func draftProgress(d draftState) string {
	return "The draft is " + strings.ReplaceAll(string(d.deploy().Status), "_", " ") + "."
}

func ifSaved(saved savedDraft, fn func() (bool, error)) (bool, error) {
	if saved.Key == "" {
		return false, nil
	}
	return fn()
}

func codeOf(err error) string {
	var out *output.Error
	var said *api.Error
	switch {
	case errors.As(err, &out):
		return out.Code
	case errors.As(err, &said):
		return said.Code
	}
	return ""
}

func draftLost(saved savedDraft, err error) bool {
	var e *output.Error
	return saved.Key != "" && errors.As(err, &e) && e.Code == "DRAFT_GONE" && e.Details["claimed"] != true
}

func draftHolds(waiting draftState, err error) error {
	switch {
	case err == nil:
		return draftWaiting(waiting)
	case codeOf(err) == "NOT_FOUND" || codeOf(err) == "DRAFT_GONE":
		return nil
	}
	return err
}

func draftKept(err error) (bool, error) {
	if codeOf(err) == "NOT_FOUND" {
		return false, nil
	}
	return err == nil, err
}
