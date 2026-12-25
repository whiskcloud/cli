//purity:shell

package whisk

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/output"
)

func loginCmd(s *session) *cobra.Command {
	c := loginCommand(func(cmd *cobra.Command, _ []string) error { return s.login(loginOptionsOf(cmd.Flags())) })
	c.Flags().Bool("no-wait", false, "print the URL and code, exit 2, do not poll (the default off a terminal)")
	c.Flags().Bool("wait", false, "wait for the approval even when not at a terminal")
	c.Flags().String("resume", "", "wait for an existing device code's approval and collect its token")
	c.Flags().String("agent", "", `the coding agent's own name, such as "Claude Code" (else WHISK_AGENT)`)
	return c
}

func loginOptionsOf(flags *pflag.FlagSet) loginOptions {
	text := func(name string) string { v, _ := flags.GetString(name); return v }
	on := func(name string) bool { v, _ := flags.GetBool(name); return v }
	return loginOptions{NoWait: on("no-wait"), Wait: on("wait"), Resume: text("resume"), Agent: text("agent")}
}

func (s *session) login(o loginOptions) error {
	client := s.anonymousClient()
	start, err := s.startLogin(client, o)
	if err != nil {
		return err
	}
	if start.Human != nil {
		return start.Human
	}
	return s.collectLogin(client, start)
}

func (s *session) startLogin(client *api.Client, o loginOptions) (loginStart, error) {
	resuming := o.Resume != ""
	if resuming {
		return s.resumeLogin(o.Resume)
	}
	return s.beginLogin(client, o)
}

func (s *session) resumeLogin(resume string) (loginStart, error) {
	pending, ok, err := s.store.Get(config.PendingProfile(s.profile))
	if err != nil {
		return loginStart{}, err
	}
	key, usable := resumeKey(pending, ok, resume)
	if !usable {
		return loginStart{}, noKeptKeyError(s.profile)
	}
	deadline := resumeDeadline(pending.ExpiresAt, time.Now())
	s.waiting("Waiting for the human to approve this login (the code expires at %s). If this is interrupted, run whisk login --resume %s again.",
		deadline.Local().Format("15:04"), resume)
	return loginStart{Code: api.DeviceCode{DeviceCode: resume, Interval: 2}, PrivateKey: key, Deadline: deadline}, nil
}

func (s *session) requestCode(client *api.Client, req api.DeviceCodeRequest) (api.DeviceCode, error) {
	dc, err := client.RequestDeviceCode(s.ctx, req)
	refused := contextRefused(req, err)
	if refused {
		return client.RequestDeviceCode(s.ctx, withoutContext(req))
	}
	return dc, err
}

func (s *session) beginLogin(client *api.Client, o loginOptions) (loginStart, error) {
	publicKey, privateKey, err := tokensig.NewKey()
	if err != nil {
		return loginStart{}, keyError(err)
	}
	org, app := s.loginContext()
	req := api.DeviceCodeRequest{PublicKey: publicKey, Agent: agentName(o.Agent, s.env.Getenv), DeviceName: deviceName(), OS: runtime.GOOS + "/" + runtime.GOARCH, Org: org, App: app}
	dc, err := s.requestCode(client, req)
	if err != nil {
		return loginStart{}, wrap(err)
	}
	deadline := time.Now().Add(time.Duration(dc.ExpiresIn) * time.Second)
	if err := s.store.Set(config.PendingProfile(s.profile), config.Credential{API: s.cfg.API, PrivateKey: privateKey, PendingCode: codeHash(dc.DeviceCode), ExpiresAt: deadline}); err != nil {
		return loginStart{}, keptKeyError(err)
	}
	openBrowser(dc.VerificationURL)
	waits := loginWaits(s.env.IsTerminal, o.NoWait, o.Wait)
	if !waits {
		return loginStart{Code: dc, PrivateKey: privateKey, Deadline: deadline, Human: loginNeedsHuman(dc)}, nil
	}
	s.waiting("Open %s and enter the code %s. Waiting for approval; if this is interrupted, run whisk login --resume %s.", dc.VerificationURL, dc.UserCode, dc.DeviceCode)
	return loginStart{Code: dc, PrivateKey: privateKey, Deadline: deadline}, nil
}

func (s *session) collectLogin(client *api.Client, start loginStart) error {
	interval := time.Duration(start.Code.Interval) * time.Second
	for {
		tok, err := client.PollDeviceToken(s.ctx, start.Code.DeviceCode)
		if err != nil {
			return wrap(err)
		}
		state := pollOutcome(tok, time.Now(), start.Deadline)
		if state.Collected {
			return tokenCollectedError()
		}
		if state.Approved {
			return s.storeLogin(tok, start.PrivateKey)
		}
		if state.Expired {
			_ = s.store.Delete(config.PendingProfile(s.profile))
			return codeExpiredError()
		}
		if err := s.pause(interval); err != nil {
			return err
		}
	}
}

func (s *session) storeLogin(tok api.DeviceToken, privateKey string) error {
	cred := loginCredential(tok, s.cfg.API, privateKey)
	previous, hadPrevious, _ := s.store.Get(s.profile)
	if err := s.store.Set(s.profile, cred); err != nil {
		return storingError(err)
	}
	_ = s.store.Delete(config.PendingProfile(s.profile))
	s.setupGitHelper(gitURLOf(s.cfg.API))
	signPrevious := previousSignOut(hadPrevious, previous.Token, tok.Token)
	if signPrevious {
		s.signOut(previous)
	}
	signedOut := s.replaceOthers(tok.Org == nil)
	s.printer.Result(loginResult(tok, deviceName(), s.profile, s.store.Where(), signedOut), func(w io.Writer) {
		_, _ = io.WriteString(w, loginSummary(tok, s.profile, s.store.Where(), signedOut))
	})
	return nil
}

func (s *session) replaceOthers(allOrgs bool) []string {
	names, err := s.store.List()
	if err != nil {
		return []string{}
	}
	held := heldCredentials(names, s.store.Get)
	replaced := replacedBy(allOrgs, s.profile, s.cfg.API, held)
	for _, name := range replaced {
		s.signOut(held[name])
		_ = s.store.Delete(name)
	}
	if allOrgs {
		s.moveProfile()
	}
	return replaced
}

func (s *session) moveProfile() {
	cfg, err := config.Load(s.cfgDir)
	if err != nil {
		return
	}
	_, stillHeld, err := s.store.Get(cfg.Profile)
	if profileMoves(cfg.Profile, s.profile, err == nil, stillHeld) {
		_ = config.Save(s.cfgDir, withProfile(cfg, s.profile))
	}
}

func (s *session) signOut(c config.Credential) bool {
	client := s.newClient(cmp.Or(c.API, s.cfg.API), c.Token)
	if key, err := tokensig.ParsePrivate(c.PrivateKey); err == nil {
		held := c.PrivateKey != ""
		if held {
			client.Key = key
		}
	}
	return api.Exec(s.ctx, client, endpoints.RevokeSelf) == nil
}

func (s *session) loginContext() (org, app string) {
	b, ok, _ := config.LoadBinding(s.env.Dir)
	return pickLoginContext(s.orgFlag, s.appFlag, b, ok)
}

func deviceName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return name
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

func (s *session) waiting(format string, args ...any) {
	if s.quiet {
		return
	}
	fmt.Fprintf(s.env.Stderr, format+"\n", args...)
}

func logoutCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Revoke this profile's token and forget it",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.logout() },
	}
}

func (s *session) logout() error {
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
}

func whoamiCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the user, orgs, scopes and expiry of the token in use",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, args []string) error { return s.whoami() },
	}
}

func (s *session) whoami() error {
	client, _, err := s.client()
	if err != nil {
		return err
	}
	me, err := api.Call(s.ctx, client, endpoints.Whoami)
	if err != nil {
		return wrap(err)
	}
	source := tokenSource(s.store.Where(), s.env.Getenv("WHISK_TOKEN"))
	token := valueOf(me.Token)
	bound := token.Bound && client.Key != nil
	s.printer.Result(whoamiResult(me, token, s.profile, client.Base, source, bound), func(w io.Writer) {
		_, _ = io.WriteString(w, whoamiText(localZone(), me, token, s.profile, client.Base, source, bound))
	})
	return nil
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
			s.printer.Result(lo.Assign(map[string]any{"orgs": me.Orgs}, notInLoginResult(me.NotInLogin)), func(w io.Writer) {
				s.printTabled(w, orgsView(me))
			})
			return nil
		},
	}
}

func useCmd(s *session) *cobra.Command {
	return &cobra.Command{
		Use:   "use <org>/<app>",
		Short: "Bind the current directory to an app (.whisk/app.json)",
		Args:  cobra.ExactArgs(1),
		RunE:  func(cmd *cobra.Command, args []string) error { return s.use(args[0]) },
	}
}

func (s *session) confirmApp(org, app string) (bool, string, error) {
	client, _, err := s.client()
	if err != nil {
		return false, "", nil
	}
	a, err := api.Call(s.ctx, client, endpoints.GetApp, org, app)
	if err != nil {
		missing := api.IsCode(err, "NOT_FOUND")
		if missing {
			return false, "", wrap(err)
		}
		s.printer.Progress("Could not confirm the app with the platform (%v); binding anyway.", err)
		return false, "", nil
	}
	return true, a.GitURL, nil
}

func (s *session) use(ref string) error {
	org, app, err := config.ParseRef(ref)
	if err != nil {
		return output.New("INVALID_REQUEST", err.Error(), "Pass <org>/<app>, for example acme/crm.", nil)
	}
	verified, gitURL, err := s.confirmApp(org, app)
	if err != nil {
		return err
	}
	b := config.Binding{Org: org, App: app, API: s.cfg.API}
	if err := config.SaveBinding(s.env.Dir, b); err != nil {
		return err
	}
	repointed := s.repointVerified(verified, gitURL)
	result, text := usedResult(org, app, s.cfg.API, verified, repointed)
	s.printer.Result(result, func(w io.Writer) {
		_, _ = io.WriteString(w, text)
	})
	return nil
}

func (s *session) repointVerified(verified bool, gitURL string) bool {
	if !repoints(verified, gitURL) {
		return false
	}
	repointed := s.repointRemote(gitURL)
	s.setupGitHelper(gitURL)
	return repointed
}

func (s *session) repointRemote(gitURL string) bool {
	cur, err := s.git.Run(s.ctx, s.env.Dir, nil, "remote", "get-url", "whisk")
	if err != nil {
		return false
	}
	if !remoteOutdated(cur, gitURL) {
		return false
	}
	res, err := s.git.Run(s.ctx, s.env.Dir, nil, "remote", "set-url", "whisk", gitURL)
	if fault := gitFault("git remote set-url", res, err); fault != nil {
		s.printer.Progress("Could not point the git remote whisk at %s; whisk deploy will refuse until it does (git remote set-url whisk %s).", gitURL, gitURL)
		return false
	}
	return true
}
