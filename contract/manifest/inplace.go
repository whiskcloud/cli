package manifest

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
)

var inPlaceKeys = []string{"accepted_callers", "calls", "category", "description", "redirects", "routes", "title"}

func SameContainer(before, after map[string]json.RawMessage) bool {
	keys := containerKeys(before)
	return slices.Equal(keys, containerKeys(after)) &&
		!slices.ContainsFunc(keys, func(k string) bool { return !bytes.Equal(before[k], after[k]) })
}

func containerKeys(fields map[string]json.RawMessage) []string {
	all := slices.Sorted(maps.Keys(fields))
	out := make([]string, 0, len(all))
	for _, k := range all {
		if !slices.Contains(inPlaceKeys, k) {
			out = append(out, k)
		}
	}
	return out
}
