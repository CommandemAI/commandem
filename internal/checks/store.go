package checks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// CheckStore persists the most recent Report per project, keyed by name.
// File location: ~/Library/Application Support/commandem/check_state.json.
// Writes are atomic (tmp + rename). Concurrent access is mu-protected
// so the scheduler can update while polaris status reads.
type CheckStore struct {
	path   string
	mu     sync.RWMutex // protects data
	saveMu sync.Mutex   // serializes Save calls; two parallel saves can otherwise race on the .tmp -> path rename
	data   map[string]*Report
	// loadedSchema is the schema_version read off disk. Save refuses to
	// rewrite a file stamped newer than this binary writes, so a
	// downgrade can't strip fields it doesn't understand.
	loadedSchema int
}

type checkStoreFile struct {
	SchemaVersion int                `json:"schema_version"`
	Reports       map[string]*Report `json:"reports"`
}

const checkStoreSchemaVersion = 1

// StorePath returns the canonical on-disk location for the check store.
func StorePath() string { return support.Path("check_state.json") }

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
		return nil, errors.New("could not determine check store path")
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
		// Corrupt check_state.json: quarantine it and self-heal with an
		// empty store rather than returning an error. This file is a
		// regenerable CACHE of check results (the next scheduler tick
		// repopulates it), and it is loaded by the KeepAlive daemon at
		// startup -- a returned error there is fatal and crash-loops the
		// daemon forever on one corrupt file. Quarantine + empty matches
		// monitor.json / links.json (the regenerable-state policy).
		if dst, qerr := store.QuarantineCorrupt(s.path); qerr == nil {
			log.Warnf("checks: corrupt %s quarantined to %s; starting empty (parse: %v)", s.path, dst, err)
		} else {
			log.Warnf("checks: corrupt %s could not be quarantined (%v); starting empty (parse: %v)", s.path, qerr, err)
		}
		return s, nil
	}
	// Filter nil reports: a VALID-JSON file like {"reports":{"x":null}} decodes
	// to a nil *Report, which Save's deep-copy (cp := *v) would dereference and
	// panic on -- and the KeepAlive daemon loads this file at startup, so that
	// panic crash-loops it. Quarantine can't catch this (the JSON parses fine);
	// dropping the nil entries on load does. (Mirror of agents.LoadStoreAt
	// filtering nil runs.)
	for name, r := range f.Reports {
		if r != nil {
			s.data[name] = r
		}
	}
	s.loadedSchema = f.SchemaVersion
	return s, nil
}

// Get returns the most recent Report for a project, or nil if none.
func (s *CheckStore) Get(name string) *Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data[name]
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

	if s.loadedSchema > checkStoreSchemaVersion {
		return fmt.Errorf("check_state.json written by a newer polaris (v%d > v%d); refusing to rewrite (run `polaris update`)",
			s.loadedSchema, checkStoreSchemaVersion)
	}

	// Deep-copy under the read lock: json.Marshal must not traverse
	// the live map / shared *Report pointers (incl. the Results
	// slice) that a concurrent Set / a GetAll caller can mutate.
	// (Confirmed race before this: TestCheckStoreConcurrentSaves
	// under -race.)
	s.mu.RLock()
	reports := make(map[string]*Report, len(s.data))
	for k, v := range s.data {
		if v == nil {
			continue // defense in depth: never dereference a nil report
		}
		cp := *v
		cp.Results = append([]Result(nil), v.Results...)
		reports[k] = &cp
	}
	s.mu.RUnlock()
	f := checkStoreFile{
		SchemaVersion: checkStoreSchemaVersion,
		Reports:       reports,
	}

	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal check store: %w", err)
	}
	return store.WriteAtomic(s.path, data, 0o644)
}
