package doctor

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
)

var (
	reCreateTable  = regexp.MustCompile(`(?i)\bcreate\s+(?:unlogged\s+)?table\s+(?:if\s+not\s+exists\s+)?((?:"[^"]+"|\w+)(?:\s*\.\s*(?:"[^"]+"|\w+))?)`)
	reAlembicTable = regexp.MustCompile(`\bop\.create_table\(\s*["'](\w+)["']`)
	reForceRLS     = regexp.MustCompile(`(?i)\balter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?((?:"[^"]+"|\w+)(?:\s*\.\s*(?:"[^"]+"|\w+))?)\s+force\s+row\s+level\s+security\b`)
)

func tableName(ref string) string {
	parts := strings.Split(ref, ".")
	return strings.ToLower(strings.Trim(strings.TrimSpace(parts[len(parts)-1]), `"`))
}

func migrationSources(r Repo) []File {
	return slices.Concat(r.Code(stack.PY), over.Keep(r.Files, func(f File) bool {
		return f.Content != nil && strings.EqualFold(path.Ext(f.Path), ".sql") && !stack.IsTest(f.Path) && !stack.IsVendored(f.Path)
	}))
}

func unprotectedTables(files []File) []hit {
	forced := over.Set(lo.Map(matchesAll(files, []*regexp.Regexp{reForceRLS}, 1), func(h hit, _ int) string { return tableName(h.Name) }))
	created := lo.Map(matchesAll(files, []*regexp.Regexp{reCreateTable, reAlembicTable}, 1), func(h hit, _ int) hit {
		return hit{Name: tableName(h.Name), File: h.File, Line: h.Line}
	})
	open := over.Keep(created, func(h hit) bool { return !forced[h.Name] })
	return slices.Concat(lo.UniqBy(open, func(h hit) string { return h.Name }))
}

func w095(r Repo, _ Context) outcome {
	if r.Manifest.CustomerIdentity != manifest.CustomerIdentityApp && r.Manifest.CustomerIdentity != manifest.CustomerIdentityOrg {
		return outcome{}
	}
	return gathered(lo.Map(unprotectedTables(migrationSources(r)), func(h hit, _ int) outcome {
		return one("W095", h.File, h.Line, fmt.Sprintf("Table %s is created in %s without row-level security, so a query that forgets its filter can show one customer another's rows.", h.Name, h.File))
	}))
}
