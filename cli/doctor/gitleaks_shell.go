//purity:shell

package doctor

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/samber/lo"
	"github.com/spf13/viper"
	"github.com/zricethezav/gitleaks/v8/config"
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

func gitleaksConfig(src string) (config.Config, error) {
	read := &configs
	if c, ok := read.Load(src); ok {
		return c.(config.Config), nil
	}
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(strings.NewReader(src)); err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	vc := &config.ViperConfig{}
	if err := v.Unmarshal(vc); err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	cfg, err := vc.Translate()
	if err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	read.Store(src, cfg)
	return cfg, nil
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
