//purity:shell

package source

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

func readIgnore(root string) ([]rule, error) {
	raw, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseIgnore(string(raw)), nil
}

func Read(root string) (map[string]File, error) {
	rules, err := readIgnore(root)
	if err != nil {
		return nil, err
	}
	return collected(slices.Collect(func(yield func(found) bool) {
		walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			slashed, next := entryStep(rules, root, p, d.Name(), d.IsDir())
			switch next {
			case stepPrune:
				return filepath.SkipDir
			case stepOn:
				return nil
			case stepRead:
			}
			file, err := readSource(root, p, slashed, d.Name())
			if err != nil {
				return err
			}
			yield(found{path: slashed, file: file})
			return nil
		})
		if walkErr != nil {
			yield(found{err: walkErr})
		}
	}))
}

func readSource(root, p, rel, name string) (File, error) {
	content, err := os.ReadFile(p)
	if err != nil {
		return File{}, err
	}
	return sourceFile(root, rel, name, content)
}
