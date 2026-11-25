package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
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
	// CheckAcked is project name -> check name -> CheckAckEntry: PER-CHECK
	// acknowledgements (`commandem ack <pattern> --check <name>`), distinct
	// from the whole-project Acked above (unchanged). Additive field added
	// 2026-10 (omitempty keeps state.json unchanged for anyone not using
	// it); older binaries ignore the key per the contract-resilience
	// doctrine (state-file evolution is additive-only).
	CheckAcked map[string]map[string]CheckAckEntry `json:"check_acked,omitempty"`
	// StepSnoozed is owner-step id (project:mission:task) -> SnoozeEntry:
	// per-step snoozes for "Your steps" (`commandem owner-steps --snooze`).
	// Additive and omitempty; a separate map so project-name iterations over
	// Snoozed never see a step key.
	StepSnoozed map[string]SnoozeEntry `json:"step_snoozed,omitempty"`
}

type AckEntry struct {
	TS   time.Time `json:"ts"`
	Hash string    `json:"hash"`
}

// CheckAckEntry is one per-check acknowledge: Hash is the sha256 hex of the
// failing check's message AT ACK TIME (hashCheckMsg), so a NEW failure
// message on the SAME check (name unchanged, ok still false) auto-
// invalidates the ack and resurfaces -- the gap whole-project AckEntry
// can't close, since rules.Hash folds only check name:ok, never the
// message. Expiry is optional (`--for`); nil means the ack holds until the
// message changes, mirroring whole-project ack's "holds until state
// changes" model rather than snooze's always-expiring one.
type CheckAckEntry struct {
	TS     time.Time  `json:"ts"`
	Hash   string     `json:"hash"`
	Expiry *time.Time `json:"expiry,omitempty"`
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
		CheckAcked:          map[string]map[string]CheckAckEntry{},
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
	if s.CheckAcked == nil {
		s.CheckAcked = map[string]map[string]CheckAckEntry{}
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
// shells running `commandem ack`/`snooze`) can't lose each other's write.
// fn returns errStateNoChange to skip the save (a no-op). The state
// passed to fn is freshly loaded under the lock.
func mutateState(fn func(*State) error) error {
	return store.WithLock(statePath(), func() error {
		s, err := loadState()
		if err != nil {
			return err
		}
		if s.SchemaVersion > stateSchemaVersion {
			return fmt.Errorf("state.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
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

// ----- per-check ack --------------------------------------------------

// hashCheckMsg is the sha256 hex of a check's failure message -- the value
// a CheckAckEntry.Hash records at ack time, compared by equality against
// the CURRENT message on every bucketing pass. A changed message (a NEW
// failure on the same check, same name, still ok=false) produces a
// different hash and the check resurfaces; an unchanged message keeps
// hashing identically across reruns, so the ack holds.
func hashCheckMsg(msg string) string {
	sum := sha256.Sum256([]byte(msg))
	return hex.EncodeToString(sum[:])
}

// applyCheckAcks returns a project.Project value with each of p's
// CURRENTLY FAILING checks that are covered by a VALID per-check ack (same
// check name in s.CheckAcked[p.Name], its stored Hash matching
// hashCheckMsg(the check's CURRENT Msg), and -- if an expiry was set --
// that expiry not yet passed) stamped project.CheckResult.Acknowledged.
// p.AcknowledgedCount/AcknowledgedChecks are set from the same pass, so a
// consumer of the returned value (status --json, the stream snapshot) can
// see WHAT was dismissed without re-deriving it. rules.Bucket/Suggest/
// Urgency read CheckResults directly (like every other augmentation
// source) and already skip an Acknowledged failure while a DIFFERENT,
// unacknowledged one still raises attention -- see internal/rules'
// failingChecks. p.CheckResults is never mutated in place: a fresh slice
// is allocated only when something is actually acknowledged, so passing
// the SAME p to rules.Hash elsewhere (whole-project ack, unaffected by
// this feature) still sees the raw, unadjusted check state. Idempotent
// (safe to call more than once on the same project) and a no-op when s has
// no per-check acks for p.Name or p has no CheckResults to filter.
func applyCheckAcks(p project.Project, s *State, now time.Time) project.Project {
	if s == nil || len(p.CheckResults) == 0 {
		return p
	}
	byCheck := s.CheckAcked[p.Name]
	if len(byCheck) == 0 {
		return p
	}
	var acked []string
	results := p.CheckResults
	copied := false
	for i, c := range results {
		if c.OK {
			continue
		}
		entry, ok := byCheck[c.Name]
		if !ok {
			continue
		}
		if entry.Expiry != nil && !now.Before(*entry.Expiry) {
			continue // expired: resurfaces
		}
		if entry.Hash != hashCheckMsg(c.Msg) {
			continue // message changed since the ack: resurfaces
		}
		if !copied {
			results = append([]project.CheckResult(nil), p.CheckResults...)
			copied = true
		}
		results[i].Acknowledged = true
		acked = append(acked, c.Name)
	}
	if !copied {
		return p
	}
	sort.Strings(acked)
	p.CheckResults = results
	p.AcknowledgedChecks = acked
	p.AcknowledgedCount = len(acked)
	return p
}
