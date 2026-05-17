package checks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// CheckStore persists the most recent Report per project, keyed by name.
// File location: ~/Library/Application Support/polaris/check_state.json.
// Writes are atomic (tmp + rename). Concurrent access is mu-protected
// so the scheduler can update while polaris status reads.
type CheckStore struct {
	path   string
	mu     sync.RWMutex // protects data
	saveMu sync.Mutex   // serializes Save calls; two parallel saves can otherwise race on the .tmp -> path rename
	data   map[string]*Report
}

type checkStoreFile struct {
	SchemaVersion int                `json:"schema_version"`
	Reports       map[string]*Report `json:"reports"`
}

const checkStoreSchemaVersion = 1

// StorePath returns the canonical on-disk location for the check store.
func StorePath() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "polaris", "check_state.json")
	}
	return ""
}

// LoadStore reads the check store from its canonical on-disk location.
func LoadStore() (*CheckStore, error) {
	return LoadStoreAt(StorePath())
}

// LoadStoreAt reads the check store from an explicit path. Missing
// file is not an error — an empty store is returned and the file is
// created lazily on the first Set + Save. Path injection exists so
// the store is testable without touching the real support dir.
func LoadStoreAt(path string) (*CheckStore, error) {
	s := &CheckStore{path: path, data: map[string]*Report{}}
	if s.path == "" {
		return nil, errors.New("could not determine check store path (UserHomeDir failed)")
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read check store: %w", err)
	}
	var f checkStoreFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse check store: %w", err)
	}
	if f.Reports != nil {
		s.data = f.Reports
	}
	return s, nil
}

// Get returns the most recent Report for a project, or nil if none.
func (s *CheckStore) Get(name string) *Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data[name]
}

// GetAll returns a fresh map (safe to add/remove keys), but the
// *Report values are shared with the store - treat them as read-only.
func (s *CheckStore) GetAll() map[string]*Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]*Report, len(s.data))
	for k, v := range s.data {
		out[k] = v
	}
	return out
}

// Set records a Report for a project and atomically saves to disk.
func (s *CheckStore) Set(name string, report *Report) error {
	s.mu.Lock()
	s.data[name] = report
	s.mu.Unlock()
	return s.Save()
}

// Save atomically writes the store to disk (tmp + rename). saveMu
// serializes concurrent calls so two goroutines don't race on the
// shared .tmp path — the loser would see ENOENT because the winner
// renamed the file out from under it.
func (s *CheckStore) Save() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	// Deep-copy under the read lock: json.Marshal must not traverse
	// the live map / shared *Report pointers (incl. the Results
	// slice) that a concurrent Set / a GetAll caller can mutate.
	// (Confirmed race before this: TestCheckStoreConcurrentSaves
	// under -race.)
	s.mu.RLock()
	reports := make(map[string]*Report, len(s.data))
	for k, v := range s.data {
		cp := *v
		cp.Results = append([]Result(nil), v.Results...)
		reports[k] = &cp
	}
	s.mu.RUnlock()
	f := checkStoreFile{
		SchemaVersion: checkStoreSchemaVersion,
		Reports:       reports,
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal check store: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write check store: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("rename check store: %w", err)
	}
	return nil
}
