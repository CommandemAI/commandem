package claude

// Compaction detection over a session's on-disk transcript -- the foundation of
// roadmap phase 31 (compaction-boundary re-seeding).
//
// The .jsonl transcript is append-only: when claude auto- or manually
// /compacts, the pre-compaction messages STAY on disk; compaction only appends
// a `type:"system" subtype:"compact_boundary"` record and a re-injected
// `isCompactSummary` message. That boundary record's
// compactMetadata.preservedMessages.uuids names EXACTLY which turns claude kept,
// so the DROPPED window (what a generic summary may have blurred and what
// re-seeding should distill back) is derivable precisely, not guessed. See the
// reference_claude_compaction_signals memory for the wire contract; re-verify
// the field names on a claude CLI upgrade.

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"time"
)

// Compaction describes the most recent compaction on a session transcript.
type Compaction struct {
	Trigger    string          `json:"trigger"` // "auto" | "manual"
	PreTokens  int             `json:"pre_tokens"`
	PostTokens int             `json:"post_tokens"`
	TS         time.Time       `json:"ts"`
	Preserved  map[string]bool `json:"-"` // message uuids claude kept across the boundary
}

// DroppedTurns finds the LAST compaction in a session file and returns the
// user/assistant turns from that compaction's window that claude did NOT
// preserve -- the content a generic summary may have dropped, which re-seeding
// distills back. The window is bounded to turns since the PREVIOUS compaction
// (so an earlier boundary's already-distilled drops aren't re-distilled).
// Returns (nil, nil, nil) when the session has never compacted. Oldest-first.
func DroppedTurns(path string) ([]Turn, *Compaction, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	var turns []Turn     // every real user/assistant turn, in order
	var uuids []string   // parallel to turns
	var last *Compaction // the most recent boundary
	lastIdx, prevIdx := -1, -1

	for sc.Scan() {
		var tl transcriptLine
		if json.Unmarshal(sc.Bytes(), &tl) != nil {
			continue
		}
		if tl.Type == "system" && tl.Subtype == "compact_boundary" && tl.CompactMetadata != nil {
			m := tl.CompactMetadata
			preserved := make(map[string]bool, len(m.PreservedMessages.UUIDs)+len(m.PreservedMessages.AllUUIDs))
			for _, u := range m.PreservedMessages.UUIDs {
				preserved[u] = true
			}
			for _, u := range m.PreservedMessages.AllUUIDs {
				preserved[u] = true
			}
			ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
			last = &Compaction{Trigger: m.Trigger, PreTokens: m.PreTokens, PostTokens: m.PostTokens, TS: ts, Preserved: preserved}
			prevIdx = lastIdx
			lastIdx = len(turns) // turns collected so far are before this boundary
			continue
		}
		if tl.Type != "user" && tl.Type != "assistant" {
			continue
		}
		if tl.IsCompactSummary {
			continue // the injected summary, not a real conversation turn
		}
		var env msgEnvelope
		if json.Unmarshal(tl.Message, &env) != nil {
			continue
		}
		text := flatten(env.Content)
		if strings.TrimSpace(text) == "" {
			continue
		}
		if tl.Type == "user" && isInjectedUserTurn(text) {
			continue // harness or other-lane text, never typed by the owner
		}
		ts, _ := time.Parse(time.RFC3339Nano, tl.Timestamp)
		turns = append(turns, Turn{Role: env.Role, Text: text, TS: ts})
		uuids = append(uuids, tl.UUID)
	}
	if err := sc.Err(); err != nil {
		return nil, nil, err
	}
	if last == nil {
		return nil, nil, nil // never compacted
	}

	// The window the LAST compaction operated on: turns since the previous
	// boundary (or the start). The dropped ones are those it did not preserve.
	start := 0
	if prevIdx >= 0 {
		start = prevIdx
	}
	var dropped []Turn
	for i := start; i < lastIdx && i < len(turns); i++ {
		if !last.Preserved[uuids[i]] {
			dropped = append(dropped, turns[i])
		}
	}
	return dropped, last, nil
}

// isInjectedUserTurn reports a user-role record the owner did not type: a
// background task notification, an automatic operator note (the
// "commandem automatic v1:" envelope) or a cross-lane "[operator from" note.
// The audit counted 2,253 notifications and 1,795 notes as owner turns in the
// coordinator lane, so its ledger held task ids and other lanes' status.
func isInjectedUserTurn(text string) bool {
	t := strings.TrimSpace(text)
	t = strings.TrimPrefix(t, "\u27f3 ")
	low := strings.ToLower(t)
	return strings.HasPrefix(low, "<task-notification") ||
		strings.HasPrefix(low, "commandem automatic v1:") ||
		strings.HasPrefix(low, "[operator from")
}
