package links

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// CurrentSchemaVersion is the links.json schema this binary writes. A file
// stamped higher was written by a newer commandem; MutateState refuses to
// rewrite it so a downgrade can't strip its fields (same ceiling as
// monitor.json / state.json).
const CurrentSchemaVersion = 1

// maxHistory caps the per-project rolling history.
const maxHistory = 50

// State is the persisted link-check state (links.json).
type State struct {
	SchemaVersion int                     `json:"schema_version"`
	Projects      map[string]ProjectState `json:"projects"`
}

// ProjectState is the latest link-check result + history for one project.
type ProjectState struct {
	// HasResult distinguishes an observed hook verdict from an error before
	// any measurement; a zero-line failed hook is still a known failure.
	HasResult   bool           `json:"has_result,omitempty"`
	OK          bool           `json:"ok"`
	BrokenCount int            `json:"broken_count"`
	LastChecked time.Time      `json:"last_checked"`
	LastOutput  string         `json:"last_output,omitempty"`
	Errored     bool           `json:"errored,omitempty"` // the hook couldn't run
	History     []HistoryEntry `json:"history"`
}

// HistoryEntry records one run in the rolling buffer.
type HistoryEntry struct {
	OK          bool      `json:"ok"`
	BrokenCount int       `json:"broken_count"`
	CheckedAt   time.Time `json:"checked_at"`
}

func statePath() string { return support.Path("links.json") }

func emptyState() State {
	return State{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{}}
}

// LoadState reads links.json. A missing/unreadable file yields an empty
// state; a CORRUPT file is quarantined (not silently returned empty) so
// the next MutateState save can't overwrite real history.
func LoadState() State {
	p := statePath()
	if p == "" {
		return emptyState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyState()
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("links: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("links: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyState()
	}
	if s.Projects == nil {
		s.Projects = map[string]ProjectState{}
	}
	return s
}

// SaveState persists the state atomically.
func SaveState(s State) error {
	p := statePath()
	if p == "" {
		return nil
	}
	s.SchemaVersion = CurrentSchemaVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// MutateState runs load -> update -> save under a cross-process lock so the
// scheduled routine and an ad-hoc `commandem links` can't clobber each other.
// Refuses to rewrite a newer-schema file.
func MutateState(update func(*State)) error {
	return store.WithLock(statePath(), func() error {
		s := LoadState()
		if s.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("links.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				s.SchemaVersion, CurrentSchemaVersion)
		}
		update(&s)
		return SaveState(s)
	})
}

// UpdateState merges a batch of results into the state and returns the
// projects that NEWLY broke this run (were OK or unseen, now broken) so the
// caller notifies only on new breakage, not every scheduled run.
func UpdateState(s *State, results []Result) (newlyBroken []string) {
	for _, r := range results {
		prev, seen := s.Projects[r.Project]
		// A run that couldn't execute (Error) leaves the prior verdict in
		// place but records that it errored -- don't flip a passing project
		// to "broken" because of an infra hiccup.
		broke := !r.OK && r.Error == ""
		if broke && (!seen || prev.OK) {
			newlyBroken = append(newlyBroken, r.Project)
		}
		ps := prev
		ps.LastChecked = r.CheckedAt
		ps.LastOutput = r.Output
		ps.Errored = r.Error != ""
		if r.Error == "" {
			ps.HasResult = true
			ps.OK = r.OK
			ps.BrokenCount = r.BrokenCount
		}
		ps.History = append(ps.History, HistoryEntry{OK: r.OK, BrokenCount: r.BrokenCount, CheckedAt: r.CheckedAt})
		if len(ps.History) > maxHistory {
			ps.History = ps.History[len(ps.History)-maxHistory:]
		}
		s.Projects[r.Project] = ps
	}
	return newlyBroken
}
