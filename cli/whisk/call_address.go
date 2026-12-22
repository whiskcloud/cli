package whisk

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"time"
)

const callAddressFor = time.Hour

type callAddress struct {
	URL         string    `json:"url"`
	Environment string    `json:"environment"`
	Saved       time.Time `json:"saved"`
}

func callAddressPath(cfgDir, apiBase, org, app, env string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%s", apiBase, org, app, env))
	return filepath.Join(cfgDir, "addresses", hex.EncodeToString(sum[:16])+".json")
}

func callAddressFile(cfgDir, apiBase, org, app, env string) string {
	if cfgDir == "" {
		return ""
	}
	return callAddressPath(cfgDir, apiBase, org, app, env)
}

func (a callAddress) usable(now time.Time) bool {
	return a.URL != "" && a.Environment != "" && !a.Saved.After(now) && now.Sub(a.Saved) < callAddressFor
}

func callAddressStale(a callAnswer, unreached bool, sendErr error) bool {
	return unreached || (sendErr == nil && (a.Status == 404 || a.Status == 421))
}
