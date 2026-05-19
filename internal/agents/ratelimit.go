package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Rate-limit telemetry persistence. claude's rate_limit_event is the
// only live headroom signal Anthropic exposes; it carries hard facts
// (status, the rolling-window reset time, overage state) — not
// estimates. We append every one to a JSONL log keyed by time +
// project + session so a later phase can learn an empirical
// per-window headroom estimate from real history. Best-effort: a
// logging failure must never disturb the chat.

// rateLimitLogPath is the append-only telemetry log location.
func rateLimitLogPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support",
		"polaris", "ratelimit.jsonl")
}

// rateLimitRecord is one persisted observation. Flat + stable so the
// future estimator can stream-parse the history cheaply.
type rateLimitRecord struct {
	TS       string `json:"ts"`        // when polaris observed it (RFC3339)
	Project  string `json:"project"`   // which project's run
	Session  string `json:"session"`   // claude session id (if known yet)
	Status   string `json:"status"`    // rate_limit_info.status
	RateType string `json:"rate_type"` // e.g. "five_hour"
	ResetsAt string `json:"resets_at"` // window reset (RFC3339 UTC)
	Overage  bool   `json:"overage"`   // isUsingOverage
}

// recordRateLimit appends one observation. Path-injectable for tests;
// the production caller uses recordRateLimitEvent.
func recordRateLimit(path, project, session string, ev ChatEvent) {
	if path == "" {
		return
	}
	rec := rateLimitRecord{
		TS:       time.Now().UTC().Format(time.RFC3339),
		Project:  project,
		Session:  session,
		Status:   ev.RateStatus,
		RateType: ev.RateType,
		ResetsAt: ev.ResetsAt,
		Overage:  ev.Overage,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

// recordRateLimitEvent persists a `ratelimit` ChatEvent to the
// canonical log. No-op for any other event. Best-effort.
func recordRateLimitEvent(project, session string, ev ChatEvent) {
	if ev.Event != "ratelimit" {
		return
	}
	recordRateLimit(rateLimitLogPath(), project, session, ev)
}

// windowDurations maps a rate_limit type to its rolling-window
// length. Unknown types yield ok=false (we won't fabricate a window).
var windowDurations = map[string]time.Duration{
	"five_hour": 5 * time.Hour,
}

// RateWindow is the current rolling window derived from the most
// recent persisted rate-limit observation.
type RateWindow struct {
	Type     string    // e.g. "five_hour"
	Status   string    // claude's status at last observation
	Overage  bool      // isUsingOverage at last observation
	ResetsAt time.Time // when the window rolls (RFC3339 from the event)
	Start    time.Time // ResetsAt - window duration
	Stale    bool      // ResetsAt already passed (no fresh event since)
}

// LatestWindow reads ratelimit.jsonl and returns the current window
// from the most recent observation. ok=false when there is no
// telemetry yet or the window duration for its type is unknown.
// Path-injectable for tests.
func LatestWindow() (RateWindow, bool) {
	return latestWindowFrom(rateLimitLogPath())
}

func latestWindowFrom(path string) (RateWindow, bool) {
	if path == "" {
		return RateWindow{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RateWindow{}, false
	}
	// Pick the record with the latest observation time. The log is
	// append-only/chronological, but scanning all is cheap (one short
	// line per infrequent event) and robust to any reordering.
	var best rateLimitRecord
	var bestTS time.Time
	for _, line := range splitLines(data) {
		var r rateLimitRecord
		if json.Unmarshal(line, &r) != nil || r.ResetsAt == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, r.TS)
		if err != nil {
			continue
		}
		if best.ResetsAt == "" || ts.After(bestTS) {
			best, bestTS = r, ts
		}
	}
	if best.ResetsAt == "" {
		return RateWindow{}, false
	}
	dur, known := windowDurations[best.RateType]
	if !known {
		return RateWindow{}, false
	}
	reset, err := time.Parse(time.RFC3339, best.ResetsAt)
	if err != nil {
		return RateWindow{}, false
	}
	return RateWindow{
		Type:     best.RateType,
		Status:   best.Status,
		Overage:  best.Overage,
		ResetsAt: reset,
		Start:    reset.Add(-dur),
		Stale:    time.Now().After(reset),
	}, true
}

// RunnerShouldPause reports whether an unattended runner should hold
// off starting a NEW task because the user's Claude quota is in
// overage, and until when. It is built on the EXISTING telemetry the
// chat path already records (LatestWindow) - a live chat or any prior
// observation populates it, so this backstop is real today. (Agent
// runs do not yet contribute their OWN rate-limit telemetry: that
// needs runClaude to parse stream-json, a high-blast-radius rewrite
// of the working ask/approve path that also depends on an unconfirmed
// premise - whether headless `claude -p` emits rate_limit_event.
// Deliberately deferred pending a user runtime confirmation rather
// than built blind; the runner is safe without it via this gate plus
// the independent --budget-runs count cap and per-run
// --max-budget-usd.)
//
// Conservative by construction: pause ONLY on a fresh (non-stale)
// overage observation whose reset is still in the future. Missing
// telemetry, stale data, non-overage, or an already-passed reset all
// mean "do not pause".
func RunnerShouldPause(now time.Time) (pause bool, until time.Time, reason string) {
	w, ok := LatestWindow()
	return runnerPauseDecision(w, ok, now)
}

// runnerPauseDecision is the pure core of RunnerShouldPause (no I/O),
// unit-tested directly.
func runnerPauseDecision(w RateWindow, ok bool, now time.Time) (bool, time.Time, string) {
	if !ok || w.Stale || !w.Overage || !w.ResetsAt.After(now) {
		return false, time.Time{}, ""
	}
	return true, w.ResetsAt, fmt.Sprintf(
		"claude quota in overage (%s); resumes %s",
		w.Type, w.ResetsAt.Format(time.RFC3339))
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}
