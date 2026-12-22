package doctor

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/cli/internal/stack"
	rules "github.com/whisk-run/contract/doctor"
	"github.com/whisk-run/contract/over"
)

const SlowStartMS = 3000

type startCommand struct {
	File string
	Line int
	Text string
	env  map[string]string
}

func lineCommands(file string, line int, text string, env map[string]string) []startCommand {
	var out []startCommand
	for _, c := range shellCommands(text, env) {
		out = append(out, startCommand{File: file, Line: line, Text: c.Text, env: env})
	}
	return out
}

type startWalk struct {
	found []startCommand
	keys  []string
}

func startKey(c startCommand) string { return fmt.Sprintf("%s:%d:%s", c.File, c.Line, c.Text) }

func (w startWalk) has(c startCommand) bool { return slices.Contains(w.keys, startKey(c)) }

func (w startWalk) with(c startCommand) startWalk {
	return startWalk{found: slices.Concat(w.found, []startCommand{c}), keys: slices.Concat(w.keys, []string{startKey(c)})}
}

func atDeepest(depth int) bool { return depth >= 3 }

type startForm int

const (
	startsNothing startForm = iota
	startsExec
	startsShell
)

func formOf(in instruction) startForm {
	switch {
	case len(in.Args) == 0:
		return startsNothing
	case in.Exec:
		return startsExec
	}
	return startsShell
}

func startInstructions(stage []instruction) []instruction {
	cmd, hasCmd := lastOf(stage, "CMD")
	entry, hasEntry := lastOf(stage, "ENTRYPOINT")
	switch {
	case hasEntry && hasCmd && entry.Line > cmd.Line:
		return []instruction{cmd, entry}
	case hasEntry && hasCmd:
		return []instruction{entry, cmd}
	case hasEntry:
		return []instruction{entry}
	case hasCmd:
		return []instruction{cmd}
	}
	return nil
}

func lastOf(ins []instruction, keyword string) (instruction, bool) {
	return lo.Last(lo.Filter(ins, func(in instruction, _ int) bool { return in.Keyword == keyword }))
}

func execScript(args []string) (string, bool) {
	name := args[0][strings.LastIndex(args[0], "/")+1:]
	last := len(args) - 1
	if i := over.First(1, last, func(i int) bool { return args[i] == "-c" }); shells[name] && i < last {
		return args[i+1], true
	}
	return "", false
}

func execLine(file string, line int, args []string, env map[string]string) []startCommand {
	return []startCommand{{File: file, Line: line, Text: strings.Join(args, " "), env: env}}
}

var (
	rePackageRun = regexp.MustCompile(`\b(npm|pnpm|yarn|bun)\s+(?:run(?:-script)?\s+)?([A-Za-z0-9_:.-]+)`)
	reShellFile  = regexp.MustCompile(`[A-Za-z0-9_./-]+\.sh\b`)
)

func scriptsNamed(m []string) []string {
	name := m[2]
	if m[1] == "npm" && !strings.Contains(m[0], " run") && name != "start" && name != "test" {
		return nil
	}
	return []string{"pre" + name, name}
}

func repoPath(r Repo, p string) (string, bool) {
	rel := strings.TrimPrefix(p, "./")
	if !strings.HasPrefix(rel, "/") {
		clean := path.Clean(rel)
		return clean, r.Read(clean) != nil
	}
	parts := strings.Split(strings.TrimPrefix(rel, "/"), "/")
	for i := range parts {
		cand := strings.Join(parts[i:], "/")
		if r.Read(cand) != nil {
			return cand, true
		}
	}
	return "", false
}

var reScriptKey = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"\s*:`)

func packageScripts(src []byte) (map[string]string, map[string]int) {
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if src == nil || json.Unmarshal(src, &pkg) != nil || len(pkg.Scripts) == 0 {
		return nil, nil
	}
	return pkg.Scripts, scriptLines(src, pkg.Scripts)
}

type scriptAt struct {
	name   string
	offset int
}

func scriptLines(src []byte, scripts map[string]string) map[string]int {
	from := strings.Index(string(src), `"scripts"`)
	if from < 0 {
		return map[string]int{}
	}
	keys := lo.FilterMap(reScriptKey.FindAllSubmatchIndex(src[from:], -1), func(m []int, _ int) (scriptAt, bool) {
		name := string(src[from+m[2] : from+m[3]])
		_, ok := scripts[name]
		return scriptAt{name: name, offset: from + m[0]}, ok
	})
	return lo.SliceToMap(lo.UniqBy(keys, func(k scriptAt) string { return k.name }), func(k scriptAt) (string, int) {
		return k.name, lineAt(src, k.offset)
	})
}

var tsAtStart = regexp.MustCompile(`(?:^|[\s"'\[,=;&|(])(tsx|ts-node(?:-dev|-esm)?|babel-node)(?:$|[\s"',\]/;&|)])`)

var migrateCommands = []*regexp.Regexp{
	regexp.MustCompile(`\bprisma\s+(?:migrate\s+deploy|db\s+push)\b`),
	regexp.MustCompile(`\bdrizzle-kit\s+(?:migrate|push)\b`),
	regexp.MustCompile(`\bknex\s+migrate:(?:latest|up)\b`),
	regexp.MustCompile(`\bsequelize(?:-cli)?\s+db:migrate\b`),
	regexp.MustCompile(`\btypeorm[\w-]*\s+migration:run\b`),
	regexp.MustCompile(`\balembic\b[^&|;\n]*\supgrade\b`),
	regexp.MustCompile(`["']alembic["']\s*,\s*["']upgrade["']`),
	regexp.MustCompile(`\bmanage\.py\s+migrate\b|\bdjango-admin\s+migrate\b`),
	regexp.MustCompile(`\bgoose\s(?:[^&|;\n]*\s)?up(?:$|[\s"'])`),
	regexp.MustCompile(`(?:^|[\s"'/])migrate\s+-(?:path|source|database)\b[^&|;\n]*\sup(?:$|[\s"'])`),
	regexp.MustCompile(`\b(?:npm|pnpm|yarn|bun)\s+(?:run(?:-script)?\s+)?[\w:.-]*migrat[\w:.-]*`),
	regexp.MustCompile(`\b(?:node|tsx|ts-node|python3?|bun|deno\s+run)\s+(?:-\S+\s+)*[\w./-]*migrat[\w.-]*\.(?:m?[jt]s|c[jt]s|py)\b`),
}

var migrateCode = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`\bmigrate\(\s*\w+\s*,\s*\{\s*migrationsFolder\b`),
		regexp.MustCompile(`\.migrate\.latest\(`),
		regexp.MustCompile(`\.migrateToLatest\(`),
		regexp.MustCompile(`\bumzug\.up\(`),
	},
	stack.PY: {
		regexp.MustCompile(`\bcommand\.upgrade\(`),
		regexp.MustCompile(`\bcall_command\(\s*["']migrate["']`),
	},
}

func entryFiles(r Repo, cmds []startCommand) []File {
	names := slices.Concat(
		lo.FlatMap(cmds, func(c startCommand, _ int) []string { return commandFiles(c.Text) }),
		packageMain(r.Read("package.json")),
		conventionalEntries,
	)
	code := lo.SliceToMap(r.AllCode(), func(f File) (string, File) { return f.Path, f })
	found := lo.Filter(lo.FlatMap(names, func(n string, _ int) []string { return sourceCandidates(n) }), func(cand string, _ int) bool {
		_, ok := code[cand]
		return ok && stack.LangOf(cand) != stack.GO
	})
	return lo.Map(lo.Uniq(found), func(cand string, _ int) File { return code[cand] })
}

func packageMain(src []byte) []string {
	var pkg struct {
		Main string `json:"main"`
	}
	if src == nil || json.Unmarshal(src, &pkg) != nil || pkg.Main == "" {
		return nil
	}
	return []string{pkg.Main}
}

var conventionalEntries = []string{
	"src/index.ts", "src/index.js", "src/index.mjs", "src/server.ts", "src/server.js", "src/main.ts", "src/main.js",
	"index.ts", "index.js", "index.mjs", "server.ts", "server.js", "server.mjs", "main.ts", "main.js",
	"main.py", "app.py", "server.py", "app/main.py", "src/main.py", "wsgi.py", "asgi.py",
}

var (
	reCodePath  = regexp.MustCompile(`[\w@./-]+\.(?:m?[jt]sx?|c[jt]s|py)\b`)
	reASGIApp   = regexp.MustCompile(`\b(?:uvicorn|gunicorn|hypercorn|granian)\b[^&|;]*?\s["']?([A-Za-z_][\w.]*):[A-Za-z_]\w*`)
	rePyModule  = regexp.MustCompile(`\bpython3?\s+(?:-\S+\s+)*-m\s+([A-Za-z_][\w.]*)`)
	buildOutDir = regexp.MustCompile(`^(?:dist|build|out|\.output)/`)
)

func commandFiles(text string) []string {
	paths := lo.Filter(reCodePath.FindAllString(text, -1), func(p string, _ int) bool { return !strings.Contains(p, "migrat") })
	apps := lo.Map(reASGIApp.FindAllStringSubmatch(text, -1), func(m []string, _ int) string { return strings.ReplaceAll(m[1], ".", "/") + ".py" })
	modules := lo.FlatMap(rePyModule.FindAllStringSubmatch(text, -1), func(m []string, _ int) []string {
		mod := strings.ReplaceAll(m[1], ".", "/")
		return []string{mod + ".py", mod + "/__main__.py"}
	})
	return slices.Concat(paths, apps, modules)
}

func sourceCandidates(p string) []string {
	rel := lo.Reduce([]string{"/app/", "/srv/", "/usr/src/app/", "/"}, func(rest, prefix string, _ int) string {
		return strings.TrimPrefix(rest, prefix)
	}, strings.TrimPrefix(p, "./"))
	ext := path.Ext(rel)
	if !buildOutDir.MatchString(rel) || (ext != ".js" && ext != ".mjs" && ext != ".cjs") {
		return []string{rel}
	}
	base := strings.TrimSuffix(buildOutDir.ReplaceAllString(rel, ""), ext)
	sources := lo.FlatMap([]string{"src/", ""}, func(dir string, _ int) []string {
		return lo.Map([]string{".ts", ".mts", ".js", ".mjs"}, func(e string, _ int) string { return dir + base + e })
	})
	return slices.Concat([]string{rel}, sources)
}

var heavyJS = map[string]bool{
	"aws-sdk": true, "googleapis": true, "firebase-admin": true, "puppeteer": true, "playwright": true,
	"@tensorflow/tfjs-node": true, "@tensorflow/tfjs": true, "@huggingface/transformers": true, "@xenova/transformers": true,
}

var heavyPython = map[string]bool{
	"pandas": true, "torch": true, "tensorflow": true, "transformers": true, "sklearn": true,
	"scipy": true, "matplotlib": true, "spacy": true,
}

var (
	reJSImportFrom = regexp.MustCompile(`(?m)^import\s+([^;'"]*?)\s*from\s*["']([^"']+)["']`)
	reJSImportBare = regexp.MustCompile(`(?m)^import\s*["']([^"']+)["']`)
	reJSRequire    = regexp.MustCompile(`(?m)^(?:const|let|var)\s+[^=;]+=\s*require\(\s*["']([^"']+)["']\s*\)`)
	rePyImport     = regexp.MustCompile(`(?m)^import\s+([\w.]+(?:\s+as\s+\w+)?(?:\s*,\s*[\w.]+(?:\s+as\s+\w+)?)*)`)
	rePyFrom       = regexp.MustCompile(`(?m)^from\s+([\w.]+)\s+import\b`)
)

type importAt struct {
	pkg string
	at  int
}

func heavyImport(f File) (hit, bool) {
	src := blankComments(stack.LangOf(f.Path), f.Content)
	found := heavyImports(stack.LangOf(f.Path), src)
	if len(found) == 0 {
		return hit{Line: -1}, false
	}
	first := lo.MinBy(found, func(a, b importAt) bool { return a.at < b.at })
	return hit{Name: first.pkg, File: f.Path, Line: lineAt(src, first.at)}, true
}

func heavyImports(lang stack.Lang, src []byte) []importAt {
	switch lang {
	case stack.JS:
		return heavyJSImports(src)
	case stack.PY:
		return heavyPyImports(src)
	case stack.GO:
	}
	return nil
}

func heavyJSImports(src []byte) []importAt {
	named := lo.FilterMap(reJSImportFrom.FindAllSubmatchIndex(src, -1), func(m []int, _ int) (importAt, bool) {
		clause, pkg := string(src[m[2]:m[3]]), string(src[m[4]:m[5]])
		return importAt{pkg, m[0]}, heavyJS[pkg] && clause != "type" && !strings.HasPrefix(clause, "type ") && !strings.HasPrefix(clause, "type{")
	})
	plain := lo.FlatMap([]*regexp.Regexp{reJSImportBare, reJSRequire}, func(re *regexp.Regexp, _ int) []importAt {
		return lo.FilterMap(re.FindAllSubmatchIndex(src, -1), func(m []int, _ int) (importAt, bool) {
			pkg := string(src[m[2]:m[3]])
			return importAt{pkg, m[0]}, heavyJS[pkg]
		})
	})
	return slices.Concat(named, plain)
}

func heavyPyImports(src []byte) []importAt {
	imported := lo.FlatMap(rePyImport.FindAllSubmatchIndex(src, -1), func(m []int, _ int) []importAt {
		return lo.FilterMap(strings.Split(string(src[m[2]:m[3]]), ","), func(part string, _ int) (importAt, bool) {
			mod := strings.Fields(strings.TrimSpace(part))
			if len(mod) == 0 {
				return importAt{}, false
			}
			top := strings.SplitN(mod[0], ".", 2)[0]
			return importAt{top, m[0]}, heavyPython[top]
		})
	})
	from := lo.FilterMap(rePyFrom.FindAllSubmatchIndex(src, -1), func(m []int, _ int) (importAt, bool) {
		top := strings.SplitN(string(src[m[2]:m[3]]), ".", 2)[0]
		return importAt{top, m[0]}, heavyPython[top]
	})
	return slices.Concat(imported, from)
}

func w100(r Repo, c Context) outcome {
	switch {
	case r.Binding == nil:
		return skip("W100", "the directory is not bound to an app, so no start times are known")
	case c.Validation == nil:
		return skip("W100", "the platform was not asked, so no start times are known")
	case c.Validation.Start == nil || c.Validation.Start.Count == 0:
		return skip("W100", "the platform has recorded no starts of this app yet")
	}
	s := *c.Validation.Start
	if s.TypicalMS <= SlowStartMS {
		return outcome{}
	}
	return one("W100", "", 0, fmt.Sprintf("%s takes %s to start (%s). %s", r.Binding.App, output.Seconds(s.TypicalMS), startsMeasured(s.Count), whoWaits(r)))
}

func startsMeasured(count int) string {
	if count == 1 {
		return "the one start recorded"
	}
	return fmt.Sprintf("typical of the last %d starts", count)
}

func whoWaits(r Repo) string {
	if r.ManifestErr == nil && r.Manifest.AlwaysOn {
		return "Every deploy and restart waits that long."
	}
	return "Visitors wait that long after it sleeps."
}

func w101(r Repo, _ Context) outcome {
	return compiledAtStart(r.parsed.start)
}

func compiledAtStart(cmds []startCommand) outcome {
	if len(cmds) == 0 {
		return skip("W101", "no start command was found (a Dockerfile CMD or ENTRYPOINT, or package.json's start script)")
	}
	compiling := lo.Filter(cmds, func(c startCommand, _ int) bool { return tsAtStart.MatchString(c.Text) })
	return outcome{findings: lo.Map(lo.UniqBy(compiling, commandFile), func(c startCommand, _ int) Finding {
		return rules.NewFinding("W101", c.File, c.Line, fmt.Sprintf("The app starts with %s, which compiles TypeScript every time it starts.", tsAtStart.FindStringSubmatch(c.Text)[1]))
	})}
}

func commandFile(c startCommand) string { return c.File }

func w102(r Repo, _ Context) outcome {
	cmds := r.parsed.start
	return migratesAtStart(r, cmds, entryFiles(r, cmds))
}

type migration struct {
	file string
	line int
	text string
}

func migratesAtStart(r Repo, cmds []startCommand, entries []File) outcome {
	if len(cmds) == 0 && len(entries) == 0 {
		return skip("W102", "no start command or entry file was found")
	}
	where := migrationsBelong(r)
	inCommands := lo.UniqBy(lo.FilterMap(cmds, commandMigration), func(m migration) string { return m.file })
	reported := lo.Keyify(lo.Map(inCommands, func(m migration, _ int) string { return m.file }))
	return outcome{findings: slices.Concat(
		lo.Map(inCommands, func(m migration, _ int) Finding {
			return rules.NewFinding("W102", m.file, m.line, fmt.Sprintf("The start command runs migrations (%s) every time the app starts; %s.", m.text, where))
		}),
		lo.FilterMap(entries, func(f File, _ int) (Finding, bool) {
			if _, ok := reported[f.Path]; ok {
				return Finding{}, false
			}
			line, ok := entryMigration(f)
			if !ok {
				return Finding{}, false
			}
			return rules.NewFinding("W102", f.Path, line, fmt.Sprintf("%s runs migrations when the app starts; %s.", f.Path, where)), true
		}),
	)}
}

func migrationsBelong(r Repo) string {
	where := migrationsAlready(r)
	if r.ManifestErr == nil && r.Manifest.Restricted() {
		return where + ", and with database_role: restricted the app's login cannot run them, so the app fails to start"
	}
	return where
}

func migrationsAlready(r Repo) string {
	if r.ManifestErr == nil && r.Manifest.Migrate != "" {
		return "whisk.yaml migrate already runs them once per deploy"
	}
	return "whisk.yaml migrate runs them once per deploy instead"
}

func commandMigration(c startCommand, _ int) (migration, bool) {
	for _, re := range migrateCommands {
		if m := re.FindString(c.Text); m != "" {
			return migration{file: c.File, line: c.Line, text: strings.Trim(strings.TrimSpace(m), `"'`)}, true
		}
	}
	return migration{}, false
}

func entryMigration(f File) (int, bool) {
	lang := stack.LangOf(f.Path)
	src := blankComments(lang, f.Content)
	found := lo.FilterMap(slices.Concat(migrateCode[lang], migrateCommands), func(re *regexp.Regexp, _ int) (int, bool) {
		loc := re.FindIndex(src)
		if loc == nil {
			return 0, false
		}
		return loc[0], true
	})
	if len(found) == 0 {
		return 0, false
	}
	return lineAt(src, slices.Min(found)), true
}

func w103(r Repo, _ Context) outcome {
	return heavyAtStart(entryFiles(r, r.parsed.start))
}

func heavyAtStart(entries []File) outcome {
	if len(entries) == 0 {
		return skip("W103", "no entry file was found (the file the start command runs, package.json main, or src/index.ts, main.py and the like)")
	}
	return outcome{findings: lo.FilterMap(entries, func(f File, _ int) (Finding, bool) {
		h, ok := heavyImport(f)
		if !ok {
			return Finding{}, false
		}
		return rules.NewFinding("W103", h.File, h.Line, fmt.Sprintf("%s loads %s when the app starts; it is a large library and slows every start.", h.File, h.Name)), true
	})}
}

var reNodeFile = regexp.MustCompile(`(?:^|[\s"'/])node\s+(?:-[\w-]+(?:=\S+)?\s+)*[\w@./-]+\.(?:m?js|cjs)\b`)

var reBundler = regexp.MustCompile(`\b(?:esbuild|tsup|rollup|webpack|ncc)\b|\bbun\s+build\b|\bvite\s+build\b[^&|;\n]*--ssr\b`)

var reInstall = regexp.MustCompile(`\b(?:npm\s+(?:ci|install|i)|yarn(?:\s+install)?|pnpm\s+(?:install|i)|bun\s+install)\b`)

var bundlerConfigs = regexp.MustCompile(`^(?:esbuild|tsup|rollup|webpack)\.config\.[cm]?[jt]s$`)

var reScriptFile = regexp.MustCompile(`\bnode\s+(?:-[\w-]+(?:=\S+)?\s+)*([\w./-]+\.(?:m?js|cjs))\b`)

var reBundlerImport = regexp.MustCompile(`["'](?:esbuild|rollup|tsup|webpack|@vercel/ncc)["']`)

func bundles(r Repo) bool {
	scripts, _ := packageScripts(r.Read("package.json"))
	for _, s := range scripts {
		if reBundler.MatchString(s) {
			return true
		}
		for _, m := range reScriptFile.FindAllStringSubmatch(s, -1) {
			if src := r.Read(strings.TrimPrefix(m[1], "./")); src != nil && reBundlerImport.Match(src) {
				return true
			}
		}
	}
	for _, in := range r.parsed.dockerfile {
		if in.Keyword == "RUN" && reBundler.MatchString(in.Text) {
			return true
		}
	}
	for _, f := range r.Files {
		if bundlerConfigs.MatchString(f.Path) {
			return true
		}
	}
	return false
}

func shipsNodeModules(r Repo) bool {
	names := dockerfiles(r)
	if len(names) == 0 {
		var pkg struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		src := r.Read("package.json")
		return src != nil && json.Unmarshal(src, &pkg) == nil && len(pkg.Dependencies) > 0
	}
	for _, in := range finalStage(r.parsed.dockerfile) {
		switch in.Keyword {
		case "COPY", "ADD":
			if strings.Contains(in.Text, "node_modules") {
				return true
			}
		case "RUN":
			if reInstall.MatchString(in.Text) {
				return true
			}
		}
	}
	return false
}

func w104(r Repo, _ Context) outcome {
	if r.Read("package.json") == nil {
		return outcome{}
	}
	at, ok := lo.Find(r.parsed.start, func(c startCommand) bool { return reNodeFile.MatchString(c.Text) })
	if !ok || !shipsNodeModules(r) || bundles(r) {
		return outcome{}
	}
	return one("W104", at.File, at.Line, appName(r)+" loads its libraries file by file at start, which is slow inside Whisk's sandbox.")
}

func appName(r Repo) string {
	if r.ManifestErr == nil && r.Manifest.Name != "" {
		return r.Manifest.Name
	}
	return "The app"
}
