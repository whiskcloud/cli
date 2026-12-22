//purity:shell

package doctor

import (
	"slices"
	"strings"

	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/safefile"
)

func applyEdits(dir string, edits []Edit) error {
	ordered := slices.SortedStableFunc(slices.Values(edits), func(a, b Edit) int { return strings.Compare(a.Path, b.Path) })
	for _, e := range ordered {
		if _, err := safefile.Inside(dir, e.Path); err != nil {
			return err
		}
	}
	for _, e := range ordered {
		if err := safefile.Write(dir, e.Path, e.Content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func planFixes(r Repo, findings []Finding) (edits []Edit, notes []string) {
	plan := lo.Reduce(findings, func(p fixPlan, f Finding, _ int) fixPlan { return planned(r, p, f) }, fixPlan{manifest: r.ManifestSrc})
	return finished(r, findings, plan)
}

func planned(r Repo, p fixPlan, f Finding) fixPlan {
	switch f.Rule {
	case "W011":
		return untrack(r, p, f)
	case "W040":
		return addGraph(r, p, f)
	}
	return changeManifest(r, p, f)
}

func changeManifest(r Repo, p fixPlan, f Finding) fixPlan {
	switch f.Rule {
	case "W051":
		return addSecret(p, firstWord(f.Message))
	case "W052":
		return removePublic(p, publicEntry(f.Message))
	case "W022":
		return healthPath(r, p)
	}
	return p
}

func addGraph(r Repo, p fixPlan, f Finding) fixPlan {
	e, ok := scaffoldGraph(r, f)
	if !ok {
		return p
	}
	return p.editing(e)
}

func addSecret(p fixPlan, name string) fixPlan {
	wanted := p.takes(name)
	if !wanted {
		return p
	}
	next, err := manifestAddSecret(p.manifest, name)
	return p.changedBy(next, err, "whisk.yaml: added "+name+" to secrets")
}

func removePublic(p fixPlan, entry string) fixPlan {
	wanted := p.drops(entry)
	if !wanted {
		return p
	}
	next, err := manifestRemovePublic(p.manifest, []string{entry})
	return p.changedBy(next, err, "whisk.yaml: removed "+entry+" from routes.public")
}

func healthPath(r Repo, p fixPlan) fixPlan {
	wanted := wantsHealthPath(r, p)
	if !wanted {
		return p
	}
	next, err := manifestSetHealthPath(p.manifest, "/health")
	if err != nil {
		return p
	}
	return p.rewriting(next, "whisk.yaml: health.path set to /health, the route that exists in code")
}

func scaffoldGraph(r Repo, f Finding) (Edit, bool) {
	name, file := missingGraph(r, f)
	steps := scaffoldSteps(r, name, file)
	none := len(steps) == 0
	if none {
		return Edit{}, false
	}
	doc := chained(steps)
	out, err := yaml.Marshal(doc)
	if err != nil {
		return Edit{}, false
	}
	return graphEdit(name, file, steps, out), true
}
