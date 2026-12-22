package doctor

import (
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/stack"
	rules "github.com/whisk-run/contract/doctor"
	"github.com/whisk-run/contract/manifest"
)

const WakeLimitSeconds = 60

func staticProblem(files []File, dir string, git, onDisk bool) string {
	prefix := dir + "/"
	for _, f := range files {
		if strings.HasPrefix(f.Path, prefix) && (f.Tracked || !git) {
			return ""
		}
	}
	switch {
	case git && onDisk:
		return "holds no file git tracks (it is git-ignored or not added)"
	case onDisk:
		return "holds no file that would be committed (it is empty or git-ignored)"
	}
	return "does not exist"
}

func w005(r Repo, c Context) outcome {
	line := yamlLine(r.ManifestNode, "/health/timeout")
	if !yamlHas(r.ManifestNode, "health", "timeout") || r.Manifest.AlwaysOn || promotedNow(c) || r.Manifest.Health.Timeout <= WakeLimitSeconds {
		return outcome{}
	}
	return one("W005", manifestFile, line, fmt.Sprintf("health.timeout is %d seconds, but a sleeping app has %d seconds to answer when a visitor wakes it.", r.Manifest.Health.Timeout, WakeLimitSeconds))
}

func yamlHas(root *yaml.Node, keys ...string) bool {
	if root == nil {
		return false
	}
	return mappingHas(documentBody(root), keys)
}

func documentBody(root *yaml.Node) *yaml.Node {
	if root.Kind == yaml.DocumentNode && len(root.Content) > 0 {
		return root.Content[0]
	}
	return root
}

func mappingHas(node *yaml.Node, keys []string) bool {
	if len(keys) == 0 {
		return true
	}
	if node.Kind != yaml.MappingNode {
		return false
	}
	next := mappingValue(node, keys[0])
	return next != nil && mappingHas(next, keys[1:])
}

var timerPatterns = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`\bsetInterval\(`),
		regexp.MustCompile(`(?:from\s+|require\(\s*)["'](node-cron|cron|node-schedule|toad-scheduler|agenda|bree|croner)["']`),
	},
	stack.PY: {
		regexp.MustCompile(`(?m)^\s*(?:from|import)\s+(apscheduler|schedule|crontab|rocketry)\b`),
		regexp.MustCompile(`\bthreading\.Timer\(`),
	},
	stack.GO: {
		regexp.MustCompile(`\btime\.(?:NewTicker|Tick)\(`),
	},
}

var timerPackages = regexp.MustCompile(`^github\.com/(?:robfig/cron(?:/v3)?|go-co-op/gocron(?:/v2)?)$`)

func timers(r Repo, f File) []hit {
	lang := stack.LangOf(f.Path)
	hs := matches(f, timerPatterns[lang], 0)
	if lang == stack.GO {
		return slices.Concat(goImports(r, f, timerPackages), hs)
	}
	return hs
}

func pageCode(p string, static []string) bool {
	for _, dir := range static {
		if dir != "" && strings.HasPrefix(p, strings.Trim(dir, "/")+"/") {
			return true
		}
	}
	return strings.HasPrefix(p, "public/") || strings.Contains(p, "/public/") || strings.HasPrefix(p, "client/") || strings.Contains(p, "/client/")
}

func serverCode(r Repo) []File {
	static := slices.Concat(lo.Map(r.Manifest.Static, func(s manifest.Static, _ int) string { return s.Dir }), browserFolders(r.Files))
	return lo.FlatMap([]stack.Lang{stack.JS, stack.PY, stack.GO}, func(lang stack.Lang, _ int) []File {
		return lo.Filter(r.Code(lang), func(f File, _ int) bool { return !pageCode(f.Path, static) })
	})
}

func w023(r Repo, _ Context) outcome {
	return outcome{findings: lo.FilterMap(serverCode(r), func(f File, _ int) (Finding, bool) {
		if stack.LangOf(f.Path) == stack.JS && browserFile(f) {
			return Finding{}, false
		}
		hs := timers(r, f)
		if len(hs) == 0 {
			return Finding{}, false
		}
		return rules.NewFinding("W023", f.Path, hs[0].Line, fmt.Sprintf("%s runs a timer or scheduler inside the app (%s), which stops when the app sleeps and runs once per container.", f.Path, strings.TrimSpace(hs[0].Name))), true
	})}
}

var sessionPatterns = []*regexp.Regexp{
	regexp.MustCompile("(?i)[\"'`]\\s*LISTEN\\s+\\w"),
	regexp.MustCompile(`(?i)\bpg_(?:try_)?advisory_lock(?:_shared)?\s*\(`),
	regexp.MustCompile("(?i)[\"'`]\\s*SET\\s+(?:SESSION\\s+)?(?:search_path|role|statement_timeout|timezone|time\\s+zone|application_name|lock_timeout|[a-z_]+\\.[a-z_]+)\\b"),
}

func w024(r Repo, _ Context) outcome {
	return outcome{findings: lo.FilterMap(serverCode(r), func(f File, _ int) (Finding, bool) {
		if migrationFile(f.Path) || directWorkerFile(r.Manifest, f.Path) {
			return Finding{}, false
		}
		hs := matches(f, sessionPatterns, 0)
		if len(hs) == 0 {
			return Finding{}, false
		}
		return rules.NewFinding("W024", f.Path, hs[0].Line, fmt.Sprintf("%s uses session state on the database connection (%s), which the pooled connection does not keep between statements.", f.Path, strings.Trim(strings.TrimSpace(hs[0].Name), "\"'`"))), true
	})}
}

func migrationFile(p string) bool {
	return strings.Contains(strings.ToLower(p), "migrat") || strings.HasPrefix(p, "alembic/") || strings.Contains(p, "/alembic/")
}

func directWorkerFile(m manifest.Manifest, p string) bool {
	if !m.DirectWorkers() {
		return false
	}
	lower := strings.ToLower(p)
	if strings.Contains(lower, "worker") || strings.Contains(lower, "job") || strings.Contains(lower, "queue") {
		return true
	}
	stem := func(s string) string { b := path.Base(s); return strings.TrimSuffix(b, path.Ext(b)) }
	for _, w := range m.Workers {
		if w.Database != manifest.WorkerDirect {
			continue
		}
		for _, word := range strings.Fields(w.Command) {
			if strings.Contains(word, ".") && strings.ToLower(stem(word)) == stem(lower) {
				return true
			}
		}
	}
	return false
}

var functionIDPatterns = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {regexp.MustCompile(`(?s)createFunction\(\s*\{.{0,300}?\bid\s*:\s*["'` + "`" + `]([^"'` + "`" + `]+)["'` + "`" + `]`)},
	stack.PY: {regexp.MustCompile(`(?s)create_function\(.{0,300}?\bfn_id\s*=\s*["']([^"']+)["']`)},
	stack.GO: {regexp.MustCompile(`(?s)FunctionOpts\{.{0,300}?\bID\s*:\s*"([^"]+)"`)},
}

func w043(r Repo, _ Context) outcome {
	if len(r.Manifest.Functions) == 0 {
		return outcome{}
	}
	ids := lo.Keyify(lo.FlatMap(serverCode(r), func(f File, _ int) []string {
		return lo.Map(matches(f, functionIDPatterns[stack.LangOf(f.Path)], 1), func(h hit, _ int) string { return h.Name })
	}))
	if len(ids) == 0 {
		return skip("W043", "no function id was found in code (createFunction({ id }), create_function(fn_id=), FunctionOpts{ID:})")
	}
	found := strings.Join(slices.Sorted(maps.Keys(ids)), ", ")
	return outcome{findings: lo.FilterMap(r.Manifest.Functions, func(fn manifest.Function, i int) (Finding, bool) {
		if _, ok := ids[fn.Name]; ok {
			return Finding{}, false
		}
		return rules.NewFinding("W043", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/functions/%d/name", i)), fmt.Sprintf("Function %s is declared in whisk.yaml, but no function in code has that id (found: %s), so it is never registered.", fn.Name, found)), true
	})}
}

func w064(r Repo, _ Context) outcome {
	if len(r.Manifest.Build.Secrets) == 0 {
		return outcome{}
	}
	names := dockerfiles(r)
	if len(names) == 0 {
		return skip("W064", "no Dockerfile; the build uses Railpack, which reads build secrets itself")
	}
	return outcome{findings: lo.FilterMap(r.Manifest.Build.Secrets, func(name string, i int) (Finding, bool) {
		if mountsSecret(r.parsed.dockerfile, name) {
			return Finding{}, false
		}
		return rules.NewFinding("W064", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/build/secrets/%d", i)), fmt.Sprintf("Build secret %s is not mounted by any RUN in %s, so the build never sees it.", name, names[0])), true
	})}
}

var identityPatterns = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`(?i)\.header\(\s*["']authorization["']\s*\)`),
		regexp.MustCompile(`(?i)\bheaders\.authorization\b`),
		regexp.MustCompile(`(?i)\bheaders\[\s*["']authorization["']\s*\]`),
		regexp.MustCompile(`(?i)\b(?:req|request|c\.req)\.headers\.get\(\s*["']authorization["']\s*\)`),
		regexp.MustCompile(`\bjwt\.verify\(|\bjwtVerify\(`),
	},
	stack.PY: {
		regexp.MustCompile(`(?i)\brequest\.headers\.get\(\s*["']authorization["']`),
		regexp.MustCompile(`(?i)\brequest\.headers\[\s*["']authorization["']\s*\]`),
		regexp.MustCompile(`(?i)\bHTTP_AUTHORIZATION\b`),
		regexp.MustCompile(`\bjwt\.decode\(`),
	},
	stack.GO: {
		regexp.MustCompile(`(?i)\b(?:r|req|request)\.Header\.Get\(\s*"authorization"\s*\)`),
		regexp.MustCompile(`\bjwt\.Parse(?:WithClaims)?\(`),
	},
}

func w092(r Repo, _ Context) outcome {
	return outcome{findings: lo.FilterMap(serverCode(r), func(f File, _ int) (Finding, bool) {
		h, ok := lo.Find(matches(f, identityPatterns[stack.LangOf(f.Path)], 0), func(h hit) bool { return !assigns(f.Content, h) })
		if !ok {
			return Finding{}, false
		}
		return rules.NewFinding("W092", f.Path, h.Line, fmt.Sprintf("%s reads who the caller is from %s; the platform's X-Whisk-* headers are the only identity it vouches for.", f.Path, strings.TrimSpace(h.Name))), true
	})}
}

func assigns(content []byte, h hit) bool {
	lines := strings.Split(string(content), "\n")
	if h.Line < 1 || h.Line > len(lines) {
		return false
	}
	line := lines[h.Line-1]
	i := strings.Index(line, h.Name)
	if i < 0 {
		return false
	}
	rest := strings.TrimSpace(line[i+len(h.Name):])
	return strings.HasPrefix(rest, "=") && !strings.HasPrefix(rest, "==")
}

type outsideService struct {
	lang     stack.Lang
	pattern  *regexp.Regexp
	instead  string
	category string
}

var outsideServices = []outsideService{
	{stack.JS, regexp.MustCompile(`(?:from\s+|require\(\s*|import\s+)["'](@auth0/[\w.-]+|auth0|@clerk/[\w.-]+|next-auth|@auth/core|@supabase/auth-js|@supabase/auth-helpers-[\w-]+|firebase/auth|lucia)["']`), "the platform's login and X-Whisk-* headers (skill §4)", "sign-in"},
	{stack.JS, regexp.MustCompile(`(?:from\s+|require\(\s*|import\s+)["'](nodemailer|@sendgrid/mail|resend|mailgun\.js|mailgun-js|postmark|@aws-sdk/client-ses)["']`), "email: true (skill §9)", "email"},
	{stack.JS, regexp.MustCompile(`(?:from\s+|require\(\s*|import\s+)["'](@upstash/redis|@upstash/ratelimit)["']`), "kv: true (skill §9)", "cache"},
	{stack.PY, regexp.MustCompile(`(?m)^\s*(?:from|import)\s+(auth0|clerk_backend_api|flask_login|allauth)\b`), "the platform's login and X-Whisk-* headers (skill §4)", "sign-in"},
	{stack.PY, regexp.MustCompile(`(?m)^\s*(?:from|import)\s+(smtplib|sendgrid|resend|postmarker|mailgun)\b`), "email: true (skill §9)", "email"},
	{stack.PY, regexp.MustCompile(`(?m)^\s*(?:from|import)\s+(upstash_redis)\b`), "kv: true (skill §9)", "cache"},
	{stack.GO, regexp.MustCompile(`^(?:github\.com/clerk/[\w./-]+|github\.com/auth0/[\w./-]+|github\.com/markbates/goth)$`), "the platform's login and X-Whisk-* headers (skill §4)", "sign-in"},
	{stack.GO, regexp.MustCompile(`^(?:net/smtp|github\.com/sendgrid/[\w./-]+|github\.com/resend/[\w./-]+|github\.com/wneessen/go-mail|gopkg\.in/gomail\.v2)$`), "email: true (skill §9)", "email"},
	{stack.GO, regexp.MustCompile(`^github\.com/upstash/[\w./-]+$`), "kv: true (skill §9)", "cache"},
}

type serviceUse struct {
	service outsideService
	hit     hit
}

func w093(r Repo, _ Context) outcome {
	uses := lo.FlatMap(serverCode(r), func(f File, _ int) []serviceUse {
		lang := stack.LangOf(f.Path)
		spoken := lo.Filter(outsideServices, func(svc outsideService, _ int) bool { return svc.lang == lang })
		return lo.FlatMap(spoken, func(svc outsideService, _ int) []serviceUse {
			return lo.Map(serviceHits(r, f, lang, svc.pattern), func(h hit, _ int) serviceUse { return serviceUse{service: svc, hit: h} })
		})
	})
	return outcome{findings: lo.Map(lo.UniqBy(uses, func(u serviceUse) string { return u.hit.Name }), func(u serviceUse, _ int) Finding {
		return rules.NewFinding("W093", u.hit.File, u.hit.Line, fmt.Sprintf("%s uses %s for %s, which Whisk already provides: use %s.", u.hit.File, u.hit.Name, u.service.category, u.service.instead))
	})}
}

func serviceHits(r Repo, f File, lang stack.Lang, pattern *regexp.Regexp) []hit {
	if lang == stack.GO {
		return goImports(r, f, pattern)
	}
	return matches(f, []*regexp.Regexp{pattern}, 1)
}

var customerScopePatterns = []*regexp.Regexp{
	regexp.MustCompile(`\b(?:scopeFor|canSee|canChange|scope_for|can_see|can_change|ScopeFor)\(`),
	regexp.MustCompile(`\.(?:CanSee|CanChange)\(`),
	regexp.MustCompile(`(?:===?|!==?)\s*["']customer["']|["']customer["']\s*(?:===?|!==?)`),
}

func helperModule(p string) bool {
	switch path.Base(p) {
	case "whisk.ts", "whisk.js", "whisk.py", "whisk.go", "whisk_shell.go":
		return true
	}
	return false
}

func w094(r Repo, _ Context) outcome {
	if r.Manifest.CustomerIdentity != "app" && r.Manifest.CustomerIdentity != "org" {
		return outcome{}
	}
	for _, f := range serverCode(r) {
		if !helperModule(f.Path) && len(matches(f, customerScopePatterns, 0)) > 0 {
			return outcome{}
		}
	}
	return one("W094", manifestFile, yamlLine(r.ManifestNode, "/customer_identity"), fmt.Sprintf("customer_identity is %s, but no code limits what a customer sees to the signed-in person, so one customer may read another's records.", r.Manifest.CustomerIdentity))
}

func promotedNow(c Context) bool { return c.Validation != nil && c.Validation.Promoted }

func w179(r Repo, _ Context) outcome {
	if !yamlHas(r.ManifestNode, "promoted") {
		return outcome{}
	}
	return one("W179", manifestFile, yamlLine(r.ManifestNode, "/promoted"), "whisk.yaml says promoted, which Whisk does not read: whether the app is a Promoted app is set on its page in the dashboard.")
}

type staticFolder struct {
	index int
	dir   string
}

func staticFolders(m manifest.Manifest) []staticFolder {
	return lo.FilterMap(m.Static, func(s manifest.Static, i int) (staticFolder, bool) {
		dir := strings.Trim(path.Clean(filepath.ToSlash(s.Dir)), "/")
		return staticFolder{index: i, dir: dir}, dir != "" && dir != "."
	})
}

func missingStatic(r Repo, folders []staticFolder, onDisk []bool) outcome {
	return outcome{findings: lo.FilterMap(folders, func(f staticFolder, i int) (Finding, bool) {
		why := staticProblem(r.Files, f.dir, r.IsGit && r.GitOK, onDisk[i])
		if why == "" {
			return Finding{}, false
		}
		return rules.NewFinding("W004", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/static/%d/dir", f.index)), fmt.Sprintf("static folder %s %s; static files are read from the commit, not from the build.", f.dir, why)), true
	})}
}
