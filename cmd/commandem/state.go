package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/project"
	"github.com/example-org/private-repo/internal/rules"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// State is persisted in ~/Library/Application Support/commandem/state.json.
// Acked entries suppress a project from the attention bucket as long
// as its attention-relevant state is unchanged (hash match). Snoozed
// entries suppress until a timestamp passes. AttentionTimestamps track
// when each project first entered the attention bucket (for decay).
type State struct {
	SchemaVersion       int                       `json:"schema_version"`
	Acked               map[string]AckEntry       `json:"acked"`
	Snoozed             map[string]SnoozeEntry    `json:"snoozed"`
	AttentionTimestamps map[string]AttentionEntry `json:"attention_timestamps,omitempty"`
}

type AckEntry struct {
	TS   time.Time `json:"ts"`
	Hash string    `json:"hash"`
}

type SnoozeEntry struct {
	Until  time.Time `json:"until"`
	Reason string    `json:"reason,omitempty"`
}

// AttentionEntry records when a project entered the attention bucket
// and the hash of its attention-relevant state at that time.
type AttentionEntry struct {
	EnteredAt time.Time `json:"entered_at"`
	Hash      string    `json:"hash"`
}

const stateSchemaVersion = 1

// ----- state (ack / snooze) -----------------------------------------

func stateDir() string { return support.Dir() }

func statePath() string {
	return filepath.Join(stateDir(), "state.json")
}

func loadState() (*State, error) {
	s := &State{
		SchemaVersion:       stateSchemaVersion,
		Acked:               map[string]AckEntry{},
		Snoozed:             map[string]SnoozeEntry{},
		AttentionTimestamps: map[string]AttentionEntry{},
	}
	data, err := os.ReadFile(statePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(data, s); err != nil {
		// Corrupt state.json: quarantine the bytes (so they survive for
		// recovery) and self-heal with an empty state rather than
		// failing every `status`/`ack`/`snooze` until a manual repair.
		// The corrupt file is preserved as state.json.corrupt, so this
		// is not a silent overwrite -- it matches monitor.json/links.json
		// and (now) check_state.json. A FUTURE-schema file parses fine
		// (unknown keys ignored) and is caught by the mutateState ceiling
		// instead, so only genuinely-corrupt files land here.
		s.SchemaVersion = stateSchemaVersion
		if dst, qerr := store.QuarantineCorrupt(statePath()); qerr == nil {
			log.Warnf("state: corrupt %s quarantined to %s; starting empty (parse: %v)", statePath(), dst, err)
		} else {
			log.Warnf("state: corrupt %s could not be quarantined (%v); starting empty (parse: %v)", statePath(), qerr, err)
		}
		return s, nil
	}
	if s.Acked == nil {
		s.Acked = map[string]AckEntry{}
	}
	if s.Snoozed == nil {
		s.Snoozed = map[string]SnoozeEntry{}
	}
	if s.AttentionTimestamps == nil {
		s.AttentionTimestamps = map[string]AttentionEntry{}
	}
	return s, nil
}

// errStateNoChange lets a mutateState callback signal "nothing to do"
// (e.g. clearing an ack that wasn't set) so the state file isn't
// rewritten and the caller can print a no-op message.
var errStateNoChange = errors.New("state: no change")

// mutateState performs a read-modify-write of the state file under a
// cross-process lock: load -> fn(state) -> saveState, all while holding
// the lock, so two processes mutating state.json concurrently (two
// shells running `polaris ack`/`snooze`) can't lose each other's write.
// fn returns errStateNoChange to skip the save (a no-op). The state
// passed to fn is freshly loaded under the lock.
func mutateState(fn func(*State) error) error {
	return store.WithLock(statePath(), func() error {
		s, err := loadState()
		if err != nil {
			return err
		}
		if s.SchemaVersion > stateSchemaVersion {
			return fmt.Errorf("state.json written by a newer polaris (v%d > v%d); refusing to rewrite (run `polaris update`)",
				s.SchemaVersion, stateSchemaVersion)
		}
		if err := fn(s); err != nil {
			if errors.Is(err, errStateNoChange) {
				return nil
			}
			return err
		}
		return saveState(s)
	})
}

func saveState(s *State) error {
	s.SchemaVersion = stateSchemaVersion
	if stateDir() == "" {
		if _, herr := os.UserHomeDir(); herr != nil {
			return fmt.Errorf("could not determine state directory: %w", herr)
		}
		return errors.New("could not determine state directory")
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal state: %w", err)
	}
	return store.WriteAtomic(statePath(), data, 0o644)
}

func isMuted(p project.Project, s *State, now time.Time) (muted bool, reason string) {
	if snz, ok := s.Snoozed[p.Name]; ok && now.Before(snz.Until) {
		return true, "snoozed"
	}
	if ack, ok := s.Acked[p.Name]; ok {
		if rules.Hash(p) == ack.Hash {
			return true, "acked"
		}
	}
	return false, ""
}
