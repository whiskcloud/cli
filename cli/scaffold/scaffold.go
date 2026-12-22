package scaffold

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/hostfiles"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/names"
)

var (
	reNotSlug = regexp.MustCompile(`[^a-z0-9]+`)
)

const MaxSlug = names.AppSlugMax

func Slug(name string) (string, error) {
	s := shorten(strings.Trim(reNotSlug.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "-"), "-"))
	if !names.AppSlug(s) {
		return "", fmt.Errorf("%q does not make a valid app slug (3 to 40 of a-z, 0-9 and single hyphens)", name)
	}
	return s, nil
}

func shorten(s string) string {
	if len(s) > MaxSlug {
		return strings.Trim(s[:MaxSlug], "-")
	}
	return s
}

func CheckSlug(s string) error {
	if !names.AppSlug(s) {
		return fmt.Errorf("%q is not a valid app slug: 3 to 40 characters of a-z, 0-9 and single hyphens, starting and ending with a letter or digit", s)
	}
	return nil
}

func ManifestName(slug string) string {
	var v any
	if err := yaml.Unmarshal([]byte(slug), &v); err == nil && v == slug {
		return slug
	}
	return strconv.Quote(slug)
}

func Manifest(slug string, s stack.Stack, h hostfiles.Found) string {
	var b strings.Builder
	w := func(lines ...string) {
		for _, l := range lines {
			b.WriteString(l + "\n")
		}
	}
	w("# whisk.yaml, conventions version 1. `whisk schema` documents every field;",
		"# `whisk doctor` checks this file and the code against the conventions.")
	if !h.Empty() {
		w("#", "# Written from "+strings.Join(h.Files, ", ")+".")
		if len(h.Notes) > 0 {
			w("# Still to do by hand:")
			for _, n := range h.Notes {
				w(comment("- "+n, "  ")...)
			}
		}
	}
	health := "/health"
	if strings.HasPrefix(h.Health, "/") {
		health = h.Health
	}
	public := `["/", "/health"]`
	if health != "/health" {
		public = fmt.Sprintf(`["/", %q]`, health)
	}
	w("whisk: 1",
		"name: "+ManifestName(slug),
		"",
		"routes:",
		"  # Anyone can reach these paths; every other path needs a signed-in member of the org.",
		"  # `*` matches within a path segment, `**` across segments.",
		"  public: "+public,
		"",
		"health:",
		"  path: "+health+"   # must answer 200 once the app can serve",
		"  timeout: 90",
		"",
		"database: app   # app (its own database), shared:<name>, or none")
	switch {
	case h.Migrate != "":
		w(fmt.Sprintf("migrate: %q   # runs before each deploy with DATABASE_URL set", h.Migrate))
	case s.Migrate != "":
		w(fmt.Sprintf("migrate: %q   # runs before each deploy with DATABASE_URL set", s.Migrate))
	default:
		w("# migrate: \"<command>\"   # runs before each deploy with DATABASE_URL set, for example", "#   node dist/migrate.js, alembic upgrade head, ./server migrate")
	}
	if d := strings.TrimPrefix(h.Dockerfile, "./"); d != "" && d != "Dockerfile" {
		w("", "build:", fmt.Sprintf("  dockerfile: %q", d))
	}
	w("", "# Names of values a human sets in the dashboard; read them from the environment.")
	if len(h.Secrets) == 0 {
		w("secrets: []")
	} else {
		w("secrets:")
		for _, n := range h.Secrets {
			w("  - " + n)
		}
	}
	w("", "# Plain configuration the app reads from the environment.")
	if len(h.Env) == 0 {
		w("# env:", "#   LOG_LEVEL: info")
	} else {
		w("env:")
		for _, k := range sortedKeys(h.Env) {
			w(fmt.Sprintf("  %s: %q", k, h.Env[k]))
		}
	}
	if h.KV {
		w("", "kv: true   # a Redis-protocol store of the app's own, as WHISK_KV_URL")
	}
	if len(h.Workers) > 0 {
		w("",
			"# Workers run beside the web process, one copy each, and only in a Promoted app:",
			"# production waits for an owner to promote it. database: direct gives a worker a",
			"# session connection, for queues that LISTEN or take advisory locks.",
			"workers:")
		for _, wk := range h.Workers {
			w("  - name: "+wk.Name,
				fmt.Sprintf("    command: %q", wk.Command),
				"    database: "+wk.Database)
		}
	}
	w("",
		"# Scheduled and event-driven functions, each with a declared graph.",
		"# functions:",
		"#   - name: nightly-summary",
		`#     cron: "0 6 * * *"`,
		"#     graph: workflows/nightly-summary.graph.yaml",
		"#   - name: on-order",
		"#     event: order.created",
		"#     graph: workflows/on-order.graph.yaml",
		"",
		"# Inbound webhooks: the platform verifies the signature and delivers to the handler.",
		"# webhooks:",
		"#   - name: stripe",
		"#     preset: stripe",
		"#     secret: STRIPE_WEBHOOK_SECRET",
		"#     handler: /hooks/stripe")
	return b.String()
}

func comment(text, indent string) []string {
	return wrap(strings.Fields(hostfiles.Clean(text)), "#", "# "+indent[1:])
}

func wrap(words []string, line, next string) []string {
	if len(words) == 0 {
		return []string{line}
	}
	if len(line)+1+len(words[0]) > 100 && line != "#" {
		return append([]string{line}, wrap(words[1:], next+" "+words[0], next)...)
	}
	return wrap(words[1:], line+" "+words[0], next)
}

func sortedKeys(m map[string]string) []string {
	return slices.Sorted(maps.Keys(m))
}

const Gitattributes = "* text=auto eol=lf\n"

var GitignoreLines = []string{".whisk/dev/", ".env", ".env.*", "!.env.example"}

func MergeGitignore(existing string) (string, []string) {
	have := strings.Split(existing, "\n")
	added := kept(GitignoreLines, func(l string) bool {
		return !slices.ContainsFunc(have, func(h string) bool { return strings.TrimSpace(h) == l })
	})
	if len(added) == 0 {
		return existing, nil
	}
	return gitignoreHead(existing) + strings.Join(added, "\n") + "\n", added
}

func gitignoreHead(existing string) string {
	switch {
	case existing == "":
		return ""
	case strings.HasSuffix(existing, "\n"):
		return existing + "\n# whisk\n"
	}
	return existing + "\n\n# whisk\n"
}

func codeNames(all []string) []string {
	return kept(all, func(n string) bool { return !Ignorable(n) })
}

var agentFiles = map[string]bool{"CLAUDE.md": true, "AGENTS.md": true, "GEMINI.md": true, "CLAUDE.local.md": true}

func Ignorable(name string) bool { return strings.HasPrefix(name, ".") || agentFiles[name] }

func ListFiles(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if stack.IsVendored(filepath.ToSlash(rel)+"/x") || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			if strings.Count(filepath.ToSlash(rel), "/") >= 1 {
				return filepath.SkipDir
			}
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	return out
}

func kept[T any](xs []T, keep func(T) bool) []T {
	return slices.Collect(func(yield func(T) bool) {
		for _, x := range xs {
			if keep(x) && !yield(x) {
				return
			}
		}
	})
}

func entryNames(entries []os.DirEntry) []string {
	return slices.Collect(func(yield func(string) bool) {
		for _, e := range entries {
			if !yield(e.Name()) {
				return
			}
		}
	})
}
