package doctor

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/scaffold"
	"github.com/whisk-run/contract/manifest"
)

type Edit struct {
	Path    string
	Content []byte
	Note    string
}

type fixPlan struct {
	manifest []byte
	changed  bool
	edits    []Edit
	notes    []string
}

func untrack(r Repo, p fixPlan, f Finding) fixPlan {
	switch {
	case localDevFile(f.File):
		if !r.IsGit {
			return p
		}
		return fixPlan{manifest: p.manifest, changed: p.changed, edits: p.edits, notes: appendNew(p.notes, []string{"run: git rm -r --cached .whisk/dev"})}
	case strings.HasPrefix(filepath.Base(f.File), ".env"):
		return p.noting("run: git rm --cached " + f.File)
	}
	return p
}

func (p fixPlan) takes(name string) bool { return name != "" && p.manifest != nil }

func (p fixPlan) drops(entry string) bool { return p.takes(entry) && !strings.ContainsAny(entry, "*") }

func (p fixPlan) changedBy(next []byte, err error, note string) fixPlan {
	if err != nil || string(next) == string(p.manifest) {
		return p
	}
	return p.rewriting(next, note)
}

func wantsHealthPath(r Repo, p fixPlan) bool {
	found, _ := routeFound(r, "/health", "GET")
	return found && r.Manifest.Health.Path != "/health" && p.manifest != nil
}

func (p fixPlan) noting(note string) fixPlan {
	return fixPlan{manifest: p.manifest, changed: p.changed, edits: p.edits, notes: slices.Concat(p.notes, []string{note})}
}

func (p fixPlan) rewriting(manifest []byte, note string) fixPlan {
	return fixPlan{manifest: manifest, changed: true, edits: p.edits, notes: slices.Concat(p.notes, []string{note})}
}

func (p fixPlan) editing(e Edit) fixPlan {
	return fixPlan{manifest: p.manifest, changed: p.changed, edits: slices.Concat(p.edits, []Edit{e}), notes: slices.Concat(p.notes, []string{e.Note})}
}

func finished(r Repo, findings []Finding, p fixPlan) ([]Edit, []string) {
	ignored := withGitignore(r, findings, p)
	if !ignored.changed {
		return ignored.edits, ignored.notes
	}
	return slices.Concat(ignored.edits, []Edit{{Path: manifestFile, Content: ignored.manifest, Note: "whisk.yaml rewritten"}}), ignored.notes
}

func withGitignore(r Repo, findings []Finding, p fixPlan) fixPlan {
	if !hasRule(findings, "W011") {
		return p
	}
	e, ok := gitignoreEdit(r)
	if !ok {
		return p
	}
	return p.editing(e)
}

func hasRule(findings []Finding, id string) bool {
	for _, f := range findings {
		if f.Rule == id {
			return true
		}
	}
	return false
}

var reFirstWord = regexp.MustCompile(`^([A-Z][A-Z0-9_]*)\b`)

func firstWord(msg string) string {
	if m := reFirstWord.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return ""
}

var rePublicEntry = regexp.MustCompile(`routes\.public entry (\S+) covers`)

func publicEntry(msg string) string {
	if m := rePublicEntry.FindStringSubmatch(msg); m != nil {
		return m[1]
	}
	return ""
}

func gitignoreEdit(r Repo) (Edit, bool) {
	existing := string(r.Read(".gitignore"))
	have := lo.Keyify(lo.Map(strings.Split(existing, "\n"), func(l string, _ int) string { return strings.TrimSpace(l) }))
	add := lo.Filter(scaffold.GitignoreLines, func(want string, _ int) bool {
		_, ok := have[want]
		return !ok
	})
	if len(add) == 0 {
		return Edit{}, false
	}
	return Edit{Path: ".gitignore", Content: []byte(endingInNewline(existing) + strings.Join(add, "\n") + "\n"), Note: ".gitignore: added " + strings.Join(add, ", ")}, true
}

func endingInNewline(s string) string {
	if s != "" && !strings.HasSuffix(s, "\n") {
		return s + "\n"
	}
	return s
}

var reGraphMissing = regexp.MustCompile(`^Function (\S+) names graph (\S+), which does not exist\.$`)

type graphStep struct {
	ID    string `yaml:"id"`
	Label string `yaml:"label,omitempty"`
	Next  string `yaml:"next,omitempty"`
}

type graphDoc struct {
	Steps []graphStep `yaml:"steps"`
}

func scaffoldSteps(r Repo, name, file string) []string {
	if name == "" || file == "" {
		return nil
	}
	return stepsForFunction(r, name)
}

func graphEdit(name, file string, steps []string, out []byte) Edit {
	header := fmt.Sprintf("# Declared graph for %s, scaffolded by whisk doctor --fix from the step names in code.\n# Add labels, decisions (id ending in ?) and branches as the function grows.\n", name)
	return Edit{Path: file, Content: []byte(header + string(out)), Note: file + ": scaffolded from " + strings.Join(steps, ", ")}
}

func missingGraph(r Repo, f Finding) (name, file string) {
	switch m := reGraphMissing.FindStringSubmatch(f.Message); {
	case m != nil:
		return m[1], m[2]
	case strings.Contains(f.Message, "the file is empty") && f.File != "":
		fn, _, _ := lo.FindLastIndexOf(r.Manifest.Functions, func(fn manifest.Function) bool { return fn.Graph == f.File })
		return fn.Name, f.File
	}
	return "", ""
}

func chained(steps []string) graphDoc {
	return graphDoc{Steps: lo.Map(steps, func(id string, i int) graphStep {
		if i+1 < len(steps) {
			return graphStep{ID: id, Next: steps[i+1]}
		}
		return graphStep{ID: id}
	})}
}

func stepsForFunction(r Repo, name string) []string {
	needle := regexp.MustCompile(`["'` + "`" + `]` + regexp.QuoteMeta(name) + `["'` + "`" + `]`)
	naming := lo.Filter(r.AllCode(), func(f File, _ int) bool { return needle.Match(f.Content) })
	return lo.Uniq(lo.FlatMap(naming, func(f File, _ int) []string {
		return lo.Map(stepCalls(f), func(h hit, _ int) string { return h.Name })
	}))
}
