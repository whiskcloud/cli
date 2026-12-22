package doctor

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/over"
)

const sqlShape = `(?:select\s[^"'` + "`" + `]*?\bfrom\b|insert\s+into\b|update\s+\S+\s+set\b|delete\s+from\b)`

var sqlFromStrings = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile("(?i)\\.(?:unsafe|query|execute|raw|run|all|get|prepare)\\(\\s*`\\s*" + sqlShape + "[^`]*\\$\\{"),
		regexp.MustCompile(`(?i)\.(?:unsafe|query|execute|raw|run|all|get|prepare)\(\s*(?:"\s*` + sqlShape + `[^"]*"|'\s*` + sqlShape + `[^']*')\s*\+`),
	},
	stack.PY: {
		regexp.MustCompile(`(?i)\bf["']{1,3}\s*` + sqlShape + `[^"']*\{`),
		regexp.MustCompile(`(?i)(?:"\s*` + sqlShape + `[^"]*"|'\s*` + sqlShape + `[^']*')\s*(?:%\s*[\w(]|\.format\(|\+\s*\w)`),
	},
}

var startsWithSQL = regexp.MustCompile(`(?is)^.\s*` + sqlShape)

func w096(r Repo, _ Context) outcome {
	constants := goConstants(r, r.Code(stack.GO))
	return gathered(lo.Map(serverCode(r), func(f File, _ int) outcome { return joinedSQL(r, f, constants) }))
}

func joinedSQL(r Repo, f File, constants map[string]bool) outcome {
	if schemaFile(f.Path) {
		return outcome{}
	}
	hs := sqlJoins(r, f, constants)
	if len(hs) == 0 {
		return outcome{}
	}
	h := earliest(hs)
	return one("W096", f.Path, h.Line, fmt.Sprintf("%s line %d builds SQL by joining text, so a value a person types can change the statement.", f.Path, h.Line))
}

func sqlJoins(r Repo, f File, constants map[string]bool) []hit {
	if stack.LangOf(f.Path) == stack.GO {
		return goSQLFromStrings(r, f, constants)
	}
	return matches(f, sqlFromStrings[stack.LangOf(f.Path)], 0)
}

var rawHTML = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {
		regexp.MustCompile(`\bdangerouslySetInnerHTML\b`),
		regexp.MustCompile("\\.(?:innerHTML|outerHTML)\\s*\\+?=\\s*(?:[^\"'`\\s]|`[^`]*\\$\\{|[\"'][^\"']*[\"']\\s*\\+)"),
		regexp.MustCompile(`\.insertAdjacentHTML\(`),
		regexp.MustCompile(`\bdocument\.write(?:ln)?\(`),
	},
	stack.PY: {
		regexp.MustCompile(`\bMarkup\(`),
		regexp.MustCompile(`\bmark_safe\(`),
		regexp.MustCompile(`\bautoescape\s*=\s*False\b`),
	},
	stack.GO: {
		regexp.MustCompile(`\btemplate\.HTML\(`),
	},
}

var rawHTMLMarkup = []*regexp.Regexp{
	regexp.MustCompile(`\|\s*safe\b`),
	regexp.MustCompile(`\bv-html\s*=`),
	regexp.MustCompile(`\{@html\s`),
	regexp.MustCompile(`\{\{\{[^}]`),
}

func w097(r Repo, _ Context) outcome {
	return gathered(lo.Map(pageFiles(r), func(f File, _ int) outcome { return rawInserts(f) }))
}

func rawInserts(f File) outcome {
	hs := matches(f, rawPatterns(f.Path), 0)
	if len(hs) == 0 {
		return outcome{}
	}
	h := earliest(hs)
	return one("W097", f.Path, h.Line, fmt.Sprintf("%s line %d inserts text as raw HTML; if any of it came from a person, it can run as script in another person's browser.", f.Path, h.Line))
}

func rawPatterns(p string) []*regexp.Regexp {
	if pats := rawHTML[stack.LangOf(p)]; pats != nil {
		return pats
	}
	return rawHTMLMarkup
}

type ownedTable struct{ table, owner string }

const ownerColumns = `owner_id|author_id|customer_id|user_id|created_by`

var (
	createTableSQL   = regexp.MustCompile(`(?is)create\s+table\s+(?:if\s+not\s+exists\s+)?(?:"?\w+"?\.)?"?(\w+)"?\s*\((.*?)\)\s*;`)
	ownerColumnSQL   = regexp.MustCompile(`(?i)(?:^|[\s,(])"?(` + ownerColumns + `)"?\s+\w`)
	drizzleTable     = regexp.MustCompile(`(?s)pgTable\(\s*["'](\w+)["']\s*,\s*\{(.*?)\n\}`)
	alembicTable     = regexp.MustCompile(`(?s)create_table\(\s*["'](\w+)["'](.*?)\n\s*\)`)
	ownerColumnQuote = regexp.MustCompile(`["'](` + ownerColumns + `)["']`)
	sqlLiteral       = regexp.MustCompile("(?s)\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|`[^`]*`")
)

func ownedTables(files []File) map[string]string {
	return lo.SliceToMap(lo.FlatMap(files, func(f File, _ int) []ownedTable { return ownedIn(f) }), func(o ownedTable) (string, string) {
		return o.table, o.owner
	})
}

func ownedIn(f File) []ownedTable {
	switch {
	case f.Content == nil || f.Binary:
		return nil
	case strings.HasSuffix(strings.ToLower(f.Path), ".sql"):
		return lo.Map(ownerMatches(f.Content, createTableSQL, ownerColumnSQL), func(o ownedTable, _ int) ownedTable {
			return ownedTable{table: o.table, owner: strings.ToLower(o.owner)}
		})
	case stack.LangOf(f.Path) == stack.JS:
		return ownerMatches(f.Content, drizzleTable, ownerColumnQuote)
	case stack.LangOf(f.Path) == stack.PY:
		return ownerMatches(f.Content, alembicTable, ownerColumnQuote)
	}
	return nil
}

func ownerMatches(content []byte, tables, column *regexp.Regexp) []ownedTable {
	return lo.FilterMap(tables.FindAllSubmatch(content, -1), func(m [][]byte, _ int) (ownedTable, bool) {
		c := column.FindSubmatch(m[2])
		if c == nil {
			return ownedTable{}, false
		}
		return ownedTable{table: strings.ToLower(string(m[1])), owner: string(c[1])}, true
	})
}

func unscopedRead(stmt, table, owner string) bool {
	s := strings.ToLower(stmt)
	t := regexp.QuoteMeta(table)
	touches := regexp.MustCompile(`\b(?:from|join|update)\s+(?:"?\w+"?\.)?"?` + t + `"?(?:\s|$|,|;|\))`)
	if !touches.MatchString(s) || strings.Contains(s, owner) {
		return false
	}
	byID := regexp.MustCompile(`\bwhere\s+(?:"?` + t + `"?\.)?"?id"?\s*=`)
	return !byID.MatchString(s)
}

func w098(r Repo, _ Context) outcome {
	if r.Manifest.CustomerIdentity != "app" && r.Manifest.CustomerIdentity != "org" {
		return outcome{}
	}
	tables := ownedTables(r.Files)
	if len(tables) == 0 {
		return outcome{}
	}
	code := over.Keep(serverCode(r), func(f File) bool { return !schemaFile(f.Path) })
	return gathered(lo.Map(slices.Sorted(maps.Keys(tables)), func(table string, _ int) outcome { return firstUnscoped(code, table, tables[table]) }))
}

func firstUnscoped(code []File, table, owner string) outcome {
	for _, f := range code {
		if line, ok := unscopedLine(f.Content, table, owner); ok {
			return one("W098", f.Path, line, fmt.Sprintf("%s line %d reads %s without limiting it to %s, so with customers signed in one customer may see another's records.", f.Path, line, table, owner))
		}
	}
	return outcome{}
}

func unscopedLine(content []byte, table, owner string) (int, bool) {
	for _, loc := range sqlLiteral.FindAllIndex(content, -1) {
		if lit := string(content[loc[0]:loc[1]]); startsWithSQL.MatchString(lit) && unscopedRead(lit, table, owner) {
			return lineAt(content, loc[0]), true
		}
	}
	return 0, false
}

func schemaFile(p string) bool {
	l := strings.ToLower(p)
	return migrationFile(p) || strings.HasPrefix(l, "drizzle/") || strings.Contains(l, "/drizzle/") || strings.HasPrefix(path.Base(l), "schema.")
}

var writeRoute = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {regexp.MustCompile("(?i)\\.(post|put|patch|delete)\\(\\s*[\"'`](/[^\"'`]*)[\"'`]")},
	stack.PY: {regexp.MustCompile(`@\w+\.(post|put|patch|delete)\(\s*["'](/[^"']*)["']`)},
	stack.GO: {
		regexp.MustCompile(`\.(Post|Put|Patch|Delete|POST|PUT|PATCH|DELETE)\(\s*"(/[^"]*)"`),
		regexp.MustCompile(`\b(?:Handle|HandleFunc)\(\s*"(POST|PUT|PATCH|DELETE) (/[^"]*)"`),
	},
}

func routeGlob(p string) string {
	return strings.Join(lo.Map(strings.Split(p, "/"), func(s string, _ int) string { return lo.Ternary(routeParameter(s), "x", s) }), "/")
}

func routeParameter(s string) bool {
	return strings.HasPrefix(s, ":") || (strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")) || (strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">"))
}

var adminSegment = regexp.MustCompile(`(?i)(?:^|/)(?:admin|administrator|manage|internal|staff)(?:/|$|\*)`)

func w099(r Repo, c Context) outcome {
	staff := gathered(lo.Map(r.Manifest.Routes.Public, func(p string, i int) outcome { return publicStaffRoute(r, i, p) }))
	if promotedNow(c) || isShop(r) || ownSignin(r) {
		return staff
	}
	written := lo.FlatMap(serverCode(r), func(f File, _ int) []openWrite { return openWrites(r, f) })
	first := lo.UniqBy(written, func(w openWrite) string { return w.method + " " + w.route })
	return gathered(slices.Concat([]outcome{staff}, lo.Map(first, func(w openWrite, _ int) outcome { return unchallenged(w) })))
}

func publicStaffRoute(r Repo, i int, p string) outcome {
	if !adminSegment.MatchString(p) {
		return outcome{}
	}
	return one("W099", manifestFile, yamlLine(r.ManifestNode, fmt.Sprintf("/routes/public/%d", i)), fmt.Sprintf("routes.public lists %s, which is named for staff; anyone on the internet can open it.", p))
}

type openWrite struct {
	method, route, file string
	line                int
}

func openWrites(r Repo, f File) []openWrite {
	return lo.FlatMap(writeRoute[stack.LangOf(f.Path)], func(re *regexp.Regexp, _ int) []openWrite {
		return lo.FilterMap(re.FindAllSubmatchIndex(f.Content, -1), func(m []int, _ int) (openWrite, bool) {
			method := strings.ToUpper(string(f.Content[m[2]:m[3]]))
			route := string(f.Content[m[4]:m[5]])
			concrete := routeGlob(route)
			guarded := !r.Manifest.IsPublic(concrete) || r.Manifest.IsService(route) || (method == "POST" && r.Manifest.NeedsChallenge(concrete))
			return openWrite{method: method, route: route, file: f.Path, line: lineAt(f.Content, m[0])}, !guarded
		})
	})
}

func unchallenged(w openWrite) outcome {
	why := lo.Ternary(w.method == "POST", "anyone on the internet can send it, with no challenge to slow down a script", "anyone on the internet can change or delete data through it")
	return one("W099", w.file, w.line, fmt.Sprintf("%s %s is a public route, so %s.", w.method, w.route, why))
}

func earliest(hs []hit) hit {
	return lo.MinBy(hs, func(a, b hit) bool { return a.Line < b.Line })
}
