//purity:shell

package doctor

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/whisk-run/contract/custom"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
)

func ReadFork(ctx context.Context, dir string) (*Fork, error) {
	tip, ok, err := gitAnswer(ctx, dir, "rev-parse", "--verify", "--quiet", upstreamRef+"^{commit}")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	made, _, err := gitAnswer(ctx, dir, "log", "-1", "--format=%cn%x00%s", tip)
	if err != nil {
		return nil, err
	}
	followed := isLineTip(made)
	if !followed {
		return nil, nil
	}
	return forkFrom(ctx, dir, tip)
}

func forkFrom(ctx context.Context, dir, tip string) (*Fork, error) {
	_, committed, err := gitAnswer(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	if err != nil {
		return &Fork{}, err
	}
	if !committed {
		return &Fork{}, nil
	}
	_, joined, err := gitAnswer(ctx, dir, "merge-base", "HEAD", tip)
	if err != nil {
		return &Fork{}, err
	}
	if !joined {
		return &Fork{}, nil
	}
	held, _, err := gitAnswer(ctx, dir, "log", "--committer="+custom.LineCommitter, "--format=%H%x00%cn%x00%s", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	base, subject := newestRelease(held)
	unreleased := base == ""
	if unreleased {
		return &Fork{Release: subject}, nil
	}
	diffed, err := gitLines(ctx, dir, "diff", "--name-status", "--no-renames", "-z", base, "--")
	if err != nil {
		return nil, err
	}
	untracked, err := gitLines(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	return forkSince(base, subject, diffed, untracked), nil
}

func gitAnswer(ctx context.Context, dir string, args ...string) (string, bool, error) {
	cmd := run.Command(ctx, gitQuick, "git", args...)
	cmd.Dir = dir
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		exited := errors.As(err, &ee)
		return gitRefusal(args, stderr.String(), exited, err)
	}
	return strings.TrimSpace(out.String()), true, nil
}

func ReadChanges(ctx context.Context, dir string) (Changes, error) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return Changes{}, nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return Changes{}, errors.New("git is not installed, and a fork's changes are read with it")
	}
	f, err := ReadFork(ctx, dir)
	if err != nil {
		return Changes{Fork: f}, err
	}
	released := f != nil && f.Base != ""
	if !released {
		return Changes{Fork: f}, nil
	}
	paths, err := gitLines(ctx, dir, "ls-files", "--cached", "--others", "--exclude-standard", "-z", "--", custom.ChangesDir+"/")
	if err != nil {
		return Changes{}, err
	}
	read := over.Fold(paths, recordsRead{}, func(read recordsRead, p string) recordsRead { return readRecord(dir, p, read) })
	if read.err != nil {
		return Changes{}, read.err
	}
	return changesOf(f, read.records), nil
}

func readRecord(dir, p string, read recordsRead) recordsRead {
	if read.err != nil {
		return read
	}
	src, ok, err := recordFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		return recordsRead{err: err}
	}
	return recordsRead{records: slices.Concat(read.records, []record{{path: p, src: src, kept: ok}})}
}

func recordFile(path string) ([]byte, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	regular := info.Mode().IsRegular()
	if !regular {
		return nil, false, nil
	}
	oversized := info.Size() > custom.RecordMax
	if oversized {
		return make([]byte, custom.RecordMax+1), true, nil
	}
	src, err := os.ReadFile(path)
	return src, err == nil, err
}

func changesOf(f *Fork, records []record) Changes {
	files := lo.SliceToMap(over.Keep(records, func(r record) bool { return r.kept }), func(r record) (string, []byte) { return r.path, r.src })
	changes, problems := custom.Records(files)
	return Changes{Fork: f, Changes: changes, Problems: problems, Uncovered: custom.Uncovered(f.Changed, changes)}
}
