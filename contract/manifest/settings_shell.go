//purity:shell

package manifest

import (
	"strings"

	"gopkg.in/yaml.v3"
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
	out := make(map[string]string, len(docs))
	for k, doc := range docs {
		b := &strings.Builder{}
		enc := yaml.NewEncoder(b)
		enc.SetIndent(2)
		if err := enc.Encode(doc); err != nil {
			return nil, err
		}
		if err := enc.Close(); err != nil {
			return nil, err
		}
		out[k] = b.String()
	}
	return out, nil
}
