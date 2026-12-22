package stub

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/webhook"
)

type Options struct {
	ManifestPath string
	Listen       string
	API          string
	Internal     string
	Upstream     string

	As       string
	Name     string
	Groups   []string
	Roles    []string
	Audience string

	OrgID string
	AppID string

	DatabaseURL string
	DirectURL   string
	SecretsFile string
	Secrets     map[string]string
	ExtraEnv    []string
	Flags       []string

	InngestURL  string
	InngestPort string
	InngestCmd  string
	NoInngest   bool
	Migrate     bool

	Log io.Writer
}

var Defaults = Options{
	ManifestPath: "whisk.yaml",
	Listen:       "127.0.0.1:3000",
	API:          "127.0.0.1:3001",
	Internal:     "127.0.0.1:3002",
	Upstream:     "http://127.0.0.1:8080",
	Audience:     "team",
	Roles:        []string{"owner"},
	SecretsFile:  ".whisk/dev/secrets.env",
	InngestPort:  "8288",
	InngestCmd:   "npx --yes inngest-cli@1.46.0",
	Migrate:      true,
}

type stub struct {
	manifest manifest.Manifest
	identity *identity
	orgID    string
	appID    string

	edgeURL        string
	apiURL         string
	internalURL    string
	upstream       *url.URL
	inngestURL     *url.URL
	eventKey       string
	signingKey     string
	deliveryKey    []byte
	deliveryMarker string
	mediaKey       []byte

	serviceToken string
	push         *pushStore
	sessionValue string
	sessionID    string
	secrets      map[string]string
	extraEnv     []string
	flags        []string
	urlTokens    map[string]string
	bodyLimit    int64
	altcha       altcha
	log          io.Writer

	store *store
	hooks *hooks
}

func rolesOr(roles, def []string) []string {
	if roles == nil {
		return def
	}
	return roles
}

func audienceProblem(o Options) error {
	if o.As != "" && o.Audience != "team" && o.Audience != "customer" {
		return errors.New("audience must be team or customer")
	}
	return nil
}

func askedIdentity(o Options, userID string) *identity {
	if o.As == "" {
		return nil
	}
	return &identity{UserID: userID, Email: strings.ToLower(o.As), Name: o.Name, Groups: o.Groups, Roles: o.Roles, Audience: o.Audience}
}

func mergedSecrets(read, given map[string]string) map[string]string {
	return maps.Collect(func(yield func(string, string) bool) {
		for _, m := range []map[string]string{read, given} {
			for _, k := range slices.Sorted(maps.Keys(m)) {
				if !yield(k, m[k]) {
					return
				}
			}
		}
	})
}

func tokenSources(webhooks []manifest.Webhook) []string {
	return over.Map(over.Keep(webhooks, func(w manifest.Webhook) bool { return w.Preset == webhook.PresetToken }),
		func(w manifest.Webhook) string { return w.Name })
}

func inngestURL(o Options) string {
	if o.InngestURL != "" {
		return o.InngestURL
	}
	return "http://127.0.0.1:" + o.InngestPort
}

func databaseProblem(m manifest.Manifest, o Options) error {
	if m.Database != "none" && o.DatabaseURL == "" {
		return errors.New("a database URL is required because the manifest declares a database; start Postgres and pass its URL")
	}
	return nil
}

func wantsInngest(o Options) bool { return !o.NoInngest && o.InngestURL == "" }

func wantsMigration(o Options, m manifest.Manifest, appCmd []string) bool {
	return o.Migrate && m.Migrate != "" && len(appCmd) > 0
}

func hasCommand(appCmd []string) bool { return len(appCmd) > 0 }

func stillWaiting(ctxErr error, now, deadline time.Time) bool {
	return ctxErr == nil && now.Before(deadline)
}

func serveLoop(srv *http.Server, ln net.Listener) func(context.Context) error {
	return func(context.Context) error {
		if ln == nil {
			var err error
			if ln, err = net.Listen("tcp", srv.Addr); err != nil {
				return err
			}
		}
		err := srv.Serve(ln)
		ln = nil
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *stub) bannerLines() []string {
	m := s.manifest
	opening := []string{
		fmt.Sprintf("app %s: %s (org %s, app %s)", m.Name, s.edgeURL, s.orgID, s.appID),
		s.signInLine(),
		fmt.Sprintf("api: %s  (GET /v1/stub describes it; WHISK_SERVICE_TOKEN is in the app's environment)", s.apiURL),
	}
	hooked := over.Map(m.Webhooks, s.webhookLine)
	unset := over.Keep(m.Secrets, func(name string) bool { _, ok := s.secrets[name]; return !ok })
	wanted := over.Map(unset, func(name string) string {
		return fmt.Sprintf("NEEDS_HUMAN: secret %s has no value; add %s=... to the secrets file", name, name)
	})
	return slices.Concat(opening, hooked, wanted)
}

func (s *stub) signInLine() string {
	if s.identity == nil {
		return "no identity given: every request is anonymous and private routes answer 401/302"
	}
	return fmt.Sprintf("sign in: %s/.whisk/login?return=/  (as %s, %s, roles %s)", s.edgeURL, s.identity.Email, s.identity.Audience, strings.Join(s.identity.Roles, ","))
}

func (s *stub) webhookLine(w manifest.Webhook) string {
	u := fmt.Sprintf("%s/hooks/%s/%s/%s", s.apiURL, s.orgID, s.appID, w.Name)
	line := u + s.tokenSuffix(w.Name)
	if w.Secret != "" && s.secrets[w.Secret] == "" {
		return fmt.Sprintf("webhook %s: %s  (secret %s is NOT set in the secrets file; deliveries will not verify)", w.Name, line, w.Secret)
	}
	return fmt.Sprintf("webhook %s: %s", w.Name, line)
}

func (s *stub) tokenSuffix(source string) string {
	if t, ok := s.urlTokens[source]; ok {
		return "/" + t
	}
	return ""
}

func (s *stub) describe() map[string]any {
	prefix := s.apiURL + "/v1/orgs/" + s.orgID + "/apps/" + s.appID
	tok := s.serviceToken
	return map[string]any{
		"org_id": s.orgID, "app_id": s.appID, "app": s.manifest.Name,
		"edge": s.edgeURL, "internal": s.internalURL,
		"events": prefix + "/events", "approvals": prefix + "/approvals", "links": prefix + "/uploads/links", "decide": s.apiURL + "/approvals/{id}",
		"email": prefix + "/email/send", "email_sent": prefix + "/email/sent", "email_sends": prefix + "/email/sends/{id}",
		"webhooks": prefix + "/webhooks/{name}/events", "domains": prefix + "/domains", "email_domains": prefix + "/email/domains", "hooks": s.apiURL + "/hooks/" + s.orgID + "/" + s.appID + "/{source}",
		"inbox":    s.describeInbox(),
		"identity": s.identity, "public_routes": s.manifest.Routes.Public, "service_routes": s.manifest.ServiceRoutes(),
		"service_token": tok,
	}
}

func (s *stub) describeInbox() map[string]any {
	if s.manifest.Inbox == nil {
		return nil
	}
	return map[string]any{"address": s.inboxAddress(), "handler": s.manifest.Inbox.Handler, "send": s.apiURL + "/v1/stub/inbox"}
}

func (s *stub) appEnv(databaseURL string) []string {
	m := s.manifest
	platform := []string{
		"PORT=" + portOf(s.upstream),
		"WHISK_APP_ID=" + s.appID,
		"WHISK_APP_NAME=" + m.Name,
		"WHISK_ORG_ID=" + s.orgID,
		"WHISK_ENV=production",
		"WHISK_REGION=eu",
		"WHISK_PUBLIC_URL=" + s.edgeURL,
		"WHISK_QUEUE_URL=" + s.apiURL + "/v1/orgs/" + s.orgID + "/apps/" + s.appID + "/events",
		"WHISK_FLAGS_URL=" + s.apiURL + "/v1/orgs/" + s.orgID + "/apps/" + s.appID + "/flags/on",
		kv("WHISK_SERVICE_TOKEN", s.serviceToken),
		"WHISK_INNGEST_URL=" + s.apiURL,
		kv("WHISK_INNGEST_SIGNING_KEY", s.signingKey),
		kv("WHISK_INNGEST_EVENT_KEY", s.eventKey),
		kv("WHISK_DELIVERY_KEY", base64.StdEncoding.EncodeToString(s.deliveryKey)),
		"WHISK_PUSH_KEY=" + s.push.key,
		"WHISK_STOP_GRACE=28",
		"TZ=UTC",
		"WHISK_DEV=1",
	}
	declared := over.Map(slices.Sorted(maps.Keys(m.Env)), func(k string) string { return k + "=" + m.Env[k] })
	held := over.Keep(m.Secrets, func(name string) bool { _, ok := s.secrets[name]; return ok })
	secrets := over.Map(held, func(name string) string { return name + "=" + s.secrets[name] })
	return slices.Concat(platform, databaseEnv(m, databaseURL), s.extraEnv, declared, secrets)
}

func databaseEnv(m manifest.Manifest, databaseURL string) []string {
	if m.Database == "none" || databaseURL == "" {
		return nil
	}
	return []string{"DATABASE_URL=" + databaseURL}
}

func WorkerEnv(env []string, w manifest.Worker, direct string) []string {
	return slices.Concat([]string{}, env, []string{"WHISK_WORKER=" + w.Name}, directEnv(w, direct))
}

func directEnv(w manifest.Worker, direct string) []string {
	if w.Database != manifest.WorkerDirect || direct == "" {
		return nil
	}
	return []string{"DATABASE_URL=" + direct}
}

func command(ctx context.Context, line string, env []string, label string, log io.Writer) *run.Cmd {
	shell, flag := "sh", "-c"
	if os.PathSeparator == '\\' {
		shell, flag = "cmd", "/C"
	}
	cmd := run.Process(ctx, shell, flag, line)
	cmd.Env = append(os.Environ(), env...)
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

func parseSecrets(name, text string) (map[string]string, error) {
	lines := over.Keep(over.Map(strings.Split(text, "\n"), strings.TrimSpace), func(line string) bool {
		return line != "" && !strings.HasPrefix(line, "#")
	})
	broken := slices.IndexFunc(lines, func(line string) bool { return !strings.Contains(line, "=") })
	if broken >= 0 {
		return nil, fmt.Errorf("%s: line %q is not NAME=value", name, lines[broken])
	}
	return maps.Collect(func(yield func(string, string) bool) {
		for _, line := range lines {
			k, v, _ := strings.Cut(line, "=")
			if !yield(strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"`)) {
				return
			}
		}
	}), nil
}

func SplitList(s string) []string {
	return over.Keep(over.Map(strings.Split(s, ","), strings.TrimSpace), func(p string) bool { return p != "" })
}

func kv(name, value string) string { return name + "=" + value }

func portOf(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return "8080"
}

func onFlags(m manifest.Manifest, asked []string) []string {
	declared := over.Keep(asked, func(f string) bool { _, ok := m.Flags[f]; return ok })
	return append([]string{}, slices.Sorted(slices.Values(over.Unique(declared)))...)
}
