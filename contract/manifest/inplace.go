package manifest

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"

	"github.com/whisk-run/contract/over"
)

var inPlaceKeys = []string{"accepted_callers", "calls", "category", "description", "redirects", "routes", "title"}

func SameContainer(before, after map[string]json.RawMessage) bool {
	keys := containerKeys(before)
	return slices.Equal(keys, containerKeys(after)) &&
		!slices.ContainsFunc(keys, func(k string) bool { return !bytes.Equal(before[k], after[k]) })
}

func containerKeys(fields map[string]json.RawMessage) []string {
	return over.Keep(slices.Sorted(maps.Keys(fields)), func(k string) bool { return !slices.Contains(inPlaceKeys, k) })
}
