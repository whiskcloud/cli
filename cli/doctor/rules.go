package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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

func (o outcome) add(id, file string, line int, message string) outcome {
	o.findings = append(o.findings, rules.NewFinding(id, file, line, message))
	return o
}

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
}

const manifestFile = "whisk.yaml"

func w001(r Repo, _ Context) outcome {
	if !r.HasManifest {
		msg := "whisk.yaml is missing from the repository root."
		for _, f := range r.Files {
			if f.Path == manifestFile && f.Binary {
				return one("W001", manifestFile, 0, "whisk.yaml is there but is not text this can read: save it as UTF-8 (in PowerShell, Set-Content -Encoding utf8, or write it from the editor as UTF-8).")
			}
			base := path.Base(f.Path)
			if (base == "whisk.yaml" || base == "whisk.yml") && f.Path != manifestFile {
				msg += " Found " + f.Path + " instead; the file must be exactly whisk.yaml at the root."
			}
		}
		return one("W001", "", 0, msg)
	}
	for _, f := range r.Files {
		if f.Path == manifestFile && f.UTF16 {
			return one("W001", manifestFile, 0, "whisk.yaml is saved as UTF-16, and the platform reads it as UTF-8: save it as UTF-8 (in PowerShell, Set-Content -Encoding utf8, or choose UTF-8 in the editor).")
		}
	}
	if r.ManifestNode == nil {
		line := 0
		msg := "whisk.yaml does not parse as YAML."
		if r.ManifestErr != nil {
			msg = "whisk.yaml does not parse as YAML: " + r.ManifestErr.Error()
			if m := regexp.MustCompile(`line (\d+)`).FindStringSubmatch(msg); m != nil {
				line, _ = strconv.Atoi(m[1])
			}
		}
		return one("W001", manifestFile, line, msg)
	}
	return outcome{}
}

var reWebhookSecret = regexp.MustCompile(`^/webhooks/\d+/secret$`)

func w002(r Repo, _ Context) outcome {
	if !r.HasManifest || r.ManifestNode == nil || r.ManifestErr == nil {
		return outcome{}
	}
	var out outcome
	for _, p := range problems(r.ManifestErr) {
		line := yamlLine(r.ManifestNode, p.Path)
		if reWebhookSecret.MatchString(p.Path) && strings.Contains(p.Message, "not listed under secrets") {
			out = out.add("W051", manifestFile, line, p.Message+".")
			continue
		}
		out = out.add("W002", manifestFile, line, p.Path+": "+p.Message)
	}
	return out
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
	return one("W006", config.BindingPath, 0, fmt.Sprintf("%s is committed and binds this directory to %s, but the git remote whisk points at %s, which is not that app's repository.", config.BindingPath, ref, gitcmd.Redact(r.WhiskRemote)))
}

func w010(r Repo, _ Context) outcome {
	hits, err := secretFindings(r)
	if err != nil {
		return skip("W010", err.Error())
	}
	var out outcome
	for _, h := range hits {
		out = out.add("W010", h.File, h.Line, fmt.Sprintf("A value matching the %s rule is in %s line %d.", h.Rule, h.File, h.Line))
	}
	return out
}

func w011(r Repo, _ Context) outcome {
	var out outcome
	for _, f := range r.Files {
		if f.Tracked && localDevFile(f.Path) {
			out = out.add("W011", f.Path, 0, f.Path+" "+carried(r)+"; .whisk/dev/ holds whisk dev's local files, secrets.env among them, and must not be committed.")
			continue
		}
		base := path.Base(f.Path)
		if !f.Tracked || (base != ".env" && !strings.HasPrefix(base, ".env.")) {
			continue
		}
		if base == ".env.example" && envExampleClean(f.Content) {
			continue
		}
		out = out.add("W011", f.Path, 0, f.Path+" is tracked by git; environment files hold values and must not be committed.")
	}
	return out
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
	var out outcome
	if ok, _ := portRead(r); !ok {
		out = out.add("W020", "", 0, "PORT is not read from the environment; the app must listen on the port in PORT.")
	}
	for _, h := range loopbackListens(r) {
		out = out.add("W020", h.File, h.Line, "The app listens on the loopback interface; listen on all interfaces (0.0.0.0) so the platform can reach it.")
	}
	return out
}

func w021(r Repo, _ Context) outcome {
	var out outcome
	for _, h := range writesOutsideTmp(r) {
		out = out.add("W021", h.File, h.Line, "Files are written under a relative directory that disappears on redeploy: "+strings.TrimSpace(h.Name)+".")
	}
	return out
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
	set := map[string]bool{}
	for _, n := range r.Manifest.Secrets {
		set[n] = true
	}
	for _, n := range r.Manifest.Build.Secrets {
		set[n] = true
	}
	for n := range r.Manifest.Env {
		set[n] = true
	}
	return set
}

func w030(r Repo, _ Context) outcome {
	declared := declaredNames(r)
	for n := range connectionKeyOwners(r.Manifest) {
		declared[n] = true
	}
	seen := map[string]bool{}
	var out outcome
	for _, f := range r.AllCode() {
		for _, h := range envReads(f) {
			if declared[h.Name] || isPlatformName(h.Name) || seen[h.Name] {
				continue
			}
			seen[h.Name] = true
			out = out.add("W030", h.File, h.Line, h.Name+" is read from the environment but not declared.")
		}
	}
	return out
}

func w031(r Repo, _ Context) outcome {
	read := map[string]bool{}
	for _, f := range r.AllCode() {
		for _, h := range append(envReads(f), nameLiterals(f)...) {
			read[h.Name] = true
		}
	}
	for _, w := range r.Manifest.Webhooks {
		read[w.Secret] = true
	}
	for _, n := range r.Manifest.Build.Secrets {
		read[n] = true
	}
	var out outcome
	for i, n := range r.Manifest.Secrets {
		if !read[n] {
			out = out.add("W031", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/secrets/%d", i)), n+" is declared under secrets but never read in code.")
		}
	}
	return out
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
	seen := map[string]bool{}
	var out []hit
	for _, h := range hits {
		if _, ok := owners[h.Name]; ok && !seen[h.Name] {
			seen[h.Name] = true
			out = append(out, h)
		}
	}
	return out
}

func connectionKeyMessage(name string, connections []string) string {
	which := "the connection " + connections[0]
	if len(connections) > 1 {
		which = "the connections " + strings.Join(connections, ", ")
	}
	return fmt.Sprintf("%s is read from the environment, but it is a key of %s: Whisk's broker holds it and it never reaches the app.", name, which)
}

func w032(r Repo, _ Context) outcome {
	owners := connectionKeyOwners(r.Manifest)
	if len(owners) == 0 {
		return outcome{}
	}
	var hits []hit
	for _, f := range r.AllCode() {
		hits = append(hits, envReads(f)...)
	}
	var out outcome
	for _, h := range connectionKeyReads(owners, hits) {
		out = out.add("W032", h.File, h.Line, connectionKeyMessage(h.Name, owners[h.Name]))
	}
	return out
}

type parsedGraph struct {
	Function string
	File     string
	Graph    graph.Graph
	Node     *yaml.Node
}

func graphs(r Repo) ([]parsedGraph, outcome) {
	var out outcome
	var ok []parsedGraph
	for i, fn := range r.Manifest.Functions {
		src := r.Read(fn.Graph)
		line := yamlLine(r.ManifestNode, fmt.Sprintf("/functions/%d/graph", i))
		if src == nil {
			out = out.add("W040", manifestFile, line, fmt.Sprintf("Function %s names graph %s, which does not exist.", fn.Name, fn.Graph))
			continue
		}
		g, err := graph.Parse(src)
		if err != nil {
			var node yaml.Node
			_ = yaml.Unmarshal(src, &node)
			for _, p := range graphProblems(err) {
				out = out.add("W040", fn.Graph, yamlLine(&node, p.Path), p.Path+": "+p.Message)
			}
			continue
		}
		var node yaml.Node
		_ = yaml.Unmarshal(src, &node)
		ok = append(ok, parsedGraph{Function: fn.Name, File: fn.Graph, Graph: g, Node: &node})
	}
	return ok, out
}

func w040(r Repo, _ Context) outcome {
	_, out := graphs(r)
	return out
}

func w041(r Repo, _ Context) outcome {
	parsed, _ := graphs(r)
	var out outcome
	for _, pg := range parsed {
		for i, s := range pg.Graph.Steps {
			if s.IsDecision() || literalFound(r, s.ID) || builtNameFound(r, s.ID) {
				continue
			}
			out = out.add("W041", pg.File, yamlLine(pg.Node, fmt.Sprintf("/steps/%d/id", i)), fmt.Sprintf("Step %s of %s is not found as a string literal in code.", s.ID, pg.Function))
		}
	}
	return out
}

func w042(r Repo, _ Context) outcome {
	parsed, _ := graphs(r)
	if len(r.Manifest.Functions) == 0 {
		return outcome{}
	}
	declared := map[string]bool{}
	for _, pg := range parsed {
		for _, s := range pg.Graph.Steps {
			declared[s.ID] = true
		}
	}
	seen := map[string]bool{}
	var out outcome
	for _, f := range r.AllCode() {
		for _, h := range stepCalls(f) {
			if declared[h.Name] || seen[h.Name] {
				continue
			}
			seen[h.Name] = true
			out = out.add("W042", h.File, h.Line, fmt.Sprintf("Step %q is used in code but is not in any declared graph.", h.Name))
		}
	}
	return out
}

func w050(r Repo, _ Context) outcome {
	var out outcome
	for _, d := range deliveryRoutes(r.Manifest) {
		found, anyRouter := routeFound(r, d.handler, "POST")
		if found {
			continue
		}
		if !anyRouter {
			return skip("W050", routesUnread(fmt.Sprintf("a POST route for %s at %s", d.what, d.handler)))
		}
		out = out.add("W050", manifestFile, yamlLine(r.ManifestNode, d.pointer), fmt.Sprintf("No POST route for %s at %s was found in code.", d.what, d.handler))
	}
	return out
}

type deliveryRoute struct{ what, handler, pointer string }

func deliveryRoutes(m manifest.Manifest) []deliveryRoute {
	out := []deliveryRoute{}
	for i, w := range m.Webhooks {
		out = append(out, deliveryRoute{what: "webhook " + w.Name, handler: w.Handler, pointer: fmt.Sprintf("/webhooks/%d/handler", i)})
	}
	if m.Inbox != nil {
		out = append(out, deliveryRoute{what: "the inbox", handler: m.Inbox.Handler, pointer: "/inbox/handler"})
	}
	return out
}

var deliveryCheckPattern = regexp.MustCompile(`\bdeliveries\.(?:Handle|handle)\b|X-Whisk-Delivery-Signature`)

func w053(r Repo, _ Context) outcome {
	var out outcome
	for _, d := range deliveryRoutes(r.Manifest) {
		files := routeFiles(r, d.handler, "POST")
		if len(files) == 0 {
			continue
		}
		verified := false
		for _, f := range files {
			if deliveryCheckPattern.Match(f.Content) {
				verified = true
				break
			}
		}
		if !verified {
			out = out.add("W053", manifestFile, yamlLine(r.ManifestNode, d.pointer), fmt.Sprintf("The handler for %s at %s (%s) does not verify X-Whisk-Delivery-Signature.", d.what, d.handler, files[0].Path))
		}
	}
	return out
}

func w052(r Repo, _ Context) outcome {
	var out outcome
	service := r.Manifest.ServiceRoutes()
	if len(r.Manifest.Functions) == 0 {
		service = service[1:]
	}
	for i, p := range r.Manifest.Routes.Public {
		for _, s := range service {
			if p == s || routes.Match(p, s) {
				out = out.add("W052", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/routes/public/%d", i)), fmt.Sprintf("routes.public entry %s covers %s, which the platform delivers to itself.", p, s))
				break
			}
		}
	}
	return out
}

func w060(r Repo, _ Context) outcome {
	names := dockerfiles(r)
	if len(names) == 0 {
		return skip("W060", "no Dockerfile; the build uses Railpack")
	}
	name := names[0]
	ins := instructions(r.Read(name))
	start := 0
	for i, line := range ins {
		if strings.HasPrefix(line, "FROM ") {
			start = i
		}
	}
	final := ins[start:]
	user := ""
	port := false
	for _, line := range final {
		fields := strings.Fields(line)
		switch fields[0] {
		case "USER":
			if len(fields) > 1 {
				user = fields[1]
			}
		case "EXPOSE":
			if strings.Contains(line, "8080") {
				port = true
			}
		case "CMD", "ENTRYPOINT":
			if strings.Contains(line, "$PORT") || strings.Contains(line, "${PORT") {
				port = true
			}
		}
	}
	var out outcome
	switch u := strings.SplitN(user, ":", 2)[0]; u {
	case "":
		out = out.add("W060", name, 0, "The Dockerfile has no USER instruction in its final stage, so the container runs as root.")
	case "root", "0":
		out = out.add("W060", name, 0, "The Dockerfile's final USER is root.")
	}
	if !port {
		out = out.add("W060", name, 0, "The Dockerfile neither exposes 8080 nor reads PORT in CMD or ENTRYPOINT.")
	}
	return out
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
	image := finalImage(instructions(r.Read(names[0])))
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
	image := ""
	for _, line := range ins {
		fields := strings.Fields(line)
		if fields[0] != "FROM" {
			continue
		}
		for _, f := range fields[1:] {
			if !strings.HasPrefix(f, "--") {
				image = f
				break
			}
		}
	}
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
	var findings []api.PackageFinding
	if c.LockCheck != nil {
		var live []api.PackageFinding
		if c.Packages.Scan != nil {
			live = c.Packages.Scan.Findings
		}
		findings = append(findings, withLiveReach(c.LockCheck.Findings, live)...)
	}
	if c.Packages.Scan != nil {
		for _, f := range c.Packages.Scan.Findings {
			if f.Where == "image" || c.LockCheck == nil {
				findings = append(findings, f)
			}
		}
	}
	var out outcome
	for _, g := range toFix(findings) {
		if g.Where == "source" && c.LockCheck == nil && !stillPinned(r.Read(g.Path), g.Path, g.Package, g.Version) {
			continue
		}
		file, where := g.Path, "the lockfile"
		if g.Where == "image" {
			file, where = "Dockerfile", "the live image"
		}
		out = out.add("W063", file, 0, fmt.Sprintf("%s %s in %s has %d known %s vulnerabilit%s (%s); %s fixes %s.",
			g.Package, g.Version, where, g.Count, g.Severity, plural(g.Count, "y", "ies"), g.ID, g.Fixed, plural(g.Count, "it", "them")))
	}
	return out
}

type packageGroup struct {
	api.PackageFinding
	Count int
}

func toFix(fs []api.PackageFinding) []packageGroup {
	var out []packageGroup
	index := map[string]int{}
	for _, f := range fs {
		if (f.Severity != "critical" && f.Severity != "high") || f.Fixed == "" || f.Reach.NotCalled() {
			continue
		}
		key := string(f.Where) + "\x00" + f.Path + "\x00" + f.Package + "\x00" + f.Version
		i, ok := index[key]
		if !ok {
			index[key] = len(out)
			out = append(out, packageGroup{PackageFinding: f, Count: 1})
			continue
		}
		g := &out[i]
		g.Count++
		if f.Severity == "critical" {
			g.Severity = "critical"
		}
		if versionLess(g.Fixed, f.Fixed) {
			g.Fixed = f.Fixed
		}
	}
	return out
}

func withLiveReach(check, live []api.PackageFinding) []api.PackageFinding {
	reach := map[string]api.PackageReach{}
	for _, f := range live {
		if f.Where != "source" || (f.Reach != api.ReachCalled && f.Reach != api.ReachNotCalled) {
			continue
		}
		for _, n := range append([]string{f.ID}, f.Aliases...) {
			reach[f.Path+"\x00"+f.Package+"\x00"+f.Version+"\x00"+n] = f.Reach
		}
	}
	out := make([]api.PackageFinding, len(check))
	for i, f := range check {
		out[i] = f
		for _, n := range append([]string{f.ID}, f.Aliases...) {
			if r, ok := reach[f.Path+"\x00"+f.Package+"\x00"+f.Version+"\x00"+n]; ok {
				out[i].Reach = r
				break
			}
		}
	}
	return out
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
	for i := 0; i < len(as) && i < len(bs); i++ {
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
	var out outcome
	for _, lang := range r.Stack.Langs {
		switch lang {
		case stack.JS:
			if !r.Has("package-lock.json") && !r.Has("pnpm-lock.yaml") && !r.Has("bun.lock") && !r.Has("bun.lockb") && !r.Has("yarn.lock") {
				out = out.add("W061", "package.json", 0, "package.json has no lockfile; commit package-lock.json, pnpm-lock.yaml, bun.lock or yarn.lock.")
			}
		case stack.PY:
			if r.Has("uv.lock") || r.Has("poetry.lock") || r.Has("pdm.lock") {
				continue
			}
			if req := r.Read("requirements.txt"); req != nil && pinned(req) {
				continue
			}
			file := "pyproject.toml"
			if !r.Has(file) {
				file = "requirements.txt"
			}
			out = out.add("W061", file, 0, "No Python lockfile; commit uv.lock, poetry.lock, pdm.lock or a requirements.txt with every version pinned.")
		case stack.GO:
			if !r.Has("go.sum") && bytes.Contains(r.Read("go.mod"), []byte("require")) {
				out = out.add("W061", "go.mod", 0, "go.mod declares requirements but go.sum is missing; run go mod tidy and commit it.")
			}
		}
	}
	return out
}

func pinned(req []byte) bool {
	any := false
	for _, line := range strings.Split(string(req), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "-") {
			continue
		}
		any = true
		if !strings.Contains(t, "==") && !strings.Contains(t, "@") {
			return false
		}
	}
	return any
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
	if blobs := r.Packed.Largest; len(blobs) > 0 {
		parts := make([]string, len(blobs))
		for i, b := range blobs {
			parts[i] = b.Path + " (" + human(b.Bytes) + ")"
		}
		msg += " Largest: " + strings.Join(parts, ", ") + "."
	}
	return one("W070", "", 0, msg)
}

func w080(r Repo, c Context) outcome {
	if c.Validation == nil {
		if r.Binding == nil {
			return skip("W080", "the directory is not bound to an app, so the plan is unknown")
		}
		return skip("W080", "the platform was not asked, so the plan is unknown")
	}
	var out outcome
	for _, setting := range c.Validation.Unavailable {
		out = out.add("W080", manifestFile, yamlLine(r.ManifestNode, "/"+setting), fmt.Sprintf("%s needs a plan the org does not have (current plan: %s).", setting, c.Validation.Plan))
	}
	return out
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
	var out outcome
	for _, h := range passwordFields(r) {
		out = out.add("W090", h.File, h.Line, fmt.Sprintf("%s line %d asks for a password; the platform signs people in, so the app never does.", h.File, h.Line))
	}
	return out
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
