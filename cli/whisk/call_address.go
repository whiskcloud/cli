package whisk

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/whisk-run/cli/internal/api"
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

func (a callAddress) usable(now time.Time) bool {
	return a.URL != "" && a.Environment != "" && !a.Saved.After(now) && now.Sub(a.Saved) < callAddressFor
}

func callAddressStale(a callAnswer, unreached bool, sendErr error) bool {
	return unreached || (sendErr == nil && (a.Status == 404 || a.Status == 421))
}

func readCallAddress(path string) (callAddress, bool) {
	var a callAddress
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &a) != nil {
		return callAddress{}, false
	}
	return a, true
}

func writeCallAddress(path string, a callAddress) {
	b, _ := json.Marshal(a)
	if os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	tmp := path + ".tmp" + fmt.Sprint(os.Getpid())
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

type callAddressResolver struct {
	s             *session
	client        *api.Client
	org, app, env string
	path          string
	now           func() time.Time

	mu        sync.Mutex
	url, name string
	cached    bool
	refreshed bool
}

func (s *session) callResolver(client *api.Client, org, app, env string) *callAddressResolver {
	path := ""
	if s.cfgDir != "" {
		path = callAddressPath(s.cfgDir, client.Base, org, app, env)
	}
	return &callAddressResolver{s: s, client: client, org: org, app: app, env: env, path: path, now: time.Now}
}

func (r *callAddressResolver) address() (url, env string, cached bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.url != "" {
		return r.url, r.name, r.cached, nil
	}
	if r.path != "" {
		if a, ok := readCallAddress(r.path); ok && a.usable(r.now()) {
			r.url, r.name, r.cached = a.URL, a.Environment, true
			return r.url, r.name, true, nil
		}
	}
	if err := r.lookup(); err != nil {
		return "", "", false, err
	}
	return r.url, r.name, false, nil
}

func (r *callAddressResolver) lookup() error {
	url, env, err := r.s.appAddress(r.client, r.org, r.app, r.env)
	if err != nil {
		if r.path != "" {
			_ = os.Remove(r.path)
		}
		return err
	}
	r.url, r.name, r.cached = url, env, false
	if r.path != "" {
		writeCallAddress(r.path, callAddress{URL: url, Environment: env, Saved: r.now()})
	}
	return nil
}
