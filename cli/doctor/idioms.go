package doctor

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/ownsignin"
	"github.com/whisk-run/contract/sourcepath"
)

type hit struct {
	Name string
	File string
	Line int
}

const envName = `([A-Z][A-Z0-9_]*)`

var envReadPatterns = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`process\.env\.` + envName),
		regexp.MustCompile(`process\.env\[["']` + envName + `["']\]`),
		regexp.MustCompile(`Bun\.env\.` + envName),
		regexp.MustCompile(`Deno\.env\.get\(\s*["']` + envName + `["']`),
	},
	stack.PY: {
		regexp.MustCompile(`os\.environ\[["']` + envName + `["']\]`),
		regexp.MustCompile(`os\.environ\.get\(\s*["']` + envName + `["']`),
		regexp.MustCompile(`os\.getenv\(\s*["']` + envName + `["']`),
	},
	stack.GO: {
		regexp.MustCompile(`os\.Getenv\(\s*"` + envName + `"`),
		regexp.MustCompile(`os\.LookupEnv\(\s*"` + envName + `"`),
	},
}

var envHelperPattern = regexp.MustCompile(`\b[A-Za-z_]*[eE]nv[A-Za-z_]*\(\s*["']` + envName + `["']`)

func envReads(f File) []hit {
	lang := stack.LangOf(f.Path)
	return matches(f, slices.Concat([]*regexp.Regexp{envHelperPattern}, envReadPatterns[lang]), 1)
}

var nameLiteralPattern = regexp.MustCompile("[\"'`]" + envName + "[\"'`]")

func nameLiterals(f File) []hit {
	return matches(f, []*regexp.Regexp{nameLiteralPattern}, 1)
}

var stepCallPatterns = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`\bstep\.(?:run|sleep|sleepUntil|waitForEvent|sendEvent|approval|invoke)\(\s*["'` + "`" + `]([^"'` + "`" + `]+)["'` + "`" + `]`),
	},
	stack.PY: {
		regexp.MustCompile(`\bstep\.(?:run|sleep|sleep_until|wait_for_event|send_event|invoke)\(\s*["']([^"']+)["']`),
	},
	stack.GO: {
		regexp.MustCompile(`\bstep\.(?:Run|Sleep|SleepUntil|WaitForEvent|Send|Invoke)(?:\[[^\]]*\])?\(\s*\w+\s*,\s*"([^"]+)"`),
	},
}

func stepCalls(f File) []hit {
	return lo.FilterMap(matches(f, stepCallPatterns[stack.LangOf(f.Path)], 1), func(h hit, _ int) (hit, bool) {
		return hit{Name: strings.TrimSuffix(h.Name, "/request"), File: h.File, Line: h.Line}, !strings.Contains(h.Name, "${")
	})
}

type routeIdiom struct {
	lang     stack.Lang
	method   string
	template string
}

var routeIdioms = []routeIdiom{
	{stack.JS, "GET", `\.(?:get)\(\s*["'` + "`" + `]{path}["'` + "`" + `]`},
	{stack.JS, "POST", `\.(?:post)\(\s*["'` + "`" + `]{path}["'` + "`" + `]`},
	{stack.JS, "", `\.(?:all|route|use|put|patch|delete)\(\s*["'` + "`" + `]{path}["'` + "`" + `]`},
	{stack.JS, "", `\.on\(\s*["'][A-Za-z]+["']\s*,\s*["'` + "`" + `]{path}["'` + "`" + `]`},
	{stack.JS, "", `\b(?:url|pathname|path)\s*===?\s*["'` + "`" + `]{path}["'` + "`" + `]|\bcase\s+["'` + "`" + `]{path}["'` + "`" + `]\s*:`},
	{stack.PY, "GET", `\.(?:get)\(\s*["']{path}["']`},
	{stack.PY, "POST", `\.(?:post)\(\s*["']{path}["']`},
	{stack.PY, "", `\.(?:route|api_route|add_api_route|add_url_rule|put|patch|delete)\(\s*["']{path}["']`},
	{stack.PY, "", `\bpath\(\s*["']{relative}/?["']`},
	{stack.GO, "GET", `\.(?:Get|GET)\(\s*"{path}"`},
	{stack.GO, "POST", `\.(?:Post|POST)\(\s*"{path}"`},
	{stack.GO, "", `\b(?:Handle|HandleFunc|Route|Mount|Any|Put|Patch|Delete)\(\s*"{path}"`},
	{stack.GO, "", `\b(?:Handle|HandleFunc)\(\s*"[A-Z]+ {path}"`},
	{stack.GO, "", `\.Method\(\s*"[A-Z]+"\s*,\s*"{path}"`},
}

func idiomPattern(template, quoted string) string {
	return strings.ReplaceAll(strings.ReplaceAll(template, "{path}", quoted), "{relative}", strings.TrimPrefix(quoted, `/`))
}

var anyRoutePattern = map[stack.Lang]*regexp.Regexp{
	stack.JS: regexp.MustCompile(`\.(?:get|post|put|patch|delete|all|route|use|on)\(\s*["'` + "`" + `]/|\b(?:url|pathname)\s*===?\s*["'` + "`" + `]/|\bcase\s+["'` + "`" + `]/`),
	stack.PY: regexp.MustCompile(`\.(?:get|post|put|patch|delete|route|api_route|add_api_route|add_url_rule)\(\s*["']/|\bpath\(\s*["']`),
	stack.GO: regexp.MustCompile(`\.(?:Get|Post|Put|Patch|Delete|Handle|HandleFunc|Route|Mount|Method)\(\s*"`),
}

func routeFound(r Repo, routePath, method string) (found, anyRouter bool) {
	if len(routeFiles(r, routePath, method)) > 0 || fileRouteExists(r, routePath) {
		return true, true
	}
	for _, lang := range []stack.Lang{stack.JS, stack.PY, stack.GO} {
		for _, f := range r.Code(lang) {
			if anyRoutePattern[lang].Match(f.Content) {
				return false, true
			}
		}
	}
	return false, false
}

func routeFiles(r Repo, routePath, method string) []File {
	if written := writtenRoutes(r, regexp.QuoteMeta(routePath), method); len(written) > 0 {
		return written
	}
	code := r.AllCode()
	return lo.FlatMap(templateFiles(routeTemplates(code), routePath, method), func(p string, _ int) []File {
		return lo.Filter(code, func(f File, _ int) bool { return f.Path == p })
	})
}

func writtenRoutes(r Repo, quoted, method string) []File {
	found := lo.FlatMap([]stack.Lang{stack.JS, stack.PY, stack.GO}, func(lang stack.Lang, _ int) []File {
		files := r.Code(lang)
		idioms := lo.Filter(routeIdioms, func(i routeIdiom, _ int) bool { return i.lang == lang && (i.method == "" || i.method == method) })
		return lo.FlatMap(idioms, func(i routeIdiom, _ int) []File {
			re := regexp.MustCompile(idiomPattern(i.template, quoted))
			return lo.Filter(files, func(f File, _ int) bool { return re.Match(f.Content) })
		})
	})
	return lo.UniqBy(found, func(f File) string { return f.Path })
}

func fileRouteExists(r Repo, routePath string) bool {
	p := strings.Trim(routePath, "/")
	candidates := []string{
		"app/" + p + "/route", "src/app/" + p + "/route",
		"pages/api/" + p, "src/pages/api/" + p, "pages/" + p, "src/pages/" + p,
		"pages/api/" + p + "/index", "pages/" + p + "/index",
		"src/api/" + p + "/route",
	}
	for _, f := range r.Files {
		ext := path.Ext(f.Path)
		if ext != ".ts" && ext != ".tsx" && ext != ".js" && ext != ".jsx" {
			continue
		}
		base := strings.TrimSuffix(f.Path, ext)
		for _, c := range candidates {
			if base == c {
				return true
			}
		}
	}
	return false
}

func namesPort(text string) bool {
	return strings.Contains(text, "$PORT") || strings.Contains(text, "${PORT")
}

func declaresOnly(line string) bool {
	word, _, _ := strings.Cut(line, " ")
	return slices.Contains([]string{"ARG", "ENV", "EXPOSE", "HEALTHCHECK", "LABEL"}, strings.ToUpper(word))
}

func portRead(r Repo) (bool, string) {
	if r.Stack.Framework == "next" {
		return true, "package.json"
	}
	for _, f := range r.AllCode() {
		for _, h := range envReads(f) {
			if h.Name == "PORT" {
				return true, f.Path
			}
		}
	}
	for _, name := range dockerfiles(r) {
		for _, line := range instructions(r) {
			if namesPort(line) && !declaresOnly(line) {
				return true, name
			}
		}
	}
	if pkg := r.Read("package.json"); pkg != nil && (namesPort(string(pkg))) {
		return true, "package.json"
	}
	return false, ""
}

var loopbackPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(?:hostname|host|addr|bind|listen)\s*[:=]\s*["'](?:127\.0\.0\.1|localhost)`),
	regexp.MustCompile(`Listen\(\s*"tcp"\s*,\s*"(?:127\.0\.0\.1|localhost):`),
	regexp.MustCompile(`--host[= ]["']?(?:127\.0\.0\.1|localhost)\b`),
	regexp.MustCompile(`["'](?:127\.0\.0\.1|localhost):\d+["']\s*(?:,|\))`),
}

func loopbackListens(r Repo) []hit {
	return matchesAll(r.AllCode(), loopbackPatterns, 0)
}

var writePatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bfs(?:\.promises)?\.(?:writeFile|writeFileSync|appendFile|appendFileSync|mkdir|mkdirSync|createWriteStream)\(\s*["'` + "`" + `](?:\./)?(?:data|uploads|tmp|cache|logs|db)\b`),
	regexp.MustCompile(`\bopen\(\s*["'](?:\./)?(?:data|uploads|tmp|cache|logs|db)/[^"']*["']\s*,\s*["'][wa]`),
	regexp.MustCompile(`\bos\.(?:makedirs|mkdir)\(\s*["'](?:\./)?(?:data|uploads|tmp|cache|logs|db)\b`),
	regexp.MustCompile(`\bos\.(?:WriteFile|MkdirAll|Mkdir|Create|OpenFile)\(\s*"(?:\./)?(?:data|uploads|tmp|cache|logs|db)\b`),
	regexp.MustCompile(`["'](?:\./)?(?:data|db|tmp|cache)/[^"']*\.(?:db|sqlite3?)["']`),
}

func writesOutsideTmp(r Repo) []hit {
	return matchesAll(r.AllCode(), writePatterns, 0)
}

func dockerfiles(r Repo) []string {
	name := dockerfileName(r)
	if r.Has(name) {
		return []string{name}
	}
	return nil
}

func dockerfileName(r Repo) string {
	if r.ManifestErr == nil && r.Manifest.Build.Dockerfile != "" {
		return r.Manifest.Build.Dockerfile
	}
	return "Dockerfile"
}

func instructions(r Repo) []string {
	return lo.Map(r.parsed.dockerfile, func(in instruction, _ int) string { return in.Text })
}

func literalFound(r Repo, value string) bool {
	re := regexp.MustCompile(`["'` + "`" + `]` + regexp.QuoteMeta(value) + `["'` + "`" + `]`)
	return slices.ContainsFunc(r.AllCode(), func(f File) bool { return re.Match(stripComments(stack.LangOf(f.Path), f.Content)) })
}

func matches(f File, pats []*regexp.Regexp, group int) []hit {
	return lo.FlatMap(pats, func(re *regexp.Regexp, _ int) []hit {
		return lo.Map(re.FindAllSubmatchIndex(f.Content, -1), func(m []int, _ int) hit { return hitAt(f, m, group) })
	})
}

func hitAt(f File, m []int, group int) hit {
	from, to := namedSpan(m, group)
	return hit{Name: string(f.Content[from:to]), File: f.Path, Line: lineAt(f.Content, m[0])}
}

func namedSpan(m []int, group int) (from, to int) {
	if group > 0 && len(m) > 2*group+1 && m[2*group] >= 0 {
		return m[2*group], m[2*group+1]
	}
	return m[0], m[1]
}

func matchesAll(files []File, pats []*regexp.Regexp, group int) []hit {
	return lo.FlatMap(files, func(f File, _ int) []hit { return matches(f, pats, group) })
}

func pageFiles(r Repo) []File {
	markup := lo.Filter(r.Files, func(f File, _ int) bool {
		return f.Content != nil && sourcepath.Markup(f.Path) && sourcepath.Page(f.Path)
	})
	return slices.Concat(r.AllCode(), markup)
}

func passwordFields(r Repo) []hit {
	return lo.FilterMap(pageFiles(r), func(f File, _ int) (hit, bool) {
		hs := matches(f, ownsignin.PasswordPatterns, 0)
		if len(hs) == 0 {
			return hit{}, false
		}
		return lo.MinBy(hs, func(a, b hit) bool { return a.Line < b.Line }), true
	})
}

type routeTemplate struct {
	file    string
	method  string
	mount   bool
	pattern string
	static  bool
}

var routeTemplateCalls = map[stack.Lang]*regexp.Regexp{
	stack.JS: regexp.MustCompile(`\.(get|post|put|patch|delete|all|route|use|on|basePath)\(\s*(?:["'][A-Za-z]+["']\s*,\s*)?(?:"([^"\n]*)"|'([^'\n]*)'|` + "`([^`]*)`" + `)(\s*\+)?`),
	stack.PY: regexp.MustCompile(`\.(get|post|put|patch|delete|route|api_route|add_api_route|add_url_rule|include_router|register_blueprint)\(\s*(?:f?"([^"\n]*)"|f?'([^'\n]*)'|())()|\b(prefix|url_prefix)\s*=\s*f?["']([^"'\n]*)["']`),
	stack.GO: regexp.MustCompile(`\.(Get|GET|Post|POST|Put|Patch|Delete|Handle|HandleFunc|Route|Mount|Any|Group|Method)\(\s*(?:"[A-Z]+"\s*,\s*)?"([^"\n]*)"()()(\s*\+)?`),
}

var (
	reTplExpr  = regexp.MustCompile(`\$\{[^}]*\}`)
	reTplParam = regexp.MustCompile(`:[A-Za-z_]\w*\??|\{[^}/]*\}|<[^>/]*>|\*`)
	reGoMethod = regexp.MustCompile(`^([A-Z]+) (/.*)$`)
)

func routePattern(written string, tail bool) (string, bool) {
	parts := reTplExpr.Split(written, -1)
	pattern := strings.Join(lo.Map(parts, func(part string, _ int) string { return partPattern(part) }), `[^/]+`)
	return pattern + lo.Ternary(tail, `.*`, ""), slices.ContainsFunc(parts, hasStaticSegment)
}

func partPattern(part string) string {
	params := reTplParam.FindAllStringIndex(part, -1)
	upTo := lo.Map(params, func(loc []int, i int) string {
		literal := regexp.QuoteMeta(part[paramEnd(params, i):loc[0]])
		return literal + lo.Ternary(part[loc[0]:loc[1]] == "*", `.*`, `[^/]+`)
	})
	return strings.Join(upTo, "") + regexp.QuoteMeta(part[paramEnd(params, len(params)):])
}

func paramEnd(params [][]int, before int) int {
	if before == 0 {
		return 0
	}
	return params[before-1][1]
}

func hasStaticSegment(part string) bool {
	return slices.ContainsFunc(strings.Split(reTplParam.ReplaceAllString(part, ""), "/"), func(seg string) bool { return strings.Trim(seg, ".-_") != "" })
}

func routeTemplates(files []File) []routeTemplate {
	return lo.FlatMap(files, func(f File, _ int) []routeTemplate {
		lang := stack.LangOf(f.Path)
		re := routeTemplateCalls[lang]
		if re == nil {
			return nil
		}
		return lo.FilterMap(re.FindAllStringSubmatch(string(blankComments(lang, f.Content)), -1), func(m []string, _ int) (routeTemplate, bool) {
			return templateOf(f.Path, lang, m)
		})
	})
}

func templateOf(file string, lang stack.Lang, m []string) (routeTemplate, bool) {
	call, called := calledWith(lang, m)
	method, written := methodAndPath(call, called)
	if !strings.HasPrefix(written, "/") && !strings.HasPrefix(written, "${") {
		return routeTemplate{}, false
	}
	pattern, static := routePattern(written, m[5] != "")
	return routeTemplate{file: file, method: method, mount: mounts(call), pattern: pattern, static: static}, true
}

func calledWith(lang stack.Lang, m []string) (call, written string) {
	if lang == stack.PY && m[6] != "" {
		return m[6], m[7]
	}
	return m[1], m[2] + m[3] + m[4]
}

func methodAndPath(call, written string) (string, string) {
	if g := reGoMethod.FindStringSubmatch(written); g != nil {
		return g[1], g[2]
	}
	switch strings.ToLower(call) {
	case "get":
		return "GET", written
	case "post":
		return "POST", written
	}
	return "", written
}

func mounts(call string) bool {
	switch call {
	case "use", "route", "basePath", "Route", "Mount", "Group", "include_router", "register_blueprint", "prefix", "url_prefix":
		return true
	}
	return false
}

func templateFiles(templates []routeTemplate, routePath, method string) []string {
	return lo.Reduce(templates, func(found []string, t routeTemplate, _ int) []string {
		if t.method != "" && t.method != method || slices.Contains(found, t.file) || !serves(t, templates, routePath) {
			return found
		}
		return slices.Concat(found, []string{t.file})
	}, nil)
}

func serves(t routeTemplate, templates []routeTemplate, routePath string) bool {
	if t.static && matchesPath(t.pattern, routePath) {
		return true
	}
	return slices.ContainsFunc(templates, func(p routeTemplate) bool {
		if !p.mount || !p.static || p.file == t.file && p.pattern == t.pattern {
			return false
		}
		return matchesPath(strings.TrimSuffix(p.pattern, "/")+t.pattern, routePath)
	})
}

func matchesPath(pattern, routePath string) bool {
	re, err := regexp.Compile(`^` + pattern + `/?$`)
	return err == nil && re.MatchString(routePath)
}

var (
	reBuiltJS = regexp.MustCompile("`([^`]*\\$\\{[^`]*)`")
	reBuiltPY = regexp.MustCompile(`\bf"([^"\n]*\{[^"\n]*)"|\bf'([^'\n]*\{[^'\n]*)'`)
	reBuiltGO = regexp.MustCompile(`\bfmt\.Sprintf\(\s*"([^"\n]*%[^"\n]*)"`)

	builtNamePatterns = map[stack.Lang]*regexp.Regexp{stack.JS: reBuiltJS, stack.PY: reBuiltPY, stack.GO: reBuiltGO}

	builtHoles = map[stack.Lang]*regexp.Regexp{
		stack.JS: regexp.MustCompile(`\$\{[^}]*\}`),
		stack.PY: regexp.MustCompile(`\{[^}]*\}`),
		stack.GO: regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`),
	}
)

func builtNames(f File) []string {
	lang := stack.LangOf(f.Path)
	re := builtNamePatterns[lang]
	if re == nil {
		return nil
	}
	return lo.Map(re.FindAllStringSubmatch(string(blankComments(lang, f.Content)), -1), func(m []string, _ int) string { return strings.Join(m[1:], "") })
}

func builtNameCovers(lang stack.Lang, built, id string) bool {
	holes := builtHoles[lang]
	if holes == nil {
		return false
	}
	loc := holes.FindStringIndex(built)
	if loc == nil {
		return false
	}
	if head := strings.TrimRight(built[:loc[0]], "-_:./ "); head != "" && head == id {
		return true
	}
	parts := lo.Map(holes.Split(built, -1), func(part string, _ int) string { return regexp.QuoteMeta(part) })
	re, err := regexp.Compile(`^` + strings.Join(parts, `.+`) + `$`)
	return err == nil && strings.Join(parts, "") != "" && re.MatchString(id)
}

func builtNameFound(r Repo, id string) bool {
	return slices.ContainsFunc(r.AllCode(), func(f File) bool {
		return slices.ContainsFunc(builtNames(f), func(b string) bool { return builtNameCovers(stack.LangOf(f.Path), b, id) })
	})
}
