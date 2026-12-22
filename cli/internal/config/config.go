package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/samber/lo"
)

const DefaultAPI = "https://api.whisk.run"

type Config struct {
	API       string `json:"api"`
	Profile   string `json:"profile"`
	Telemetry bool   `json:"telemetry"`
	Dashboard string `json:"dashboard,omitempty"`
}

func configDir(xdg, userConfig string, userConfigErr error, home string) string {
	switch {
	case xdg != "":
		return filepath.Join(xdg, "whisk")
	case userConfigErr == nil && userConfig != "":
		return filepath.Join(userConfig, "whisk")
	}
	return filepath.Join(home, ".config", "whisk")
}

func parseConfig(path string, src []byte, readErr error) (Config, error) {
	defaults := Config{API: DefaultAPI, Profile: "default"}
	if errors.Is(readErr, os.ErrNotExist) {
		return defaults, nil
	}
	if readErr != nil {
		return defaults, readErr
	}
	var parsed Config
	if err := json.Unmarshal(src, &parsed); err != nil {
		return parsed, fmt.Errorf("%s: %v", path, err)
	}
	return Config{
		API:       cmp.Or(parsed.API, DefaultAPI),
		Profile:   cmp.Or(parsed.Profile, "default"),
		Telemetry: parsed.Telemetry,
		Dashboard: parsed.Dashboard,
	}, nil
}

func encodeConfig(cfg Config) []byte {
	out, _ := json.MarshalIndent(cfg, "", "  ")
	return slices.Concat(out, []byte{'\n'})
}

type Credential struct {
	Token       string    `json:"token"`
	API         string    `json:"api"`
	Org         string    `json:"org,omitempty"`
	OrgID       string    `json:"org_id,omitempty"`
	User        string    `json:"user,omitempty"`
	Scopes      []string  `json:"scopes,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
	PrivateKey  string    `json:"private_key,omitempty"`
	PendingCode string    `json:"pending_code,omitempty"`
}

const RenewWithin = 7 * 24 * time.Hour

func RenewDue(c Credential, now time.Time) bool {
	if c.Token == "" || c.PrivateKey == "" || c.PendingCode != "" || c.ExpiresAt.IsZero() {
		return false
	}
	left := c.ExpiresAt.Sub(now)
	return left > 0 && left < RenewWithin
}

func PendingProfile(profile string) string { return profile + ":pending" }

type Store interface {
	Get(profile string) (Credential, bool, error)
	Set(profile string, c Credential) error
	Delete(profile string) error
	List() ([]string, error)
	Where() string
}

const keyringService = "whisk"

const keyringIndex = ":profiles"

var KeyringTimeout = 3 * time.Second

var ErrKeyringSlow = errors.New("the OS keychain did not answer in time")

type keyringStore struct{}

func withProfile(names []string, profile string) []string {
	if strings.HasSuffix(profile, ":pending") {
		return withoutProfile(names, "")
	}
	return withoutProfile(slices.Concat(names, []string{profile}), "")
}

func withoutProfile(names []string, profile string) []string {
	kept := lo.Filter(names, func(n string, _ int) bool {
		return n != "" && n != profile && !strings.HasSuffix(n, ":pending")
	})
	return lo.Uniq(slices.Sorted(slices.Values(kept)))
}

func (cf credentialsFile) with(profile string, c Credential) credentialsFile {
	return credentialsFile{Profiles: lo.Assign(cf.Profiles, map[string]Credential{profile: c})}
}

func (cf credentialsFile) without(profile string) credentialsFile {
	return credentialsFile{Profiles: lo.OmitByKeys(cf.Profiles, []string{profile})}
}

type MemoryStore struct {
	mu sync.Mutex
	m  map[string]Credential
}

func NewMemoryStore(profile string, c Credential) *MemoryStore {
	return &MemoryStore{m: map[string]Credential{profile: c}}
}

func (s *MemoryStore) Delete(profile string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, profile)
	return nil
}

type fileStore struct{ path string }

type credentialsFile struct {
	Profiles map[string]Credential `json:"profiles"`
}

type Binding struct {
	Org string `json:"org"`
	App string `json:"app"`
	API string `json:"api"`
}

const BindingPath = ".whisk/app.json"

func ParseBinding(src []byte) (Binding, bool, error) {
	var b Binding
	if err := json.Unmarshal(src, &b); err != nil {
		return Binding{}, false, fmt.Errorf("%s: %v", BindingPath, err)
	}
	if b.Org == "" || b.App == "" {
		return Binding{}, false, fmt.Errorf("%s: org and app are required", BindingPath)
	}
	return b, true, nil
}

func ParseRef(ref string) (string, string, error) {
	org, app, ok := strings.Cut(ref, "/")
	if !ok || org == "" || app == "" || strings.Contains(app, "/") {
		return "", "", fmt.Errorf("%q is not <org>/<app>", ref)
	}
	return org, app, nil
}

func unlisted(names []string, listErr error, profile string) bool {
	return listErr == nil && !slices.Contains(names, profile)
}
