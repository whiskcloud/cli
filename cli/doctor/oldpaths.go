package doctor

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/over"
)

var oldAddress = regexp.MustCompile(`(?:^|["'(=\s])(/(?:[A-Za-z0-9._~%-]+/)*(?:(?:wp-content|wp-includes|wp-admin|cgi-bin)/[^\s"'()<>?#\\]*[^\s"'()<>?#\\./]|[A-Za-z0-9._~%-]+\.php))(\?[^\s"'()<>#\\]*)?`)

var oldLinkFiles = map[string]bool{
	".html": true, ".htm": true, ".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true,
	".css": true, ".scss": true, ".md": true, ".mdx": true, ".astro": true, ".vue": true,
	".svelte": true, ".json": true, ".py": true, ".go": true,
}

type oldLink struct {
	Path, Query string
	Line        int
}

func oldLinks(content []byte) []oldLink {
	return slices.Concat(lo.Map(bytes.Split(content, []byte("\n")), func(line []byte, i int) []oldLink {
		return lo.Map(oldAddress.FindAllSubmatch(line, -1), func(m [][]byte, _ int) oldLink {
			return oldLink{Path: string(m[1]), Query: strings.TrimPrefix(string(m[2]), "?"), Line: i + 1}
		})
	})...)
}

func servedFrom(files []File, address string) bool {
	for _, f := range files {
		if "/"+f.Path == address || strings.HasSuffix("/"+f.Path, address) {
			return true
		}
	}
	return false
}

type oldAddressed struct{ path, query string }

func (l oldLink) addressed() oldAddressed { return oldAddressed{path: l.Path, query: l.Query} }

func readOldLinks(files []File) map[string][]oldLink {
	return lo.SliceToMap(over.Keep(files, mayLinkOld), func(f File) (string, []oldLink) { return f.Path, oldLinks(f.Content) })
}

func w177(r Repo, _ Context) outcome {
	return gathered(lo.Map(r.Files, func(f File, _ int) outcome {
		return deadLinks(f.Path, over.Keep(r.parsed.oldLinks[f.Path], func(l oldLink) bool {
			return !servedFrom(r.Files, l.Path) && !r.parsed.sentOn[l.addressed()]
		}))
	}))
}

func mayLinkOld(f File) bool {
	return f.Content != nil && oldLinkFiles[strings.ToLower(path.Ext(f.Path))] && !stack.IsVendored(f.Path) && !stack.IsTest(f.Path)
}

func deadLinks(file string, missing []oldLink) outcome {
	switch len(missing) {
	case 0:
		return outcome{}
	case 1:
		return one("W177", file, missing[0].Line, fmt.Sprintf("%s links to %s, which no file in the repository holds and no redirect sends on, so the edge answers it 404.", file, missing[0].Path))
	}
	return one("W177", file, missing[0].Line, fmt.Sprintf("%s links to %d old WordPress or PHP addresses no file in the repository holds and no redirect sends on, %s first, so the edge answers them 404.", file, len(missing), missing[0].Path))
}
