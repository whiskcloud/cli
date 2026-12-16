//purity:shell

package config

import (
	"errors"
	"os"
	"path/filepath"
)

func LoadBinding(dir string) (Binding, bool, error) {
	src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(BindingPath)))
	if errors.Is(err, os.ErrNotExist) {
		return Binding{}, false, nil
	}
	if err != nil {
		return Binding{}, false, err
	}
	return ParseBinding(src)
}
