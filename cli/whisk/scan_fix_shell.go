//purity:shell

package whisk

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/whisk-run/cli/internal/api"
	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/over"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/supply"
)

const fixWindow = 10 * time.Minute

type fixRun struct {
	done []fixed
	err  error
}

func scanFix(ctx context.Context, dir string, steps []fixStep, skipped []api.PackageFinding, progress func(string, ...any)) (scanFixResult, error) {
	ran := over.Fold(steps, fixRun{}, func(r fixRun, s fixStep) fixRun {
		if r.err != nil {
			return r
		}
		f, err := runFixStep(ctx, dir, s, progress)
		if err != nil {
			return fixRun{done: r.done, err: err}
		}
		return fixRun{done: slices.Concat(r.done, []fixed{f})}
	})
	res, why := fixedResult(ran.done, skipped, ran.err)
	if ran.err != nil {
		return res, ran.err
	}
	if !res.Changed {
		return res, nil
	}
	allowed, problems, err := allowTooNew(ctx, dir, why)
	return res.allowing(allowed, problems), err
}

func runFixStep(ctx context.Context, dir string, s fixStep, progress func(string, ...any)) (fixed, error) {
	for _, c := range s.Commands {
		if err := runFixCommand(ctx, dir, s.Dir, c, progress); err != nil {
			return fixed{}, err
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(installedIn(s))))
	if err != nil {
		return fixed{}, output.New("SCAN_FIX_FAILED", "The lockfile "+installedIn(s)+" could not be read after the update: "+err.Error(),
			"Run whisk scan --fix in the app's directory.", nil)
	}
	installed, err := supply.Parse(installedIn(s), b)
	if err != nil {
		return fixed{}, output.New("SCAN_FIX_FAILED", err.Error(), "Run whisk scan --fix in the app's directory.", nil)
	}
	done, notDone := splitByFix(installed, s.Packages)
	return fixed{step: s, done: done, notDone: notDone}, nil
}

func runFixCommand(ctx context.Context, dir, in string, c []string, progress func(string, ...any)) error {
	progress("scan: %s in %s", strings.Join(c, " "), in)
	cmd := run.Command(ctx, fixWindow, c[0], c[1:]...)
	cmd.Dir = filepath.Join(dir, filepath.FromSlash(in))
	if out, err := cmd.CombinedOutput(); err != nil {
		return output.New("SCAN_FIX_FAILED", fmt.Sprintf("%s in %s failed: %s", strings.Join(c, " "), in, lastOutput(string(out), err)),
			"Fix what the package manager says, or move the package by hand, then run whisk scan --fix again.", map[string]any{"dir": in, "command": c})
	}
	return nil
}

func allowTooNew(ctx context.Context, dir string, why map[string]string) (allowed []string, problems []supply.Problem, err error) {
	check, err := supply.Check(ctx, supply.Options{Dir: dir})
	if err != nil {
		return nil, nil, output.New("PACKAGE_AGE_UNKNOWN", "The new versions' ages could not be read: "+err.Error(), "Run whisk packages check to see which, then whisk scan --fix again.", nil)
	}
	tooNew, rest := splitTooNew(check.Problems, why)
	none := len(tooNew) == 0
	if none {
		return nil, rest, nil
	}
	if err := writeAllowed(filepath.Join(dir, filepath.FromSlash(allowFile)), tooNew, why); err != nil {
		return nil, rest, err
	}
	return packageKeys(tooNew), rest, keepAllowCommitted(dir)
}

func writeAllowed(file string, tooNew []supply.Package, why map[string]string) error {
	old, _ := os.ReadFile(file)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(allowLines(string(old), tooNew, why)), 0o644)
}

func keepAllowCommitted(dir string) error {
	gi := filepath.Join(dir, ".gitignore")
	b, err := os.ReadFile(gi)
	if err != nil {
		return nil
	}
	next, changed := gitignoreKeepsAllow(string(b))
	if changed {
		return os.WriteFile(gi, []byte(next), 0o644)
	}
	return nil
}

func printScanFix(w io.Writer, r scanFixResult) {
	_, _ = io.WriteString(w, scanFixText(r))
}
