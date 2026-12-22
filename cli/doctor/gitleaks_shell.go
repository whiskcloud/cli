//purity:shell

package doctor

import (
	"slices"
	"sync"

	"github.com/samber/lo"
	"github.com/zricethezav/gitleaks/v8/detect"

	"github.com/whisk-run/contract/over"
)

var configs sync.Map

func newDetector(r Repo) (*detect.Detector, error) {
	cfg, err := gitleaksConfig(gitleaksSource(r))
	if err != nil {
		return nil, err
	}
	d := detect.NewDetector(cfg)
	ignores := r.Has(".gitleaksignore")
	if ignores {
		_ = d.AddGitleaksIgnore(r.Dir + "/.gitleaksignore")
	}
	return d, nil
}

func secretFindings(r Repo) ([]secretHit, error) {
	d, err := newDetector(r)
	if err != nil {
		return nil, err
	}
	found := lo.Map(over.Keep(r.Files, scannedForSecrets), func(f File, _ int) []secretHit {
		return secretsIn(f.Path, d.Detect(detect.Fragment{Raw: string(f.Content), FilePath: f.Path})) //nolint:staticcheck
	})
	return slices.Concat(found...), nil
}

func withSecrets(r Repo) Repo {
	hits, err := secretFindings(r)
	return r.with(r.Undeployed, r.parsed, secretScan{hits: hits, err: err})
}
