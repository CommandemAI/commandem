package agents

import (
	"encoding/json"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// RateWindowUsage is one subscription window's real utilization, in the SAME
// on-disk shape `commandem statusline` already writes to claude_usage.json --
// so every existing consumer (the Usage view, the composer ring, the weekly
// traffic light) reads fresh numbers with no change.
type RateWindowUsage struct {
	UsedPercentage int   `json:"used_percentage"`
	ResetsAt       int64 `json:"resets_at,omitempty"`
}

// realUsageCacheVersion mirrors cmd/commandem's claudeUsageCacheVersion. The
// two writers must agree; a reader tolerates a future version by ignoring
// unknown keys (the additive-only state contract).
const realUsageCacheVersion = 1

// realUsagePath is the cache `commandem statusline` also writes. Shared here
// as a named helper so the writer and its test can never disagree about which
// file "the usage cache" means.
func realUsagePath() string { return support.Path("claude_usage.json") }

// PersistRealUsage writes the harvested per-window utilization to
// claude_usage.json.
//
// WHY THIS EXISTS (2026-09-08): the previous ONLY source of real subscription
// usage was the interactive-terminal statusLine, which commandem harvests via
// `commandem statusline`. But commandem drives claude HEADLESSLY, so that
// harvest only refreshed when the owner happened to open an interactive claude
// -- and in practice it had gone TEN DAYS stale, which is what "getting the
// usage % didn't work" actually was: not a bug, a starved source.
//
// Re-probing the CLI contract (the standing "re-verify on upgrade" rule) showed
// headless rate_limit_event now carries unifiedWindows with per-window
// utilization, so the proxy can keep this fresh from ordinary chat. Best-effort
// by design: usage telemetry must never fail a turn.
func PersistRealUsage(windows map[string]RateWindowUsage) {
	if len(windows) == 0 {
		return
	}
	rl, err := json.Marshal(windows)
	if err != nil {
		return
	}
	payload := struct {
		SchemaVersion int             `json:"schema_version"`
		CapturedAt    string          `json:"captured_at"`
		Source        string          `json:"source,omitempty"`
		RateLimits    json.RawMessage `json:"rate_limits,omitempty"`
	}{
		SchemaVersion: realUsageCacheVersion,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
		// Provenance: which surface captured it. The statusLine writer leaves
		// this empty, so a reader can tell a headless capture from an
		// interactive one without guessing.
		Source:     "chat-proxy",
		RateLimits: rl,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	_ = store.WriteAtomic(realUsagePath(), data, 0o600)
}
