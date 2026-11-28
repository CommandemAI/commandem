package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Mission m-e0113534. The automatic-resume gate reads only the account usage
// file, which a live turn, the statusline or a refresh writes. After a quiet
// limit window nothing wrote it, so the gate kept seeing pre-reset evidence.
// After the reset, a check that finds no post-reset observation now starts one
// detached `commandem usage --account <bound> --refresh`, at most once per
// two minutes and five per episode. Allowed for auto-resume even with the
// usage_auto_refresh opt-in off (owner's choice of this scope). The probe never
// blocks the check; the next tick reads what it wrote.
const (
	autoResumeProbeCooldown = 2 * time.Minute
	autoResumeProbeMax      = 5
)

type autoResumeProbeState struct {
	Episode  string    `json:"episode"`
	Attempts int       `json:"attempts"`
	LastAt   time.Time `json:"last_at"`
}

func autoResumeProbePath() string { return filepath.Join(support.Dir(), "auto_resume_probe.json") }

func autoResumeLogPath() string { return filepath.Join(support.Dir(), "auto_resume.log") }

// appendAutoResumeLog records one decision. Never message text.
func appendAutoResumeLog(fields map[string]any) {
	fields["at"] = time.Now().UTC().Format(time.RFC3339)
	line, err := json.Marshal(fields)
	if err != nil {
		return
	}
	_ = store.AppendLineCapped(autoResumeLogPath(), line, 0o600, 2000)
}

// autoResumeProbeDecision applies the cooldown and the per-episode cap and
// returns "spawned", "cooldown", "exhausted" or "spawn_failed", plus the
// attempts used. The sidecar keeps the counts across the app's separate
// check invocations.
func autoResumeProbeDecision(path, episode string, now time.Time, spawn func() error) (string, int) {
	var st autoResumeProbeState
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Episode != episode {
		st = autoResumeProbeState{Episode: episode}
	}
	if st.Attempts >= autoResumeProbeMax {
		return "exhausted", st.Attempts
	}
	if !st.LastAt.IsZero() && now.Sub(st.LastAt) < autoResumeProbeCooldown {
		return "cooldown", st.Attempts
	}
	// Record BEFORE the spawn so a failing spawn still respects the budget.
	st.Attempts++
	st.LastAt = now
	if b, err := json.Marshal(st); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
	if err := spawn(); err != nil {
		return "spawn_failed", st.Attempts
	}
	return "spawned", st.Attempts
}

// autoResumeProbingReader wraps the gate reader. Before the reset, for other
// agents, and whenever a post-reset observation exists it is a pass-through.
func autoResumeProbingReader(base announce.GateReader, b announce.AutoResumeBinding, spawn func(account string) error, now func() time.Time) announce.GateReader {
	return func(ctx context.Context, agent, account string) (announce.GateObservation, error) {
		obs, err := base(ctx, agent, account)
		t := now()
		entry := map[string]any{"action": "check", "episode": b.Episode, "account": b.Account}
		if !obs.ObservedAt.IsZero() {
			entry["observed_at"] = obs.ObservedAt.UTC().Format(time.RFC3339)
			entry["age_s"] = int(t.Sub(obs.ObservedAt).Seconds())
		}
		if agent != "claude" || t.Before(b.ResetAt) {
			return obs, err
		}
		if err == nil && !obs.ObservedAt.Before(b.ResetAt) {
			entry["probe"] = "not_needed"
			appendAutoResumeLog(entry)
			return obs, err
		}
		status, attempts := autoResumeProbeDecision(autoResumeProbePath(), b.Episode, t, func() error { return spawn(b.Account) })
		entry["probe"], entry["attempts"] = status, attempts
		appendAutoResumeLog(entry)
		return obs, err
	}
}
