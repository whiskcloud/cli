//purity:shell

package templates

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/whisk-run/cli/internal/safefile"
	"github.com/whisk-run/cli/scaffold"
)

func (s *fileSet) add(name string, set map[string]File) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byName[name] == nil {
		s.byName[name] = map[string]File{}
	}
	maps.Copy(s.byName[name], set)
}

func (s *fileSet) get(name string) (map[string]File, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.byName[name]
	return f, ok
}

func (s *fileSet) names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.byName))
}

func add(name string, set map[string]File) {
	held := files
	held.add(name, set)
}

func Files(name string) (map[string]File, bool) {
	folder, ok := Names[name]
	if !ok {
		return nil, false
	}
	held := files
	return held.get(folder)
}

func List() []string {
	held := files
	return slices.Sorted(slices.Values(slices.Concat(held.names(), slices.Collect(maps.Keys(Remote)))))
}

func RenameManifest(src, slug string) string { return renamed(src, scaffold.ManifestName(slug)) }

func Write(dir, name, slug string) ([]string, error) {
	tf, ok := Files(name)
	if !ok {
		return nil, fmt.Errorf("unknown template %q; use ts, py, go, next, astro, shop or site", name)
	}
	return WriteFiles(dir, tf, slug)
}

func WriteFiles(dir string, tf map[string]File, slug string) ([]string, error) {
	paths := append([]string{}, slices.Sorted(maps.Keys(tf))...)
	for _, p := range paths {
		target, err := safefile.Inside(dir, p)
		if err != nil {
			return nil, err
		}
		if _, err := os.Lstat(target); err == nil {
			return nil, fmt.Errorf("%s exists; a template is only written into an empty directory", p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	for _, p := range paths {
		f := tf[p]
		if err := safefile.Write(dir, p, []byte(contentFor(p, f.Content, slug)), f.Mode.Perm()); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

func contentFor(path, content, slug string) string {
	manifest := path == "whisk.yaml"
	if manifest {
		return RenameManifest(content, slug)
	}
	return content
}
