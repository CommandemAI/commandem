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

// autoResumeProbeSchema stamps the sidecar. A file stamped newer than this is
// never rewritten. The pre-stamp single-episode shape (no schema_version) is
// read as empty: one extra probe at worst, never a lost cap.
const autoResumeProbeSchema = 1

// autoResumeProbeAccount is one account's probe budget. The cooldown is per
// account (the probe refreshes that account's usage for every limited chat on
// it); attempts are counted per episode.
type autoResumeProbeAccount struct {
	LastAt   time.Time      `json:"last_at"`
	Episodes map[string]int `json:"episodes"`
}

type autoResumeProbeState struct {
	SchemaVersion int                               `json:"schema_version"`
	Accounts      map[string]autoResumeProbeAccount `json:"accounts"`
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

// autoResumeProbeDecision applies the per-account cooldown and the
// per-episode cap and returns "spawned", "cooldown", "exhausted",
// "spawn_failed" or "state_newer", plus the attempts used for the episode. The
// sidecar keeps the counts across the app's separate check invocations; the
// read-modify-write runs under a lock so concurrent checks cannot both pass.
func autoResumeProbeDecision(path, account, episode string, now time.Time, spawn func() error) (string, int) {
	release, err := store.Lock(path)
	if err != nil {
		return "cooldown", 0 // cannot serialize: skip this tick rather than risk a double spawn
	}
	status, attempts, doSpawn := autoResumeProbeLocked(path, account, episode, now)
	release()
	if !doSpawn {
		return status, attempts
	}
	if err := spawn(); err != nil {
		return "spawn_failed", attempts
	}
	return "spawned", attempts
}

func autoResumeProbeLocked(path, account, episode string, now time.Time) (string, int, bool) {
	var st autoResumeProbeState
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &st) != nil {
			_, _ = store.QuarantineCorrupt(path)
			st = autoResumeProbeState{}
		}
	}
	if st.SchemaVersion > autoResumeProbeSchema {
		return "state_newer", 0, false
	}
	if st.SchemaVersion < autoResumeProbeSchema {
		st = autoResumeProbeState{} // pre-stamp single-episode shape
	}
	st.SchemaVersion = autoResumeProbeSchema
	if st.Accounts == nil {
		st.Accounts = map[string]autoResumeProbeAccount{}
	}
	acc := st.Accounts[account]
	if acc.Episodes == nil {
		acc.Episodes = map[string]int{}
	}
	if acc.Episodes[episode] >= autoResumeProbeMax {
		return "exhausted", acc.Episodes[episode], false
	}
	if !acc.LastAt.IsZero() && now.Sub(acc.LastAt) < autoResumeProbeCooldown {
		return "cooldown", acc.Episodes[episode], false
	}
	// Record BEFORE the spawn so a failing spawn still respects the budget.
	acc.Episodes[episode]++
	acc.LastAt = now
	st.Accounts[account] = acc
	if b, err := json.Marshal(st); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
	return "spawned", acc.Episodes[episode], true
}

// autoResumeProbingReader wraps the gate reader. Before the reset, for other
// agents, and whenever a post-reset observation exists it is a pass-through.
func autoResumeProbingReader(base announce.GateReader, b announce.AutoResumeBinding, spawn func(account string) error, now func() time.Time) announce.GateReader {
	return func(ctx context.Context, agent, account string) (announce.GateObservation, error) {
		ctx = contextWithAutoResumeReset(ctx, b.ResetAt)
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
		status, attempts := autoResumeProbeDecision(autoResumeProbePath(), b.Account, b.Episode, t, func() error { return spawn(b.Account) })
		entry["probe"], entry["attempts"] = status, attempts
		appendAutoResumeLog(entry)
		return obs, err
	}
}
