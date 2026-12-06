package reseed

// Per-session boundary delivery state. A RECOVERED CONTEXT block belongs to one
// compaction boundary and rides at most one turn: the compaction audit
// (2026-12-06) found 109 of 131 injections were repeats, because a resumed
// process start re-injected the stored ledger every time. The state file records
// which boundary was noted (a counter bumped per compaction) and which was
// delivered, so a start only primes a boundary nobody has received yet.

import (
	"encoding/json"
	"os"
	"sync"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type boundaryState struct {
	Boundary  int `json:"boundary"`
	Delivered int `json:"delivered"`
}

var boundaryMu sync.Mutex

func boundaryPath(session string) string {
	if session == "" {
		return ""
	}
	return support.Path("reseed", session+".boundary.json")
}

func loadBoundary(p string) boundaryState {
	var st boundaryState
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveBoundary(p string, st boundaryState) {
	if b, err := json.Marshal(st); err == nil {
		_ = store.WriteAtomic(p, append(b, '\n'), 0o644)
	}
}

// NoteBoundary records a new compaction boundary for the session and returns
// its number (0 when the support directory or id is unresolved).
func NoteBoundary(session string) int {
	p := boundaryPath(session)
	if p == "" {
		return 0
	}
	boundaryMu.Lock()
	defer boundaryMu.Unlock()
	st := loadBoundary(p)
	st.Boundary++
	saveBoundary(p, st)
	return st.Boundary
}

// PendingBoundary reports the newest boundary and whether it is still
// undelivered. A session with no recorded boundary is never pending.
func PendingBoundary(session string) (int, bool) {
	p := boundaryPath(session)
	if p == "" {
		return 0, false
	}
	boundaryMu.Lock()
	defer boundaryMu.Unlock()
	st := loadBoundary(p)
	return st.Boundary, st.Boundary > st.Delivered
}

// MarkDelivered records that boundary n rode a turn. It never moves backward.
func MarkDelivered(session string, n int) {
	p := boundaryPath(session)
	if p == "" || n <= 0 {
		return
	}
	boundaryMu.Lock()
	defer boundaryMu.Unlock()
	st := loadBoundary(p)
	if n > st.Delivered {
		st.Delivered = n
		saveBoundary(p, st)
	}
}
