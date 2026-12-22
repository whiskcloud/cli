package custom

import (
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

type yamlPair struct{ key, value *yaml.Node }

func yamlPairs(mapping *yaml.Node) []yamlPair {
	return over.MapAt(make([]struct{}, len(mapping.Content)/2), func(i int, _ struct{}) yamlPair {
		return yamlPair{mapping.Content[2*i], mapping.Content[2*i+1]}
	})
}

func firstKeys(pairs []yamlPair) map[string]int {
	return maps.Collect(func(yield func(string, int) bool) {
		for i, p := range slices.Backward(pairs) {
			if !yield(p.key.Value, i) {
				return
			}
		}
	})
}

type recordWords struct {
	brief, empty, shape string
}

var changeWords = recordWords{
	brief: "a record says what was asked in a few sentences",
	empty: "is empty: write what was asked in asked, the files in touches and the tests in checks",
	shape: "is not a mapping of asked, touches and checks",
}

var movedWords = recordWords{
	brief: "a note says what moved in a few lines",
	empty: "is empty: name each name that moved in moved, with where it went, and say what code that used it does instead in fix",
	shape: "is not a mapping of moved, values and fix",
}

func textProblems(src []byte, brief string) []Problem {
	switch {
	case len(src) > RecordMax:
		return []Problem{{Message: fmt.Sprintf("is over %d KiB, and %s", RecordMax>>10, brief)}}
	case !utf8.Valid(src) || slices.Contains(src, 0):
		return []Problem{{Message: "is not UTF-8 text"}}
	}
	return nil
}

func mappingPairs(content []*yaml.Node, words recordWords) ([]yamlPair, []Problem) {
	if len(content) == 0 {
		return nil, []Problem{{Message: words.empty}}
	}
	root := content[0]
	if root.Kind != yaml.MappingNode {
		return nil, []Problem{{Line: root.Line, Message: words.shape}}
	}
	return yamlPairs(root), nil
}
