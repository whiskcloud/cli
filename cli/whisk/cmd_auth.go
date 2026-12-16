package whisk

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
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
	out := []string{}
	if !allOrgs {
		return out
	}
	for name, c := range held {
		if name != current && c.Token != "" && sameAPI(c.API, api) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *session) signOut(c config.Credential) bool {
	base := c.API
	if base == "" {
		base = s.cfg.API
	}
	client := s.newClient(base, c.Token)
	if key, err := tokensig.ParsePrivate(c.PrivateKey); err == nil && c.PrivateKey != "" {
		client.Key = key
	}
	return api.Exec(s.ctx, client, endpoints.RevokeSelf) == nil
}

func (s *session) loginContext() (org, app string) {
	b, ok, _ := config.LoadBinding(s.env.Dir)
	return pickLoginContext(s.orgFlag, s.appFlag, b, ok)
}

func pickLoginContext(orgFlag, appFlag string, b config.Binding, bound bool) (org, app string) {
	org, app = orgFlag, appFlag
	if bound {
		if org == "" {
			org = b.Org
		}
		if app == "" && org == b.Org {
			app = b.App
		}
	}
	if org == "" {
		app = ""
	}
	return org, app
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

func deviceName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return name
}

func logoutCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Revoke this profile's token and forget it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cred, ok, err := s.store.Get(s.profile)
			if err != nil {
				return err
			}
			if !ok {
				s.printer.Result(map[string]any{"revoked": false, "profile": s.profile}, func(w io.Writer) {
					fmt.Fprintf(w, "No token stored for profile %s.\n", s.profile)
				})
				return nil
			}
			revoked := s.signOut(cred)
			if !revoked {
				s.printer.Progress("The platform could not revoke the token; it is forgotten locally and expires on its own.")
			}
			if err := s.store.Delete(s.profile); err != nil {
				return err
			}
			s.printer.Result(map[string]any{"revoked": revoked, "profile": s.profile}, func(w io.Writer) {
				fmt.Fprintf(w, "Logged out of profile %s.\n", s.profile)
			})
			return nil
		},
	}
}

func whoamiCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the user, orgs, scopes and expiry of the token in use",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, cred, err := s.client()
			if err != nil {
				return err
			}
			me, err := api.Call(s.ctx, client, endpoints.Whoami)
			if err != nil {
				return wrap(err)
			}
			source := s.store.Where()
			if s.env.Getenv("WHISK_TOKEN") != "" {
				source = "WHISK_TOKEN"
			}
			token := valueOf(me.Token)
			bound := token.Bound && client.Key != nil
			out := map[string]any{"user": me.User, "orgs": me.Orgs, "token": token, "profile": s.profile, "api": client.Base, "token_source": source, "bound_to_this_device": bound}
			if me.Identity != nil {
				out["identity"] = me.Identity
			}
			if len(me.NotInLogin) > 0 {
				out["not_in_login"] = me.NotInLogin
			}
			s.printer.Result(out, func(w io.Writer) {
				fmt.Fprintf(w, "%s (%s)\n", me.User.Email, me.User.Name)
				for _, o := range me.Orgs {
					fmt.Fprintf(w, "  org %s (%s, %s plan, %s)\n", o.Slug, o.Role, o.Plan, o.Status)
				}
				printNotInLogin(w, me.NotInLogin)
				if me.Identity != nil {
					fmt.Fprintf(w, "  agent identity %s, acting for %s: %s\n", me.Identity.Name, me.User.Email, strings.Join(me.Identity.Categories, ", "))
				}
				fmt.Fprintf(w, "  token %s scopes %s, expires %s\n", token.Kind, strings.Join(token.Scopes, ","), token.ExpiresAt.Local().Format("2006-01-02 15:04"))
				if bound {
					fmt.Fprintf(w, "  bound to this device (%s): every request is signed with its key\n", orDash(token.DeviceName))
				} else {
					fmt.Fprintf(w, "  not bound to a device: the token works wherever it is copied\n")
				}
				fmt.Fprintf(w, "  profile %s from %s, api %s\n", s.profile, source, client.Base)
				_ = cred
			})
			return nil
		},
	}
}

func orgsCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "orgs",
		Short: "List the orgs the token can see",
		Args:  orgsArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := s.client()
			if err != nil {
				return err
			}
			me, err := api.Call(s.ctx, client, endpoints.Whoami)
			if err != nil {
				return wrap(err)
			}
			out := map[string]any{"orgs": me.Orgs}
			if len(me.NotInLogin) > 0 {
				out["not_in_login"] = me.NotInLogin
			}
			s.printer.Result(out, func(w io.Writer) {
				rows := make([][]string, len(me.Orgs))
				for i, o := range me.Orgs {
					rows[i] = []string{o.Slug, o.Name, string(o.Role), o.Plan, string(o.Status)}
				}
				s.printer.Table(w, []string{"ORG", "NAME", "ROLE", "PLAN", "STATUS"}, rows)
				printNotInLogin(w, me.NotInLogin)
			})
			return nil
		},
	}
}

func printNotInLogin(w io.Writer, gaps []api.NotInLogin) {
	if len(gaps) == 0 {
		return
	}
	fmt.Fprintf(w, "Not in this login:\n")
	for _, g := range gaps {
		fmt.Fprintf(w, "  %s (%s): %s\n", g.Slug, g.Name, g.Fix)
	}
}

func useCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "use <org>/<app>",
		Short: "Bind the current directory to an app (.whisk/app.json)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			org, app, err := config.ParseRef(args[0])
			if err != nil {
				return output.New("INVALID_REQUEST", err.Error(), "Pass <org>/<app>, for example acme/crm.", nil)
			}
			verified, gitURL := false, ""
			if client, _, err := s.client(); err == nil {
				if a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app); err != nil {
					if api.IsCode(err, "NOT_FOUND") {
						return wrap(err)
					}
					s.printer.Progress("Could not confirm the app with the platform (%v); binding anyway.", err)
				} else {
					verified, gitURL = true, a.GitURL
				}
			}
			b := config.Binding{Org: org, App: app, API: s.cfg.API}
			if err := config.SaveBinding(s.env.Dir, b); err != nil {
				return err
			}
			repointed := verified && s.repointRemote(gitURL)
			if verified {
				s.setupGitHelper(gitURL)
			}
			s.printer.Result(map[string]any{"org": org, "app": app, "api": s.cfg.API, "verified": verified, "file": config.BindingPath, "remote_updated": repointed}, func(w io.Writer) {
				fmt.Fprintf(w, "Bound this directory to %s/%s in %s.\n", org, app, config.BindingPath)
				if repointed {
					fmt.Fprintf(w, "Pointed the git remote whisk at %s/%s's repository.\n", org, app)
				}
			})
			return nil
		},
	}
}

func (s *session) repointRemote(gitURL string) bool {
	if gitURL == "" {
		return false
	}
	cur, err := s.git.Run(s.ctx, s.env.Dir, nil, "remote", "get-url", "whisk")
	if err != nil || !cur.OK() || !gitcmd.RemoteDisagrees(cur.Out(), gitURL) {
		return false
	}
	res, err := s.git.Run(s.ctx, s.env.Dir, nil, "remote", "set-url", "whisk", gitURL)
	if err != nil || !res.OK() {
		s.printer.Progress("Could not point the git remote whisk at %s; whisk deploy will refuse until it does (git remote set-url whisk %s).", gitURL, gitURL)
		return false
	}
	return true
}

func (s *session) waiting(format string, args ...any) {
	if s.quiet {
		return
	}
	fmt.Fprintf(s.env.Stderr, format+"\n", args...)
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

func (s *session) pause(d time.Duration) error {
	if s.env.RetryWait != nil {
		s.env.RetryWait(d)
		return nil
	}
	select {
	case <-s.ctx.Done():
		return s.ctx.Err()
	case <-time.After(d):
		return nil
	}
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

func loginSummary(tok api.DeviceToken, profile, storedIn string, signedOut []string) string {
	covered := orgSlugs(tok.Orgs)
	what := "org " + valueOf(tok.Org).Slug
	if tok.Org == nil {
		what = "all your orgs"
	}
	if tok.Org == nil && len(covered) > 0 {
		what = "your businesses " + strings.Join(covered, ", ")
	}
	text := fmt.Sprintf("Signed in as %s (%s), profile %s, token stored in %s and bound to this computer.\n", valueOf(tok.User).Email, what, profile, storedIn)
	if len(signedOut) > 0 {
		text += fmt.Sprintf("Signed out the other sign-ins on this computer: %s.\n", strings.Join(signedOut, ", "))
	}
	return text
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
