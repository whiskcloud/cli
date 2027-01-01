package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/words"

	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract"
	"github.com/whisk-run/contract/connect"
	rules "github.com/whisk-run/contract/doctor"
	"github.com/whisk-run/contract/graph"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/ownsignin"
	"github.com/whisk-run/contract/routes"
)

type Finding = rules.Finding

type Context struct {
	Validation  *api.Validation
	Packages    *api.Packages
	LockCheck   *api.PackageCheck
	BoundGitURL string
}

const RepoWarnBytes = 500 << 20

type outcome struct {
	findings []Finding
	skipped  []string
}

func one(id, file string, line int, message string) outcome {
	return outcome{findings: []Finding{rules.NewFinding(id, file, line, message)}}
}

func skip(id, why string) outcome { return outcome{skipped: []string{id + ": skipped, " + why}} }

type rule struct {
	id            string
	needsManifest bool
	run           func(Repo, Context) outcome
}

var ruleTable = []rule{
	{"W001", false, w001},
	{"W002", false, w002},
	{"W003", true, w003},
	{"W004", true, w004},
	{"W005", true, w005},
	{"W006", false, w006},
	{"W010", false, w010},
	{"W011", false, w011},
	{"W020", false, w020},
	{"W021", false, w021},
	{"W022", true, w022},
	{"W023", false, w023},
	{"W024", false, w024},
	{"W030", true, w030},
	{"W031", true, w031},
	{"W032", true, w032},
	{"W040", true, w040},
	{"W041", true, w041},
	{"W042", true, w042},
	{"W043", true, w043},
	{"W050", true, w050},
	{"W052", true, w052},
	{"W053", true, w053},
	{"W060", false, w060},
	{"W061", false, w061},
	{"W062", true, w062},
	{"W063", false, w063},
	{"W064", true, w064},
	{"W070", false, w070},
	{"W080", true, w080},
	{"W090", false, w090},
	{"W092", false, w092},
	{"W093", false, w093},
	{"W094", false, w094},
	{"W095", true, w095},
	{"W096", false, w096},
	{"W097", false, w097},
	{"W098", false, w098},
	{"W099", false, w099},
	{"W100", false, w100},
	{"W101", false, w101},
	{"W102", false, w102},
	{"W103", false, w103},
	{"W104", false, w104},
	{"W105", true, w105},
	{"W106", true, w106},
	{"W110", true, w110},
	{"W111", true, w111},
	{"W120", true, w120},
	{"W121", true, w121},
	{"W130", true, w130},
	{"W131", true, w131},
	{"W132", true, w132},
	{"W140", false, w140},
	{"W141", false, w141},
	{"W150", true, w150},
	{"W160", true, w160},
	{"W161", true, w161},
	{"W170", false, w170},
	{"W171", false, w171},
	{"W172", false, w172},
	{"W173", false, w173},
	{"W174", false, w174},
	{"W175", true, w175},
	{"W176", true, w176},
	{"W177", false, w177},
	{"W178", false, w178},
	{"W179", true, w179},
	{"W180", true, w180},
	{"W181", false, w181},
	{"W182", false, w182},
	{"W183", true, w183},
}

const manifestFile = "whisk.yaml"

func w001(r Repo, _ Context) outcome {
	switch {
	case !r.HasManifest:
		return missingManifest(r.Files)
	case slices.ContainsFunc(r.Files, func(f File) bool { return f.Path == manifestFile && f.UTF16 }):
		return one("W001", manifestFile, 0, "whisk.yaml is saved as UTF-16, and the platform reads it as UTF-8: save it as UTF-8 (in PowerShell, Set-Content -Encoding utf8, or choose UTF-8 in the editor).")
	case r.ManifestNode == nil:
		line, msg := yamlFailure(r.ManifestErr)
		return one("W001", manifestFile, line, msg)
	}
	return outcome{}
}

func missingManifest(files []File) outcome {
	if slices.ContainsFunc(files, func(f File) bool { return f.Path == manifestFile && f.Binary }) {
		return one("W001", manifestFile, 0, "whisk.yaml is there but is not text this can read: save it as UTF-8 (in PowerShell, Set-Content -Encoding utf8, or write it from the editor as UTF-8).")
	}
	misplaced := lo.FilterMap(files, func(f File, _ int) (string, bool) {
		base := path.Base(f.Path)
		return " Found " + f.Path + " instead; the file must be exactly whisk.yaml at the root.", (base == "whisk.yaml" || base == "whisk.yml") && f.Path != manifestFile
	})
	return one("W001", "", 0, "whisk.yaml is missing from the repository root."+strings.Join(misplaced, ""))
}

var reYAMLLine = regexp.MustCompile(`line (\d+)`)

func yamlFailure(err error) (int, string) {
	if err == nil {
		return 0, "whisk.yaml does not parse as YAML."
	}
	msg := "whisk.yaml does not parse as YAML: " + err.Error()
	m := reYAMLLine.FindStringSubmatch(msg)
	if m == nil {
		return 0, msg
	}
	line, _ := strconv.Atoi(m[1])
	return line, msg
}

var reWebhookSecret = regexp.MustCompile(`^/webhooks/\d+/secret$`)

func w002(r Repo, _ Context) outcome {
	if !r.HasManifest || r.ManifestNode == nil || r.ManifestErr == nil {
		return outcome{}
	}
	return outcome{findings: lo.Map(r.parsed.manifestProblems, func(p problem, _ int) Finding {
		line := yamlLine(r.ManifestNode, p.Path)
		if reWebhookSecret.MatchString(p.Path) && strings.Contains(p.Message, "not listed under secrets") {
			return rules.NewFinding("W051", manifestFile, line, p.Message+".")
		}
		return rules.NewFinding("W002", manifestFile, line, p.Path+": "+p.Message)
	})}
}

func w003(r Repo, c Context) outcome {
	if r.Binding == nil {
		return skip("W003", "the directory is not bound to an app (.whisk/app.json is absent)")
	}
	if r.Manifest.Name != r.Binding.App && !takesName(c, r.Manifest.Name) {
		return one("W003", manifestFile, yamlLine(r.ManifestNode, "/name"), fmt.Sprintf("name is %q but .whisk/app.json binds this directory to app %q.", r.Manifest.Name, r.Binding.App))
	}
	return outcome{}
}

func takesName(c Context, name string) bool {
	return c.Validation != nil && slices.Contains(c.Validation.Names, name)
}

func bindingTracked(r Repo) bool {
	if r.Binding == nil {
		return false
	}
	for _, f := range r.Files {
		if f.Path == config.BindingPath {
			return f.Tracked
		}
	}
	return false
}

func bindsRemote(r Repo) bool { return bindingTracked(r) && r.WhiskRemote != "" }

func w006(r Repo, c Context) outcome {
	switch {
	case !bindingTracked(r):
		return outcome{}
	case r.WhiskRemote == "":
		return outcome{}
	case c.BoundGitURL == "":
		return skip("W006", "the platform was not asked for the bound app's repository")
	}
	if !gitcmd.RemoteDisagrees(r.WhiskRemote, c.BoundGitURL) {
		return outcome{}
	}
	ref := r.Binding.Org + "/" + r.Binding.App
	return one("W006", config.BindingPath, 0, fmt.Sprintf("%s is committed and binds this directory to %s, but the git remote whisk points at %s, which is not that app's repository.", config.BindingPath, ref, r.parsed.remote))
}

func w010(r Repo, _ Context) outcome {
	if r.secrets.err != nil {
		return skip("W010", r.secrets.err.Error())
	}
	return outcome{findings: lo.Map(r.secrets.hits, func(h secretHit, _ int) Finding {
		return rules.NewFinding("W010", h.File, h.Line, fmt.Sprintf("A value matching the %s rule is in %s line %d.", h.Rule, h.File, h.Line))
	})}
}

func w011(r Repo, _ Context) outcome {
	return outcome{findings: lo.FilterMap(r.Files, func(f File, _ int) (Finding, bool) {
		if f.Tracked && localDevFile(f.Path) {
			return rules.NewFinding("W011", f.Path, 0, f.Path+" "+carried(r)+"; .whisk/dev/ holds whisk dev's local files, secrets.env among them, and must not be committed."), true
		}
		base := path.Base(f.Path)
		if !f.Tracked || (base != ".env" && !strings.HasPrefix(base, ".env.")) {
			return Finding{}, false
		}
		if base == ".env.example" && envExampleClean(f.Content) {
			return Finding{}, false
		}
		return rules.NewFinding("W011", f.Path, 0, f.Path+" is tracked by git; environment files hold values and must not be committed."), true
	})}
}

func localDevFile(p string) bool { return strings.HasPrefix(p, ".whisk/dev/") }

func carried(r Repo) string {
	if r.IsGit && r.GitOK {
		return "is tracked by git"
	}
	return "is not git-ignored, so a commit would carry it"
}

func w020(r Repo, _ Context) outcome {
	if len(r.Stack.Langs) == 0 && len(dockerfiles(r)) == 0 {
		return skip("W020", "no language doctor understands was detected")
	}
	loopback := lo.Map(loopbackListens(r), func(h hit, _ int) Finding {
		return rules.NewFinding("W020", h.File, h.Line, "The app listens on the loopback interface; listen on all interfaces (0.0.0.0) so the platform can reach it.")
	})
	if ok, _ := portRead(r); !ok {
		return outcome{findings: slices.Concat([]Finding{rules.NewFinding("W020", "", 0, "PORT is not read from the environment; the app must listen on the port in PORT.")}, loopback)}
	}
	return outcome{findings: loopback}
}

func w021(r Repo, _ Context) outcome {
	return outcome{findings: lo.Map(writesOutsideTmp(r), func(h hit, _ int) Finding {
		return rules.NewFinding("W021", h.File, h.Line, "Files are written under a relative directory that disappears on redeploy: "+strings.TrimSpace(h.Name)+".")
	})}
}

func routesUnread(what string) string {
	return "doctor could not confirm " + what + " because it found no routes it can read. It reads " +
		"router calls (Express, Hono, Fastify and Koa app.get(\"/path\"); FastAPI, Flask and Django; " +
		"net/http, chi and gorilla), Next.js route files, and plain node:http checks " +
		"(req.url === \"/path\", case \"/path\":). Confirm the route by hand, or write it in one of those forms."
}

func w022(r Repo, _ Context) outcome {
	found, anyRouter := routeFound(r, r.Manifest.Health.Path, "GET")
	if found {
		return outcome{}
	}
	if !anyRouter {
		return skip("W022", routesUnread("a GET route for the health path "+r.Manifest.Health.Path))
	}
	return one("W022", manifestFile, yamlLine(r.ManifestNode, "/health/path"), fmt.Sprintf("No route for the health path %s was found in code.", r.Manifest.Health.Path))
}

var rePlatformName = regexp.MustCompile("`([A-Z][A-Z0-9_]+)`")

var reFirstCell = regexp.MustCompile("(?m)^\\|([^|\n]+)\\|")

func injectedNames(doc string) []string {
	return lo.FlatMap(reFirstCell.FindAllStringSubmatch(doc, -1), func(cell []string, _ int) []string {
		return lo.Map(rePlatformName.FindAllStringSubmatch(cell[1], -1), func(m []string, _ int) string { return m[1] })
	})
}

var platformSet = lo.Keyify(slices.Concat([]string{"NODE_ENV", "NEXT_RUNTIME", "PYTHONPATH", "HOME", "PATH", "WHISK_DEV"}, injectedNames(contract.EnvironmentDoc)))

func isPlatformName(n string) bool {
	_, injected := platformSet[n]
	return injected || strings.HasPrefix(n, "WHISK_") || strings.HasPrefix(n, "INNGEST_")
}

func declaredNames(r Repo) map[string]bool {
	names := slices.Concat(r.Manifest.Secrets, r.Manifest.Build.Secrets, slices.Sorted(maps.Keys(r.Manifest.Env)))
	return lo.SliceToMap(names, func(n string) (string, bool) { return n, true })
}

func w030(r Repo, _ Context) outcome {
	declared := declaredNames(r)
	owners := r.parsed.keyOwners
	undeclared := lo.Filter(lo.FlatMap(r.AllCode(), func(f File, _ int) []hit { return envReads(f) }), func(h hit, _ int) bool {
		_, owned := owners[h.Name]
		return !declared[h.Name] && !owned && !isPlatformName(h.Name)
	})
	return outcome{findings: lo.Map(lo.UniqBy(undeclared, func(h hit) string { return h.Name }), func(h hit, _ int) Finding {
		return rules.NewFinding("W030", h.File, h.Line, h.Name+" is read from the environment but not declared.")
	})}
}

func w031(r Repo, _ Context) outcome {
	named := slices.Concat(
		lo.FlatMap(r.AllCode(), func(f File, _ int) []string {
			return lo.Map(slices.Concat(envReads(f), nameLiterals(f)), func(h hit, _ int) string { return h.Name })
		}),
		lo.Map(r.Manifest.Webhooks, func(w manifest.Webhook, _ int) string { return w.Secret }),
		r.Manifest.Build.Secrets,
	)
	read := lo.Keyify(named)
	return outcome{findings: lo.FilterMap(r.Manifest.Secrets, func(n string, i int) (Finding, bool) {
		if _, ok := read[n]; ok {
			return Finding{}, false
		}
		return rules.NewFinding("W031", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/secrets/%d", i)), n+" is declared under secrets but never read in code."), true
	})}
}

func connectionKeyOwners(m manifest.Manifest) map[string][]string {
	names := make([]string, 0, len(m.Connections))
	for name := range m.Connections {
		names = append(names, name)
	}
	sort.Strings(names)
	out := map[string][]string{}
	for _, name := range names {
		for _, n := range connect.Secrets(m.Connections[name]) {
			out[n] = append(out[n], name)
		}
	}
	return out
}

func connectionKeyReads(owners map[string][]string, hits []hit) []hit {
	owned := lo.Filter(hits, func(h hit, _ int) bool {
		_, ok := owners[h.Name]
		return ok
	})
	return slices.Concat(lo.UniqBy(owned, func(h hit) string { return h.Name }))
}

func connectionKeyMessage(name string, connections []string) string {
	return fmt.Sprintf("%s is read from the environment, but it is a key of %s: Whisk's broker holds it and it never reaches the app.", name, theConnections(connections))
}

func theConnections(connections []string) string {
	if len(connections) > 1 {
		return "the connections " + strings.Join(connections, ", ")
	}
	return "the connection " + connections[0]
}

func w032(r Repo, _ Context) outcome {
	owners := r.parsed.keyOwners
	if len(owners) == 0 {
		return outcome{}
	}
	hits := lo.FlatMap(r.AllCode(), func(f File, _ int) []hit { return envReads(f) })
	return outcome{findings: lo.Map(connectionKeyReads(owners, hits), func(h hit, _ int) Finding {
		return rules.NewFinding("W032", h.File, h.Line, connectionKeyMessage(h.Name, owners[h.Name]))
	})}
}

type parsedGraph struct {
	Function string
	File     string
	Graph    graph.Graph
	Node     *yaml.Node
}

type graphRead struct {
	graph    *parsedGraph
	findings []Finding
}

func graphs(r Repo) ([]parsedGraph, outcome) {
	reads := r.parsed.graphs
	ok := lo.FilterMap(reads, func(g graphRead, _ int) (parsedGraph, bool) {
		if g.graph == nil {
			return parsedGraph{}, false
		}
		return *g.graph, true
	})
	return ok, outcome{findings: lo.FlatMap(reads, func(g graphRead, _ int) []Finding { return g.findings })}
}

func missingGraphRead(fn manifest.Function, line int) graphRead {
	return graphRead{findings: []Finding{rules.NewFinding("W040", manifestFile, line, fmt.Sprintf("Function %s names graph %s, which does not exist.", fn.Name, fn.Graph))}}
}

func brokenGraphRead(fn manifest.Function, broken []problem, node *yaml.Node) graphRead {
	return graphRead{findings: lo.Map(broken, func(p problem, _ int) Finding {
		return rules.NewFinding("W040", fn.Graph, yamlLine(node, p.Path), p.Path+": "+p.Message)
	})}
}

func w040(r Repo, _ Context) outcome {
	_, out := graphs(r)
	return out
}

func w041(r Repo, _ Context) outcome {
	parsed, _ := graphs(r)
	return outcome{findings: lo.FlatMap(parsed, func(pg parsedGraph, _ int) []Finding {
		return lo.FilterMap(pg.Graph.Steps, func(s graph.Step, i int) (Finding, bool) {
			if s.IsDecision() || literalFound(r, s.ID) || builtNameFound(r, s.ID) {
				return Finding{}, false
			}
			return rules.NewFinding("W041", pg.File, yamlLine(pg.Node, fmt.Sprintf("/steps/%d/id", i)), fmt.Sprintf("Step %s of %s is not found as a string literal in code.", s.ID, pg.Function)), true
		})
	})}
}

func w042(r Repo, _ Context) outcome {
	parsed, _ := graphs(r)
	if len(r.Manifest.Functions) == 0 {
		return outcome{}
	}
	declared := lo.Keyify(lo.FlatMap(parsed, func(pg parsedGraph, _ int) []string {
		return lo.Map(pg.Graph.Steps, func(s graph.Step, _ int) string { return s.ID })
	}))
	unknown := lo.Filter(lo.FlatMap(r.AllCode(), func(f File, _ int) []hit { return stepCalls(f) }), func(h hit, _ int) bool {
		_, ok := declared[h.Name]
		return !ok
	})
	return outcome{findings: lo.Map(lo.UniqBy(unknown, func(h hit) string { return h.Name }), func(h hit, _ int) Finding {
		return rules.NewFinding("W042", h.File, h.Line, fmt.Sprintf("Step %q is used in code but is not in any declared graph.", h.Name))
	})}
}

type deliveryCheck struct {
	route            deliveryRoute
	found, anyRouter bool
}

func w050(r Repo, _ Context) outcome {
	checks := lo.Map(deliveryRoutes(r.Manifest), func(d deliveryRoute, _ int) deliveryCheck {
		found, anyRouter := routeFound(r, d.handler, "POST")
		return deliveryCheck{route: d, found: found, anyRouter: anyRouter}
	})
	if i := slices.IndexFunc(checks, func(c deliveryCheck) bool { return !c.found && !c.anyRouter }); i >= 0 {
		return skip("W050", routesUnread(fmt.Sprintf("a POST route for %s at %s", checks[i].route.what, checks[i].route.handler)))
	}
	return outcome{findings: lo.FilterMap(checks, func(c deliveryCheck, _ int) (Finding, bool) {
		if c.found {
			return Finding{}, false
		}
		return rules.NewFinding("W050", manifestFile, yamlLine(r.ManifestNode, c.route.pointer), fmt.Sprintf("No POST route for %s at %s was found in code.", c.route.what, c.route.handler)), true
	})}
}

type deliveryRoute struct{ what, handler, pointer string }

func deliveryRoutes(m manifest.Manifest) []deliveryRoute {
	hooks := lo.Map(m.Webhooks, func(w manifest.Webhook, i int) deliveryRoute {
		return deliveryRoute{what: "webhook " + w.Name, handler: w.Handler, pointer: fmt.Sprintf("/webhooks/%d/handler", i)}
	})
	if m.Inbox == nil {
		return hooks
	}
	return slices.Concat(hooks, []deliveryRoute{{what: "the inbox", handler: m.Inbox.Handler, pointer: "/inbox/handler"}})
}

var deliveryCheckPattern = regexp.MustCompile(`\bdeliveries\.(?:Handle|handle)\b|X-Whisk-Delivery-Signature`)

func w053(r Repo, _ Context) outcome {
	return outcome{findings: lo.FilterMap(deliveryRoutes(r.Manifest), func(d deliveryRoute, _ int) (Finding, bool) {
		files := routeFiles(r, d.handler, "POST")
		if len(files) == 0 || slices.ContainsFunc(files, func(f File) bool { return deliveryCheckPattern.Match(f.Content) }) {
			return Finding{}, false
		}
		return rules.NewFinding("W053", manifestFile, yamlLine(r.ManifestNode, d.pointer), fmt.Sprintf("The handler for %s at %s (%s) does not verify X-Whisk-Delivery-Signature.", d.what, d.handler, files[0].Path)), true
	})}
}

func w052(r Repo, _ Context) outcome {
	service := deliveredToItself(r.Manifest)
	return outcome{findings: lo.FilterMap(r.Manifest.Routes.Public, func(p string, i int) (Finding, bool) {
		s, ok := lo.Find(service, func(s string) bool { return p == s || routes.Match(p, s) })
		if !ok {
			return Finding{}, false
		}
		return rules.NewFinding("W052", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/routes/public/%d", i)), fmt.Sprintf("routes.public entry %s covers %s, which the platform delivers to itself.", p, s)), true
	})}
}

func deliveredToItself(m manifest.Manifest) []string {
	if len(m.Functions) == 0 {
		return m.ServiceRoutes()[1:]
	}
	return m.ServiceRoutes()
}

func w060(r Repo, _ Context) outcome {
	names := dockerfiles(r)
	if len(names) == 0 {
		return skip("W060", "no Dockerfile; the build uses Railpack")
	}
	name := names[0]
	return finalStageProblems(name, instructions(r))
}

func finalStageProblems(name string, ins []string) outcome {
	from := lo.Reduce(ins, func(at int, line string, i int) int { return lo.Ternary(strings.HasPrefix(line, "FROM "), i, at) }, 0)
	final := ins[from:]
	users := lo.FilterMap(final, func(line string, _ int) (string, bool) {
		fields := strings.Fields(line)
		if fields[0] != "USER" || len(fields) < 2 {
			return "", false
		}
		return fields[1], true
	})
	user, _ := lo.Last(users)
	return outcome{findings: slices.Concat(rootUser(name, user), unservedPort(name, slices.ContainsFunc(final, servesPort)))}
}

func servesPort(line string) bool {
	switch strings.Fields(line)[0] {
	case "EXPOSE":
		return strings.Contains(line, "8080")
	case "CMD", "ENTRYPOINT":
		return strings.Contains(line, "$PORT") || strings.Contains(line, "${PORT")
	}
	return false
}

func rootUser(name, user string) []Finding {
	switch strings.SplitN(user, ":", 2)[0] {
	case "":
		return []Finding{rules.NewFinding("W060", name, 0, "The Dockerfile has no USER instruction in its final stage, so the container runs as root.")}
	case "root", "0":
		return []Finding{rules.NewFinding("W060", name, 0, "The Dockerfile's final USER is root.")}
	}
	return nil
}

func unservedPort(name string, served bool) []Finding {
	if served {
		return nil
	}
	return []Finding{rules.NewFinding("W060", name, 0, "The Dockerfile neither exposes 8080 nor reads PORT in CMD or ENTRYPOINT.")}
}

func w062(r Repo, _ Context) outcome {
	names := dockerfiles(r)
	if len(names) == 0 {
		return skip("W062", "no Dockerfile; the build uses Railpack")
	}
	migrate := strings.TrimSpace(r.Manifest.Migrate)
	if migrate == "" {
		return skip("W062", "no migrate command")
	}
	image := finalImage(instructions(r))
	if !shellless(image) {
		return outcome{}
	}
	if why := needsShell(migrate); why != "" {
		return one("W062", manifestFile, yamlLine(r.ManifestNode, "/migrate"),
			fmt.Sprintf("migrate %q %s, but the final image %s has no shell or package manager.", migrate, why, image))
	}
	return outcome{}
}

func finalImage(ins []string) string {
	images := lo.FilterMap(ins, func(line string, _ int) (string, bool) {
		fields := strings.Fields(line)
		if fields[0] != "FROM" {
			return "", false
		}
		return lo.Find(fields[1:], func(f string) bool { return !strings.HasPrefix(f, "--") })
	})
	image, _ := lo.Last(images)
	return image
}

func shellless(image string) bool {
	name, _, _ := strings.Cut(image, "@")
	return name == "scratch" || (strings.HasPrefix(name, "gcr.io/distroless/") && !strings.Contains(name, ":debug"))
}

func needsShell(command string) string {
	switch strings.Fields(command)[0] {
	case "npm", "npx", "yarn", "pnpm", "bun":
		return "runs " + strings.Fields(command)[0]
	case "sh", "bash", "/bin/sh", "/bin/bash":
		return "runs a shell"
	}
	if strings.ContainsAny(command, "&|;<>$`*") {
		return "uses shell syntax"
	}
	return ""
}

func w063(r Repo, c Context) outcome {
	if c.Packages == nil {
		return skip("W063", "the platform was not asked for the app's package scan")
	}
	if !c.Packages.Included {
		return outcome{}
	}
	findings := slices.Concat(lockFindings(c), scanFindings(c))
	return outcome{findings: lo.FilterMap(toFix(findings), func(g packageGroup, _ int) (Finding, bool) {
		if !onlyInImage(g.PackageFinding) && c.LockCheck == nil && !stillPinned(r.Read(g.Path), g.Path, g.Package, g.Version) {
			return Finding{}, false
		}
		return vulnerable(g), true
	})}
}

func lockFindings(c Context) []api.PackageFinding {
	if c.LockCheck == nil {
		return nil
	}
	return withLiveReach(c.LockCheck.Findings, liveFindings(c.Packages.Scan))
}

func liveFindings(scan *api.PackageScan) []api.PackageFinding {
	if scan == nil {
		return nil
	}
	return scan.Findings
}

func scanFindings(c Context) []api.PackageFinding {
	if c.Packages.Scan == nil {
		return nil
	}
	return lo.Filter(c.Packages.Scan.Findings, func(f api.PackageFinding, _ int) bool { return onlyInImage(f) || c.LockCheck == nil })
}

func onlyInImage(f api.PackageFinding) bool { return f.Where == "image" && f.Ecosystem == "" }

func vulnerable(g packageGroup) Finding {
	file, where := vulnerableAt(g)
	return rules.NewFinding("W063", file, 0, fmt.Sprintf("%s %s in %s has %d known %s vulnerabilit%s (%s); %s fixes %s.",
		g.Package, g.Version, where, g.Count, g.Severity, plural(g.Count, "y", "ies"), g.ID, g.Fixed, plural(g.Count, "it", "them")))
}

func vulnerableAt(g packageGroup) (file, where string) {
	if onlyInImage(g.PackageFinding) {
		return "Dockerfile", "the live image"
	}
	return g.Path, "the lockfile"
}

type packageGroup struct {
	api.PackageFinding
	Count int
}

func toFix(fs []api.PackageFinding) []packageGroup {
	fixable := lo.Filter(fs, func(f api.PackageFinding, _ int) bool {
		return (f.Severity == "critical" || f.Severity == "high") && f.Fixed != "" && !f.Reach.NotCalled()
	})
	byPackage := lo.GroupBy(fixable, packageKey)
	return lo.Map(lo.UniqBy(fixable, packageKey), func(first api.PackageFinding, _ int) packageGroup {
		group := byPackage[packageKey(first)]
		return lo.Reduce(group[1:], func(g packageGroup, f api.PackageFinding, _ int) packageGroup { return withAnother(g, f) }, packageGroup{PackageFinding: first, Count: 1})
	})
}

func packageKey(f api.PackageFinding) string {
	return string(f.Where) + "\x00" + f.Path + "\x00" + f.Package + "\x00" + f.Version
}

func withAnother(g packageGroup, f api.PackageFinding) packageGroup {
	worst := new(g.PackageFinding)
	if f.Severity == "critical" {
		worst.Severity = "critical"
	}
	if versionLess(worst.Fixed, f.Fixed) {
		worst.Fixed = f.Fixed
	}
	return packageGroup{PackageFinding: *worst, Count: g.Count + 1}
}

func withLiveReach(check, live []api.PackageFinding) []api.PackageFinding {
	judged := lo.Filter(live, func(f api.PackageFinding, _ int) bool {
		return !onlyInImage(f) && (f.Reach == api.ReachCalled || f.Reach == api.ReachNotCalled)
	})
	reach := lo.FromEntries(lo.FlatMap(judged, func(f api.PackageFinding, _ int) []lo.Entry[string, api.PackageReach] {
		return lo.Map(advisoryKeys(f), func(k string, _ int) lo.Entry[string, api.PackageReach] {
			return lo.Entry[string, api.PackageReach]{Key: k, Value: f.Reach}
		})
	}))
	return lo.Map(check, func(f api.PackageFinding, _ int) api.PackageFinding {
		k, ok := lo.Find(advisoryKeys(f), func(k string) bool {
			_, known := reach[k]
			return known
		})
		if !ok {
			return f
		}
		return withReach(f, reach[k])
	})
}

func advisoryKeys(f api.PackageFinding) []string {
	return lo.Map(slices.Concat([]string{f.ID}, f.Aliases), func(n string, _ int) string {
		return f.Path + "\x00" + f.Package + "\x00" + f.Version + "\x00" + n
	})
}

func withReach(f api.PackageFinding, r api.PackageReach) api.PackageFinding {
	reached := new(f)
	reached.Reach = r
	return *reached
}

func stillPinned(lock []byte, file, pkg, version string) bool {
	if lock == nil {
		return false
	}
	if path.Base(file) == "package-lock.json" {
		var l struct {
			Packages map[string]struct {
				Version string `json:"version"`
			} `json:"packages"`
		}
		if json.Unmarshal(lock, &l) == nil && l.Packages != nil {
			for k, v := range l.Packages {
				if (k == "node_modules/"+pkg || strings.HasSuffix(k, "/node_modules/"+pkg)) && v.Version == version {
					return true
				}
			}
			return false
		}
	}
	for _, line := range strings.Split(string(lock), "\n") {
		if strings.Contains(line, pkg) && strings.Contains(line, version) {
			return true
		}
	}
	return false
}

func versionLess(a, b string) bool {
	as, bs := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range min(len(as), len(bs)) {
		x, errA := strconv.Atoi(as[i])
		y, errB := strconv.Atoi(bs[i])
		if errA != nil || errB != nil {
			if as[i] != bs[i] {
				return as[i] < bs[i]
			}
			continue
		}
		if x != y {
			return x < y
		}
	}
	return len(as) < len(bs)
}

func plural(n int, one, many string) string {
	return words.Pick(n, one, many)
}

func w061(r Repo, _ Context) outcome {
	return outcome{findings: lo.FlatMap(r.Stack.Langs, func(lang stack.Lang, _ int) []Finding { return missingLockfile(r, lang) })}
}

func missingLockfile(r Repo, lang stack.Lang) []Finding {
	switch lang {
	case stack.JS:
		if !slices.ContainsFunc([]string{"package-lock.json", "pnpm-lock.yaml", "bun.lock", "bun.lockb", "yarn.lock"}, r.Has) {
			return []Finding{rules.NewFinding("W061", "package.json", 0, "package.json has no lockfile; commit package-lock.json, pnpm-lock.yaml, bun.lock or yarn.lock.")}
		}
	case stack.PY:
		return unpinnedPython(r)
	case stack.GO:
		if !r.Has("go.sum") && bytes.Contains(r.Read("go.mod"), []byte("require")) {
			return []Finding{rules.NewFinding("W061", "go.mod", 0, "go.mod declares requirements but go.sum is missing; run go mod tidy and commit it.")}
		}
	}
	return nil
}

func unpinnedPython(r Repo) []Finding {
	if r.Has("uv.lock") || r.Has("poetry.lock") || r.Has("pdm.lock") {
		return nil
	}
	if req := r.Read("requirements.txt"); req != nil && pinned(req) {
		return nil
	}
	file := lo.Ternary(r.Has("pyproject.toml"), "pyproject.toml", "requirements.txt")
	return []Finding{rules.NewFinding("W061", file, 0, "No Python lockfile; commit uv.lock, poetry.lock, pdm.lock or a requirements.txt with every version pinned.")}
}

func pinned(req []byte) bool {
	wanted := lo.FilterMap(strings.Split(string(req), "\n"), func(line string, _ int) (string, bool) {
		t := strings.TrimSpace(line)
		return t, t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "-")
	})
	return len(wanted) > 0 && !slices.ContainsFunc(wanted, func(t string) bool { return !strings.Contains(t, "==") && !strings.Contains(t, "@") })
}

func w070(r Repo, c Context) outcome {
	if !r.IsGit {
		return skip("W070", "not a git repository yet; whisk deploy creates one")
	}
	if !r.GitOK {
		return skip("W070", "git is not installed, so the packed size cannot be measured")
	}
	if r.Packed.Err != "" {
		return skip("W070", r.Packed.Err)
	}
	if r.Packed.Bytes <= RepoWarnBytes {
		return outcome{}
	}
	msg := fmt.Sprintf("The repository is %s packed. It counts towards the storage allowance, and every build clones it, which slows each deploy.", human(r.Packed.Bytes))
	return one("W070", "", 0, msg+largestWords(r.Packed.Largest))
}

func largestWords(blobs []blob) string {
	if len(blobs) == 0 {
		return ""
	}
	parts := lo.Map(blobs, func(b blob, _ int) string { return b.Path + " (" + human(b.Bytes) + ")" })
	return " Largest: " + strings.Join(parts, ", ") + "."
}

func w080(r Repo, c Context) outcome {
	if c.Validation == nil {
		if r.Binding == nil {
			return skip("W080", "the directory is not bound to an app, so the plan is unknown")
		}
		return skip("W080", "the platform was not asked, so the plan is unknown")
	}
	return outcome{findings: lo.Map(c.Validation.Unavailable, func(setting string, _ int) Finding {
		return rules.NewFinding("W080", manifestFile, yamlLine(r.ManifestNode, "/"+setting), fmt.Sprintf("%s needs a plan the org does not have (current plan: %s).", setting, c.Validation.Plan))
	})}
}

type Packed struct {
	Bytes   int64
	Largest []blob
	Err     string
}

type blob struct {
	Path  string
	Bytes int64
}

func human(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(b)/float64(1<<20))
	default:
		return fmt.Sprintf("%d KB", b/1024)
	}
}

type problem struct{ Path, Message string }

func problems(err error) []problem {
	var out []problem
	if ps, ok := errors.AsType[manifest.Problems](err); ok {
		for _, p := range ps {
			out = append(out, problem{p.Path, p.Message})
		}
	} else if ps, ok := errors.AsType[graph.Problems](err); ok {
		for _, p := range ps {
			out = append(out, problem{p.Path, p.Message})
		}
	} else {
		out = append(out, problem{"", err.Error()})
	}
	return out
}

func graphProblems(err error) []problem { return problems(err) }

func w090(r Repo, c Context) outcome {
	if promotedNow(c) {
		return skip("W090", "the app is a Promoted app, which may keep its own sign-in")
	}
	if isShop(r) {
		return skip("W090", "the app is a shop, which keeps its customers' sign-in")
	}
	return outcome{findings: lo.Map(passwordFields(r), func(h hit, _ int) Finding {
		return rules.NewFinding("W090", h.File, h.Line, fmt.Sprintf("%s line %d asks for a password; the platform signs people in, so the app never does.", h.File, h.Line))
	})}
}

func isShop(r Repo) bool { return ownsignin.Shop(r.Manifest.Commerce) }

func w106(r Repo, c Context) outcome {
	public := r.Manifest.Routes.Public
	switch {
	case !ownsignin.Keeps(public), len(passwordFields(r)) == 0:
		return outcome{}
	case promotedNow(c):
		return skip("W106", "the app is a Promoted app, which may keep its own sign-in")
	case isShop(r):
		return skip("W106", "the app is a shop, which keeps its customers' sign-in")
	}
	return one("W106", manifestFile, yamlLine(r.ManifestNode, catchAllPointer(public)), ownsignin.Message(r.Manifest.Name))
}

func ownSignin(r Repo) bool {
	return ownsignin.Keeps(r.Manifest.Routes.Public) && len(passwordFields(r)) > 0
}

func catchAllPointer(public []string) string {
	for i, p := range public {
		if routes.CoversAll([]string{p}) {
			return fmt.Sprintf("/routes/public/%d", i)
		}
	}
	return "/routes/public"
}
