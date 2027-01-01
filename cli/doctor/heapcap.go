package doctor

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"

	"github.com/samber/lo"
)

const heapShare = 4

var heapCap = []*regexp.Regexp{regexp.MustCompile(`--max[-_]old[-_]space[-_]size(?:=|\s+|",\s*")(\d+)`)}

func memoryOf(c Context) int64 {
	if c.Validation == nil {
		return 0
	}
	return c.Validation.MemoryBytes >> 20
}

func w183(r Repo, c Context) outcome {
	memory := memoryOf(c)
	caps := lo.FlatMap(slices.Concat([]string{manifestFile}, dockerfiles(r)), func(name string, _ int) []hit {
		return matches(File{Path: name, Content: withoutHashComments(r.Read(name))}, heapCap, 1)
	})
	if len(caps) > 0 && memory == 0 {
		return skip("W183", "the platform does not say how much memory the app has")
	}
	return gathered(lo.FilterMap(caps, func(h hit, _ int) (outcome, bool) {
		mib, err := strconv.ParseInt(h.Name, 10, 64)
		return one("W183", h.File, h.Line, fmt.Sprintf("Node's heap is capped at %d MiB, and the app has %d MiB of memory: Node stops the app at the cap with the rest unused.", mib, memory)), err == nil && mib*heapShare < memory
	}))
}

var hashComment = regexp.MustCompile(`(?m)^[ \t]*#.*$`)

func withoutHashComments(src []byte) []byte { return hashComment.ReplaceAll(src, nil) }
