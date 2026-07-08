package reseed

// The unattended analog of the chat proxy's re-seed (roadmap phase 31 P4): a
// turn-by-turn agent loop (autopilot/runner) has no live stream to watch, so it
// detects an auto-compaction BETWEEN turns by reading the session transcript and
// seeds the next turn with what the compaction dropped.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/example-org/private-repo/internal/sources/claude"
)

// HeadlessSeeder tracks the last compaction it handled so a given compaction
// seeds exactly ONE continuation turn, not every turn after it.
type HeadlessSeeder struct {
	workingDir, project string
	mu                  sync.Mutex
	lastTS              time.Time
}

// NewHeadlessSeeder returns a seeder for one unattended run.
func NewHeadlessSeeder(workingDir, project string) *HeadlessSeeder {
	return &HeadlessSeeder{workingDir: workingDir, project: project}
}

// SeedForNextTurn returns a recovered-context block to prepend to the next turn
// IF the session compacted since the last call, else "". On a NEW compaction it
// distills the dropped window, persists it to the session ledger, and composes
// facts + code + lessons. Best-effort: any failure yields "".
func (s *HeadlessSeeder) SeedForNextTurn(ctx context.Context, sessionID string) string {
	if s == nil || sessionID == "" || s.workingDir == "" {
		return ""
	}
	path, ok := claude.SessionPath(s.workingDir, sessionID)
	if !ok {
		return ""
	}
	dropped, comp, err := claude.DroppedTurns(path)
	if err != nil || comp == nil || len(dropped) == 0 {
		return ""
	}
	s.mu.Lock()
	isNew := comp.TS.After(s.lastTS)
	if isNew {
		s.lastTS = comp.TS
	}
	s.mu.Unlock()
	if !isNew {
		return "" // already handled this compaction
	}

	ledger, ok := Ledger(dropped)
	if !ok {
		return ""
	}
	accumulated, aerr := Append(sessionID, ledger)
	if aerr != nil || strings.TrimSpace(accumulated) == "" {
		accumulated = ledger
	}
	code := CodeContext(ctx, s.workingDir, s.project, accumulated, 3)
	lessons := Lessons(accumulated, 3)
	return Compose(accumulated, code, lessons)
}
