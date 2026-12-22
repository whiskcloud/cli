package doctor

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
)

var staffRoute = map[stack.Lang][]*regexp.Regexp{
	stack.JS: {regexp.MustCompile("(?i)\\.(?:get|post|put|patch|delete|all|use|route)\\(\\s*[\"'`](/[^\"'`]*)[\"'`]")},
	stack.PY: {regexp.MustCompile(`@\w+\.(?:get|post|put|patch|delete|route|api_route)\(\s*["'](/[^"']*)["']`)},
	stack.GO: {
		regexp.MustCompile(`\.(?:Get|Post|Put|Patch|Delete|Any|Group|Route|Handle|HandleFunc|GET|POST|PUT|PATCH|DELETE)\(\s*"(?:[A-Z]+ )?(/[^"]*)"`),
	},
}

var fileRouteDir = regexp.MustCompile(`(?:^|/)(?:app|pages|routes|server/api)/`)

var fileRouteExt = map[string]bool{".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".svelte": true, ".vue": true, ".astro": true}

var callerChecks = regexp.MustCompile(`(?i)x-whisk-(?:audience|roles)|x_whisk_(?:audience|roles)|\b(?:has_?role|scope_?for|can_?see|can_?change|require_?team|is_?team)\s*\(|\.(?:audience|roles)\b|\[["'](?:audience|roles)["']\]`)

func middlewareFile(p string) bool {
	base := strings.TrimSuffix(path.Base(p), path.Ext(p))
	return base == "middleware" || base == "hooks.server"
}

func w180(r Repo, c Context) outcome {
	if r.Manifest.CustomerIdentity != "app" && r.Manifest.CustomerIdentity != "org" {
		return outcome{}
	}
	if promotedNow(c) || isShop(r) || ownSignin(r) {
		return outcome{}
	}
	code := serverCode(r)
	if slices.ContainsFunc(code, func(f File) bool { return middlewareFile(f.Path) && callerChecks.Match(f.Content) }) {
		return outcome{}
	}
	return gathered(lo.Map(code, func(f File, _ int) outcome { return uncheckedStaffRoute(f) }))
}

func uncheckedStaffRoute(f File) outcome {
	if helperModule(f.Path) || callerChecks.Match(f.Content) {
		return outcome{}
	}
	route, line, ok := firstStaffRoute(f)
	if !ok {
		return outcome{}
	}
	return one("W180", f.Path, line, fmt.Sprintf("%s serves %s, a route named for staff, and never checks who the caller is, so every signed-in customer can open it.", f.Path, route))
}

func firstStaffRoute(f File) (string, int, bool) {
	if loc := fileRouteDir.FindStringIndex(f.Path); loc != nil && fileRouteExt[path.Ext(f.Path)] {
		rest := "/" + f.Path[loc[1]:]
		if adminSegment.MatchString(path.Dir(rest)) {
			return path.Dir(rest), 1, true
		}
	}
	for _, re := range staffRoute[stack.LangOf(f.Path)] {
		for _, m := range re.FindAllSubmatchIndex(f.Content, -1) {
			if route := string(f.Content[m[2]:m[3]]); adminSegment.MatchString(route) {
				return route, lineAt(f.Content, m[0]), true
			}
		}
	}
	return "", 0, false
}
