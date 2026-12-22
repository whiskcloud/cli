package doctor

import (
	"maps"
	"slices"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/manifest"
)

func w150On(r Repo, today string) outcome {
	return gathered(lo.Map(slices.Sorted(maps.Keys(r.Manifest.Flags)), func(name string, _ int) outcome {
		f := r.Manifest.Flags[name]
		switch {
		case f.Kind != manifest.FlagRelease:
			return outcome{}
		case f.RemoveBy == "":
			return one("W150", manifestFile, yamlLine(r.ManifestNode, "/flags/"+name),
				"The release flag "+name+" has no remove_by, so nothing says when it should be gone.")
		case f.RemoveBy < today:
			return one("W150", manifestFile, yamlLine(r.ManifestNode, "/flags/"+name+"/remove_by"),
				"The release flag "+name+" was to be gone by "+f.RemoveBy+".")
		}
		return outcome{}
	}))
}
