//purity:shell

package supply

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
)

func Check(ctx context.Context, o Options) (Result, error) {
	days, now := waitDays(o.Days), nowOr(o.Now, time.Now())
	dir, err := repoDir(ctx, o.Dir)
	if err != nil {
		return Result{}, err
	}
	base := cmp.Or(o.Base, "HEAD")
	before, err := treeFiles(ctx, dir, base, IsLockfile)
	if err != nil {
		return Result{}, err
	}
	after, err := treeFiles(ctx, dir, o.Head, IsLockfile)
	if err != nil {
		return Result{}, err
	}
	allowFiles, err := treeFiles(ctx, dir, o.Head, inAllowDir)
	if err != nil {
		return Result{}, err
	}
	was, err := parseAll(before)
	if err != nil {
		return Result{}, fmt.Errorf("at %s: %w", base, err)
	}
	is, err := parseAll(after)
	if err != nil {
		return Result{}, err
	}
	added := Added(was, is)
	allow := Allowed(allowFiles)
	ages := Ages(ctx, o, Needs(added, allow))
	return Result{Added: added, Problems: Decide(added, ages, allow, now, days), Days: days}, nil
}

func repoDir(ctx context.Context, dir string) (string, error) {
	answer, err := git(ctx, dir, "rev-parse", "--is-bare-repository")
	if err != nil {
		return "", err
	}
	bare := saysTrue(answer)
	if bare {
		return dir, nil
	}
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(top)), nil
}

func treeFiles(ctx context.Context, dir, rev string, keep func(string) bool) (map[string][]byte, error) {
	list, err := listTree(ctx, dir, rev)
	if err != nil {
		return nil, err
	}
	return filesRead(over.Unfold(reading{left: keptPaths(list, keep)}, func(r reading) (fileRead, reading, bool) {
		more := r.more()
		if !more {
			return fileRead{}, r, false
		}
		read := readAt(ctx, dir, rev, r.left[0])
		return read, r.after(read), true
	}))
}

func listTree(ctx context.Context, dir, rev string) ([]byte, error) {
	switch rev {
	case "":
		return git(ctx, dir, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	}
	return git(ctx, dir, "ls-tree", "-r", "-z", "--name-only", rev)
}

func readAt(ctx context.Context, dir, rev, p string) fileRead {
	switch rev {
	case "":
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if errors.Is(err, fs.ErrNotExist) {
			return fileRead{path: p, gone: true}
		}
		return fileRead{path: p, body: b, err: err}
	}
	b, err := git(ctx, dir, "show", rev+":"+p)
	return fileRead{path: p, body: b, err: err}
}

func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := run.Command(ctx, 2*time.Minute, "git", args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}
