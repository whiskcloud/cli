//purity:shell

package whisk

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/whisk-run/cli/internal/api"
)

func readCallAddress(path string) (callAddress, bool) {
	var a callAddress
	b, err := os.ReadFile(path)
	if err != nil {
		return callAddress{}, false
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return callAddress{}, false
	}
	return a, true
}

func writeCallAddress(path string, a callAddress) {
	b, _ := json.Marshal(a)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp" + fmt.Sprint(os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err == nil {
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
	path := callAddressFile(s.cfgDir, client.Base, org, app, env)
	return &callAddressResolver{s: s, client: client, org: org, app: app, env: env, path: path, now: time.Now}
}

func (r *callAddressResolver) address() (url, env string, cached bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	known := r.url != ""
	if known {
		return r.url, r.name, r.cached, nil
	}
	remembered := r.recall()
	if remembered {
		return r.url, r.name, true, nil
	}
	if err := r.lookup(); err != nil {
		return "", "", false, err
	}
	return r.url, r.name, false, nil
}

func (r *callAddressResolver) recall() bool {
	kept := r.path != ""
	if !kept {
		return false
	}
	a, ok := readCallAddress(r.path)
	fresh := ok && a.usable(r.now())
	if fresh {
		r.url, r.name, r.cached = a.URL, a.Environment, true
	}
	return fresh
}

func (r *callAddressResolver) lookup() error {
	url, env, err := r.s.appAddress(r.client, r.org, r.app, r.env)
	if err != nil {
		r.forget()
		return err
	}
	r.url, r.name, r.cached = url, env, false
	r.remember(callAddress{URL: url, Environment: env, Saved: r.now()})
	return nil
}

func (r *callAddressResolver) forget() {
	kept := r.path != ""
	if kept {
		_ = os.Remove(r.path)
	}
}

func (r *callAddressResolver) remember(a callAddress) {
	kept := r.path != ""
	if kept {
		writeCallAddress(r.path, a)
	}
}

func (r *callAddressResolver) refresh(was string) (url, env string, changed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	lookup := refreshLookup(r.cached, r.refreshed)
	if lookup {
		r.refreshed = true
		if err := r.lookup(); err != nil {
			return "", "", false
		}
	}
	return r.url, r.name, addressChanged(was, r.url)
}
