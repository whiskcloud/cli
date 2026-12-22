package custom

import (
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

type patchState struct {
	file  string
	next  int
	added []patchLine
}

type patchLine struct {
	file string
	line Line
}

func PatchAdded(patch string) map[string][]Line {
	states := over.Scan(strings.Split(patch, "\n"), patchState{}, func(_ int, s patchState, l string) patchState { return s.read(l) })
	added := over.Flat(states, func(s patchState) []patchLine { return s.added })
	byFile := slices.SortedStableFunc(slices.Values(added), func(a, b patchLine) int { return strings.Compare(a.file, b.file) })
	starts := over.Keep(over.MapAt(byFile, func(i int, _ patchLine) int { return i }), func(i int) bool {
		return i == 0 || byFile[i].file != byFile[i-1].file
	})
	ends := slices.Concat(starts, []int{len(byFile)})
	return over.Table(over.MapAt(starts, func(k, from int) []patchLine { return byFile[from:ends[k+1]] }), func(group []patchLine) (string, []Line) {
		return group[0].file, over.Map(group, func(p patchLine) Line { return p.line })
	})
}

func (s patchState) read(l string) patchState {
	switch {
	case strings.HasPrefix(l, "diff --git "):
		return patchState{}
	case s.next == 0 && strings.HasPrefix(l, "+++ "):
		return patchState{file: patchPath(strings.TrimPrefix(l, "+++ "))}
	case strings.HasPrefix(l, "@@ "):
		return patchState{file: s.file, next: hunkStart(l)}
	case s.next > 0 && strings.HasPrefix(l, "+"):
		return patchState{file: s.file, next: s.next + 1, added: s.addition(l[1:])}
	case s.next > 0 && strings.HasPrefix(l, " "):
		return patchState{file: s.file, next: s.next + 1}
	}
	return patchState{file: s.file, next: s.next}
}

func (s patchState) addition(text string) []patchLine {
	if s.file == "" {
		return nil
	}
	return []patchLine{{file: s.file, line: Line{Number: s.next, Text: text}}}
}

func patchPath(s string) string {
	p, ok := strings.CutPrefix(unquoted(s), "b/")
	if !ok {
		return ""
	}
	return p
}

func unquoted(s string) string {
	if !strings.HasPrefix(s, `"`) {
		return s
	}
	if unq, err := strconv.Unquote(s); err == nil {
		return unq
	}
	return s
}

func hunkStart(header string) int {
	_, after, ok := strings.Cut(header, " +")
	if !ok {
		return 0
	}
	first, _, _ := strings.Cut(after, ",")
	digits, _, _ := strings.Cut(first, " ")
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return max(n, 1)
}
