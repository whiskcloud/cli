package doctor

import (
	"bytes"
	"cmp"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	gitignore "github.com/sabhiram/go-gitignore"
	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/cli/internal/textenc"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/over"
)

type File struct {
	Path    string
	Content []byte
	Tracked bool
	Size    int64
	Binary  bool
	Head    []byte
	UTF16   bool
}

type Repo struct {
	Dir   string
	Files []File
	IsGit bool
	GitOK bool
	Stack stack.Stack

	ManifestSrc  []byte
	ManifestNode *yaml.Node
	Manifest     manifest.Manifest
	ManifestErr  error
	HasManifest  bool

	Binding     *config.Binding
	WhiskRemote string
	Fork        *Fork
	ForkErr     string
	Undeployed  []string
	Packed      Packed

	parsed  parsedRepo
	secrets secretScan
}

func (r Repo) with(undeployed []string, parsed parsedRepo, secrets secretScan) Repo {
	return Repo{
		Dir: r.Dir, Files: r.Files, IsGit: r.IsGit, GitOK: r.GitOK, Stack: r.Stack,
		ManifestSrc: r.ManifestSrc, ManifestNode: r.ManifestNode, Manifest: r.Manifest, ManifestErr: r.ManifestErr, HasManifest: r.HasManifest,
		Binding: r.Binding, WhiskRemote: r.WhiskRemote, Fork: r.Fork, ForkErr: r.ForkErr, Packed: r.Packed,
		Undeployed: undeployed, parsed: parsed, secrets: secrets,
	}
}

const contentCap = 4 << 20

const headSize = 16

func FileOf(p string, tracked bool, raw []byte) File {
	content, size := textenc.Decode(raw), int64(len(raw))
	utf16 := len(raw) >= 2 && (raw[0] == 0xFF && raw[1] == 0xFE || raw[0] == 0xFE && raw[1] == 0xFF)
	if isBinary(content) {
		return File{Path: p, Tracked: tracked, Size: size, UTF16: utf16, Binary: true, Head: content[:min(len(content), headSize)]}
	}
	return File{Path: p, Tracked: tracked, Size: size, UTF16: utf16, Content: content}
}

func sortedFiles(files []File) []File {
	return slices.SortedFunc(slices.Values(files), func(a, b File) int { return strings.Compare(a.Path, b.Path) })
}

func pathsOf(files []File) []string {
	return lo.Map(files, func(f File, _ int) string { return f.Path })
}

func contentOf(files []File, p string) []byte {
	f, _ := lo.Find(files, func(f File) bool { return f.Path == p })
	return f.Content
}

type listing struct {
	Paths   []string
	Tracked map[string]bool
}

func listingOf(all, tracked []string) listing {
	return listing{Paths: all, Tracked: lo.SliceToMap(tracked, func(p string) (string, bool) { return p, true })}
}

func nulSplit(raw []byte) []string {
	return lo.FilterMap(bytes.Split(raw, []byte{0}), func(p []byte, _ int) (string, bool) { return string(p), len(p) > 0 })
}

func packedBytes(raw []byte) int64 {
	return 1024 * lo.SumBy(strings.Split(string(raw), "\n"), func(line string) int64 {
		k, v, _ := strings.Cut(line, ":")
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return lo.Ternary(k == "size" || k == "size-pack", n, 0)
	})
}

func remoteURL(out []byte, err error) string {
	return lo.Ternary(err == nil, strings.TrimSpace(string(out)), "")
}

type step int

const (
	skipEntry step = iota
	keepFile
	descend
)

func stepOf(ign *gitignore.GitIgnore, rel string, dir bool) step {
	switch {
	case hidden(ign, rel, dir):
		return skipEntry
	case dir:
		return descend
	}
	return keepFile
}

func childOf(rel, name string) string {
	return lo.Ternary(rel == ".", name, rel+"/"+name)
}

func largest(raw []byte, n int) []blob {
	blobs := lo.FilterMap(strings.Split(string(raw), "\n"), func(line string, _ int) (blob, bool) {
		fields := strings.SplitN(line, " ", 3)
		if len(fields) < 3 || fields[0] != "blob" {
			return blob{}, false
		}
		size, _ := strconv.ParseInt(fields[1], 10, 64)
		return blob{Path: fields[2], Bytes: size}, true
	})
	sorted := slices.SortedStableFunc(slices.Values(blobs), func(a, b blob) int { return cmp.Compare(b.Bytes, a.Bytes) })
	return sorted[:min(len(sorted), n)]
}

func ignoreRules(src []byte) *gitignore.GitIgnore {
	if src == nil {
		return nil
	}
	return gitignore.CompileIgnoreLines(strings.Split(string(src), "\n")...)
}

func hidden(ign *gitignore.GitIgnore, rel string, dir bool) bool {
	if dir {
		return path.Base(rel) == ".git" || (ign != nil && ign.MatchesPath(rel+"/"))
	}
	return ign != nil && ign.MatchesPath(rel)
}

func Visible(paths []string, gitignore []byte) []string {
	ign := ignoreRules(gitignore)
	return lo.Filter(paths, func(p string, _ int) bool {
		return !hidden(ign, p, false) && !slices.ContainsFunc(folders(p), func(d string) bool { return hidden(ign, d, true) })
	})
}

func folders(p string) []string {
	parts := strings.Split(path.Dir(p), "/")
	if parts[0] == "." {
		return nil
	}
	return lo.Map(parts, func(_ string, i int) string { return strings.Join(parts[:i+1], "/") })
}

const (
	gitQuick   = 2 * time.Minute
	gitHistory = 10 * time.Minute
)

func isBinary(b []byte) bool {
	return bytes.IndexByte(b[:min(len(b), 8000)], 0) >= 0
}

func (r Repo) Read(p string) []byte {
	for _, f := range r.Files {
		if f.Path == p {
			return f.Content
		}
	}
	return nil
}

func (r Repo) Has(p string) bool {
	for _, f := range r.Files {
		if f.Path == p {
			return true
		}
	}
	return false
}

func (r Repo) Code(lang stack.Lang) []File {
	return over.Keep(r.Files, func(f File) bool {
		return f.Content != nil && stack.LangOf(f.Path) == lang && !stack.IsTest(f.Path) && !stack.IsVendored(f.Path) && !undeployed(f.Path, r.Undeployed)
	})
}

func (r Repo) AllCode() []File {
	return slices.Concat(lo.Map([]stack.Lang{stack.JS, stack.PY, stack.GO}, func(l stack.Lang, _ int) []File { return r.Code(l) })...)
}

func lineAt(content []byte, offset int) int {
	return bytes.Count(content[:min(offset, len(content))], []byte{'\n'}) + 1
}

type foundFile struct {
	regular bool
	over    bool
}

func fileFound(mode fs.FileMode, size, most int64) foundFile {
	return foundFile{regular: mode.IsRegular(), over: size > most}
}
