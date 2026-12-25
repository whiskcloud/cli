//purity:shell

package doctor

import (
	"go/token"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/gitcmd"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/redirects"
)

func readBuild(r Repo) []instruction {
	names := dockerfiles(r)
	none := len(names) == 0
	if none {
		return nil
	}
	return instructionLines(r.Read(names[0]))
}

func withParsed(r Repo) Repo {
	built := r.with(r.Undeployed, parsedRepo{dockerfile: readBuild(r)}, r.secrets)
	changes, changeProblems := custom.Records(recordSources(built.Files))
	moved, movedProblems := readNotes(over.Map(movedFiles(built.Files), readNote))
	links := readOldLinks(built.Files)
	read := readRedirects(built)
	return built.with(built.Undeployed, parsedRepo{
		dockerfile:       built.parsed.dockerfile,
		start:            walkStart(built),
		goFiles:          readGoFiles(built.Code(stack.GO)),
		graphs:           readGraphs(built),
		keyOwners:        readKeyOwners(built),
		changes:          changes,
		changeProblems:   changeProblems,
		moved:            moved,
		movedProblems:    movedProblems,
		redirects:        read,
		manifestProblems: readManifestProblems(built),
		remote:           gitcmd.Redact(built.WhiskRemote),
		oldLinks:         links,
		sentOn:           readSentOn(links, read.set.Rules),
	}, built.secrets)
}

func withRedirects(r Repo) Repo {
	return r.with(r.Undeployed, parsedRepo{redirects: readRedirects(r), manifestProblems: readManifestProblems(r)}, r.secrets)
}

func readGoFiles(files []File) map[string]goFacts {
	return lo.SliceToMap(files, func(f File) (string, goFacts) { return f.Path, goFactsOf(token.NewFileSet(), f) })
}

func readManifestProblems(r Repo) []problem {
	if r.ManifestErr == nil {
		return nil
	}
	return problems(r.ManifestErr)
}

func readRedirects(r Repo) redirectRead {
	set, out := loadRedirects(r)
	problems := redirects.Check(set.Rules)
	return redirectRead{
		set: set, out: out, problems: problems,
		chains: chainable(set, out, problems).Chains(),
	}
}

func readSentOn(links map[string][]oldLink, rules []redirects.Rule) map[oldAddressed]bool {
	matcher := redirects.Compile(rules)
	all := lo.Uniq(lo.Map(lo.Flatten(lo.Values(links)), func(l oldLink, _ int) oldAddressed { return l.addressed() }))
	return lo.SliceToMap(all, func(a oldAddressed) (oldAddressed, bool) {
		_, ok := matcher.Match(a.path, a.query, "https://app.example")
		return a, ok
	})
}

func readNote(f File) noteRead {
	id, ok := custom.MovedID(f.Path)
	if !ok {
		return unnamedNote(f.Path)
	}
	note, problems := custom.ParseMoved(id, recordContent(f))
	return noteRead{path: f.Path, note: note, problems: problems}
}
