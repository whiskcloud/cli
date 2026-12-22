package whisk

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/apitypes"
)

func heldCheckNeeded(configLoaded bool, cfgProfile, current string) bool {
	return configLoaded && cfgProfile != current
}

func profileMoves(lookupOK, stillHeld bool) bool {
	return lookupOK && !stillHeld
}

func withProfile(cfg config.Config, profile string) config.Config {
	return config.Config{API: cfg.API, Profile: profile, Telemetry: cfg.Telemetry, Dashboard: cfg.Dashboard}
}

func heldCredentials(names []string, lookup func(string) (config.Credential, bool, error)) map[string]config.Credential {
	return lo.SliceToMap(lo.Filter(names, func(name string, _ int) bool {
		_, ok, err := lookup(name)
		return err == nil && ok
	}), func(name string) (string, config.Credential) {
		c, _, _ := lookup(name)
		return name, c
	})
}

func replacedBy(allOrgs bool, current, api string, held map[string]config.Credential) []string {
	if !allOrgs {
		return []string{}
	}
	return lo.Filter(slices.Sorted(maps.Keys(held)), func(name string, _ int) bool {
		return name != current && held[name].Token != "" && sameAPI(held[name].API, api)
	})
}

func pickLoginContext(orgFlag, appFlag string, b config.Binding, bound bool) (org, app string) {
	named := lo.Ternary(bound, cmp.Or(orgFlag, b.Org), orgFlag)
	if named == "" {
		return "", ""
	}
	return named, boundApp(named, appFlag, b, bound)
}

func boundApp(org, appFlag string, b config.Binding, bound bool) string {
	if appFlag == "" && bound && org == b.Org {
		return b.App
	}
	return appFlag
}

func contextRefused(req api.DeviceCodeRequest, err error) bool {
	var ae *api.Error
	if req.Org == "" || !errors.As(err, &ae) || ae.Code != "INVALID_REQUEST" {
		return false
	}
	return strings.Contains(ae.Message, "unknown field")
}

func resumeKey(pending config.Credential, found bool, code string) (string, bool) {
	if !found || pending.PrivateKey == "" || pending.PendingCode != codeHash(code) {
		return "", false
	}
	return pending.PrivateKey, true
}

func loginNeedsHuman(dc api.DeviceCode) *output.Error {
	return &output.Error{Code: "NEEDS_HUMAN",
		Message: fmt.Sprintf("Approve this login: open %s and enter the code %s.", dc.VerificationURL, dc.UserCode),
		Fix:     "Show the human the URL and the code, then run whisk login --resume " + dc.DeviceCode + " once they have approved; it waits for the approval.",
		Docs:    "https://skill.whisk.run/errors/NEEDS_HUMAN",
		Details: map[string]any{"url": dc.VerificationURL, "user_code": dc.UserCode, "device_code": dc.DeviceCode, "expires_in": dc.ExpiresIn,
			"resume": "whisk login --resume " + dc.DeviceCode}}
}

func loginWaits(terminal, noWait, wait bool) bool {
	switch {
	case noWait:
		return false
	case wait:
		return true
	}
	return terminal
}

func resumeDeadline(kept, now time.Time) time.Time {
	if kept.IsZero() {
		return now.Add(10 * time.Minute)
	}
	return kept
}

func codeHash(deviceCode string) string {
	sum := sha256.Sum256([]byte(deviceCode))
	return hex.EncodeToString(sum[:])
}

func agentName(flag string, getenv func(string) string) string {
	if name := strings.TrimSpace(flag); name != "" {
		return name
	}
	if name := strings.TrimSpace(getenv("WHISK_AGENT")); name != "" {
		return name
	}
	if getenv("CLAUDECODE") == "1" {
		return "Claude Code"
	}
	return ""
}

func whoamiResult(me apitypes.Whoami, token apitypes.WhoamiToken, profile, base, source string, bound bool) map[string]any {
	return lo.Assign(
		map[string]any{"user": me.User, "orgs": me.Orgs, "token": token, "profile": profile, "api": base, "token_source": source, "bound_to_this_device": bound},
		lo.Ternary(me.Identity != nil, map[string]any{"identity": me.Identity}, nil),
		notInLoginResult(me.NotInLogin),
	)
}

func notInLoginResult(gaps []apitypes.NotInLogin) map[string]any {
	if len(gaps) == 0 {
		return nil
	}
	return map[string]any{"not_in_login": gaps}
}

func whoamiText(loc *time.Location, me apitypes.Whoami, token apitypes.WhoamiToken, profile, base, source string, bound bool) string {
	orgs := lines(me.Orgs, func(o apitypes.Org) string {
		return fmt.Sprintf("  org %s (%s, %s plan, %s)\n", o.Slug, o.Role, o.Plan, o.Status)
	})
	return fmt.Sprintf("%s (%s)\n", me.User.Email, me.User.Name) + orgs + notInLoginText(me.NotInLogin) + actingText(me) +
		fmt.Sprintf("  token %s scopes %s, expires %s\n", token.Kind, strings.Join(token.Scopes, ","), token.ExpiresAt.In(loc).Format("2006-01-02 15:04")) +
		bindingText(token, bound) + fmt.Sprintf("  profile %s from %s, api %s\n", profile, source, base)
}

func actingText(me apitypes.Whoami) string {
	if me.Identity == nil {
		return ""
	}
	return fmt.Sprintf("  agent identity %s, acting for %s: %s\n", me.Identity.Name, me.User.Email, strings.Join(me.Identity.Categories, ", "))
}

func bindingText(token apitypes.WhoamiToken, bound bool) string {
	if bound {
		return fmt.Sprintf("  bound to this device (%s): every request is signed with its key\n", orDash(token.DeviceName))
	}
	return "  not bound to a device: the token works wherever it is copied\n"
}

func lines[T any](items []T, line func(T) string) string {
	return strings.Join(lo.Map(items, func(item T, _ int) string { return line(item) }), "")
}

func orgsView(me apitypes.Whoami) tabledText {
	rows := lo.Map(me.Orgs, func(o apitypes.Org, _ int) []string {
		return []string{o.Slug, o.Name, string(o.Role), o.Plan, string(o.Status)}
	})
	return tabledText{Header: []string{"ORG", "NAME", "ROLE", "PLAN", "STATUS"}, Rows: rows, After: notInLoginText(me.NotInLogin)}
}

func notInLoginText(gaps []apitypes.NotInLogin) string {
	if len(gaps) == 0 {
		return ""
	}
	return "Not in this login:\n" + lines(gaps, func(g apitypes.NotInLogin) string { return fmt.Sprintf("  %s (%s): %s\n", g.Slug, g.Name, g.Fix) })
}

func usedResult(org, app, apiBase string, verified, repointed bool) (map[string]any, string) {
	moved := lo.Ternary(repointed, fmt.Sprintf("Pointed the git remote whisk at %s/%s's repository.\n", org, app), "")
	text := fmt.Sprintf("Bound this directory to %s/%s in %s.\n", org, app, config.BindingPath) + moved
	return map[string]any{"org": org, "app": app, "api": apiBase, "verified": verified, "file": config.BindingPath, "remote_updated": repointed}, text
}

func valueOf[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func orgsArgs(_ *cobra.Command, args []string) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "list") {
		return nil
	}
	return output.New("INVALID_REQUEST", fmt.Sprintf("whisk orgs lists every org and takes no %q.", strings.Join(args, " ")),
		"Run whisk orgs for the orgs the token can see; to work in one, pass --org <slug> to any command.", nil)
}

func loginCommand(run func(*cobra.Command, []string) error) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Sign in with a device code; the human approves in the browser",
		Long: `Requests a device code and prints the URL and the code for the human to approve.

At a terminal it waits for the approval. Anywhere else (an agent's shell, whisk mcp) it does not
wait: it exits 2 with a NEEDS_HUMAN error carrying url, user_code and device_code, so the agent
can show them to the human; once they have approved, whisk login --resume <device_code> on the
same computer collects the token. --resume waits until the approval arrives or the code
expires (10 minutes); if it is interrupted, run it again. --wait waits even off a terminal, and
--no-wait never waits. While waiting, the URL and code are always on stderr, also with --json.

--agent names the coding agent running the login ("Claude Code", "Codex"), so the approval page,
deploys and the token list say who acted; WHISK_AGENT stands in when it is not given. The person
approving can change the name.

The token is bound to this computer: login makes a key pair, sends the public key with the
code request, and keeps the private key with the token. Every request is signed with it, so a
copied token is useless on its own.

The code request also says what this directory is working on: the app and business from
.whisk/app.json, or --org and --app. The approval page then starts on the narrowest login that
fits: that app, else that business, else the person's only business, else it asks them to pick
one. The person can still choose all their businesses: such a login covers the businesses they
belong to when they approve it, never one they join later. When a login is used in a business
it does not cover, commands answer NEEDS_HUMAN with the link where the person adds it, with no
new login.`,
		Args: cobra.NoArgs,
		RunE: run,
	}
}

type loginOptions struct {
	NoWait, Wait  bool
	Resume, Agent string
}

type loginStart struct {
	Code       api.DeviceCode
	PrivateKey string
	Deadline   time.Time
	Human      *output.Error
}

type pollState struct{ Approved, Collected, Expired bool }

func pollOutcome(tok api.DeviceToken, now, deadline time.Time) pollState {
	approved := tok.Status == "approved"
	return pollState{
		Approved:  approved && tok.Token != "",
		Collected: approved && tok.Token == "",
		Expired:   !approved && now.After(deadline),
	}
}

func loginResult(tok api.DeviceToken, device, profile, storedIn string, signedOut []string) map[string]any {
	allOrgs := tok.Org == nil
	covered := orgSlugs(tok.Orgs)
	base := map[string]any{"user": valueOf(tok.User), "all_orgs": allOrgs, "scopes": tok.Scopes, "expires_at": valueOf(tok.ExpiresAt), "profile": profile, "stored_in": storedIn, "bound": true, "device_name": device, "signed_out": signedOut}
	switch {
	case !allOrgs:
		return lo.Assign(base, map[string]any{"org": valueOf(tok.Org)})
	case len(covered) > 0:
		return lo.Assign(base, map[string]any{"orgs": covered})
	}
	return base
}

func signedInAs(tok api.DeviceToken) string {
	covered := orgSlugs(tok.Orgs)
	switch {
	case tok.Org != nil:
		return "org " + tok.Org.Slug
	case len(covered) > 0:
		return "your businesses " + strings.Join(covered, ", ")
	}
	return "all your orgs"
}

func loginSummary(tok api.DeviceToken, profile, storedIn string, signedOut []string) string {
	others := lo.Ternary(len(signedOut) > 0, fmt.Sprintf("Signed out the other sign-ins on this computer: %s.\n", strings.Join(signedOut, ", ")), "")
	return fmt.Sprintf("Signed in as %s (%s), profile %s, token stored in %s and bound to this computer.\n", valueOf(tok.User).Email, signedInAs(tok), profile, storedIn) + others
}

func previousSignOut(had bool, previous, current string) bool {
	return had && previous != "" && previous != current
}

func tokenCollectedError() *output.Error {
	return output.New("TOKEN_EXPIRED", "The token for this device code was already collected.", "Run whisk login again.", nil)
}

func codeExpiredError() *output.Error {
	return output.New("TOKEN_EXPIRED", "The device code expired before it was approved.", "Run whisk login again for a new code.", nil)
}

func noKeptKeyError(profile string) *output.Error {
	return output.New("INVALID_REQUEST", "This computer holds no key for that device code, so its token could not be used here.",
		"Run whisk login on the computer that will use the token, and whisk login --resume <device_code> on that same computer.", map[string]any{"profile": profile})
}

func withoutContext(req api.DeviceCodeRequest) api.DeviceCodeRequest {
	return api.DeviceCodeRequest{PublicKey: req.PublicKey, Agent: req.Agent, DeviceName: req.DeviceName, OS: req.OS}
}

func keyError(err error) error { return fmt.Errorf("making this computer's key: %v", err) }

func keptKeyError(err error) error { return fmt.Errorf("keeping this computer's key: %v", err) }

func storingError(err error) error { return fmt.Errorf("storing the token: %v", err) }

func tokenSource(stored, envToken string) string {
	if envToken != "" {
		return "WHISK_TOKEN"
	}
	return stored
}

func loginCredential(tok api.DeviceToken, platform, privateKey string) config.Credential {
	org := valueOf(tok.Org)
	return config.Credential{Token: tok.Token, API: platform, Org: org.Slug, OrgID: org.ID, User: valueOf(tok.User).Email, Scopes: tok.Scopes, ExpiresAt: valueOf(tok.ExpiresAt), PrivateKey: privateKey}
}
