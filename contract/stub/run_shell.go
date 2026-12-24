//purity:shell

package stub

import (
	"bufio"
	"cmp"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/run/runhttp"
)

func (o Options) withDefaults() Options {
	def := Defaults
	o.ManifestPath = cmp.Or(o.ManifestPath, def.ManifestPath)
	o.Listen = cmp.Or(o.Listen, def.Listen)
	o.API = cmp.Or(o.API, def.API)
	o.Internal = cmp.Or(o.Internal, def.Internal)
	o.Upstream = cmp.Or(o.Upstream, def.Upstream)
	o.Audience = cmp.Or(o.Audience, def.Audience)
	o.SecretsFile = cmp.Or(o.SecretsFile, def.SecretsFile)
	o.InngestPort = cmp.Or(o.InngestPort, def.InngestPort)
	o.InngestCmd = cmp.Or(o.InngestCmd, def.InngestCmd)
	o.Roles = rolesOr(o.Roles, def.Roles)
	o.Log = logTo(o.Log)
	return o
}

func logTo(w io.Writer) io.Writer {
	if w == nil {
		return os.Stderr
	}
	return w
}

func (s *stub) logf(format string, args ...any) {
	fmt.Fprintf(logTo(s.log), "stub: "+format+"\n", args...)
}

func orULID(s string) string {
	return cmp.Or(s, newULID())
}

func build(o Options) (*stub, manifest.Manifest, error) {
	src, err := os.ReadFile(o.ManifestPath)
	if err != nil {
		return nil, manifest.Manifest{}, fmt.Errorf("W001: %v", err)
	}
	m, err := manifest.Parse(src)
	if err != nil {
		return nil, m, fmt.Errorf("W002: %v", err)
	}
	upstream, err := url.Parse(o.Upstream)
	if err != nil {
		return nil, m, err
	}
	s := &stub{
		manifest:       m,
		orgID:          orULID(o.OrgID),
		appID:          orULID(o.AppID),
		edgeURL:        "http://" + o.Listen,
		apiURL:         "http://" + o.API,
		internalURL:    "http://" + o.Internal,
		upstream:       upstream,
		eventKey:       "whisk-stub-event-key",
		signingKey:     "signkey-test-" + strings.Repeat("0", 64),
		serviceToken:   "whsk_service_" + randomToken(32),
		deliveryKey:    randomBytes(32),
		deliveryMarker: randomToken(32),
		mediaKey:       randomBytes(32),
		sessionValue:   randomToken(32),
		sessionID:      newULID(),
		extraEnv:       o.ExtraEnv,
		flags:          onFlags(m, o.Flags),
		urlTokens:      urlTokensFor(tokenSources(m.Webhooks)),
		bodyLimit:      8 << 20,
		altcha:         altcha{key: []byte(randomToken(32)), maxNumber: 50000},
		store:          newStore(),
		push:           newPushStore(),
		log:            o.Log,
	}
	s.hooks = newHooks(s)
	if err := audienceProblem(o); err != nil {
		return nil, m, err
	}
	s.identity = askedIdentity(o, newULID())
	secrets, err := readSecrets(o.SecretsFile)
	if err != nil {
		return nil, m, err
	}
	s.secrets = mergedSecrets(secrets, o.Secrets)
	if o.NoInngest {
		return s, m, nil
	}
	inngest, err := url.Parse(inngestURL(o))
	s.inngestURL = inngest
	if err != nil {
		return nil, m, err
	}
	return s, m, nil
}

func Env(o Options) ([]string, error) {
	filled := o.withDefaults()
	s, _, err := build(filled)
	if err != nil {
		return nil, err
	}
	return s.appEnv(filled.DatabaseURL), nil
}

func Run(ctx context.Context, asked Options, appCmd []string) error {
	o := asked.withDefaults()
	s, m, err := build(o)
	if err != nil {
		return err
	}
	if err := databaseProblem(m, o); err != nil {
		return err
	}
	env := s.appEnv(o.DatabaseURL)
	servers, err := s.serve(ctx, o)
	if err != nil {
		return err
	}
	children, err := s.launch(ctx, o, m, env, appCmd)
	if err != nil {
		s.shutDown(children, servers)
		return err
	}
	run.Spawn(ctx, "stub health check", func(ctx context.Context) error {
		s.waitHealthy(ctx)
		return nil
	})
	s.banner()

	<-ctx.Done()
	s.shutDown(children, servers)
	return nil
}

func (s *stub) serve(ctx context.Context, o Options) ([]*http.Server, error) {
	servers := []*http.Server{
		{Addr: o.Listen, Handler: newEdge(s)},
		{Addr: o.API, Handler: newAPI(s)},
		{Addr: o.Internal, Handler: newInternal(s)},
	}
	for _, srv := range servers {
		ln, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			return nil, fmt.Errorf("listen %s: %v", srv.Addr, err)
		}
		run.Go(ctx, "stub listener "+srv.Addr, serveLoop(srv, ln))
	}
	return servers, nil
}

func (s *stub) launch(ctx context.Context, o Options, m manifest.Manifest, env, appCmd []string) ([]*run.Cmd, error) {
	engine, err := s.startInngest(ctx, o, m)
	if err != nil {
		return nil, err
	}
	if err := s.migrate(ctx, o, m, env, appCmd); err != nil {
		return engine, err
	}
	apps, err := s.startApp(ctx, o, m, env, appCmd)
	return slices.Concat(engine, apps), err
}

func (s *stub) shutDown(children []*run.Cmd, servers []*http.Server) {
	s.logf("stopping")
	for _, c := range children {
		terminate(c.Cmd, time.Duration(28)*time.Second)
	}
	for _, srv := range servers {
		_ = srv.Close()
	}
}

func (s *stub) startInngest(ctx context.Context, o Options, m manifest.Manifest) ([]*run.Cmd, error) {
	wanted := wantsInngest(o)
	if !wanted {
		return nil, nil
	}
	if err := reach(s.inngestURL.String()); err == nil {
		return nil, nil
	}
	cmd := command(ctx, o.InngestCmd+" dev -u "+s.internalURL+m.Queue.Endpoint+" --no-discovery --port "+o.InngestPort, nil, "inngest", o.Log)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start inngest dev server (%s): %v; pass a running dev server URL or run without a workflow engine", o.InngestCmd, err)
	}
	s.logf("inngest dev server starting on %s (ui at %s)", s.inngestURL, s.inngestURL)
	return []*run.Cmd{cmd}, nil
}

func (s *stub) migrate(ctx context.Context, o Options, m manifest.Manifest, env, appCmd []string) error {
	wanted := wantsMigration(o, m, appCmd)
	if !wanted {
		return nil
	}
	s.logf("migrate: %s", m.Migrate)
	cmd := command(ctx, m.Migrate, env, "migrate", o.Log)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("MIGRATE_FAILED: %s: %v", m.Migrate, err)
	}
	return nil
}

func (s *stub) startApp(ctx context.Context, o Options, m manifest.Manifest, env, appCmd []string) ([]*run.Cmd, error) {
	given := len(appCmd) > 0
	if !given {
		s.logf("no app command given; expecting the app on %s with this environment:", s.upstream)
		for _, kv := range env {
			fmt.Fprintln(o.Log, "  "+kv)
		}
		return nil, nil
	}
	cmd := command(ctx, strings.Join(appCmd, " "), env, "", o.Log)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start app: %v", err)
	}
	s.logf("app started (pid %d): %s", cmd.Process.Pid, strings.Join(appCmd, " "))
	started := make([]*run.Cmd, 1, 1+len(m.Workers))
	started[0] = cmd
	for _, w := range m.Workers {
		wcmd := command(ctx, w.Command, WorkerEnv(env, w, o.DirectURL), "worker:"+w.Name, o.Log)
		if err := wcmd.Start(); err != nil {
			return started, fmt.Errorf("start worker %s: %v", w.Name, err)
		}
		started = append(started, wcmd)
		s.logf("worker %s started (pid %d): %s", w.Name, wcmd.Process.Pid, w.Command)
	}
	return started, nil
}

func waitAtMost(c *exec.Cmd, grace time.Duration) bool {
	done := make(chan struct{})
	run.Spawn(context.Background(), "stub child wait", func(context.Context) error {
		_ = c.Wait()
		close(done)
		return nil
	})
	select {
	case <-done:
		return true
	case <-time.After(grace):
		return false
	}
}

func (s *stub) banner() {
	for _, line := range s.bannerLines() {
		s.logf("%s", line)
	}
}

func (s *stub) waitHealthy(ctx context.Context) {
	deadline := time.Now().Add(time.Duration(s.manifest.Health.Timeout) * time.Second)
	s.pollHealth(ctx, s.upstream.String()+s.manifest.Health.Path, deadline)
}

func (s *stub) pollHealth(ctx context.Context, target string, deadline time.Time) {
	waiting := stillWaiting(ctx.Err(), time.Now(), deadline)
	if !waiting {
		s.healthGivenUp(ctx, target)
		return
	}
	if err := healthy(target); err == nil {
		s.logf("app healthy: GET %s is 200; open %s", s.manifest.Health.Path, s.edgeURL)
		return
	}
	time.Sleep(500 * time.Millisecond)
	s.pollHealth(ctx, target, deadline)
}

func (s *stub) healthGivenUp(ctx context.Context, target string) {
	if ctx.Err() == nil {
		s.logf("HEALTH_CHECK_FAILED: GET %s did not return 200 within %d seconds", target, s.manifest.Health.Timeout)
	}
}

func reach(u string) error {
	resp, err := runhttp.Client(500 * time.Millisecond).Get(u) //nolint:noctx
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func healthy(u string) error {
	resp, err := runhttp.Client(2 * time.Second).Get(u) //nolint:noctx
	if err != nil {
		return err
	}
	resp.Body.Close()
	return healthProblem(resp.StatusCode)
}

func urlTokensFor(sources []string) map[string]string {
	return over.Table(sources, func(name string) (string, string) { return name, randomToken(24) })
}

func command(ctx context.Context, line string, env []string, label string, log io.Writer) *run.Cmd {
	shell, flag := shellFor(os.PathSeparator)
	cmd := run.Process(ctx, shell, flag, line)
	cmd.Env = slices.Concat(os.Environ(), env)
	cmd.Stdin = nil
	setProcessGroup(cmd.Cmd)
	cmd.WaitDelay = 30 * time.Second
	if label == "" {
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd
	}
	cmd.Stdout = prefixed(ctx, label, log)
	cmd.Stderr = prefixed(ctx, label, log)
	return cmd
}

func prefixed(ctx context.Context, label string, log io.Writer) *os.File {
	r, w, err := os.Pipe()
	if err != nil {
		return os.Stderr
	}
	run.Spawn(context.WithoutCancel(ctx), "stub "+label+" output", func(context.Context) error {
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			fmt.Fprintf(log, "%s: %s\n", label, sc.Text())
		}
		return nil
	})
	return w
}
