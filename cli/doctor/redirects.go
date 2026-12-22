package doctor

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/samber/lo"

	rules "github.com/whisk-run/contract/doctor"
	"github.com/whisk-run/contract/redirects"
)

type RedirectSet struct {
	Rules []redirects.Rule
	File  []string
	Line  []int
}

func loadRedirects(r Repo) (RedirectSet, outcome) {
	own := manifestRedirects(r)
	if r.Manifest.RedirectsFile == "" {
		return own, outcome{}
	}
	name := path.Clean(r.Manifest.RedirectsFile)
	if !r.Has(name) {
		line := yamlLine(r.ManifestNode, "/redirects_file")
		return own, one("W110", manifestFile, line, fmt.Sprintf("redirects_file names %s, which does not exist.", name))
	}
	parsed, bad := redirects.ParseFile(r.Read(name))
	out := gathered(lo.Map(bad, func(p redirects.LineProblem, _ int) outcome { return one("W110", name, p.Line, p.Message) }))
	return RedirectSet{
		Rules: slices.Concat(own.Rules, parsed.Rules),
		File:  slices.Concat(own.File, lo.Map(parsed.Rules, func(redirects.Rule, int) string { return name })),
		Line:  slices.Concat(own.Line, lo.Map(parsed.Rules, func(_ redirects.Rule, i int) int { return parsed.Lines[i] })),
	}, out
}

func manifestRedirects(r Repo) RedirectSet {
	return RedirectSet{
		Rules: slices.Concat(r.Manifest.Redirects),
		File:  slices.Concat(lo.Map(r.Manifest.Redirects, func(redirects.Rule, int) string { return manifestFile })),
		Line: slices.Concat(lo.Map(r.Manifest.Redirects, func(_ redirects.Rule, i int) int {
			return yamlLine(r.ManifestNode, fmt.Sprintf("/redirects/%d", i))
		})),
	}
}

func w110(r Repo, _ Context) outcome {
	set, out := r.parsed.redirects.set, r.parsed.redirects.out
	if len(out.findings) > 0 || r.Manifest.RedirectsFile == "" {
		return out
	}
	return gathered(lo.Map(r.parsed.redirects.problems, func(p redirects.Problem, _ int) outcome {
		i := min(p.Index, len(set.Rules)-1)
		return one("W110", set.File[i], set.Line[i], fmt.Sprintf("%s %s", p.Field, p.Message))
	}))
}

func w111(r Repo, _ Context) outcome {
	return outcome{findings: r.parsed.redirects.chains}
}

func chainWords(hops []string) string {
	return hops[0] + " redirects to " + hops[1] + strings.Join(lo.Map(hops[2:], func(h string, _ int) string { return ", which redirects to " + h }), "") + "."
}

func (s RedirectSet) Chains() []Finding {
	var out []Finding
	for _, c := range redirects.Chains(s.Rules) {
		out = append(out, rules.NewFinding("W111", s.File[c.Index], s.Line[c.Index], chainWords(c.Hops)))
	}
	return out
}

func manifestUnread(r Repo) ([]Finding, bool) {
	if found := w001(r, Context{}).findings; len(found) > 0 {
		return found, true
	}
	found := w002(r, Context{}).findings
	return found, len(found) > 0
}
