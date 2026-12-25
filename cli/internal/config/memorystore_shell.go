//purity:shell

package config

import (
	"maps"
	"slices"
)

func (s *MemoryStore) Where() string { return "memory" }

func (s *MemoryStore) Get(profile string) (Credential, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[profile]
	return c, ok, nil
}

func (s *MemoryStore) Set(profile string, c Credential) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[profile] = c
	return nil
}

func (s *MemoryStore) Delete(profile string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, profile)
	return nil
}

func (s *MemoryStore) List() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return withoutProfile(slices.Collect(maps.Keys(s.m)), ""), nil
}

func (s *MemoryStore) update(profile string, change func(Credential, bool) (Credential, bool)) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, held := s.m[profile]
	next, ok := change(c, held)
	if ok {
		s.m[profile] = next
	}
	return ok, nil
}
