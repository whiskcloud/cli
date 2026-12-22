package doctor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/spf13/viper"
	"github.com/zricethezav/gitleaks/v8/config"
	"github.com/zricethezav/gitleaks/v8/report"
)

type secretHit struct {
	Rule string
	File string
	Line int
}

func gitleaksConfig(src string) (config.Config, error) {
	if c, ok := configs.Load(src); ok {
		return c.(config.Config), nil
	}
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(strings.NewReader(src)); err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	var vc config.ViperConfig
	if err := v.Unmarshal(&vc); err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	cfg, err := vc.Translate()
	if err != nil {
		return config.Config{}, fmt.Errorf(".gitleaks.toml: %v", err)
	}
	configs.Store(src, cfg)
	return cfg, nil
}

func gitleaksSource(r Repo) string {
	if src := r.Read(".gitleaks.toml"); src != nil {
		return string(src)
	}
	return config.DefaultConfig
}

func scannedForSecrets(f File) bool {
	return f.Tracked && f.Content != nil && f.Path != ".gitleaks.toml"
}

func secretsIn(file string, findings []report.Finding) []secretHit {
	hits := lo.Map(findings, func(finding report.Finding, _ int) secretHit {
		return secretHit{Rule: finding.RuleID, File: file, Line: finding.StartLine + 1}
	})
	return slices.SortedStableFunc(slices.Values(hits), func(a, b secretHit) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Rule, b.Rule))
	})
}

func envExampleClean(content []byte) bool {
	return !slices.ContainsFunc(strings.Split(string(content), "\n"), assignsValue)
}

func assignsValue(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" || strings.HasPrefix(t, "#") {
		return false
	}
	_, value, ok := strings.Cut(t, "=")
	return !ok || strings.TrimSpace(value) != ""
}
