//purity:shell

package stub

import (
	"errors"
	"os"
	"path/filepath"
)

func readSecrets(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseSecrets(filepath.Base(path), string(data))
}
