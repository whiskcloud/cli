//purity:shell

package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/whisk-run/cli/internal/safefile"
)

func (f fileStore) Where() string { return f.path }

func (f fileStore) read() (credentialsFile, error) {
	src, err := os.ReadFile(f.path)
	return parseCredentials(f.path, src, err)
}

func (f fileStore) write(cf credentialsFile) error {
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	out, _ := json.MarshalIndent(cf, "", "  ")
	return safefile.WriteFile(f.path, slices.Concat(out, []byte{'\n'}), 0o600)
}

func (f fileStore) Get(profile string) (Credential, bool, error) {
	cf, err := f.read()
	if err != nil {
		return Credential{}, false, err
	}
	c, ok := cf.Profiles[profile]
	return c, ok, nil
}

func (f fileStore) Set(profile string, c Credential) error {
	_, err := locked(f, func() (struct{}, error) {
		cf, err := f.read()
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, f.write(cf.with(profile, c))
	})
	return err
}

func (f fileStore) List() ([]string, error) {
	cf, err := f.read()
	if err != nil {
		return nil, err
	}
	return withoutProfile(slices.Collect(maps.Keys(cf.Profiles)), ""), nil
}

func (f fileStore) Delete(profile string) error {
	_, err := locked(f, func() (struct{}, error) {
		cf, err := f.read()
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, f.write(cf.without(profile))
	})
	return err
}

func (f fileStore) update(profile string, change func(Credential, bool) (Credential, bool)) (bool, error) {
	return locked(f, func() (bool, error) {
		cf, err := f.read()
		if err != nil {
			return false, err
		}
		c, held := cf.Profiles[profile]
		next, ok := change(c, held)
		if !ok {
			return false, nil
		}
		return true, f.write(cf.with(profile, next))
	})
}

func locked[T any](f fileStore, change func() (T, error)) (T, error) {
	var none T
	lock := f.path + ".lock"
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return none, err
	}
	if err := acquire(lock, time.Now().Add(lockWait)); err != nil {
		return none, err
	}
	defer os.Remove(lock)
	return change()
}

func acquire(lock string, deadline time.Time) error {
	for {
		h, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			h.Close()
			return nil
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if err := awaitHolder(lock, deadline); err != nil {
			return err
		}
	}
}

func awaitHolder(lock string, deadline time.Time) error {
	modified, held := modifiedAt(lock)
	step := lockStepAt(modified, held, time.Now(), deadline)
	switch step {
	case lockBreak:
		_ = os.Remove(lock)
	case lockGiveUp:
		return fmt.Errorf("%s is held by another whisk; if none is running, delete it", lock)
	default:
		time.Sleep(20 * time.Millisecond)
	}
	return nil
}

func modifiedAt(path string) (time.Time, bool) {
	st, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	return st.ModTime(), true
}

func parseCredentials(path string, src []byte, readErr error) (credentialsFile, error) {
	empty := credentialsFile{Profiles: map[string]Credential{}}
	if errors.Is(readErr, os.ErrNotExist) {
		return empty, nil
	}
	if readErr != nil {
		return credentialsFile{}, readErr
	}
	var cf credentialsFile
	if err := json.Unmarshal(src, &cf); err != nil {
		return cf, fmt.Errorf("%s: %v", path, err)
	}
	if cf.Profiles == nil {
		return empty, nil
	}
	return cf, nil
}
