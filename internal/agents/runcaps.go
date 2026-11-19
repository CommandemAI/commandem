package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
)

// run_caps.json is a sidecar for the per-run cost cap (max_budget_usd,
// spent_usd, unreported_turns). Why it exists: every writer of agents.json
// reloads it into typed structs and saves the whole file, so a commandem
// process started BEFORE a field existed (the Nov 3 chat proxies, still alive
// after the cap shipped) rewrites every run without it. Reproduced
// 2026-11-04: an old build's chat-turn write stripped max_budget_usd from a
// queued run, which would then execute under the $5 backstop instead of its $1
// cap. The sidecar is a file no older binary knows, so nothing rewrites it.
//
// Fail-closed rules (CapsError is the single answer; execution refuses on it):
//   - a sidecar that cannot be parsed, or is from a newer schema, is left in
//     place untouched (never renamed or rewritten) so the error is durable and
//     the data is not lost; writes to agents.json still proceed (kill must
//     work) but never touch the sidecar;
//   - a sidecar that is missing while some run carries a cap is an error (the
//     file is always written before agents.json, so that state means it was
//     deleted);
//   - only RepairRunCaps clears these states.
//
// Remaining limit, stated plainly: if the sidecar is deleted while NO run in
// agents.json still carries a cap, the loss is undetectable and those runs
// read as uncapped; the same holds for a run enqueued capped whose record was
// stripped before this code ever ran. The file is not in backup or sync-state.
const (
	runCapsFile          = "run_caps.json"
	runCapsSchemaVersion = 1
)

type runCap struct {
	MaxBudgetUSD    float64 `json:"max_budget_usd"`
	SpentUSD        float64 `json:"spent_usd,omitempty"`
	UnreportedTurns int     `json:"unreported_turns,omitempty"`
	// Project and EnqueuedAt bind the entry to the run it was written for, so
	// a stale entry can never cap a different record.
	Project    string `json:"project,omitempty"`
	EnqueuedAt string `json:"enqueued_at,omitempty"`
}

type runCapsDoc struct {
	SchemaVersion int `json:"schema_version"`
	// EverCapped is the sentinel: once any cap has been recorded the file
	// exists for good, even with no current caps.
	EverCapped bool               `json:"ever_capped"`
	Caps       map[string]*runCap `json:"caps"`
}

func (s *Store) capsPath() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), runCapsFile)
}

func capEntryFor(r *AgentRun) *runCap {
	return &runCap{MaxBudgetUSD: r.MaxBudgetUSD, SpentUSD: r.SpentUSD, UnreportedTurns: r.UnreportedTurns,
		Project: r.Project, EnqueuedAt: r.EnqueuedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")}
}

func (c *runCap) matches(r *AgentRun) bool {
	return c.Project == r.Project && c.EnqueuedAt == r.EnqueuedAt.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

// readCaps reads the sidecar. missing reports an absent file (not an error).
// An unparseable or newer-schema file is an error and is left untouched.
func (s *Store) readCaps() (doc runCapsDoc, missing bool, err error) {
	doc.Caps = map[string]*runCap{}
	p := s.capsPath()
	if p == "" {
		return doc, true, nil
	}
	raw, rerr := os.ReadFile(p)
	if rerr != nil {
		if errors.Is(rerr, os.ErrNotExist) {
			return doc, true, nil
		}
		return doc, false, fmt.Errorf("read run caps: %w", rerr)
	}
	if jerr := json.Unmarshal(raw, &doc); jerr != nil {
		return runCapsDoc{Caps: map[string]*runCap{}}, false, fmt.Errorf("run_caps.json is unreadable (left in place): %w", jerr)
	}
	if doc.SchemaVersion > runCapsSchemaVersion {
		return runCapsDoc{Caps: map[string]*runCap{}}, false, fmt.Errorf("run_caps.json was written by a newer commandem (v%d > v%d); refusing to use or rewrite it", doc.SchemaVersion, runCapsSchemaVersion)
	}
	if doc.Caps == nil {
		doc.Caps = map[string]*runCap{}
	}
	return doc, false, nil
}

// anyRunCapped: only runs that can still execute count; a finished capped run
// in history must not make a missing sidecar an error.
func (s *Store) anyRunCapped() bool {
	for _, r := range s.runs {
		if r.MaxBudgetUSD > 0 && !isTerminalPhase(r.Phase) {
			return true
		}
	}
	return false
}

// restoreCaps re-applies the sidecar to runs whose cap fields were stripped
// and sets capsErr. Spend only ever grows (max both ways). Called with s.mu
// held for write (or before the store is shared).
func (s *Store) restoreCaps() {
	doc, missing, err := s.readCaps()
	s.capsErr = err
	if err != nil {
		return
	}
	if missing && s.anyRunCapped() {
		s.capsErr = errors.New("run_caps.json is missing although a run carries a cap (deleted?)")
		return
	}
	for id, r := range s.runs {
		c := doc.Caps[id]
		if c == nil || !c.matches(r) {
			continue
		}
		if r.MaxBudgetUSD <= 0 {
			r.MaxBudgetUSD = c.MaxBudgetUSD
		}
		if c.SpentUSD > r.SpentUSD {
			r.SpentUSD = c.SpentUSD
		}
		if c.UnreportedTurns > r.UnreportedTurns {
			r.UnreportedTurns = c.UnreportedTurns
		}
	}
}

// writeCaps refreshes the sidecar from the in-memory runs. It never touches a
// sidecar that is in an error state. Called inside mutate's file lock.
func (s *Store) writeCaps() error {
	p := s.capsPath()
	if p == "" || s.capsErr != nil {
		return nil
	}
	doc, _, err := s.readCaps()
	if err != nil {
		s.capsErr = err
		return nil
	}
	s.mu.RLock()
	next := map[string]*runCap{}
	// Missing run records are not evidence that their independent budget
	// guard may be discarded: agents.json can self-heal empty after corruption.
	// Keep orphan bindings so recovery of the same run restores its cap/spend.
	for id, entry := range doc.Caps {
		next[id] = entry
	}
	for id, r := range s.runs {
		old := doc.Caps[id]
		if old != nil && !old.matches(r) {
			old = nil // entry belongs to a different record
			delete(next, id)
		}
		switch {
		case r.MaxBudgetUSD > 0:
			e := capEntryFor(r)
			if old != nil {
				if old.SpentUSD > e.SpentUSD {
					e.SpentUSD = old.SpentUSD
				}
				if old.UnreportedTurns > e.UnreportedTurns {
					e.UnreportedTurns = old.UnreportedTurns
				}
			}
			next[id] = e
		case old != nil:
			next[id] = old // stripped record: keep its cap for restore
		}
	}
	s.mu.RUnlock()
	ever := doc.EverCapped || len(next) > 0
	if !ever {
		return nil
	}
	b, err := json.Marshal(runCapsDoc{SchemaVersion: runCapsSchemaVersion, EverCapped: true, Caps: next})
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(p, b, 0o600); err != nil {
		return fmt.Errorf("record run cap (refusing to accept a run whose cap cannot be recorded): %w", err)
	}
	return nil
}

// CapsError is non-nil when run caps cannot be verified (unreadable, newer
// schema, or deleted while a run carries a cap). Execution paths refuse rather
// than fall back to the $5 per-invocation backstop.
func (s *Store) CapsError() error { return s.capsErr }

// RepairRunCaps is the explicit way out of a CapsError. A readable sidecar
// stays in place so reload can restore independently recorded guards; an unusable
// sidecar is moved aside (run_caps.json.corrupt) and rebuilt from the caps the
// agents.json records still carry. Runs whose cap was stripped and not
// restorable are returned so the owner can re-enqueue them with their cap.
func (s *Store) RepairRunCaps() (uncapped []string, err error) {
	p := s.capsPath()
	if p == "" {
		return nil, errors.New("no support directory")
	}
	werr := withFileLock(s.path, func() {
		_, _, readErr := s.readCaps()
		if _, serr := os.Stat(p); readErr != nil && serr == nil {
			if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
				err = qerr
				return
			}
		}
		s.mu.Lock()
		s.capsErr = nil
		s.mu.Unlock()
		if err = s.reloadFromDisk(); err != nil {
			return
		}
		s.capsErr = nil
		err = s.writeCaps()
	})
	if werr != nil && err == nil {
		err = werr
	}
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for id, r := range s.runs {
		if r.MaxBudgetUSD <= 0 && (r.Phase == Queued || r.Phase == AwaitingApproval) {
			uncapped = append(uncapped, id)
		}
	}
	return uncapped, nil
}
