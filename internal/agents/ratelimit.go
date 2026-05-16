package agents

import (
	"encoding/json"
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
