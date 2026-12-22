//purity:shell

package config

import "sync"

func LazyStore(open func() Store) Store {
	return &lazyStore{open: sync.OnceValue(open)}
}

type lazyStore struct{ open func() Store }

func (l *lazyStore) Get(profile string) (Credential, bool, error) { return l.open().Get(profile) }
func (l *lazyStore) Set(profile string, c Credential) error       { return l.open().Set(profile, c) }
func (l *lazyStore) Delete(profile string) error                  { return l.open().Delete(profile) }
func (l *lazyStore) List() ([]string, error)                      { return l.open().List() }
func (l *lazyStore) Where() string                                { return l.open().Where() }
