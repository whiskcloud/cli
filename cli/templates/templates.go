package templates

//go:generate go run ./gen

import (
	"os"
	"slices"
	"strings"
	"sync"
)

type File struct {
	Mode    os.FileMode
	Content string
}

var files = &fileSet{byName: map[string]map[string]File{}}

type fileSet struct {
	mu     sync.Mutex
	byName map[string]map[string]File
}

var Names = map[string]string{"ts": "typescript", "typescript": "typescript", "py": "python", "python": "python", "go": "go", "next": "next", "nextjs": "next", "astro": "astro", "shop": "shop", "site": "site", "website": "site"}

func renamed(src, name string) string {
	lines := strings.Split(src, "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "name:") })
	if i < 0 {
		return src
	}
	return strings.Join(slices.Concat(lines[:i], []string{"name: " + name}, lines[i+1:]), "\n")
}
