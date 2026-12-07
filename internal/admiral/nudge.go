package admiral

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/store"
)

// The Lookout's auto-nudge: a lane that has ready work and has sat idle for
// more than nudgeIdleMinutes is sent the banner's Continue line, at most once
// per NudgeEvery per lane. Trigger 2026-12-07: idle lanes with ready work
// waited for the owner to notice (Lookout wakes #134, #135, #176).
const (
	nudgeIdleMinutes = 10
	NudgeEvery       = 15 * time.Minute

	nudgeStateFile = "nudges.json"
	nudgeLogFile   = "nudges.jsonl"
	nudgeLogLines  = 2000
	nudgeSchema    = 1
)

// Nudger holds the injected clock and sender so the rule is testable without
// a live lane. Dir is the Lookout state directory.
type Nudger struct {
	Dir  string
	Now  func() time.Time
	Send func(lane rules.AdmIdleLane, text string) error
	// Disabled is the kill switch: when it reports true, Run sends nothing.
	Disabled func() bool
}

// NudgeEntry is one send attempt and one line of nudges.jsonl. Fields are
// additive: never rename or repurpose one.
type NudgeEntry struct {
	At      time.Time `json:"at"`
	Lane    string    `json:"lane"`
	Address string    `json:"address"`
	Project string    `json:"project"`
	Reason  string    `json:"reason"`
	OK      bool      `json:"ok"`
	Error   string    `json:"error,omitempty"`
}

type nudgeState struct {
	SchemaVersion int                  `json:"schema_version"`
	LastSent      map[string]time.Time `json:"last_sent"`
}

func (n *Nudger) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

func (n *Nudger) loadState() (nudgeState, error) {
	st := nudgeState{SchemaVersion: nudgeSchema, LastSent: map[string]time.Time{}}
	raw, err := os.ReadFile(filepath.Join(n.Dir, nudgeStateFile))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	var f nudgeState
	if json.Unmarshal(raw, &f) != nil {
		// A corrupt file is quarantined and read as empty, never overwritten in place.
		_ = os.Rename(filepath.Join(n.Dir, nudgeStateFile), filepath.Join(n.Dir, nudgeStateFile+".corrupt"))
		return st, nil
	}
	if f.SchemaVersion > nudgeSchema {
		return st, fmt.Errorf("%s is schema %d, newer than this build knows (%d)", nudgeStateFile, f.SchemaVersion, nudgeSchema)
	}
	if f.LastSent != nil {
		st.LastSent = f.LastSent
	}
	return st, nil
}

// Run nudges every lane that is idle past the threshold with ready work and
// was not nudged within NudgeEvery. It returns the attempts it made. A failed
// send still counts as an attempt, so a broken route is retried once per
// NudgeEvery, not every tick.
func (n *Nudger) Run(lanes []rules.AdmIdleLane, work []rules.AdmReadyWork) ([]NudgeEntry, error) {
	if n.Send == nil || n.Dir == "" || (n.Disabled != nil && n.Disabled()) {
		return nil, nil
	}
	now := n.now()
	hit := rules.IdleLanesWithReadyWork(now, nudgeIdleMinutes, lanes, work)
	if len(hit) == 0 {
		return nil, nil
	}
	sort.Slice(hit, func(i, j int) bool { return hit[i].Key < hit[j].Key })
	if err := os.MkdirAll(n.Dir, 0o755); err != nil {
		return nil, err
	}
	var out []NudgeEntry
	err := store.WithLock(filepath.Join(n.Dir, nudgeStateFile), func() error {
		st, err := n.loadState()
		if err != nil {
			return err
		}
		changed := false
		for _, l := range hit {
			if !announce.ValidLaneAddress(l.Key) {
				continue // a lane known only by session id has no address to reach
			}
			if last, ok := st.LastSent[l.Key]; ok && now.Sub(last) < NudgeEvery {
				continue
			}
			label := l.Name
			if label == "" {
				label = l.Key
			}
			e := NudgeEntry{
				At: now.UTC(), Lane: label, Address: l.Key, Project: l.Project,
				Reason: fmt.Sprintf("idle %s with ready work in %s", now.Sub(l.IdleSince).Round(time.Minute), l.Project),
			}
			if serr := n.Send(l, contract.LaneContinueLine); serr != nil {
				e.Error = serr.Error()
			} else {
				e.OK = true
			}
			st.LastSent[l.Key] = now.UTC()
			changed = true
			out = append(out, e)
			if b, merr := json.Marshal(e); merr == nil {
				_ = store.AppendLineCapped(filepath.Join(n.Dir, nudgeLogFile), b, 0o600, nudgeLogLines)
			}
		}
		if !changed {
			return nil
		}
		st.SchemaVersion = nudgeSchema
		b, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(filepath.Join(n.Dir, nudgeStateFile), append(b, '\n'), 0o600)
	})
	return out, err
}
