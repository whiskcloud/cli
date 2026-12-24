//purity:shell

package doctor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	gitignore "github.com/sabhiram/go-gitignore"
	"github.com/samber/lo"
	"gopkg.in/yaml.v3"

	"github.com/whisk-run/cli/internal/config"
	"github.com/whisk-run/cli/internal/stack"
	"github.com/whisk-run/contract/manifest"
	"github.com/whisk-run/contract/run"
)

type gitFacts struct {
	Remote  string
	Fork    *Fork
	ForkErr string
	Packed  Packed
}

func Load(ctx context.Context, dir string) (Repo, error) {
	r, err := read(ctx, dir)
	if err != nil {
		return r, err
	}
	return Derive(r), nil
}

func read(ctx context.Context, dir string) (Repo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return Repo{}, err
	}
	_, dotGit := os.Stat(filepath.Join(abs, ".git"))
	_, gitBin := exec.LookPath("git")
	isGit, gitOK := dotGit == nil, gitBin == nil
	useGit := isGit && gitOK
	l, err := listFiles(ctx, abs, useGit)
	if err != nil {
		return Repo{Dir: abs, IsGit: isGit, GitOK: gitOK}, err
	}
	b, bound, bindErr := config.LoadBinding(abs)
	facts := readGit(ctx, abs, useGit)
	return Repo{
		Dir: abs, IsGit: isGit, GitOK: gitOK, Files: readFiles(abs, l),
		Binding:     lo.Ternary(bindErr == nil && bound, &b, nil),
		WhiskRemote: facts.Remote, Fork: facts.Fork, ForkErr: facts.ForkErr, Packed: facts.Packed,
	}, nil
}

func Derive(r Repo) Repo {
	return withSecrets(withParsed(derive(r)))
}

func derive(r Repo) Repo {
	files := sortedFiles(r.Files)
	src := contentOf(files, "whisk.yaml")
	m, mErr, node := parseManifest(src)
	derived := Repo{
		Dir: r.Dir, Files: files, IsGit: r.IsGit, GitOK: r.GitOK,
		Stack:       stack.Detect(pathsOf(files), func(p string) []byte { return contentOf(files, p) }),
		ManifestSrc: src, ManifestNode: node, Manifest: m, ManifestErr: mErr, HasManifest: src != nil,
		Binding: r.Binding, WhiskRemote: r.WhiskRemote, Fork: r.Fork, ForkErr: r.ForkErr, Packed: r.Packed,
	}
	built := derived.with(nil, parsedRepo{dockerfile: readBuild(derived)}, secretScan{})
	return built.with(undeployedFolders(built), built.parsed, secretScan{})
}

func parseManifest(src []byte) (manifest.Manifest, error, *yaml.Node) {
	present := src != nil
	if !present {
		return manifest.Manifest{}, nil, nil
	}
	m, err := manifest.Parse(src)
	node := &yaml.Node{}
	yamlErr := yaml.Unmarshal(src, node)
	return m, err, lo.Ternary(yamlErr == nil, node, nil)
}

func readGit(ctx context.Context, abs string, useGit bool) gitFacts {
	if !useGit {
		return gitFacts{}
	}
	out, err := gitOutput(ctx, abs, gitQuick, nil, "remote", "get-url", "whisk")
	fork, forkErr := ReadFork(ctx, abs)
	return gitFacts{Remote: remoteURL(out, err), Fork: fork, ForkErr: errText(forkErr), Packed: measurePacked(ctx, abs)}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func readFiles(abs string, l listing) []File {
	return lo.FilterMap(l.Paths, func(p string, _ int) (File, bool) { return readFile(abs, p, l.Tracked[p]) })
}

func readFile(abs, p string, tracked bool) (File, bool) {
	full := filepath.Join(abs, filepath.FromSlash(p))
	info, err := os.Lstat(full)
	if err != nil {
		return File{}, false
	}
	regular, small := info.Mode().IsRegular(), info.Size() <= contentCap
	if !regular {
		return File{}, false
	}
	if !small {
		return File{Path: p, Tracked: tracked, Size: info.Size()}, true
	}
	content, err := os.ReadFile(full)
	if err != nil {
		return File{Path: p, Tracked: tracked, Size: info.Size()}, true
	}
	return FileOf(p, tracked, content), true
}

func listFiles(ctx context.Context, abs string, useGit bool) (listing, error) {
	if useGit {
		return gitListing(ctx, abs)
	}
	src, _ := os.ReadFile(filepath.Join(abs, ".gitignore"))
	paths := walk(abs, ".", ignoreRules(src))
	return listingOf(paths, paths), nil
}

func gitListing(ctx context.Context, abs string) (listing, error) {
	all, err := gitLines(ctx, abs, "ls-files", "-co", "--exclude-standard", "-z")
	if err != nil {
		return listing{}, err
	}
	tracked, err := gitLines(ctx, abs, "ls-files", "-z")
	if err != nil {
		return listing{}, err
	}
	return listingOf(all, tracked), nil
}

func walk(abs, rel string, ign *gitignore.GitIgnore) []string {
	entries, err := os.ReadDir(filepath.Join(abs, filepath.FromSlash(rel)))
	if err != nil {
		return nil
	}
	return slices.Concat(lo.Map(entries, func(e os.DirEntry, _ int) []string {
		return visit(abs, childOf(rel, e.Name()), e.IsDir(), ign)
	})...)
}

func visit(abs, rel string, dir bool, ign *gitignore.GitIgnore) []string {
	s := stepOf(ign, rel, dir)
	switch s {
	case descend:
		return walk(abs, rel, ign)
	case keepFile:
		return []string{rel}
	case skipEntry:
		return nil
	}
	return nil
}

func gitLines(ctx context.Context, dir string, args ...string) ([]string, error) {
	raw, err := gitOutput(ctx, dir, gitQuick, nil, args...)
	if err != nil {
		return nil, err
	}
	return nulSplit(raw), nil
}

func gitOutput(ctx context.Context, dir string, timeout time.Duration, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := run.Command(ctx, timeout, "git", args...)
	cmd.Dir = dir
	cmd.Stdin = stdin
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, errors.New("git " + strings.Join(args, " ") + ": " + strings.TrimSpace(stderr.String()))
		}
		return nil, err
	}
	return out.Bytes(), nil
}

func measurePacked(ctx context.Context, dir string) Packed {
	raw, err := gitOutput(ctx, dir, gitQuick, nil, "count-objects", "-v")
	if err != nil {
		return Packed{Err: "git count-objects: " + err.Error()}
	}
	size := packedBytes(raw)
	big := size > RepoWarnBytes
	if !big {
		return Packed{Bytes: size}
	}
	return Packed{Bytes: size, Largest: largestBlobs(ctx, dir, 5)}
}

func largestBlobs(ctx context.Context, dir string, n int) []blob {
	objects, err := gitOutput(ctx, dir, gitHistory, nil, "rev-list", "--objects", "--all")
	if err != nil {
		return nil
	}
	raw, err := gitOutput(ctx, dir, gitHistory, bytes.NewReader(objects), "cat-file", "--batch-check=%(objecttype) %(objectsize) %(rest)")
	if err != nil {
		return nil
	}
	return largest(raw, n)
}
