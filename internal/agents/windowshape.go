package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/claudebin"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Window SHAPE: which subscription windows a Claude account actually has.
// Contract and the justification of every constant: the usage window shape design note (internal).
//
// The shape is learned from evidence (the windows Claude reports), never from
// the plan name, and it is bound to one account and one epoch (plan, auth,
// CLI build). Absence in a single payload proves nothing; only a run of
// complete observations spanning real time does.

const (
	// WindowShapeSchemaVersion of window_shape.json. Additive-only; a reader
	// that sees a newer version answers "unknown" and a writer refuses to
	// rewrite it (the state-file ceiling rule).
	WindowShapeSchemaVersion = 1

	// WindowShapeMinObservations is N: distinct complete observations that
	// must ALL lack a window before it is declared not applicable.
	WindowShapeMinObservations = 10
	// WindowShapeMinSpan is T: the elapsed time those N observations must span.
	WindowShapeMinSpan = 24 * time.Hour
	// WindowShapeMaxEvidenceAge: evidence older than this proves nothing about
	// today's plan; every verdict degrades to unknown.
	WindowShapeMaxEvidenceAge = 14 * 24 * time.Hour

	// windowShapeMaxPerHour caps how many observations in one clock hour count
	// toward N, so N=10 needs at least five distinct hours and a burst of
	// payloads cannot stand in for elapsed time.
	windowShapeMaxPerHour = 2

	windowShapeMinSpacing  = time.Minute      // two counted observations are at least this far apart
	windowShapeRepeatAfter = 10 * time.Minute // an identical payload counts again only after this
)

// The two windows whose applicability varies by plan.
const (
	WindowFiveHour = "five_hour"
	WindowSevenDay = "seven_day"
)

var windowShapeKeys = []string{WindowFiveHour, WindowSevenDay}

// WindowApplicability is the closed vocabulary of a window's verdict.
type WindowApplicability string

const (
	// WindowApplicable: the window was reported in this epoch.
	WindowApplicable WindowApplicability = "applicable"
	// WindowNotApplicable: N complete observations over >=T never carried it.
	WindowNotApplicable WindowApplicability = "not_applicable"
	// WindowNotSeenYet: complete evidence exists but is below the N/T bar.
	WindowNotSeenYet WindowApplicability = "not_seen_yet"
	// WindowUnknown: no trustworthy evidence for this account/epoch.
	WindowUnknown WindowApplicability = "unknown"
)

// WindowVerdict is one window's applicability with the reason it was reached.
type WindowVerdict struct {
	State      WindowApplicability `json:"state"`
	Reason     string              `json:"reason"`
	LastSeenAt string              `json:"last_seen_at,omitempty"`
}

// WindowShape is the account's read-side answer. Plan is the CLI's string,
// verbatim, and never decides a verdict.
type WindowShape struct {
	Account      string `json:"account"`
	Plan         string `json:"plan,omitempty"`
	Observations int    `json:"observations"`
	// LastCompleteAt is the newest complete observation, counted or not.
	LastCompleteAt time.Time                `json:"last_complete_at,omitempty"`
	Windows        map[string]WindowVerdict `json:"windows"`
}

// State returns the verdict for a window; absent shape data is unknown.
func (s WindowShape) State(window string) WindowApplicability {
	if v, ok := s.Windows[window]; ok {
		return v.State
	}
	return WindowUnknown
}

type windowShapeIdentity struct {
	Plan string `json:"plan,omitempty"`
	Auth string `json:"auth,omitempty"`
	CLI  string `json:"cli,omitempty"`
}

type windowShapeWindow struct {
	LastSeenAt  string `json:"last_seen_at,omitempty"`
	AbsentCount int    `json:"absent_count"`
	AbsentSince string `json:"absent_since,omitempty"`
}

type windowShapeRecord struct {
	SchemaVersion   int                           `json:"schema_version"`
	Account         string                        `json:"account"`
	Identity        windowShapeIdentity           `json:"identity"`
	EpochStartedAt  string                        `json:"epoch_started_at,omitempty"`
	Observations    int                           `json:"observations"`
	LastCompleteAt  string                        `json:"last_complete_at,omitempty"`
	LastObservedAt  string                        `json:"last_observed_at,omitempty"`
	LastFingerprint string                        `json:"last_fingerprint,omitempty"`
	HourStart       string                        `json:"hour_start,omitempty"`
	HourCount       int                           `json:"hour_count,omitempty"`
	Windows         map[string]*windowShapeWindow `json:"windows,omitempty"`
}

// ClaudeWindowShapePath is the per-account evidence file. It sits beside the
// usage cache so the same account boundary applies.
func ClaudeWindowShapePath(account string) string {
	account = strings.TrimSpace(account)
	if account == "" || strings.EqualFold(account, agentaccount.DefaultName) {
		return support.Path("claude_window_shape.json")
	}
	return support.Path("agent-accounts", "claude", filepath.Base(account), "window_shape.json")
}

// windowShapeCLIFingerprint identifies the installed claude build without
// spawning it: resolved path, size and mtime. A reinstall or upgrade changes
// it. Tests replace it.
var windowShapeCLIFingerprint = func() string {
	p := claudebin.Path()
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	st, err := os.Stat(p)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s|%d|%d", p, st.Size(), st.ModTime().Unix())
}

// UnifiedWindowWire is one entry of rate_limit_info.unifiedWindows as sent.
// Utilization is a pointer so a missing field is not a measured zero.
type UnifiedWindowWire struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    int64    `json:"resetsAt"`
}

// ParseUnifiedWindows converts the wire map to cache windows, dropping any
// entry whose utilization is missing, negative or non-finite (counted in
// malformed) instead of recording a fabricated 0%.
func ParseUnifiedWindows(in map[string]UnifiedWindowWire) (windows map[string]RateWindowUsage, malformed int) {
	windows = make(map[string]RateWindowUsage, len(in))
	for k, v := range in {
		if v.Utilization == nil || math.IsNaN(*v.Utilization) || math.IsInf(*v.Utilization, 0) || *v.Utilization < 0 {
			malformed++
			continue
		}
		windows[k] = RateWindowUsage{UsedPercentage: int(math.Round(*v.Utilization * 100)), ResetsAt: v.ResetsAt}
	}
	return windows, malformed
}

// completeWindowObservation reports whether a payload may count as evidence.
// Complete means: no malformed entry, seven_day present (the anchor that
// proves this is a full snapshot rather than a sparse fragment), and every
// shape window that is present carries a reset time.
func completeWindowObservation(windows map[string]RateWindowUsage, malformed int) bool {
	if malformed > 0 {
		return false
	}
	if _, ok := windows[WindowSevenDay]; !ok {
		return false
	}
	for _, k := range windowShapeKeys {
		if w, ok := windows[k]; ok && w.ResetsAt <= 0 {
			return false
		}
	}
	return true
}

func windowObservationFingerprint(windows map[string]RateWindowUsage) string {
	var parts []string
	for _, k := range windowShapeKeys {
		if w, ok := windows[k]; ok {
			parts = append(parts, fmt.Sprintf("%s:%d:%d", k, w.UsedPercentage, w.ResetsAt))
		}
	}
	sort.Strings(parts)
	sum := sha256.Sum256([]byte(strings.Join(parts, ";")))
	return hex.EncodeToString(sum[:8])
}

func shapeStamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func loadWindowShapeRecord(account string) (rec windowShapeRecord, state string) {
	data, err := os.ReadFile(ClaudeWindowShapePath(account))
	if err != nil {
		return windowShapeRecord{}, "absent"
	}
	if json.Unmarshal(data, &rec) != nil {
		return windowShapeRecord{}, "corrupt"
	}
	if rec.SchemaVersion > WindowShapeSchemaVersion {
		return windowShapeRecord{}, "future"
	}
	if !strings.EqualFold(rec.Account, normalizedClaudeUsageAccount(account)) {
		return windowShapeRecord{}, "foreign"
	}
	return rec, "ok"
}

func freshWindowShapeRecord(account string, id windowShapeIdentity, now time.Time) windowShapeRecord {
	return windowShapeRecord{SchemaVersion: WindowShapeSchemaVersion, Account: normalizedClaudeUsageAccount(account),
		Identity: id, EpochStartedAt: shapeStamp(now), Windows: map[string]*windowShapeWindow{}}
}

// mutateWindowShape runs fn on the account's record under the file lock and
// writes it back. A corrupt file is quarantined and replaced; a file written
// by a newer schema is never rewritten.
func mutateWindowShape(account string, now time.Time, fn func(rec *windowShapeRecord)) {
	path := ClaudeWindowShapePath(account)
	_ = store.WithLock(path, func() error {
		rec, st := loadWindowShapeRecord(account)
		switch st {
		case "future":
			return nil
		case "corrupt", "foreign":
			_, _ = store.QuarantineCorrupt(path)
			fallthrough
		case "absent":
			rec = freshWindowShapeRecord(account, windowShapeIdentity{}, now)
		}
		if rec.Windows == nil {
			rec.Windows = map[string]*windowShapeWindow{}
		}
		fn(&rec)
		data, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return nil
		}
		return store.WriteAtomic(path, data, 0o600)
	})
}

// ObserveClaudeWindows records one rate_limit_event's unifiedWindows against
// the account's shape evidence. It is best-effort and never fails a turn.
// Replayed history, unbound accounts, sparse or malformed payloads, and
// near-duplicate repeats are ignored.
func ObserveClaudeWindows(account string, windows map[string]RateWindowUsage, malformed int, now time.Time) {
	if account == "history-replay" || !completeWindowObservation(windows, malformed) {
		return
	}
	bound, ok := ResolveClaudeUsageAccount(account, "")
	if !ok {
		return
	}
	cli := windowShapeCLIFingerprint()
	fp := windowObservationFingerprint(windows)
	mutateWindowShape(bound, now, func(rec *windowShapeRecord) {
		if rec.Identity.CLI != "" && cli != "" && rec.Identity.CLI != cli {
			*rec = freshWindowShapeRecord(bound, windowShapeIdentity{Plan: rec.Identity.Plan, Auth: rec.Identity.Auth}, now)
		}
		if cli != "" {
			rec.Identity.CLI = cli
		}
		rec.LastCompleteAt = shapeStamp(now)
		if last, err := time.Parse(time.RFC3339, rec.LastObservedAt); err == nil {
			gap := now.Sub(last)
			if gap < windowShapeMinSpacing || (fp == rec.LastFingerprint && gap < windowShapeRepeatAfter) {
				return
			}
		}
		hour := now.UTC().Truncate(time.Hour).Format(time.RFC3339)
		if rec.HourStart != hour {
			rec.HourStart, rec.HourCount = hour, 0
		}
		if rec.HourCount >= windowShapeMaxPerHour {
			// Over the hourly cap: not counted toward N, but a window that IS
			// reported is positive evidence and always registers.
			for _, k := range windowShapeKeys {
				if _, present := windows[k]; present {
					if w := rec.Windows[k]; w != nil {
						w.LastSeenAt, w.AbsentCount, w.AbsentSince = shapeStamp(now), 0, ""
					}
				}
			}
			return
		}
		rec.HourCount++
		rec.Observations++
		rec.LastObservedAt = shapeStamp(now)
		rec.LastFingerprint = fp
		for _, k := range windowShapeKeys {
			w := rec.Windows[k]
			if w == nil {
				w = &windowShapeWindow{}
				rec.Windows[k] = w
			}
			if _, present := windows[k]; present {
				w.LastSeenAt, w.AbsentCount, w.AbsentSince = shapeStamp(now), 0, ""
				continue
			}
			w.AbsentCount++
			if w.AbsentSince == "" {
				w.AbsentSince = shapeStamp(now)
			}
		}
	})
	// Start the identity probe only AFTER this observation is written. The
	// probe runs on its own goroutine and may reset the epoch when it sees a
	// plan or login change; started before the write, it could win the race
	// and file the triggering observation under the NEW epoch, so which epoch
	// an observation belonged to depended on scheduling.
	refreshWindowShapeIdentity(bound, now)
}

// NoteClaudeAccountIdentity supplies the plan (verbatim) and an auth stamp
// from a surface that already ran `claude auth status`. A change from a
// previously noted non-empty value starts a new epoch: evidence from the old
// plan or login must not describe the new one. Signing out invalidates.
func NoteClaudeAccountIdentity(account, plan, auth string, now time.Time) {
	bound, ok := ResolveClaudeUsageAccount(account, "")
	if !ok {
		return
	}
	mutateWindowShape(bound, now, func(rec *windowShapeRecord) {
		changed := (rec.Identity.Plan != "" && plan != "" && rec.Identity.Plan != plan) ||
			(rec.Identity.Auth != "" && auth != "" && rec.Identity.Auth != auth)
		if changed {
			*rec = freshWindowShapeRecord(bound, windowShapeIdentity{CLI: rec.Identity.CLI}, now)
		}
		if plan != "" {
			rec.Identity.Plan = plan
		}
		if auth != "" {
			rec.Identity.Auth = auth
		}
	})
}

// InvalidateClaudeWindowShape discards an account's evidence (sign-out,
// re-authentication, or an explicit reset).
func InvalidateClaudeWindowShape(account string) {
	_ = os.Remove(ClaudeWindowShapePath(account))
}

// LoadWindowShape reads the account's verdicts. It never errors and never
// guesses: anything it cannot vouch for is unknown, with the reason.
func LoadWindowShape(account string, now time.Time) WindowShape {
	shape := WindowShape{Account: normalizedClaudeUsageAccount(account), Windows: map[string]WindowVerdict{}}
	unknown := func(reason string) WindowShape {
		for _, k := range windowShapeKeys {
			shape.Windows[k] = WindowVerdict{State: WindowUnknown, Reason: reason}
		}
		return shape
	}
	rec, st := loadWindowShapeRecord(account)
	if st != "ok" {
		return unknown("no usable window evidence for this account (" + st + ")")
	}
	shape.Plan, shape.Observations = rec.Identity.Plan, rec.Observations
	if t, err := time.Parse(time.RFC3339, rec.LastCompleteAt); err == nil {
		shape.LastCompleteAt = t
	}
	if cli := windowShapeCLIFingerprint(); rec.Identity.CLI != "" && cli != "" && cli != rec.Identity.CLI {
		return unknown("claude CLI changed since the evidence was recorded")
	}
	last, err := time.Parse(time.RFC3339, rec.LastObservedAt)
	if rec.Observations == 0 || err != nil {
		return unknown("no complete observation in this epoch")
	}
	if now.Sub(last) > WindowShapeMaxEvidenceAge {
		return unknown("evidence is older than the freshness bound")
	}
	for _, k := range windowShapeKeys {
		w := rec.Windows[k]
		if w == nil {
			w = &windowShapeWindow{}
		}
		v := WindowVerdict{LastSeenAt: w.LastSeenAt}
		since, serr := time.Parse(time.RFC3339, w.AbsentSince)
		switch {
		case w.AbsentCount == 0 && w.LastSeenAt != "":
			v.State, v.Reason = WindowApplicable, "reported in the latest complete observation"
		case w.AbsentCount >= WindowShapeMinObservations && serr == nil && last.Sub(since) >= WindowShapeMinSpan:
			v.State = WindowNotApplicable
			v.Reason = fmt.Sprintf("absent from %d consecutive complete observations over %s", w.AbsentCount, last.Sub(since).Round(time.Minute))
		case w.LastSeenAt != "":
			v.State, v.Reason = WindowApplicable, fmt.Sprintf("seen earlier in this epoch; absent from %d recent observation(s), below the not-applicable bar", w.AbsentCount)
		default:
			v.State = WindowNotSeenYet
			v.Reason = fmt.Sprintf("absent from %d complete observation(s); needs %d over %s", w.AbsentCount, WindowShapeMinObservations, WindowShapeMinSpan)
		}
		shape.Windows[k] = v
	}
	return shape
}
