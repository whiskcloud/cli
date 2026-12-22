package source

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samber/lo"
)

type File struct {
	Mode    fs.FileMode
	Content string
}

var skipDirs = map[string]bool{"node_modules": true, ".venv": true, "venv": true, "dist": true, "__pycache__": true, ".whisk": true, "bin": true, ".git": true, "coverage": true}

func skipFile(base string) bool {
	switch {
	case base == ".DS_Store", strings.HasSuffix(base, ".pyc"), strings.HasSuffix(base, ".test.out"):
		return true
	case strings.HasPrefix(base, ".env") && base != ".env.example":
		return true
	}
	return false
}

type rule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

func parseIgnore(text string) []rule {
	return slices.Collect(func(yield func(rule) bool) {
		for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			if r, ok := parseRule(strings.TrimSpace(line)); ok && !yield(r) {
				return
			}
		}
	})
}

func parseRule(line string) (rule, bool) {
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}
	unnegated := strings.TrimPrefix(line, "!")
	pattern := strings.TrimSuffix(unnegated, "/")
	return rule{
		pattern:  strings.TrimPrefix(pattern, "/"),
		negate:   strings.HasPrefix(line, "!"),
		dirOnly:  strings.HasSuffix(unnegated, "/"),
		anchored: strings.Contains(pattern, "/"),
	}, true
}

func ignored(rules []rule, rel string, dir bool) bool {
	for _, r := range slices.Backward(rules) {
		if r.matches(rel, dir) {
			return !r.negate
		}
	}
	return false
}

func (r rule) matches(rel string, dir bool) bool {
	if r.dirOnly && !dir {
		return false
	}
	ok, err := path.Match(r.pattern, r.subject(rel))
	return err == nil && ok
}

func (r rule) subject(rel string) string {
	if r.anchored {
		return rel
	}
	return path.Base(rel)
}

func isText(content []byte) bool {
	return bytes.IndexByte(content, 0) < 0 && utf8.Valid(content)
}

type step int

const (
	stepOn step = iota
	stepPrune
	stepRead
)

func walkStep(rules []rule, rel, name string, dir bool) step {
	switch {
	case dir && (skipDirs[name] || ignored(rules, rel, true)):
		return stepPrune
	case dir, skipFile(name), ignored(rules, rel, false):
		return stepOn
	}
	return stepRead
}

func sourceFile(root, rel, name string, content []byte) (File, error) {
	if !isText(content) {
		dir := filepath.ToSlash(root)
		return File{}, fmt.Errorf("%s/%s is not text: a template holds source only, and this file would ship inside every whisk binary. Delete it, or list it in %s/.gitignore if the template builds it", dir, rel, dir)
	}
	return File{Mode: sourceMode(name), Content: unixLines(content)}, nil
}

func sourceMode(name string) fs.FileMode {
	if strings.HasSuffix(name, ".test") {
		return 0o755
	}
	return 0o644
}

func unixLines(content []byte) string { return strings.ReplaceAll(string(content), "\r\n", "\n") }

func entryStep(rules []rule, root, p, name string, dir bool) (string, step) {
	if p == root {
		return "", stepOn
	}
	rel, _ := filepath.Rel(root, p)
	slashed := filepath.ToSlash(rel)
	return slashed, walkStep(rules, slashed, name, dir)
}

type found struct {
	path string
	file File
	err  error
}

func collected(all []found) (map[string]File, error) {
	read := lo.Filter(all, func(f found, _ int) bool { return f.err == nil })
	failed, _ := lo.Find(all, func(f found) bool { return f.err != nil })
	return lo.SliceToMap(read, func(f found) (string, File) { return f.path, f.file }), failed.err
}
