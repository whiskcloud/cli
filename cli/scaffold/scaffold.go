package scaffold

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/lo"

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

func origin(h hostfiles.Found) []string {
	if h.Empty() {
		return nil
	}
	written := []string{"#", "# Written from " + strings.Join(h.Files, ", ") + "."}
	if len(h.Notes) == 0 {
		return written
	}
	notes := lo.FlatMap(h.Notes, func(n string, _ int) []string { return comment("- "+n, "  ") })
	return slices.Concat(written, []string{"# Still to do by hand:"}, notes)
}

func routesAndHealth(name string, h hostfiles.Found) []string {
	health := lo.Ternary(strings.HasPrefix(h.Health, "/"), h.Health, "/health")
	if health != "/health" {
		return routeLines(name, health, fmt.Sprintf(`["/", %q]`, health))
	}
	return routeLines(name, health, `["/", "/health"]`)
}

func routeLines(name, health, public string) []string {
	return []string{"whisk: 1",
		"name: " + name,
		"",
		"routes:",
		"  # Anyone can reach these paths; every other path needs a signed-in member of the org.",
		"  # `*` matches within a path segment, `**` across segments.",
		"  public: " + public,
		"",
		"health:",
		"  path: " + health + "   # must answer 200 once the app can serve",
		"  timeout: 90",
		"",
		"database: app   # app (its own database), shared:<name>, or none"}
}

func migrateLines(s stack.Stack, h hostfiles.Found) []string {
	command := cmp.Or(h.Migrate, s.Migrate)
	if command == "" {
		return []string{"# migrate: \"<command>\"   # runs before each deploy with DATABASE_URL set, for example", "#   node dist/migrate.js, alembic upgrade head, ./server migrate"}
	}
	return []string{fmt.Sprintf("migrate: %q   # runs before each deploy with DATABASE_URL set", command)}
}

func buildLines(h hostfiles.Found) []string {
	d := strings.TrimPrefix(h.Dockerfile, "./")
	if d == "" || d == "Dockerfile" {
		return nil
	}
	return []string{"", "build:", fmt.Sprintf("  dockerfile: %q", d)}
}

func secretLines(h hostfiles.Found) []string {
	head := []string{"", "# Names of values a human sets in the dashboard; read them from the environment."}
	if len(h.Secrets) == 0 {
		return slices.Concat(head, []string{"secrets: []"})
	}
	return slices.Concat(head, []string{"secrets:"}, lo.Map(h.Secrets, func(n string, _ int) string { return "  - " + n }))
}

func envLines(h hostfiles.Found) []string {
	head := []string{"", "# Plain configuration the app reads from the environment."}
	if len(h.Env) == 0 {
		return slices.Concat(head, []string{"# env:", "#   LOG_LEVEL: info"})
	}
	return slices.Concat(head, []string{"env:"}, lo.Map(sortedKeys(h.Env), func(k string, _ int) string { return fmt.Sprintf("  %s: %q", k, h.Env[k]) }))
}

func storeAndWorkers(h hostfiles.Found) []string {
	kv := lo.Ternary(h.KV, []string{"", "kv: true   # a Redis-protocol store of the app's own, as WHISK_KV_URL"}, nil)
	if len(h.Workers) == 0 {
		return kv
	}
	return slices.Concat(kv, []string{"",
		"# Workers run beside the web process, one copy each, and only in a Promoted app:",
		"# production waits for an owner to promote it. database: direct gives a worker a",
		"# session connection, for queues that LISTEN or take advisory locks.",
		"workers:"},
		lo.FlatMap(h.Workers, func(w hostfiles.Worker, _ int) []string {
			return []string{"  - name: " + w.Name, fmt.Sprintf("    command: %q", w.Command), "    database: " + w.Database}
		}))
}

var trailingExamples = []string{"",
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
	"#     handler: /hooks/stripe"}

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

type walk int

const (
	walkOn walk = iota
	walkPrune
	walkTake
)

func listStep(rel, name string, dir bool) walk {
	switch {
	case rel == ".":
		return walkOn
	case !dir:
		return walkTake
	case stack.IsVendored(rel+"/x") || strings.HasPrefix(name, ".") || strings.Count(rel, "/") >= 1:
		return walkPrune
	}
	return walkOn
}
