//purity:shell

package whisk

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/whisk-run/cli/internal/output"
	"github.com/whisk-run/contract/run"
	"github.com/whisk-run/contract/supply"
)

func packagesCmd(s *session) *cobra.Command {
	c := packagesCommand()
	c.AddCommand(packagesCheckCmd(s), packagesSettleCmd(s), packagesReadyCmd(s))
	return c
}

func packagesCheckCmd(s *session) *cobra.Command {
	var base, head string
	c := packagesCheckCommand(func(_ *cobra.Command, _ []string) error { return s.checkPackages(base, head) })
	c.Flags().StringVar(&base, "base", "", "the commit to measure from (default HEAD)")
	c.Flags().StringVar(&head, "head", "", "the commit holding the change (default the working tree)")
	return c
}

func packagesSettleCmd(s *session) *cobra.Command {
	var base string
	c := packagesSettleCommand(func(_ *cobra.Command, _ []string) error { return s.settlePackages(base) })
	c.Flags().StringVar(&base, "base", "", "the commit to measure from (default HEAD)")
	return c
}

func packagesReadyCmd(s *session) *cobra.Command {
	return packagesReadyCommand(func(_ *cobra.Command, args []string) error { return s.readyPackages(args[0], args[1]) })
}

func refusal(r packageRefusal) error {
	return output.New(r.Code, r.Message, r.Fix, r.Details)
}

func (s *session) checkPackages(base, head string) error {
	r, err := supply.Check(s.ctx, supply.Options{Dir: s.env.Dir, Base: base, Head: head})
	if err != nil {
		return ageUnknown(err)
	}
	if bad, refused := checkRefusal(r); refused {
		return refusal(bad)
	}
	s.printer.Result(map[string]any{"added": len(r.Added), "days": r.Days}, func(w io.Writer) { printChecked(w, r) })
	return nil
}

func (s *session) settlePackages(base string) error {
	r, err := settle(s.ctx, s.env.Dir, base, s.printer.Progress)
	if err != nil {
		return err
	}
	if bad, refused := settleRefusal(r); refused {
		return refusal(bad)
	}
	s.printer.Result(settleSummary(r), func(w io.Writer) { printSettle(w, r) })
	return nil
}

func (s *session) readyPackages(word, name string) error {
	if unknown := unknownEcosystem(word); unknown != nil {
		return unknown
	}
	ecosystem, _ := ecosystemNamed(word)
	releases, err := supply.FetchReleases(s.ctx, supply.Options{}, ecosystem, name)
	if err != nil {
		return output.New("PACKAGE_AGE_UNKNOWN", "The registry did not list "+name+": "+err.Error(),
			"Check the package's name and the registry, then run it again.", map[string]any{"ecosystem": ecosystem, "name": name})
	}
	ready := readyVersions(releases, cutoffFor(time.Now(), supply.DefaultDays))
	if none := readyRefusal(ecosystem, name, ready, supply.DefaultDays); none != nil {
		return none
	}
	s.printer.Result(readySummary(ecosystem, name, ready, supply.DefaultDays), func(w io.Writer) {
		printReady(w, ecosystem, name, ready, supply.DefaultDays)
	})
	return nil
}

func ageUnknown(err error) error {
	return output.New("PACKAGE_AGE_UNKNOWN", "The lockfiles could not be read: "+err.Error(),
		"Run it inside the repository, with --base naming a commit it has.", nil)
}

func settle(ctx context.Context, dir, base string, progress func(string, ...any)) (settleResult, error) {
	first, err := supply.Check(ctx, supply.Options{Dir: dir, Base: base})
	if err != nil {
		return settleResult{}, ageUnknown(err)
	}
	left, failed, err := settleFrom(ctx, dir, base, first.Problems, nil, settleRounds, first.Days, progress)
	if err != nil {
		return settleResult{}, err
	}
	return settleOutcome(first, left, failed), nil
}

func settleFrom(ctx context.Context, dir, base string, left []supply.Problem, failed []settleFailure, rounds, days int, progress func(string, ...any)) ([]supply.Problem, []settleFailure, error) {
	steps := planSettle(left, cutoffFor(time.Now(), days))
	stop := settleStops(rounds, steps)
	if stop {
		return left, failed, nil
	}
	tried := uniqueFailures(slices.Concat(failed, lo.FlatMap(steps, func(st settleStep, _ int) []settleFailure {
		return runSettleStep(ctx, dir, st, progress)
	})))
	again, err := supply.Check(ctx, supply.Options{Dir: dir, Base: base})
	if err != nil {
		return nil, nil, ageUnknown(err)
	}
	still := len(settledKeys(left, again.Problems)) == 0
	if still {
		return again.Problems, tried, nil
	}
	return settleFrom(ctx, dir, base, again.Problems, tried, rounds-1, days, progress)
}

func runSettleStep(ctx context.Context, dir string, st settleStep, progress func(string, ...any)) []settleFailure {
	lock := filepath.Join(dir, filepath.FromSlash(st.Lockfile))
	original, err := os.ReadFile(lock)
	if err != nil {
		return []settleFailure{{Dir: st.Dir, Command: []string{"read", st.Lockfile}, Output: err.Error()}}
	}
	if editsLock(st) {
		return settleEditedLock(ctx, dir, lock, original, st, progress)
	}
	return runSettleCommands(ctx, dir, st, progress)
}

func settleEditedLock(ctx context.Context, dir, lock string, original []byte, st settleStep, progress func(string, ...any)) []settleFailure {
	if err := dropNPMVersions(lock, original, st.Packages); err != nil {
		return []settleFailure{{Dir: st.Dir, Command: []string{"edit", st.Lockfile}, Output: err.Error()}}
	}
	failed := runSettleCommands(ctx, dir, st, progress)
	if len(failed) > 0 {
		_ = os.WriteFile(lock, original, 0o644)
	}
	return failed
}

func runSettleCommands(ctx context.Context, dir string, st settleStep, progress func(string, ...any)) []settleFailure {
	return lo.FlatMap(st.Commands, func(c []string, _ int) []settleFailure { return runSettleCommand(ctx, dir, st.Dir, c, progress) })
}

func runSettleCommand(ctx context.Context, dir, sub string, c []string, progress func(string, ...any)) []settleFailure {
	progress("packages: %v in %s", c, sub)
	cmd := run.Command(ctx, fixWindow, c[0], c[1:]...)
	cmd.Dir = filepath.Join(dir, filepath.FromSlash(sub))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return []settleFailure{{Dir: sub, Command: c, Output: firstError(string(out), err)}}
	}
	return nil
}

func dropNPMVersions(lock string, original []byte, drop []supply.Package) error {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(original, &doc); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(doc["packages"], &raw); err != nil {
		return err
	}
	var entries map[string]npmEntry
	if err := json.Unmarshal(doc["packages"], &entries); err != nil {
		return err
	}
	packages, err := json.Marshal(lo.OmitByKeys(raw, npmKeysToDrop(entries, drop)))
	if err != nil {
		return err
	}
	next, err := json.MarshalIndent(withPackages(doc, packages), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(lock, slices.Concat(next, []byte("\n")), 0o644)
}
