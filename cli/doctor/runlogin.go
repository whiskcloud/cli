package doctor

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/over"
)

var (
	reSetRole = regexp.MustCompile(`(?i)\bset\s+(?:local\s+|session\s+)?role\s+\S`)
	reRunDDL  = regexp.MustCompile(`(?i)\b(?:create\s+(?:or\s+replace\s+)?(?:unique\s+)?(?:table|index|schema|policy|extension|function|trigger|view|sequence|type)|alter\s+(?:table|policy|schema|sequence|function|view)|drop\s+(?:table|policy|schema|index|function|trigger|view|sequence))\b`)
)

func migrationPath(p string) bool {
	lower := strings.ToLower(p)
	return strings.Contains(lower, "migrat") || strings.Contains(lower, "alembic") || strings.HasPrefix(lower, "drizzle/") || strings.Contains(lower, "/drizzle/") || strings.HasSuffix(lower, ".sql")
}

func migrationFiles(files []File, migrate string) map[string]bool {
	start := over.Keep(files, func(f File) bool { return migrationPath(f.Path) || commandNames(migrate, f.Path) })
	return importClosure(files, pathsOf(start))
}

func commandNames(command, p string) bool {
	if command == "" {
		return false
	}
	stem := strings.TrimSuffix(path.Base(p), path.Ext(p))
	for _, word := range strings.Fields(command) {
		w := strings.Trim(word, `"'`)
		if strings.TrimSuffix(path.Base(w), path.Ext(w)) == stem && strings.ContainsAny(w, "./") {
			return true
		}
	}
	return false
}

func runLoginHits(files []File, migrations map[string]bool) (roles, ddl []hit) {
	sources := lo.Map(files, func(f File, _ int) File {
		return File{Path: f.Path, Content: blankComments(stack.LangOf(f.Path), f.Content)}
	})
	switched := lo.Map(sources, func(f File, _ int) []hit { return roleHits(f) })
	changed := lo.Map(sources, func(f File, _ int) []hit {
		if migrations[f.Path] {
			return nil
		}
		return ddlHits(f)
	})
	return slices.Concat(switched...), slices.Concat(changed...)
}

func roleHits(f File) []hit {
	return lo.Map(reSetRole.FindAllIndex(f.Content, -1), func(loc []int, _ int) hit {
		return hit{Name: strings.TrimSpace(string(f.Content[loc[0]:loc[1]])), File: f.Path, Line: lineAt(f.Content, loc[0])}
	})
}

func ddlHits(f File) []hit {
	loc := reRunDDL.FindIndex(f.Content)
	if loc == nil {
		return nil
	}
	return []hit{{Name: strings.Join(strings.Fields(string(f.Content[loc[0]:loc[1]])), " "), File: f.Path, Line: lineAt(f.Content, loc[0])}}
}

func w105(r Repo, _ Context) outcome {
	if !r.Manifest.Restricted() {
		return outcome{}
	}
	code := r.AllCode()
	roles, ddl := runLoginHits(code, migrationFiles(code, r.Manifest.Migrate))
	switched := lo.Map(roles, func(h hit, _ int) outcome {
		return one("W105", h.File, h.Line, fmt.Sprintf("%s switches role at line %d; with database_role: restricted the app's login is a member of no role, so it fails.", h.File, h.Line))
	})
	changed := lo.Map(ddl, func(h hit, _ int) outcome {
		return one("W105", h.File, h.Line, fmt.Sprintf("%s runs %s outside the migrations; with database_role: restricted the app's login cannot change the schema, so it fails with permission denied.", h.File, strings.ToLower(h.Name)))
	})
	return gathered(slices.Concat(switched, changed))
}
