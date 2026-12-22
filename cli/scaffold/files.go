//purity:shell

package scaffold

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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

func ListFiles(dir string) []string {
	return slices.Collect(func(yield func(string) bool) {
		_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(dir, p)
			step := listStep(filepath.ToSlash(rel), d.Name(), d.IsDir())
			switch step {
			case walkOn:
			case walkPrune:
				return filepath.SkipDir
			case walkTake:
				yield(filepath.ToSlash(rel))
			}
			return nil
		})
	})
}
