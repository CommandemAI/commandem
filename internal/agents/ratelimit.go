package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// rateLimitLogMaxLines caps ratelimit.jsonl. claude emits rate-limit
// events infrequently, and the reader only needs the latest window, so
// 1000 is months of history while keeping the file (and every per-tick
// read) bounded.
const rateLimitLogMaxLines = 1000

// Rate-limit telemetry persistence. claude's rate_limit_event is the
// only live headroom signal Anthropic exposes; it carries hard facts
// (status, the rolling-window reset time, overage state) — not
// estimates. We append every one to a JSONL log keyed by time +
// project + session so a later phase can learn an empirical
// per-window headroom estimate from real history. Best-effort: a
// logging failure must never disturb the chat.

// rateLimitLogPath is the append-only telemetry log location.
func rateLimitLogPath() string {
	return support.Path("ratelimit.jsonl")
}

// rateLimitRecord is one persisted observation. Flat + stable so the
// future estimator can stream-parse the history cheaply.
type rateLimitRecord struct {
	TS       string `json:"ts"`        // when commandem observed it (RFC3339)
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
	// Capped: this is append-only and the runner re-reads the whole file
	// every tick (RunnerShouldPause -> LatestWindow), so an unbounded log
	// makes a long-uptime runner slower forever. The reader only wants the
	// most recent observation, so keeping the last N lines is lossless for
	// its purpose. Best-effort (don't fail the session on log I/O).
	_ = store.AppendLineCapped(path, line, 0o644, rateLimitLogMaxLines)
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
// length. Unknown types are skipped (we won't fabricate a window) so a
// record of an unrecognized type can't blind the gate -- see
// latestWindowFrom.
var windowDurations = map[string]time.Duration{
	"five_hour": 5 * time.Hour,
	"seven_day": 7 * 24 * time.Hour,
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

// LatestWindows returns the most recent observation PER known window type
// (five_hour, seven_day) -- the traffic-light data the Usage surface shows. A
// type absent from the log is absent from the map. Unlike LatestWindow (the
// single latest, used by the runner gate), this keeps BOTH windows so the app
// can show a SESSION (5h) and a WEEKLY (7d) light side by side.
func LatestWindows() map[string]RateWindow {
	return latestWindowsFrom(rateLimitLogPath())
}

func latestWindowsFrom(path string) map[string]RateWindow {
	out := map[string]RateWindow{}
	if path == "" {
		return out
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	bestTS := map[string]time.Time{}
	for _, line := range store.SplitLines(data) {
		var r rateLimitRecord
		if json.Unmarshal(line, &r) != nil || r.ResetsAt == "" {
			continue
		}
		dur, known := windowDurations[r.RateType]
		if !known {
			continue
		}
		ts, err := time.Parse(time.RFC3339, r.TS)
		if err != nil {
			continue
		}
		if prev, ok := bestTS[r.RateType]; ok && !ts.After(prev) {
			continue
		}
		reset, err := time.Parse(time.RFC3339, r.ResetsAt)
		if err != nil {
			continue
		}
		bestTS[r.RateType] = ts
		out[r.RateType] = RateWindow{
			Type:     r.RateType,
			Status:   r.Status,
			Overage:  r.Overage,
			ResetsAt: reset,
			Start:    reset.Add(-dur),
			Stale:    time.Now().After(reset),
		}
	}
	return out
}

func latestWindowFrom(path string) (RateWindow, bool) {
	if path == "" {
		return RateWindow{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return RateWindow{}, false
	}
	// Pick the latest observation OF A KNOWN WINDOW TYPE. The log is
	// append-only/chronological, but scanning all is cheap (one short
	// line per infrequent event) and robust to any reordering. The
	// known-type filter lives INSIDE the loop on purpose: claude emits
	// more than one window type (five_hour AND seven_day), so selecting
	// the latest record of any type and only then rejecting an unknown
	// type would let a newer unrecognized event blind the gate -- e.g. a
	// seven_day event arriving after a five_hour overage would make this
	// return ok=false and RunnerShouldPause stop pausing mid-overage
	// (fail-open). Skipping unknown types here means the latest KNOWN
	// window always wins.
	var best rateLimitRecord
	var bestTS time.Time
	var bestDur time.Duration
	for _, line := range store.SplitLines(data) {
		var r rateLimitRecord
		if json.Unmarshal(line, &r) != nil || r.ResetsAt == "" {
			continue
		}
		dur, known := windowDurations[r.RateType]
		if !known {
			continue
		}
		ts, err := time.Parse(time.RFC3339, r.TS)
		if err != nil {
			continue
		}
		if best.ResetsAt == "" || ts.After(bestTS) {
			best, bestTS, bestDur = r, ts, dur
		}
	}
	if best.ResetsAt == "" {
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
		Start:    reset.Add(-bestDur),
		Stale:    time.Now().After(reset),
	}, true
}

// RunnerShouldPause reports whether an unattended runner should hold
// off starting a NEW task because the user's Claude quota is in
// overage, and until when. It is built on telemetry the chat path
// AND now headless agent runs both record (LatestWindow). The
// previously-deferred agent-side contribution shipped after
// TestProbeRateLimitEvent confirmed claude -p emits the event with
// --output-format stream-json --verbose: runClaude switched to
// stream-json and hooks each rate_limit_event into
// recordRateLimitEvent the same way Chat does.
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
