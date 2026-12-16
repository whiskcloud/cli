//purity:shell

package scaffold

import (
	"errors"
	"io/fs"
	"os"
)

func CodeFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return codeNames(entryNames(entries)), nil
}

func IsEmptyDir(dir string) (bool, error) {
	others, err := CodeFiles(dir)
	return len(others) == 0, err
}
