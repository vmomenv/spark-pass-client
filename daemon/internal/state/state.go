package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"spark-pass-deepin-sync-daemon/internal/modules"
)

type State struct {
	Enabled   bool              `json:"enabled"`
	Modules   map[string]bool   `json:"modules"`
	Revision  map[string]int64  `json:"revision"`
	LocalHash map[string]string `json:"local_hash"`
	LastSync  int64             `json:"last_sync"`

	mu   sync.Mutex
	path string
}

func New() *State {
	state := &State{
		Modules:   map[string]bool{},
		Revision:  map[string]int64{},
		LocalHash: map[string]string{},
	}
	for _, name := range modules.Order {
		state.Modules[name] = true
	}
	return state
}

func Load(path string) (*State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		state := New()
		state.path = path
		return state, nil
	}
	if err != nil {
		return nil, err
	}

	state := New()
	state.path = path
	if err := json.Unmarshal(data, state); err != nil {
		return nil, err
	}
	if state.Modules == nil {
		state.Modules = map[string]bool{}
	}
	if state.Revision == nil {
		state.Revision = map[string]int64{}
	}
	if state.LocalHash == nil {
		state.LocalHash = map[string]string{}
	}
	for _, name := range modules.Order {
		if _, ok := state.Modules[name]; !ok {
			state.Modules[name] = true
		}
	}
	return state, nil
}

func (s *State) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path == "" {
		return nil
	}
	return s.writeLocked()
}

func (s *State) SaveAs(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.path = path
	return s.writeLocked()
}

func (s *State) writeLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(s.path), ".sync-state-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)

	if err := temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}

func (s *State) IsEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Enabled
}

func (s *State) SetEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Enabled = enabled
}

func (s *State) SetModule(name string, enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Modules[name] = enabled
}

func (s *State) Module(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Modules[name]
}

func (s *State) SetRevision(module string, revision int64, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Revision[module] = revision
	s.LocalHash[module] = hash
}

func (s *State) RevisionFor(module string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Revision[module]
}

func (s *State) HashFor(module string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.LocalHash[module]
}

func (s *State) SetLastSync(seconds int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastSync = seconds
}

type Snapshot struct {
	Enabled   bool
	Modules   map[string]bool
	Revision  map[string]int64
	LocalHash map[string]string
	LastSync  int64
}

func (s *State) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := Snapshot{
		Enabled:   s.Enabled,
		Modules:   map[string]bool{},
		Revision:  map[string]int64{},
		LocalHash: map[string]string{},
		LastSync:  s.LastSync,
	}
	for key, value := range s.Modules {
		copy.Modules[key] = value
	}
	for key, value := range s.Revision {
		copy.Revision[key] = value
	}
	for key, value := range s.LocalHash {
		copy.LocalHash[key] = value
	}
	return copy
}
