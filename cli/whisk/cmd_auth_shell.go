//purity:shell

package whisk

import (
	"io"
	"runtime"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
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
	resuming := o.Resume != ""
	var start loginStart
	var err error
	if resuming {
		start, err = s.resumeLogin(o.Resume)
	} else {
		start, err = s.beginLogin(client, o)
	}
	if err != nil {
		return err
	}
	if start.Human != nil {
		return start.Human
	}
	return s.collectLogin(client, start)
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
	start := loginStart{Code: dc, PrivateKey: privateKey, Deadline: deadline}
	waits := loginWaits(s.env.IsTerminal, o.NoWait, o.Wait)
	if !waits {
		start.Human = loginNeedsHuman(dc)
		return start, nil
	}
	s.waiting("Open %s and enter the code %s. Waiting for approval; if this is interrupted, run whisk login --resume %s.", dc.VerificationURL, dc.UserCode, dc.DeviceCode)
	return start, nil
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
	user, expires := valueOf(tok.User), valueOf(tok.ExpiresAt)
	org := valueOf(tok.Org)
	cred := config.Credential{Token: tok.Token, API: s.cfg.API, Org: org.Slug, OrgID: org.ID, User: user.Email, Scopes: tok.Scopes, ExpiresAt: expires, PrivateKey: privateKey}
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
	if !allOrgs {
		return replaced
	}
	cfg, cerr := config.Load(s.cfgDir)
	check := heldCheckNeeded(cerr == nil, cfg.Profile, s.profile)
	if check {
		_, stillHeld, lerr := s.store.Get(cfg.Profile)
		move := profileMoves(lerr == nil, stillHeld)
		if move {
			_ = config.Save(s.cfgDir, withProfile(cfg, s.profile))
		}
	}
	return replaced
}
