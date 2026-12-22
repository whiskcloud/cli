//purity:shell

package custom

import (
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func recordPairs(src []byte, words recordWords) ([]yamlPair, []Problem) {
	if problems := textProblems(src, words.brief); problems != nil {
		return nil, problems
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, yamlProblems(err)
	}
	return mappingPairs(doc.Content, words)
}

func ParseChange(name string, src []byte) (Change, []Problem) {
	pairs, problems := recordPairs(src, changeWords)
	if problems != nil {
		return Change{Name: name}, problems
	}
	return changeFrom(name, pairs)
}

func ParseMoved(id string, src []byte) (Moved, []Problem) {
	pairs, problems := recordPairs(src, movedWords)
	if problems != nil {
		return Moved{ID: id}, problems
	}
	return movedFrom(id, pairs)
}

func Records(files map[string][]byte) ([]Change, map[string][]Problem) {
	return sortRecords(over.Map(slices.Sorted(maps.Keys(files)), func(p string) record { return recordFrom(p, files[p]) }))
}

func recordFrom(p string, src []byte) record {
	name, ok := RecordName(p)
	if !ok {
		return record{path: p, problems: []Problem{{Message: "is not a record: custom/changes holds one file a change, named for it in lower-case letters, digits and dashes and ending .yaml"}}}
	}
	c, ps := ParseChange(name, src)
	return record{path: p, change: c, problems: ps}
}
