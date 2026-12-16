//purity:shell

package whisk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/whisk-run/contract/apitypes"
	"github.com/whisk-run/contract/endpoints"
	"github.com/whisk-run/contract/tokensig"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/output"
)

var Version = "dev"

var Released = ""

type Env struct {
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	Getenv       func(string) string
	Dir          string
	IsTerminal   bool
	ReadHidden   func() ([]byte, error)
	ConfigDir    string
	Store        config.Store
	Git          gitcmd.Runner
	Executable   string
	TryBinary    func(ctx context.Context, path string, args ...string) ([]byte, error)
	GOOS         string
	Now          func() time.Time
	RetryWait    func(time.Duration)
	ReportMisses bool
	SetupGit     bool
}

type session struct {
	ctx      context.Context
	env      Env
	cfg      config.Config
	cfgDir   string
	printer  output.Printer
	update   *output.UpdateCheck
	security *output.SecurityNotices
	store    config.Store
	git      gitcmd.Runner

	json    bool
	quiet   bool
	profile string
	orgFlag string
	appFlag string

	caughtUp    map[string]any
	forkUpdate  map[string]any
	followsData bool
	name        string
}

func (s *session) program() string {
	if s.name == "" {
		return "whisk"
	}
	return s.name
}

func Run(ctx context.Context, args []string, env Env) int {
	return runProgram(ctx, args, env, "whisk", newRoot)
}

func runProgram(ctx context.Context, args []string, env Env, name string, build func(*session) *cobra.Command) int {
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	s := &session{ctx: ctx, env: env, git: env.Git, update: &output.UpdateCheck{Current: Version}, security: &output.SecurityNotices{}, name: name}
	if s.git == nil {
		s.git = gitcmd.Exec{}
	}
	s.printer = output.Printer{Out: env.Stdout, Err: env.Stderr, Version: Version, Update: s.update, Security: s.security}
	root := build(s)
	markUsage(root)
	var helped []string
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, a []string) { helped = a; help(c, a) })
	root.SetArgs(args)
	root.SetIn(env.Stdin)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)
	if err := root.ExecuteContext(ctx); err != nil {
		if !s.printer.JSON && hasJSONFlag(args) {
			s.printer.JSON, s.printer.Quiet = true, true
		}
		code := s.printer.Fail(unknownInput(err))
		if m, ok := missOf(err, root, args); ok {
			s.reportMiss(m)
		}
		s.noticeUpdate()
		s.noticeSecurity()
		return code
	}
	if m, ok := helpMiss(root, helped); ok {
		s.reportMiss(m)
	}
	s.noticeUpdate()
	s.noticeSecurity()
	return output.ExitOK
}

func (s *session) noticeSecurity() {
	if s.printer.JSON {
		return
	}
	for _, n := range s.security.All() {
		fmt.Fprintln(s.env.Stderr, "\n"+n)
	}
}

func (s *session) noticeUpdate() {
	if line := s.update.Sentence(); line != "" && !s.printer.JSON && !s.printer.Quiet {
		fmt.Fprintln(s.env.Stderr, line)
	}
}

func unknownInput(err error) error {
	msg := err.Error()
	var uf *usageFault
	if errors.As(err, &uf) && uf.kind == apitypes.MissArgs && uf.cmd != nil {
		return output.New("CLI_ERROR", uf.cmd.CommandPath()+" "+strings.TrimSpace(firstLine(msg))+".",
			"Run it as "+uf.cmd.UseLine()+"; "+uf.cmd.CommandPath()+" --help says more.", map[string]any{"usage": uf.cmd.UseLine()})
	}
	if !strings.HasPrefix(msg, "unknown command") && !strings.HasPrefix(msg, "unknown flag") && !strings.HasPrefix(msg, "unknown shorthand flag") {
		return err
	}
	first := firstLine(msg)
	fix := "Run whisk update to install the platform's current CLI, then retry; run whisk --help for what this build offers."
	if errors.As(err, &uf) && uf.cmd != nil {
		if hint := flagHint(uf.cmd.CommandPath(), unknownFlag(first)); hint != "" {
			fix = hint
		}
	}
	return output.New("UNKNOWN_COMMAND", "This whisk ("+Version+") has no such command or flag: "+strings.TrimSpace(first)+".",
		fix, map[string]any{"whisk_cli": Version})
}

func unknownFlag(msg string) string {
	if rest, ok := strings.CutPrefix(msg, "unknown flag: "); ok {
		name, _, _ := strings.Cut(strings.TrimSpace(rest), "=")
		return name
	}
	if rest, ok := strings.CutPrefix(msg, "unknown shorthand flag: "); ok {
		if len(rest) >= 3 && rest[0] == '\'' && rest[2] == '\'' {
			return "-" + rest[1:2]
		}
	}
	return ""
}

func flagHint(command, flag string) string {
	switch {
	case flag == "--output" || flag == "--format" || flag == "-o":
		return "whisk has no " + flag + ": machine output is --json, one JSON object on stdout. Run " + command + " --json."
	case command == "whisk status" && (flag == "--env" || flag == "--environment"):
		return "whisk status shows the app as a whole and its current deploy, with no --env; run whisk envs list for every environment's state, URL and live deploy."
	}
	return ""
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

func newRoot(s *session) *cobra.Command {
	root := rootCommand(s.preRun)
	pf := root.PersistentFlags()
	pf.BoolVar(&s.json, "json", false, "machine output: one JSON object on stdout")
	pf.BoolVarP(&s.quiet, "quiet", "q", false, "no progress on stderr")
	pf.StringVar(&s.profile, "profile", "", "credential profile (or WHISK_PROFILE)")
	pf.StringVar(&s.orgFlag, "org", "", "org slug, instead of .whisk/app.json")
	pf.StringVar(&s.appFlag, "app", "", "app slug, instead of .whisk/app.json")

	root.AddCommand(
		versionCmd(s), updateCmd(s), skillCmd(s), errorGroupsCmd(s, errorsCmd(s)), schemaCmd(s), cronCmd(s), webhooksCmd(s), inboxWithAddresses(s), emailCmd(s), pushCmd(s),
		logsCmd(s), tracesCmd(s), analyticsCmd(s), mcpCmd(s),
		loginCmd(s), logoutCmd(s), whoamiCmd(s), accountCmd(s), orgsCmd(s), useCmd(s), cloneCmd(s), gitCredentialCmd(s),
		initCmd(s), appsWithFind(s), managedCmd(s), changesCmd(s), doctorCmd(s), packagesCmd(s), devCmd(s),
		deployCmd(s), deploysCmd(s), rollbackCmd(s), statusCmd(s), scanCmd(s), openCmd(s),
		secretsCmd(s), connectionsWithCall(s), domainsCmd(s), flagsCmd(s), redirectsCmd(s), cdnCmd(s), envsCmd(s), githubCmd(s),
		membersCmd(s), accessCmd(s), requestsCmd(s), callCmd(s), deployKeysCmd(s), customersCmd(s), uploadsCmd(s),
		agentTokenCmd(s), tokensCmd(s), feedbackCmd(s),
		functionsCmd(s), runsCmd(s), eventsCmd(s), approvalsCmd(s),
		dbCmd(s), restoreCmd(s), exportCmd(s), billingCmd(s), auditCmd(s),
		restartCmd(s),
	)
	aliasLookups(root)
	root.SetVersionTemplate(versionTemplate())
	return root
}

func (s *session) preRun(cmd *cobra.Command, _ []string) error {
	terminal := terminalStreams(s.json, cmd.Name())
	if terminal {
		s.env = terminalEnv(s.env)
	}
	return s.prepare()
}

var machineProtocol = map[string]bool{"mcp": true, "git-credential": true}

func (s *session) prepare() error {
	dir := s.env.ConfigDir
	if dir == "" {
		dir = config.Dir(s.env.Getenv)
	}
	s.cfgDir = dir
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if v := s.env.Getenv("WHISK_API"); v != "" {
		cfg.API = v
	}
	if s.profile == "" {
		s.profile = s.env.Getenv("WHISK_PROFILE")
	}
	if s.profile == "" {
		s.profile = cfg.Profile
	}
	s.cfg = cfg
	s.store = s.env.Store
	if s.store == nil {
		s.store = config.LazyStore(func() config.Store { return config.OpenStore(dir) })
	}
	s.printer = output.Printer{JSON: s.json, Quiet: s.quiet || s.json, Color: s.env.IsTerminal && !s.json && s.env.Getenv("NO_COLOR") == "", Out: s.env.Stdout, Err: s.env.Stderr, Version: Version, Update: s.update, Security: s.security}
	return nil
}

func (s *session) credential() (config.Credential, bool, error) {
	if t := s.env.Getenv("WHISK_TOKEN"); t != "" {
		return config.Credential{Token: t, API: s.cfg.API}, true, nil
	}
	return s.store.Get(s.profile)
}

func (s *session) client() (*api.Client, config.Credential, error) {
	cred, ok, err := s.credential()
	if err != nil {
		return nil, cred, err
	}
	if !ok || cred.Token == "" {
		return nil, cred, output.New("AUTH_REQUIRED", "No token for profile "+s.profile+".", "Run whisk login, or set WHISK_TOKEN.", map[string]any{"profile": s.profile})
	}
	base := s.cfg.API
	if cred.API != "" {
		if s.env.Getenv("WHISK_TOKEN") == "" && s.env.Getenv("WHISK_API") != "" && !sameAPI(cred.API, s.cfg.API) {
			return nil, cred, output.New("AUTH_REQUIRED", "The token stored for profile "+s.profile+" was issued by "+cred.API+", and WHISK_API points at "+s.cfg.API+"; it is not sent there.",
				"Run whisk login with WHISK_API set to sign in to "+s.cfg.API+" under another profile (--profile or WHISK_PROFILE), set WHISK_TOKEN to a token for it, or unset WHISK_API.",
				map[string]any{"profile": s.profile, "token_api": cred.API, "api": s.cfg.API})
		}
		base = cred.API
	}
	c := s.newClient(base, cred.Token)
	if cred.PrivateKey != "" && s.env.Getenv("WHISK_TOKEN") == "" {
		key, err := tokensig.ParsePrivate(cred.PrivateKey)
		if err != nil {
			return nil, cred, output.New("AUTH_REQUIRED", "The key stored with profile "+s.profile+"'s token cannot be read: "+err.Error()+".",
				"Run whisk login again on this computer.", map[string]any{"profile": s.profile})
		}
		c.Key = key
		s.renewIfDue(c, &cred)
	}
	return c, cred, nil
}

const renewTimeout = 5 * time.Second

func (s *session) renewIfDue(c *api.Client, cred *config.Credential) {
	if !config.RenewDue(*cred, s.now()) {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, renewTimeout)
	defer cancel()
	out, err := api.Call(ctx, c, endpoints.RenewSelf)
	if err != nil || !out.ExpiresAt.After(cred.ExpiresAt) {
		return
	}
	if kept, _ := config.Renew(s.store, s.profile, cred.Token, out.ExpiresAt); kept {
		cred.ExpiresAt = out.ExpiresAt
	}
}

type Credential = config.Credential

func MemoryStore(profile string, c Credential) config.Store {
	return config.NewMemoryStore(profile, c)
}

func sameAPI(a, b string) bool {
	return strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(b, "/"))
}

func (s *session) newClient(base, token string) *api.Client {
	c := api.New(base, token, s.env.Getenv("WHISK_AGENT"), Version)
	if s.program() == "whisk" {
		c.OnCLIVersion = s.update.SetLatest
	}
	c.OnSecurityNotice = s.security.Add
	if wait := s.env.RetryWait; wait != nil {
		c.Sleep = func(ctx context.Context, d time.Duration) error { wait(d); return ctx.Err() }
	}
	return c
}

func (s *session) anonymousClient() *api.Client {
	return s.newClient(s.cfg.API, "")
}

func (s *session) target() (org, app string, err error) {
	if s.orgFlag != "" && s.appFlag != "" {
		return s.orgFlag, s.appFlag, nil
	}
	b, ok, err := config.LoadBinding(s.env.Dir)
	if err != nil {
		return "", "", err
	}
	if !ok && s.appFlag == "" {
		return "", "", output.New("INVALID_REQUEST", "This directory is not bound to an app.", "Run whisk use <org>/<app>, whisk init, or pass --org and --app.", nil)
	}
	if !ok {
		org, err := s.org()
		return org, s.appFlag, err
	}
	org, app = b.Org, b.App
	if s.orgFlag != "" {
		org = s.orgFlag
	}
	if s.appFlag != "" {
		app = s.appFlag
	}
	return org, app, nil
}

func needsHumanLogin(ae *api.Error) *output.Error {
	if ae.Code != "BUSINESS_NOT_IN_LOGIN" {
		return nil
	}
	link, _ := ae.Details["url"].(string)
	if link == "" {
		return nil
	}
	name, _ := ae.Details["org_name"].(string)
	if name == "" {
		name, _ = ae.Details["org"].(string)
	}
	details := map[string]any{"reason": ae.Code}
	for k, v := range ae.Details {
		details[k] = v
	}
	return &output.Error{Code: "NEEDS_HUMAN", Message: ae.Message,
		Fix:     "Ask the person to open this link signed in, check the login is theirs and tap Add " + name + ", then run the command again. No new login is needed.",
		Docs:    "https://skill.whisk.run/errors/BUSINESS_NOT_IN_LOGIN",
		Details: details, Status: ae.Status}
}

func wrap(err error) error {
	if err == nil {
		return nil
	}
	var ae *api.Error
	if errors.As(err, &ae) {
		if e := needsHumanLogin(ae); e != nil {
			return e
		}
		return &output.Error{Code: ae.Code, Message: ae.Message, Fix: ae.Fix, Docs: ae.Docs, Details: ae.Details, Status: ae.Status}
	}
	var u *api.Unavailable
	if errors.As(err, &u) {
		if e := apiTLSUntrusted(u.Err, runtime.GOOS, os.Getenv); e != nil {
			return e
		}
		return output.New("PLATFORM_UNAVAILABLE", "The platform could not be reached: "+u.Err.Error(), "Retry with backoff. Check WHISK_API if you meant another endpoint.", nil)
	}
	return err
}

func (s *session) appClient() (client *api.Client, org, app string, err error) {
	if org, app, err = s.target(); err != nil {
		return nil, "", "", err
	}
	client, _, err = s.client()
	return client, org, app, err
}

func (s *session) orgClient() (client *api.Client, org string, err error) {
	if org, err = s.org(); err != nil {
		return nil, "", err
	}
	client, _, err = s.client()
	return client, org, err
}

func aliasLookups(root *cobra.Command) {
	for _, c := range root.Commands() {
		subs := c.Commands()
		for _, sub := range subs {
			sub.Aliases = slices.Concat(sub.Aliases, lookupAliasesFor(sub.Name(), siblingNames(subs)))
		}
		aliasLookups(c)
	}
}
