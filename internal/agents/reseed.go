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
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// reseedHolder is the thread-safe hand-off between the compaction detector and
// the turn injector. It carries the fully-composed RECOVERED CONTEXT block
// (facts + code + lessons), ready to prepend.
type reseedHolder struct {
	mu       sync.Mutex
	seed     string
	disabled bool
	// suppressRecovered: the Admiral and coordinator lanes never receive a
	// RECOVERED CONTEXT block (audit 2026-12-06: zero of 56 decisions added).
	suppressRecovered bool
	// pendingSession/pendingBoundary name the compaction boundary the held
	// recovered block belongs to; consuming the seed marks it delivered.
	pendingSession  string
	pendingBoundary int
}

// LaneSuppressesRecoveredContext reports the lane roles that never receive the
// RECOVERED CONTEXT block.
func LaneSuppressesRecoveredContext(role contract.OperationalLaneRole) bool {
	return role == contract.LaneRoleAdmiral || role == contract.LaneRoleCoordinator
}

// setBoundary holds a recovered block for one boundary; it is delivered once.
func (h *reseedHolder) setBoundary(seed, session string, boundary int) {
	if h == nil || h.disabled || h.suppressRecovered {
		return
	}
	h.mu.Lock()
	h.seed = seed
	h.pendingSession, h.pendingBoundary = session, boundary
	h.mu.Unlock()
}

// prependSeed and appendSeed add carried context around any held recovered
// block without consuming it, so the block keeps its boundary.
func (h *reseedHolder) prependSeed(s string) {
	if h == nil || h.disabled {
		return
	}
	h.mu.Lock()
	h.seed = s + h.seed
	h.mu.Unlock()
}

func (h *reseedHolder) appendSeed(s string) {
	if h == nil || h.disabled {
		return
	}
	h.mu.Lock()
	h.seed += s
	h.mu.Unlock()
}

// consumedLocked records, under h.mu, that the held seed rode a turn.
func (h *reseedHolder) consumedLocked() {
	if h.pendingBoundary > 0 {
		reseed.MarkDelivered(h.pendingSession, h.pendingBoundary)
	}
	h.pendingSession, h.pendingBoundary = "", 0
}

func (h *reseedHolder) set(s string) {
	if h == nil || h.disabled {
		return
	}
	h.mu.Lock()
	h.seed = s
	h.mu.Unlock()
}

// take returns the pending seed block and clears it, so a recovered context is
// injected into exactly ONE turn.
func (h *reseedHolder) take() string {
	if h == nil || h.disabled {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.seed
	h.seed = ""
	if s != "" {
		h.consumedLocked()
	}
	return s
}

// takeAfterCheck gates the exact context that will be consumed. A refusal
// leaves it pending; a concurrent compaction cannot replace it between the
// check and consumption. check must not call back into this holder.
// A nil or disabled holder still checks the user's turn without a seed.
func (h *reseedHolder) takeAfterCheck(check func(string) error) (string, error) {
	if h == nil || h.disabled {
		return "", check("")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := check(h.seed); err != nil {
		return "", err
	}
	seed := h.seed
	h.seed = ""
	if seed != "" {
		h.consumedLocked()
	}
	return seed, nil
}

// primeFromResume seeds the holder from a RESUMED session's persisted ledger
// (roadmap phase 31 P4): a session that compacted in a prior run has accumulated
// facts its summary dropped, and resuming restores only the summary -- so
// re-inject the ledger on the first turn after resume. No-op when the session
// has no ledger (never compacted). Facts-only (no coderag/memory latency at
// session start); the live path adds code + lessons on the next compaction.
func (h *reseedHolder) primeFromResume(sessionID string, emit func(ChatEvent)) {
	if h == nil || h.disabled || h.suppressRecovered {
		return
	}
	if sessionID == "" {
		return
	}
	// At most once per compaction boundary: a start whose boundary already
	// rode a turn injects nothing (audit: 109 of 131 injections were repeats).
	boundary, pending := reseed.PendingBoundary(sessionID)
	if !pending {
		return
	}
	led, _ := reseed.Load(sessionID)
	if strings.TrimSpace(led) == "" {
		return
	}
	h.setBoundary(reseed.Compose(led, "", ""), sessionID, boundary)
	if emit != nil {
		emit(ChatEvent{Event: "message", Role: "system",
			Ts:   time.Now().UTC().Format(time.RFC3339),
			Text: fmt.Sprintf("Restored %d fact(s) from this session's re-seed ledger (resumed after an earlier compaction).", countBullets(led))})
	}
}

// codeContextTimeout bounds the coderag search (first index of a big repo can be
// slow); on timeout the seed simply carries no code block that round.
const codeContextTimeout = 25 * time.Second

// distillAsync runs on a compaction: read the dropped window from the session
// transcript (retrying briefly, since the on-disk boundary record can lag the
// stream event), distill it with a FREE model, AUGMENT it with the most relevant
// code regions (coderag) + cross-project lessons (memory) -- because a
// compaction drops code understanding too -- compose the seed for the next turn,
// and emit a marker. Any failure (no free model, no session id yet, nothing
// durable) silently skips -- the compaction's own summary stands alone.
func (h *reseedHolder) distillAsync(workingDir, project, sessionID string, emit func(ChatEvent)) {
	if h == nil || h.disabled || h.suppressRecovered {
		return
	}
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
					// P3: augment with relevant code + cross-project lessons,
					// keyed on the recovered ledger. Both best-effort ("" when
					// unavailable). coderag is bounded by a timeout (first index
					// of a large repo can be slow).
					cctx, cancel := context.WithTimeout(context.Background(), codeContextTimeout)
					code := reseed.CodeContext(cctx, workingDir, project, accumulated, 3)
					cancel()
					lessons := reseed.Lessons(accumulated, 3)

					h.setBoundary(reseed.Compose(accumulated, code, lessons), sessionID, reseed.NoteBoundary(sessionID))
					emit(ChatEvent{Event: "message", Role: "system",
						Ts:   time.Now().UTC().Format(time.RFC3339),
						Text: reseedMarker(countBullets(ledger), code != "", lessons != "")})
				}
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// reseedMarker builds the one-line system note shown when a re-seed lands.
func reseedMarker(facts int, hasCode, hasLessons bool) string {
	extra := ""
	switch {
	case hasCode && hasLessons:
		extra = " (+ relevant code + cross-project lessons)"
	case hasCode:
		extra = " (+ relevant code)"
	case hasLessons:
		extra = " (+ cross-project lessons)"
	}
	return fmt.Sprintf("Recovered %d fact(s)%s the compaction dropped -- seeding your next message (on-device, no quota).", facts, extra)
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

// LaneRoleFromEnv names the lane's operational role from the variables the app
// exports to its chat process: an explicit COMMANDEM_CHAT_LANE_ROLE wins; else
// the Admiral tab's carry-over marker means admiral, and a tab whose Role is
// orchestrator means coordinator. Anything else is "" (an ordinary lane).
func LaneRoleFromEnv(getenv func(string) string) contract.OperationalLaneRole {
	if v := contract.OperationalLaneRole(strings.ToLower(strings.TrimSpace(getenv("COMMANDEM_CHAT_LANE_ROLE")))); v != "" {
		for _, r := range contract.OperationalLaneRoles() {
			if r == v {
				return v
			}
		}
	}
	if getenv("COMMANDEM_CHAT_CARRY_OVER_SESSION") == "1" {
		return contract.LaneRoleAdmiral
	}
	if strings.EqualFold(strings.TrimSpace(getenv("COMMANDEM_CHAT_ROLE")), "orchestrator") {
		return contract.LaneRoleCoordinator
	}
	return ""
}
