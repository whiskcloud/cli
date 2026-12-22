package manifest

import (
	"maps"
	"slices"

	"github.com/whisk-run/contract/over"
)

const File = "whisk.yaml"

func SameBuild(a, b Manifest) bool {
	return a.Build.Dockerfile == b.Build.Dockerfile &&
		slices.Equal(sortedSet(a.Build.Secrets), sortedSet(b.Build.Secrets)) &&
		maps.Equal(a.Env, b.Env) &&
		slices.Equal(sortedSet(staticDirs(a.Static)), sortedSet(staticDirs(b.Static))) &&
		a.B2B == b.B2B
}

func SettingsOnly(changed []string, before, after Manifest) bool {
	return !slices.ContainsFunc(changed, func(p string) bool { return p != File }) && SameBuild(before, after)
}

func staticDirs(s []Static) []string {
	return over.Map(s, func(st Static) string { return st.Dir })
}

func sortedSet(in []string) []string {
	return slices.Sorted(slices.Values(over.Unique(in)))
}
