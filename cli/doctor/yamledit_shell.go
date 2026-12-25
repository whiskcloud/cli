//purity:shell

package doctor

import (
	"bytes"

	"gopkg.in/yaml.v3"
)

func editManifest(src []byte, edit func(root *yaml.Node) (*yaml.Node, bool)) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, err
	}
	root, ok := edit(rootMapping(doc))
	if !ok {
		return src, nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(rooted(doc, root)); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

func manifestAddSecret(src []byte, name string) ([]byte, error) {
	return editManifest(src, func(root *yaml.Node) (*yaml.Node, bool) { return secretAdded(root, name) })
}

func manifestRemovePublic(src []byte, entries []string) ([]byte, error) {
	return editManifest(src, func(root *yaml.Node) (*yaml.Node, bool) { return publicRemoved(root, entries) })
}

func manifestSetHealthPath(src []byte, path string) ([]byte, error) {
	return editManifest(src, func(root *yaml.Node) (*yaml.Node, bool) { return healthPathSet(root, path), true })
}
