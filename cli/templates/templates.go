package templates

//go:generate go run ./gen

import (
	"os"
	"sort"
	"strings"
	"sync"

	"github.com/whisk-run/cli/scaffold"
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

func isManifest(path string) bool { return path == "whisk.yaml" }

func add(name string, set map[string]File) { files.add(name, set) }

func Files(name string) (map[string]File, bool) {
	folder, ok := Names[name]
	if !ok {
		return nil, false
	}
	return files.get(folder)
}

func List() []string {
	out := files.names()
	for k := range Remote {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func RenameManifest(src, slug string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "name:") {
			lines[i] = "name: " + scaffold.ManifestName(slug)
			break
		}
	}
	return strings.Join(lines, "\n")
}
