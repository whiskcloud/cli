//purity:shell

package doctor

import (
	"context"
	"slices"

	"github.com/samber/lo"
	"github.com/whisk-run/cli/internal/api"
)

const fixPasses = 4

func Run(ctx context.Context, opts Options) (Report, error) {
	repo, err := Load(ctx, opts.Dir)
	if err != nil {
		return Report{}, err
	}
	c, skipped := ask(ctx, opts, repo)
	others, notes := askOtherApps(ctx, opts)
	answers := slices.Concat(skipped, notes)
	report := withAnswers(Check(repo, c), answers, others)
	if !opts.Fix {
		return report, nil
	}
	return fix(ctx, opts, repo, c, answers, report, nil, 0)
}

func fix(ctx context.Context, opts Options, repo Repo, c Context, answers []string, report Report, fixed []string, pass int) (Report, error) {
	over := pass >= fixPasses
	if over {
		return withFixed(report, fixed), nil
	}
	edits, notes := planFixes(repo, report.Findings)
	all := appendNew(fixed, notes)
	settled := len(edits) == 0
	if settled {
		return withFixed(report, all), nil
	}
	if err := applyEdits(repo.Dir, edits); err != nil {
		return report, err
	}
	next, err := Load(ctx, opts.Dir)
	if err != nil {
		return report, err
	}
	return fix(ctx, opts, next, c, answers, withAnswers(Check(next, c), answers, report.OtherApps), all, pass+1)
}

func ask(ctx context.Context, opts Options, repo Repo) (Context, []string) {
	v, vNote := askValidation(ctx, opts, repo)
	p, lock, pNotes := askPackages(ctx, opts, repo)
	u, uNote := askBoundURL(ctx, opts, repo)
	return Context{Validation: v, Packages: p, LockCheck: lock, BoundGitURL: u}, lo.Compact(slices.Concat([]string{vNote}, pNotes, []string{uNote}))
}

func askValidation(ctx context.Context, opts Options, repo Repo) (*api.Validation, string) {
	asked := opts.Validate != nil && repo.HasManifest && repo.ManifestErr == nil
	if !asked {
		return nil, ""
	}
	v, err := opts.Validate(ctx, repo.ManifestSrc)
	if err != nil {
		return nil, "validate: the platform could not be asked (" + err.Error() + "); plan checks skipped"
	}
	return &v, ""
}

func askPackages(ctx context.Context, opts Options, repo Repo) (*api.Packages, *api.PackageCheck, []string) {
	if opts.Packages == nil {
		return nil, nil, nil
	}
	p, err := opts.Packages(ctx)
	if err != nil {
		return nil, nil, []string{"packages: the platform could not be asked (" + err.Error() + "); package scan skipped"}
	}
	files := lockfiles(repo)
	checked := p.Included && opts.CheckLockfiles != nil && len(files) > 0
	if !checked {
		return &p, nil, nil
	}
	check, err := opts.CheckLockfiles(ctx, files)
	if err != nil {
		return &p, nil, []string{"packages: the local lockfiles could not be checked (" + err.Error() + "); the live app's scan is used instead"}
	}
	return &p, &check, nil
}

func askBoundURL(ctx context.Context, opts Options, repo Repo) (string, string) {
	asked := opts.BoundGitURL != nil && bindingTracked(repo) && repo.WhiskRemote != ""
	if !asked {
		return "", ""
	}
	u, err := opts.BoundGitURL(ctx)
	if err != nil {
		return "", "W006: the platform could not be asked for the bound app's repository (" + err.Error() + "); remote check skipped"
	}
	return u, ""
}
