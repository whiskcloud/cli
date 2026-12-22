package doctor

import (
	"errors"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/over"
)

type Fork struct {
	Release string   `json:"release"`
	Base    string   `json:"base"`
	Changed []string `json:"changed"`
	Added   []string `json:"added"`
}

const upstreamRef = "refs/remotes/whisk/upstream"

func isLineTip(made string) bool {
	by, subject, _ := strings.Cut(made, "\x00")
	return by == custom.LineCommitter && custom.IsLineSubject(subject)
}

type release struct {
	base, subject string
	n             int
}

func newestRelease(log string) (base, subject string) {
	found := over.Fold(strings.Split(log, "\n"), release{}, newerRelease)
	return found.base, found.subject
}

func newerRelease(newest release, line string) release {
	sha, rest, _ := strings.Cut(line, "\x00")
	by, s, _ := strings.Cut(rest, "\x00")
	if _, n, ok := custom.LineRelease(s); ok && by == custom.LineCommitter && n > newest.n {
		return release{base: sha, subject: s, n: n}
	}
	return newest
}

func forkSince(base, subject string, diffed, untracked []string) *Fork {
	changed, added := nameStatus(diffed)
	return &Fork{Base: base, Release: subject, Changed: slices.Concat(changed, untracked), Added: slices.Concat(added, untracked)}
}

func nameStatus(fields []string) ([]string, []string) {
	pairs := over.Keep(lo.Chunk(fields, 2), func(pair []string) bool { return len(pair) == 2 })
	changed := slices.Concat(lo.Map(pairs, func(pair []string, _ int) []string { return pair[1:] })...)
	added := slices.Concat(lo.Map(pairs, func(pair []string, _ int) []string {
		if pair[0] != "A" {
			return nil
		}
		return pair[1:]
	})...)
	return changed, added
}

func gitRefusal(args []string, stderr string, exited bool, err error) (string, bool, error) {
	said := strings.TrimSpace(stderr)
	switch {
	case exited && said == "":
		return "", false, nil
	case exited:
		return "", false, errors.New("git " + strings.Join(args, " ") + ": " + said)
	}
	return "", false, err
}

type Changes struct {
	Fork      *Fork
	Changes   []custom.Change
	Problems  map[string][]custom.Problem
	Uncovered []string
}

type record struct {
	path string
	src  []byte
	kept bool
}

type recordsRead struct {
	records []record
	err     error
}

func forkRecords(r Repo) ([]custom.Change, map[string][]custom.Problem) {
	files := map[string][]byte{}
	for _, f := range r.Files {
		if custom.InChanges(f.Path) {
			files[f.Path] = recordContent(f)
		}
	}
	return custom.Records(files)
}

func recordContent(f File) []byte {
	switch {
	case f.Size > custom.RecordMax:
		return make([]byte, custom.RecordMax+1)
	case f.Binary || f.UTF16:
		return []byte{0}
	}
	return f.Content
}
