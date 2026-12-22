//purity:shell

package manifest

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/whisk-run/contract/over"
)

func Apply(src []byte, c Change) (Applied, error) {
	before, top, current, err := readSettings(src)
	if err != nil {
		return Applied{}, err
	}
	p, err := planSettings(top, current, c)
	if err != nil {
		return Applied{}, err
	}
	texts, err := renderSettings(settingDocs(p))
	if err != nil {
		return Applied{}, err
	}
	out := spliced(src, top, p, texts)
	next, _, after, err := readSettings(out)
	if err != nil {
		return Applied{}, err
	}
	return settled(out, before, next, current, after, p)
}

func readSettings(src []byte) (Manifest, yaml.Node, map[string]any, error) {
	m, err := Parse(src)
	if err != nil {
		return Manifest{}, yaml.Node{}, nil, err
	}
	doc := &yaml.Node{}
	if err := yaml.Unmarshal(src, doc); err != nil {
		return Manifest{}, yaml.Node{}, nil, err
	}
	values := &map[string]any{}
	if err := yaml.Unmarshal(src, values); err != nil {
		return Manifest{}, yaml.Node{}, nil, err
	}
	return m, topNode(*doc), *values, nil
}

func renderSettings(docs map[string]*yaml.Node) (map[string]string, error) {
	return renderedTexts(over.Map(slices.Sorted(maps.Keys(docs)), func(k string) rendering {
		text, err := renderSetting(docs[k])
		return rendering{key: k, text: text, err: err}
	}))
}

func renderSetting(doc *yaml.Node) (string, error) {
	b := &strings.Builder{}
	enc := yaml.NewEncoder(b)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return b.String(), nil
}
