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
	pats := append([]*regexp.Regexp{envHelperPattern}, envReadPatterns[lang]...)
	return matches(f, pats, 1)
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
	var out []hit
	for _, h := range matches(f, stepCallPatterns[stack.LangOf(f.Path)], 1) {
		if strings.Contains(h.Name, "${") {
			continue
		}
		h.Name = strings.TrimSuffix(h.Name, "/request")
		out = append(out, h)
	}
	return out
}

type routeIdiom struct {
	lang   stack.Lang
	method string
	build  func(quoted string) string
}

var routeIdioms = []routeIdiom{
	{stack.JS, "GET", func(p string) string { return `\.(?:get)\(\s*["'` + "`" + `]` + p + `["'` + "`" + `]` }},
	{stack.JS, "POST", func(p string) string { return `\.(?:post)\(\s*["'` + "`" + `]` + p + `["'` + "`" + `]` }},
	{stack.JS, "", func(p string) string {
		return `\.(?:all|route|use|put|patch|delete)\(\s*["'` + "`" + `]` + p + `["'` + "`" + `]`
	}},
	{stack.JS, "", func(p string) string {
		return `\.on\(\s*["'][A-Za-z]+["']\s*,\s*["'` + "`" + `]` + p + `["'` + "`" + `]`
	}},
	{stack.JS, "", func(p string) string {
		return `\b(?:url|pathname|path)\s*===?\s*["'` + "`" + `]` + p + `["'` + "`" + `]|\bcase\s+["'` + "`" + `]` + p + `["'` + "`" + `]\s*:`
	}},
	{stack.PY, "GET", func(p string) string { return `\.(?:get)\(\s*["']` + p + `["']` }},
	{stack.PY, "POST", func(p string) string { return `\.(?:post)\(\s*["']` + p + `["']` }},
	{stack.PY, "", func(p string) string {
		return `\.(?:route|api_route|add_api_route|add_url_rule|put|patch|delete)\(\s*["']` + p + `["']`
	}},
	{stack.PY, "", func(p string) string { return `\bpath\(\s*["']` + strings.TrimPrefix(p, `/`) + `/?["']` }},
	{stack.GO, "GET", func(p string) string { return `\.(?:Get|GET)\(\s*"` + p + `"` }},
	{stack.GO, "POST", func(p string) string { return `\.(?:Post|POST)\(\s*"` + p + `"` }},
	{stack.GO, "", func(p string) string {
		return `\b(?:Handle|HandleFunc|Route|Mount|Any|Put|Patch|Delete)\(\s*"` + p + `"`
	}},
	{stack.GO, "", func(p string) string { return `\b(?:Handle|HandleFunc)\(\s*"[A-Z]+ ` + p + `"` }},
	{stack.GO, "", func(p string) string { return `\.Method\(\s*"[A-Z]+"\s*,\s*"` + p + `"` }},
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
	quoted := regexp.QuoteMeta(routePath)
	var out []File
	for _, lang := range []stack.Lang{stack.JS, stack.PY, stack.GO} {
		files := r.Code(lang)
		for _, idiom := range routeIdioms {
			if idiom.lang != lang || (idiom.method != "" && idiom.method != method) {
				continue
			}
			re := regexp.MustCompile(idiom.build(quoted))
			for _, f := range files {
				if re.Match(f.Content) && !hasPath(out, f.Path) {
					out = append(out, f)
				}
			}
		}
	}
	if len(out) > 0 {
		return out
	}
	code := r.AllCode()
	for _, p := range templateFiles(routeTemplates(code), routePath, method) {
		for _, f := range code {
			if f.Path == p {
				out = append(out, f)
			}
		}
	}
	return out
}

func hasPath(files []File, p string) bool {
	for _, f := range files {
		if f.Path == p {
			return true
		}
	}
	return false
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
		for _, line := range instructions(r.Read(name)) {
			if (strings.HasPrefix(line, "CMD") || strings.HasPrefix(line, "ENTRYPOINT")) && strings.Contains(line, "$PORT") || strings.Contains(line, "${PORT") {
				return true, name
			}
		}
	}
	if pkg := r.Read("package.json"); pkg != nil && (strings.Contains(string(pkg), "$PORT") || strings.Contains(string(pkg), "${PORT")) {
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
	name := "Dockerfile"
	if r.ManifestErr == nil && r.Manifest.Build.Dockerfile != "" {
		name = r.Manifest.Build.Dockerfile
	}
	if r.Has(name) {
		return []string{name}
	}
	return nil
}

func instructions(src []byte) []string {
	lines := instructionLines(src)
	out := make([]string, len(lines))
	for i, in := range lines {
		out[i] = in.Text
	}
	return out
}

func literalFound(r Repo, value string) bool {
	re := regexp.MustCompile(`["'` + "`" + `]` + regexp.QuoteMeta(value) + `["'` + "`" + `]`)
	for _, f := range r.AllCode() {
		if re.Match(stripComments(stack.LangOf(f.Path), f.Content)) {
			return true
		}
	}
	return false
}

func matches(f File, pats []*regexp.Regexp, group int) []hit {
	var out []hit
	for _, re := range pats {
		for _, m := range re.FindAllSubmatchIndex(f.Content, -1) {
			name := ""
			if group > 0 && len(m) > 2*group+1 && m[2*group] >= 0 {
				name = string(f.Content[m[2*group]:m[2*group+1]])
			} else {
				name = string(f.Content[m[0]:m[1]])
			}
			out = append(out, hit{Name: name, File: f.Path, Line: lineAt(f.Content, m[0])})
		}
	}
	return out
}

func matchesAll(files []File, pats []*regexp.Regexp, group int) []hit {
	var out []hit
	for _, f := range files {
		out = append(out, matches(f, pats, group)...)
	}
	return out
}

func pageFiles(r Repo) []File {
	markup := lo.Filter(r.Files, func(f File, _ int) bool {
		return f.Content != nil && sourcepath.Markup(f.Path) && sourcepath.Page(f.Path)
	})
	return slices.Concat(r.AllCode(), markup)
}

func passwordFields(r Repo) []hit {
	var out []hit
	for _, f := range pageFiles(r) {
		hs := matches(f, ownsignin.PasswordPatterns, 0)
		if len(hs) == 0 {
			continue
		}
		first := hs[0]
		for _, h := range hs[1:] {
			if h.Line < first.Line {
				first = h
			}
		}
		out = append(out, first)
	}
	return out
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
	var b strings.Builder
	static := false
	parts := reTplExpr.Split(written, -1)
	for i, part := range parts {
		last := 0
		for _, loc := range reTplParam.FindAllStringIndex(part, -1) {
			b.WriteString(regexp.QuoteMeta(part[last:loc[0]]))
			if part[loc[0]:loc[1]] == "*" {
				b.WriteString(`.*`)
			} else {
				b.WriteString(`[^/]+`)
			}
			last = loc[1]
		}
		b.WriteString(regexp.QuoteMeta(part[last:]))
		for _, seg := range strings.Split(reTplParam.ReplaceAllString(part, ""), "/") {
			if strings.Trim(seg, ".-_") != "" {
				static = true
			}
		}
		if i < len(parts)-1 {
			b.WriteString(`[^/]+`)
		}
	}
	if tail {
		b.WriteString(`.*`)
	}
	return b.String(), static
}

func routeTemplates(files []File) []routeTemplate {
	var out []routeTemplate
	for _, f := range files {
		lang := stack.LangOf(f.Path)
		re := routeTemplateCalls[lang]
		if re == nil {
			continue
		}
		src := blankComments(lang, f.Content)
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			call, written, tail := m[1], m[2]+m[3]+m[4], m[5] != ""
			if lang == stack.PY && m[6] != "" {
				call, written = m[6], m[7]
			}
			method := ""
			switch strings.ToLower(call) {
			case "get":
				method = "GET"
			case "post":
				method = "POST"
			}
			if g := reGoMethod.FindStringSubmatch(written); g != nil {
				method, written = g[1], g[2]
			}
			if !strings.HasPrefix(written, "/") && !strings.HasPrefix(written, "${") {
				continue
			}
			mount := false
			switch call {
			case "use", "route", "basePath", "Route", "Mount", "Group", "include_router", "register_blueprint", "prefix", "url_prefix":
				mount = true
			}
			pattern, static := routePattern(written, tail)
			out = append(out, routeTemplate{file: f.Path, method: method, mount: mount, pattern: pattern, static: static})
		}
	}
	return out
}

func templateFiles(templates []routeTemplate, routePath, method string) []string {
	var out []string
	matchesPath := func(pattern string) bool {
		re, err := regexp.Compile(`^` + pattern + `/?$`)
		return err == nil && re.MatchString(routePath)
	}
	for _, t := range templates {
		if t.method != "" && t.method != method || slices.Contains(out, t.file) {
			continue
		}
		if t.static && matchesPath(t.pattern) {
			out = append(out, t.file)
			continue
		}
		for _, p := range templates {
			if !p.mount || !p.static || p.file == t.file && p.pattern == t.pattern {
				continue
			}
			if matchesPath(strings.TrimSuffix(p.pattern, "/") + t.pattern) {
				out = append(out, t.file)
				break
			}
		}
	}
	return out
}

var (
	reBuiltJS = regexp.MustCompile("`([^`]*\\$\\{[^`]*)`")
	reBuiltPY = regexp.MustCompile(`\bf"([^"\n]*\{[^"\n]*)"|\bf'([^'\n]*\{[^'\n]*)'`)
	reBuiltGO = regexp.MustCompile(`\bfmt\.Sprintf\(\s*"([^"\n]*%[^"\n]*)"`)

	builtHoles = map[stack.Lang]*regexp.Regexp{
		stack.JS: regexp.MustCompile(`\$\{[^}]*\}`),
		stack.PY: regexp.MustCompile(`\{[^}]*\}`),
		stack.GO: regexp.MustCompile(`%[-+# 0-9.]*[a-zA-Z]`),
	}
)

func builtNames(f File) []string {
	lang := stack.LangOf(f.Path)
	re := map[stack.Lang]*regexp.Regexp{stack.JS: reBuiltJS, stack.PY: reBuiltPY, stack.GO: reBuiltGO}[lang]
	if re == nil {
		return nil
	}
	var out []string
	for _, m := range re.FindAllStringSubmatch(string(blankComments(lang, f.Content)), -1) {
		out = append(out, strings.Join(m[1:], ""))
	}
	return out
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
	parts := holes.Split(built, -1)
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	re, err := regexp.Compile(`^` + strings.Join(parts, `.+`) + `$`)
	return err == nil && strings.Join(parts, "") != "" && re.MatchString(id)
}

func builtNameFound(r Repo, id string) bool {
	for _, f := range r.AllCode() {
		for _, b := range builtNames(f) {
			if builtNameCovers(stack.LangOf(f.Path), b, id) {
				return true
			}
		}
	}
	return false
}
