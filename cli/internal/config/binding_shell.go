//purity:shell

package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/whisk-run/cli/internal/safefile"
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

func SaveBinding(dir string, b Binding) error {
	out, _ := json.MarshalIndent(b, "", "  ")
	return safefile.Write(dir, BindingPath, slices.Concat(out, []byte{'\n'}), 0o644)
}
