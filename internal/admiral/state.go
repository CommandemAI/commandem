package admiral

// The watch's files, all under <support>/admiral/. State evolves additively:
// a writer refuses a file stamped with a newer schema than it knows, and a
// corrupt file is quarantined to <name>.corrupt and read as empty, never
// overwritten in place.
//
// state.json   the watch's own state (StateFile), written with store.WriteAtomic.
// wakes.jsonl  one WakeRecord per line, appended with store.AppendLineCapped.
//              This file is the seam to the delivery slice: a consumer reads
//              records with seq above its cursor (`commandem admiral wakes
//              --since SEQ`), delivers them, then records the cursor with
//              Watch.MarkDelivered. seq starts at 1 and only increases.
// state.json.lck  the lock that serializes the daemon tick with the verbs.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// StateSchema is the schema this build writes and the newest it reads.
const StateSchema = 1

const (
	stateFileName = "state.json"
	wakesFileName = "wakes.jsonl"
	// wakesMaxLines caps wakes.jsonl; oldest lines drop first.
	wakesMaxLines = 2000
)

// Defaults, all editable in state.json (the "alert" and "min_gap_seconds"
// fields); a zero value in the file means "use the default".
const (
	DefaultMinGap = 10 * time.Minute
	// The 10-minute minimum gap caps a rolling hour at 6 wakes, so the hourly
	// limits must sit below 6 for "more than the limit" to be reachable at
	// all (2026-12-06 audit finding 5: at 6 the alert could never fire).
	DefaultWakesPerHour   = 5
	DefaultWakesPerDay    = 60
	DefaultTriggerPerHour = 5
	// LoadHeavyLine and LoadSkipLine are load per core. Over the first the tick
	// skips its heavy reads; over the second it skips the whole tick.
	LoadHeavyLine = 2.5
	LoadSkipLine  = 6.0
)

// ErrNewerSchema is returned when a file was written by a newer build.
var ErrNewerSchema = errors.New("admiral state was written by a newer commandem; update this binary")

// AlertConfig holds the frequency-alert thresholds.
type AlertConfig struct {
	WakesPerHour   int `json:"wakes_per_hour,omitempty"`
	WakesPerDay    int `json:"wakes_per_day,omitempty"`
	TriggerPerHour int `json:"trigger_per_hour,omitempty"`
	// OwnerSet marks limits the owner chose. Older builds saved the default
	// tuple 4/48/3 unasked, so without this marker an owner who picked exactly
	// 4/48/3 was read as the legacy default (2026-12-06 audit finding 5).
	OwnerSet bool `json:"owner_set,omitempty"`
}

// OpenEsc is an escalation that has been seen and is still firing.
type OpenEsc struct {
	FirstSeen time.Time `json:"first_seen"`
	Trigger   string    `json:"trigger"`
	// WakeSeq is the wake that carried it; 0 while it waits for a wake.
	WakeSeq int `json:"wake_seq,omitempty"`
}

// ReopenGrace is how long a woken escalation that closed is remembered. An id
// that fires again inside it is the same episode and does not wake again; a
// condition that stays clear for longer is a new one.
const ReopenGrace = 6 * time.Hour

// ClosedEsc remembers a woken escalation that stopped firing.
type ClosedEsc struct {
	FirstSeen time.Time `json:"first_seen"`
	Trigger   string    `json:"trigger"`
	WakeSeq   int       `json:"wake_seq"`
	ClosedAt  time.Time `json:"closed_at"`
}

// WakeStamp is the compact history the frequency alert counts.
type WakeStamp struct {
	Seq      int       `json:"seq"`
	At       time.Time `json:"at"`
	Triggers []string  `json:"triggers"`
}

// Skip records a tick that skipped its heavy parts or itself, and why.
type Skip struct {
	At          time.Time `json:"at"`
	Whole       bool      `json:"whole_tick"`
	LoadPerCore float64   `json:"load_per_core"`
	Reason      string    `json:"reason"`
}

// SlotsInfo is the build-slot limit the Lookout last saw. ChangedAt is when
// the effective value last moved (the change itself is logged by buildslot in
// scale-changes.jsonl).
type SlotsInfo struct {
	Effective   int        `json:"effective"`
	Base        int        `json:"base"`
	Adaptive    bool       `json:"adaptive"`
	LoadPerCore float64    `json:"load_per_core"`
	ChangedAt   *time.Time `json:"changed_at,omitempty"`
}

// StateFile is state.json.
type StateFile struct {
	Schema       int        `json:"schema"`
	State        string     `json:"state"`
	LastTick     *time.Time `json:"last_tick"`
	NextWake     *time.Time `json:"next_wake"`
	LandedToday  int        `json:"landed_today"`
	Seq          int        `json:"seq"`
	DeliveredSeq int        `json:"delivered_seq"`
	// DeliverOff is the owner's switch for the app delivering wakes into the
	// Admiral tab. Stored inverted so a state file without it means "on".
	DeliverOff bool               `json:"deliver_off,omitempty"`
	LastWakeAt *time.Time         `json:"last_wake_at,omitempty"`
	MinGapSecs int                `json:"min_gap_seconds,omitempty"`
	Open       map[string]OpenEsc `json:"open"`
	// Closed is additive: woken escalations that stopped firing, kept for
	// ReopenGrace so a flapping condition wakes once.
	Closed       map[string]ClosedEsc `json:"closed,omitempty"`
	Mutes        map[string]time.Time `json:"mutes"`
	Wakes        []WakeStamp          `json:"wake_history"`
	Alert        AlertConfig          `json:"alert"`
	AlertedAt    map[string]time.Time `json:"alerted_at"`
	LastAlertErr string               `json:"last_alert_error,omitempty"`
	LastSkip     *Skip                `json:"last_skip,omitempty"`
	BuildSlots   *SlotsInfo           `json:"build_slots,omitempty"`
	TickMillis   int64                `json:"last_tick_ms,omitempty"`
}

func (s *StateFile) fill() {
	if s.Schema == 0 {
		s.Schema = StateSchema
	}
	if s.State == "" {
		s.State = StateWatching
	}
	if s.Open == nil {
		s.Open = map[string]OpenEsc{}
	}
	if s.Closed == nil {
		s.Closed = map[string]ClosedEsc{}
	}
	if s.Mutes == nil {
		s.Mutes = map[string]time.Time{}
	}
	if s.AlertedAt == nil {
		s.AlertedAt = map[string]time.Time{}
	}
	s.Alert = s.Alert.effective()
}

// MinGap is the coalescing window between wakes.
func (s *StateFile) MinGap() time.Duration {
	if s.MinGapSecs > 0 {
		return time.Duration(s.MinGapSecs) * time.Second
	}
	return DefaultMinGap
}

// LoadState reads dir/state.json. A missing file is an empty default state.
// An unparsable file is an error, and when quarantine is true it is first
// renamed to state.json.corrupt (the default state is returned with a nil
// error and quarantined=true so the caller can say so). A newer schema
// returns ErrNewerSchema and is never touched.
func LoadState(dir string, quarantine bool) (st StateFile, quarantined bool, err error) {
	path := filepath.Join(dir, stateFileName)
	b, rerr := os.ReadFile(path)
	if os.IsNotExist(rerr) {
		st.fill()
		return st, false, nil
	}
	if rerr != nil {
		return StateFile{}, false, rerr
	}
	var probe struct {
		Schema int `json:"schema"`
	}
	jerr := json.Unmarshal(b, &probe)
	if jerr == nil && probe.Schema > StateSchema {
		return StateFile{}, false, ErrNewerSchema
	}
	if jerr == nil {
		jerr = json.Unmarshal(b, &st)
	}
	if jerr != nil {
		if !quarantine {
			return StateFile{}, false, fmt.Errorf("unreadable, treated as no watch: %v", jerr)
		}
		if _, qerr := store.QuarantineCorrupt(path); qerr != nil {
			return StateFile{}, false, qerr
		}
		st = StateFile{}
		st.fill()
		return st, true, nil
	}
	st.fill()
	return st, false, nil
}

func saveState(dir string, st StateFile) error {
	st.Schema = StateSchema
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(dir, stateFileName), append(b, '\n'), 0o600)
}

// WakeRecord is one line of wakes.jsonl.
type WakeRecord struct {
	V           int          `json:"v"`
	Seq         int          `json:"seq"`
	At          time.Time    `json:"at"`
	Escalations []Escalation `json:"escalations"`
	// Coalesced is how many escalations were merged into this wake.
	Coalesced int `json:"coalesced"`
	// Related carries past notes found by a deterministic memory lookup, keyed
	// by escalation id. Context only: no rule or policy reads it.
	Related map[string][]RelatedNote `json:"related,omitempty"`
}

// ReadWakes returns every readable wake with seq above since, in order. A torn
// or unparsable line is skipped.
func ReadWakes(dir string, since int) ([]WakeRecord, error) {
	f, err := os.Open(filepath.Join(dir, wakesFileName))
	if os.IsNotExist(err) {
		return []WakeRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := []WakeRecord{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var w WakeRecord
		if json.Unmarshal([]byte(line), &w) != nil || w.Seq <= 0 {
			continue
		}
		if w.Seq > since {
			out = append(out, w)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, sc.Err()
}

func appendWake(dir string, w WakeRecord) error {
	b, err := json.Marshal(w)
	if err != nil {
		return err
	}
	return store.AppendLineCapped(filepath.Join(dir, wakesFileName), b, 0o600, wakesMaxLines)
}
