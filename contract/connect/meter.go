package connect

import (
	"bytes"
	"encoding/json"
	"maps"
	"mime"
	"slices"
	"strconv"
	"strings"

	"github.com/whisk-run/contract/over"
)

const (
	MaxMetered   = 64 << 20
	MaxEventLine = 1 << 20
)

type rankedValue struct {
	rank  int
	value float64
}

type frame struct {
	up      *frame
	object  bool
	key     string
	index   int
	wantKey bool
	depth   int
}

type reading struct {
	top   frame
	found map[int]rankedValue
}

func isEventStream(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	return err == nil && mt == "text/event-stream"
}

func deepest(ts map[string][]meterTarget) int {
	return over.Fold(slices.Sorted(maps.Keys(ts)), 0, func(most int, k string) int {
		return max(most, strings.Count(k, "\x00")+1)
	})
}

func meteredOut(read int64) bool { return read >= MaxMetered }

func admitted(closed bool, read int64, p []byte) []byte {
	if closed || meteredOut(read) {
		return nil
	}
	return p[:min(int64(len(p)), MaxMetered-read)]
}

func lineOverlong(already bool, held, more int) bool { return already || held+more > MaxEventLine }

func eventData(line []byte) ([]byte, bool) {
	rest, ok := bytes.CutPrefix(bytes.TrimRight(line, "\r"), []byte("data:"))
	if !ok {
		return nil, false
	}
	data := bytes.TrimSpace(rest)
	if len(data) == 0 || (data[0] != '{' && data[0] != '[') {
		return nil, false
	}
	return data, true
}

func readDoc(ts map[string][]meterTarget, limit int, found map[int]rankedValue, v any, path []string) map[int]rankedValue {
	switch d := v.(type) {
	case map[string]any:
		if len(path) >= limit {
			return found
		}
		return over.Fold(slices.Sorted(maps.Keys(d)), found, func(found map[int]rankedValue, k string) map[int]rankedValue {
			return readDoc(ts, limit, found, d[k], slices.Concat(path, []string{k}))
		})
	case []any:
		if len(path) >= limit {
			return found
		}
		indexed := over.MapAt(d, func(i int, _ any) int { return i })
		return over.Fold(indexed, found, func(found map[int]rankedValue, i int) map[int]rankedValue {
			return readDoc(ts, limit, found, d[i], slices.Concat(path, []string{strconv.Itoa(i)}))
		})
	}
	return see(found, ts[strings.Join(path, "\x00")], v)
}

func see(found map[int]rankedValue, ts []meterTarget, v any) map[int]rankedValue {
	if len(ts) == 0 {
		return found
	}
	n, ok := numberOf(v)
	if !ok {
		return found
	}
	return over.Fold(ts, found, func(found map[int]rankedValue, t meterTarget) map[int]rankedValue {
		if have, ok := found[t.part]; ok && t.rank >= have.rank {
			return found
		}
		return with(found, t.part, rankedValue{t.rank, n})
	})
}

func with(found map[int]rankedValue, part int, rv rankedValue) map[int]rankedValue {
	parts := slices.Concat(slices.Sorted(maps.Keys(found)), []int{part})
	return over.Table(parts, func(k int) (int, rankedValue) {
		if k == part {
			return k, rv
		}
		return k, found[k]
	})
}

func amounts(found map[int]rankedValue) map[int]float64 {
	return over.Table(slices.Sorted(maps.Keys(found)), func(part int) (int, float64) { return part, found[part].value })
}

func push(f frame, object bool) frame {
	return frame{up: &f, object: object, wantKey: object, depth: f.depth + 1}
}

func pop(f frame) frame {
	if f.depth == 0 {
		return f
	}
	return *f.up
}

func advance(f frame) frame {
	switch {
	case f.depth == 0:
		return f
	case f.object:
		return frame{up: f.up, object: true, key: f.key, wantKey: true, depth: f.depth}
	}
	return frame{up: f.up, index: f.index + 1, depth: f.depth}
}

func keyed(f frame, key string) frame {
	return frame{up: f.up, object: true, key: key, depth: f.depth}
}

func rootArray(f frame) bool { return f.depth == 1 && !f.object }

func pathTo(f frame) []string {
	if f.depth == 0 || rootArray(f) {
		return nil
	}
	return slices.Concat(pathTo(*f.up), []string{segment(f)})
}

func pathLength(f frame) int {
	if f.depth == 0 || rootArray(f) {
		return 0
	}
	return 1 + pathLength(*f.up)
}

func segment(f frame) string {
	if f.object {
		return f.key
	}
	return strconv.Itoa(f.index)
}

func targetsAt(ts map[string][]meterTarget, limit int, f frame) []meterTarget {
	if f.depth > limit+1 || pathLength(f) > limit {
		return nil
	}
	return ts[strings.Join(pathTo(f), "\x00")]
}

func step(ts map[string][]meterTarget, limit int, r reading, tok json.Token) (reading, map[int]rankedValue) {
	if d, ok := tok.(json.Delim); ok {
		if d == '{' || d == '[' {
			return reading{push(r.top, d == '{'), r.found}, nil
		}
		return ended(reading{pop(r.top), r.found})
	}
	if r.top.object && r.top.wantKey {
		key, _ := tok.(string)
		return reading{keyed(r.top, key), r.found}, nil
	}
	return ended(reading{r.top, see(r.found, targetsAt(ts, limit, r.top), tok)})
}

func ended(r reading) (reading, map[int]rankedValue) {
	if r.top.depth == 0 || rootArray(r.top) {
		return reading{top: advance(r.top)}, r.found
	}
	return reading{advance(r.top), r.found}, nil
}
