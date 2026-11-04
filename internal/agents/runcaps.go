package agents

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
)

// run_caps.json is a sidecar for the per-run cost cap (max_budget_usd,
// spent_usd, unreported_turns). Why it exists: every writer of agents.json
// reloads it into typed structs and saves the whole file, so a commandem
// process started BEFORE a field existed (the Nov 3 chat proxies, still alive
// after the cap shipped) rewrites every run without it. Reproduced
// 2026-11-04: an old build's chat-turn write (SetChatWaitingInput) stripped
// max_budget_usd from a queued run, which would then execute under the $5
// backstop instead of its $1 cap. The sidecar is a file no older binary knows,
// so nothing rewrites it. Stores restore a stripped cap from it on every load
// and reload, and every committed write refreshes it. A cap that cannot be
// recorded fails the write (the run is not accepted uncapped); a sidecar that
// cannot be read is reported by CapsError so execution can refuse.
const runCapsFile = "run_caps.json"

type runCap struct {
	MaxBudgetUSD    float64 `json:"max_budget_usd"`
	SpentUSD        float64 `json:"spent_usd,omitempty"`
	UnreportedTurns int     `json:"unreported_turns,omitempty"`
}

type runCapsDoc struct {
	SchemaVersion int                `json:"schema_version"`
	Caps          map[string]*runCap `json:"caps"`
}

func (s *Store) capsPath() string {
	if s.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.path), runCapsFile)
}

// readCaps returns the sidecar's caps. A missing file is an empty set; a file
// that cannot be parsed is quarantined and reported as an error.
func (s *Store) readCaps() (map[string]*runCap, error) {
	p := s.capsPath()
	if p == "" {
		return map[string]*runCap{}, nil
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]*runCap{}, nil
		}
		return nil, fmt.Errorf("read run caps: %w", err)
	}
	var d runCapsDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		if dst, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Warnf("agents: corrupt %s quarantined to %s", p, dst)
		}
		return nil, fmt.Errorf("run caps file unreadable (quarantined): %w", err)
	}
	if d.Caps == nil {
		d.Caps = map[string]*runCap{}
	}
	return d.Caps, nil
}

// restoreCaps re-applies the sidecar to runs whose cap fields were stripped.
// Called with s.mu held for write (or before the store is shared).
func (s *Store) restoreCaps() {
	caps, err := s.readCaps()
	s.capsErr = err
	if err != nil {
		return
	}
	for id, r := range s.runs {
		c := caps[id]
		if c == nil || r.MaxBudgetUSD > 0 {
			continue
		}
		r.MaxBudgetUSD = c.MaxBudgetUSD
		if c.SpentUSD > r.SpentUSD {
			r.SpentUSD = c.SpentUSD
		}
		if c.UnreportedTurns > r.UnreportedTurns {
			r.UnreportedTurns = c.UnreportedTurns
		}
	}
}

// writeCaps refreshes the sidecar from the in-memory runs. Entries for runs no
// longer in the store are dropped. Called inside mutate's file lock.
func (s *Store) writeCaps() error {
	p := s.capsPath()
	if p == "" {
		return nil
	}
	caps, err := s.readCaps()
	if err != nil {
		caps = map[string]*runCap{}
	}
	s.mu.RLock()
	next := map[string]*runCap{}
	for id, r := range s.runs {
		switch {
		case r.MaxBudgetUSD > 0:
			next[id] = &runCap{MaxBudgetUSD: r.MaxBudgetUSD, SpentUSD: r.SpentUSD, UnreportedTurns: r.UnreportedTurns}
		case caps[id] != nil:
			next[id] = caps[id]
		}
	}
	s.mu.RUnlock()
	if len(next) == 0 && len(caps) == 0 {
		return nil
	}
	b, err := json.Marshal(runCapsDoc{SchemaVersion: 1, Caps: next})
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(p, b, 0o600); err != nil {
		return fmt.Errorf("record run cap (refusing to accept a run whose cap cannot be recorded): %w", err)
	}
	s.capsErr = nil
	return nil
}

// CapsError is non-nil when the run-caps sidecar could not be read, so a run's
// cap cannot be verified. Execution paths refuse rather than fall back to the
// $5 per-invocation backstop.
func (s *Store) CapsError() error { return s.capsErr }
