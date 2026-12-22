package doctor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/over"
)

func w174(r Repo, _ Context) outcome {
	if r.Manifest.Managed == nil || r.Fork != nil || r.ForkErr != "" {
		return outcome{}
	}
	notes, problems := r.parsed.moved, r.parsed.movedProblems
	wrong := lo.Map(slices.Sorted(maps.Keys(problems)), func(p string, _ int) outcome { return problemsAt("W174", p, problems[p]) })
	unsaid := lo.Map(over.Keep(sortedFiles(r.Files), movesSQL), func(f File, _ int) outcome { return unexplainedMoves(f, notes) })
	return gathered(slices.Concat(wrong, unsaid))
}

func movesSQL(f File) bool {
	return custom.WhiskSQL(f.Path) && !strings.HasSuffix(strings.ToLower(f.Path), ".down.sql") && !f.Binary
}

func unexplainedMoves(f File, notes []custom.Moved) outcome {
	first := lo.UniqBy(custom.Unexplained(custom.SQLMoves(string(f.Content)), notes), func(m custom.SQLMove) string { return m.Name })
	return gathered(lo.Map(first, func(m custom.SQLMove, _ int) outcome {
		return one("W174", f.Path, m.Line, fmt.Sprintf("%s %s, and no note in %s/ says where it went.", f.Path, moveWords(m), custom.MovedDir))
	}))
}

func moveWords(m custom.SQLMove) string {
	if m.To != "" {
		return "renames " + m.Name + " to " + m.To
	}
	return "removes " + m.Name
}

func movedNotes(r Repo) ([]custom.Moved, map[string][]custom.Problem) {
	var notes []custom.Moved
	problems := map[string][]custom.Problem{}
	for _, f := range r.Files {
		if !custom.InMoved(f.Path) {
			continue
		}
		id, ok := custom.MovedID(f.Path)
		if !ok {
			problems[f.Path] = []custom.Problem{{Message: "is not a note: " + custom.MovedDir + "/ holds one file for each note, named in lower-case letters, digits and dashes and ending .yaml"}}
			continue
		}
		n, ps := custom.ParseMoved(id, recordContent(f))
		if len(ps) > 0 {
			problems[f.Path] = ps
			continue
		}
		notes = append(notes, n)
	}
	return notes, problems
}
