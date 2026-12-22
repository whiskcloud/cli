//purity:shell

package whisk

import (
	"cmp"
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
	helpWords   []string
}

func (s *session) program() string {
	return cmp.Or(s.name, "whisk")
}

func Run(ctx context.Context, args []string, env Env) int {
	return runProgram(ctx, args, env, "whisk", withElsewhere(newRoot))
}

func runProgram(ctx context.Context, args []string, env Env, name string, build func(*session) *cobra.Command) int {
	s := newSession(ctx, filledEnv(env), name)
	root := build(s)
	s.wire(root, args)
	if err := root.ExecuteContext(ctx); err != nil {
		return s.failed(err, root, args)
	}
	return s.succeeded(root)
}

func filledEnv(env Env) Env {
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.Stdin == nil {
		env.Stdin = strings.NewReader("")
	}
	return env
}

func newSession(ctx context.Context, env Env, name string) *session {
	s := &session{ctx: ctx, env: env, git: env.Git, update: &output.UpdateCheck{Current: Version}, security: &output.SecurityNotices{}, name: name}
	if s.git == nil {
		s.git = gitcmd.Exec{}
	}
	s.printer = output.Printer{Out: env.Stdout, Err: env.Stderr, Version: Version, Update: s.update, Security: s.security}
	return s
}

func (s *session) wire(root *cobra.Command, args []string) {
	markUsage(root)
	help := root.HelpFunc()
	root.SetHelpFunc(func(c *cobra.Command, a []string) { s.helpWords = a; help(c, a) })
	root.SetArgs(args)
	root.SetIn(s.env.Stdin)
	root.SetOut(s.env.Stdout)
	root.SetErr(s.env.Stderr)
}

func (s *session) failed(err error, root *cobra.Command, args []string) int {
	asked := jsonAsked(s.printer.JSON, args)
	if asked {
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

func (s *session) succeeded(root *cobra.Command) int {
	if m, ok := helpMiss(root, s.helpWords); ok {
		s.reportMiss(m)
	}
	s.noticeUpdate()
	s.noticeSecurity()
	return output.ExitOK
}

func (s *session) noticeSecurity() {
	for _, line := range securityLines(s.security.All(), s.printer.JSON) {
		fmt.Fprintln(s.env.Stderr, line)
	}
}

func (s *session) noticeUpdate() {
	for _, line := range updateLines(s.update.Sentence(), s.printer.JSON, s.printer.Quiet) {
		fmt.Fprintln(s.env.Stderr, line)
	}
}

func unknownInput(err error) error {
	return inputFault(err, Version, usageFactsOf(err))
}

func usageFactsOf(err error) usageFacts {
	var uf *usageFault
	if errors.As(err, &uf) && uf.cmd != nil {
		return usageFacts{Has: true, Kind: uf.kind, Path: uf.cmd.CommandPath(), Line: useLine(uf.cmd)}
	}
	return usageFacts{}
}

func useLine(c *cobra.Command) string {
	own := *c
	return own.UseLine()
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
		restartCmd(s), settingsCmd(s),
	)
	root.AddCommand(linkCmds(s)...)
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

func configDirOf(env Env) string {
	given := env.ConfigDir != ""
	if given {
		return env.ConfigDir
	}
	return config.Dir(env.Getenv)
}

func (s *session) prepare() error {
	dir := configDirOf(s.env)
	s.cfgDir = dir
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	overridden := withAPI(cfg, s.env.Getenv("WHISK_API"))
	s.profile = cmp.Or(s.profile, s.env.Getenv("WHISK_PROFILE"), overridden.Profile)
	s.cfg = overridden
	s.store = storeOrDefault(s.env.Store, dir)
	quiet, color := outputModes(s.json, s.quiet, s.env.IsTerminal, s.env.Getenv("NO_COLOR"))
	s.printer = output.Printer{JSON: s.json, Quiet: quiet, Color: color, Out: s.env.Stdout, Err: s.env.Stderr, Version: Version, Update: s.update, Security: s.security}
	return nil
}

func storeOrDefault(given config.Store, dir string) config.Store {
	if given != nil {
		return given
	}
	return config.LazyStore(func() config.Store { return config.OpenStore(dir) })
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
	plan, err := planClient(s.profile, s.cfg.API, cred, ok, s.env.Getenv("WHISK_TOKEN"), s.env.Getenv("WHISK_API"))
	if err != nil {
		return nil, cred, err
	}
	c := s.newClient(plan.Base, cred.Token)
	if !plan.Bound {
		return c, cred, nil
	}
	key, err := tokensig.ParsePrivate(cred.PrivateKey)
	if err != nil {
		return nil, cred, keyUnreadable(s.profile, err)
	}
	c.Key = key
	s.renewIfDue(c, &cred)
	return c, cred, nil
}

const renewTimeout = 5 * time.Second

func (s *session) renewIfDue(c *api.Client, cred *config.Credential) {
	due := config.RenewDue(*cred, s.now())
	if !due {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, renewTimeout)
	defer cancel()
	out, err := api.Call(ctx, c, endpoints.RenewSelf)
	if err != nil {
		return
	}
	extended := out.ExpiresAt.After(cred.ExpiresAt)
	if !extended {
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
	b, bound, loadErr := config.LoadBinding(s.env.Dir)
	plan := planTarget(s.orgFlag, s.appFlag, b, bound, loadErr)
	if plan.Err != nil {
		return "", "", plan.Err
	}
	if plan.AskOrg {
		org, err := s.org()
		return org, plan.App, err
	}
	return plan.Org, plan.App, nil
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

func (s *session) appClient() (*api.Client, string, string, error) {
	org, app, err := s.target()
	if err != nil {
		return nil, "", "", err
	}
	client, _, cerr := s.client()
	return client, org, app, cerr
}

func (s *session) orgClient() (*api.Client, string, error) {
	org, err := s.org()
	if err != nil {
		return nil, "", err
	}
	client, _, cerr := s.client()
	return client, org, cerr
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
