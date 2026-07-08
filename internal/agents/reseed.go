package agents

// Compaction-boundary re-seeding in the chat proxy (roadmap phase 31, P1).
//
// When claude compacts a long conversation, its generic summary can drop
// load-bearing facts (decisions, constraints, the active task, file anchors).
// The proxy sees the compaction on the stream (compact_boundary); this carries a
// distilled facts ledger from that detector (pumpOutput, one goroutine) to the
// turn injector (classifyInput, another) and prepends it to the NEXT user turn,
// so the model regains what the summary blurred. Best-effort + zero cloud quota:
// distillation runs on a FREE on-device/local model or is silently skipped.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/example-org/private-repo/internal/reseed"
	"github.com/example-org/private-repo/internal/sources/claude"
)

// reseedHolder is the thread-safe hand-off between the compaction detector and
// the turn injector.
type reseedHolder struct {
	mu     sync.Mutex
	ledger string
}

func (h *reseedHolder) set(l string) { h.mu.Lock(); h.ledger = l; h.mu.Unlock() }

// take returns the pending seed block (formatted for prepend) and clears it, so
// a recovered ledger is injected into exactly ONE turn.
func (h *reseedHolder) take() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ledger == "" {
		return ""
	}
	seed := reseed.FormatSeed(h.ledger)
	h.ledger = ""
	return seed
}

// distillAsync runs on a compaction: read the dropped window from the session
// transcript (retrying briefly, since the on-disk boundary record can lag the
// stream event), distill it with a FREE model, stash the ledger for the next
// turn, and emit a marker. Any failure (no free model, no session id yet,
// nothing durable) silently skips -- the compaction's own summary stands alone.
func (h *reseedHolder) distillAsync(workingDir, sessionID string, emit func(ChatEvent)) {
	if workingDir == "" || sessionID == "" {
		return
	}
	for attempt := 0; attempt < 6; attempt++ {
		if path, ok := claude.SessionPath(workingDir, sessionID); ok {
			dropped, comp, err := claude.DroppedTurns(path)
			if err == nil && comp != nil && len(dropped) > 0 {
				if ledger, ok := reseed.Ledger(dropped); ok {
					// Persist + accumulate (P2): merge into the session's durable
					// ledger so facts don't decay across repeated compactions, and
					// seed the next turn with the whole (bounded) accumulated set,
					// not just this delta. Fall back to the fresh delta if the
					// persist fails.
					accumulated, aerr := reseed.Append(sessionID, ledger)
					if aerr != nil || strings.TrimSpace(accumulated) == "" {
						accumulated = ledger
					}
					h.set(accumulated)
					emit(ChatEvent{Event: "message", Role: "system",
						Ts:   time.Now().UTC().Format(time.RFC3339),
						Text: fmt.Sprintf("Recovered %d fact(s) the compaction dropped -- they'll seed your next message (on-device, no quota).", countBullets(ledger))})
				}
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func countBullets(ledger string) int {
	n := 0
	for _, ln := range strings.Split(ledger, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "- ") {
			n++
		}
	}
	if n == 0 {
		n = 1
	}
	return n
}

// isCompactBoundary reports whether a raw stream line is the compaction marker
// (type=="system", subtype=="compact_boundary"). Mirrors mapClaudeEvent's head
// parse; kept here so pumpOutput can trigger the re-seed without re-mapping.
func isCompactBoundary(raw []byte) bool {
	var head struct {
		Type    string `json:"type"`
		Subtype string `json:"subtype"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return false
	}
	return head.Type == "system" && head.Subtype == "compact_boundary"
}
