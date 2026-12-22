//purity:shell

package config

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"github.com/samber/lo"

	"github.com/zalando/go-keyring"

	"github.com/whisk-run/contract/run"
)

func bounded[T any](call func() (T, error)) (T, error) {
	type answer struct {
		v   T
		err error
	}
	got := make(chan answer, 1)
	run.Spawn(context.Background(), "keychain", func(context.Context) error {
		v, err := call()
		got <- answer{v, err}
		return nil
	})
	select {
	case a := <-got:
		return a.v, a.err
	case <-time.After(KeyringTimeout):
		var zero T
		return zero, ErrKeyringSlow
	}
}

func keyringGet(service, user string) (string, error) {
	return bounded(func() (string, error) { return keyring.Get(service, user) })
}

func keyringSet(service, user, value string) error {
	_, err := bounded(func() (struct{}, error) { return struct{}{}, keyring.Set(service, user, value) })
	return err
}

func keyringDelete(service, user string) error {
	_, err := bounded(func() (struct{}, error) { return struct{}{}, keyring.Delete(service, user) })
	return err
}

func OpenStore(dir string) Store {
	if _, err := keyringGet(keyringService, "whisk-probe"); err == nil || errors.Is(err, keyring.ErrNotFound) {
		return keyringStore{}
	}
	return fileStore{path: filepath.Join(dir, "credentials.json")}
}

func (keyringStore) Where() string { return "os keychain" }

func (k keyringStore) Get(profile string) (Credential, bool, error) {
	raw, err := keyringGet(keyringService, profile)
	if errors.Is(err, keyring.ErrNotFound) {
		return Credential{}, false, nil
	}
	if err != nil {
		return Credential{}, false, err
	}
	var c Credential
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return Credential{}, false, err
	}
	names, listErr := k.List()
	missing := unlisted(names, listErr, profile)
	if missing {
		_ = k.index(func(names []string) []string { return withProfile(names, profile) })
	}
	return c, true, nil
}

func (k keyringStore) Set(profile string, c Credential) error {
	raw, _ := json.Marshal(c)
	if err := keyringSet(keyringService, profile, string(raw)); err != nil {
		return err
	}
	return k.index(func(names []string) []string { return withProfile(names, profile) })
}

func (k keyringStore) Delete(profile string) error {
	err := keyringDelete(keyringService, profile)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return k.index(func(names []string) []string { return withoutProfile(names, profile) })
}

func (keyringStore) List() ([]string, error) {
	raw, err := keyringGet(keyringService, keyringIndex)
	if errors.Is(err, keyring.ErrNotFound) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		return nil, err
	}
	return withoutProfile(names, ""), nil
}

func (k keyringStore) index(change func([]string) []string) error {
	names, err := k.List()
	raw, _ := json.Marshal(change(lo.Ternary(err == nil, names, []string{})))
	return keyringSet(keyringService, keyringIndex, string(raw))
}
