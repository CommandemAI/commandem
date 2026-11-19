package monitor

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// CurrentSchemaVersion is the monitor.json schema this binary writes. A
// loaded file stamped higher was written by a newer commandem; MutateState
// refuses to rewrite it so a downgrade can't strip its fields.
//
// Bumped 1 -> 2 (contract v3, alongside [[environment]]): a project that
// declares named deploy environments gets ONE Projects entry PER
// environment, keyed "<project>:<environment>" (StateKey) instead of a
// single "<project>" entry -- the same namespacing idiom internal/fleet
// uses for "<node>:<run_id>". A project with NO declared environments is
// unaffected (its key stays the plain, unnamespaced project name). An
// older binary reading a file with namespaced keys sees them as ordinary
// (if unfamiliar-looking) project entries -- nothing is removed or
// reshaped, so the ceiling here is a conservative "a future convention
// change is disclosed", not evidence of an actual struct-shape break.
const CurrentSchemaVersion = 2

// StateKey returns the monitor.json Projects map key for one project's
// environment: the plain project name when environment is "" (a project
// with no declared [[environment]] blocks -- unchanged from before
// environments existed), else "<project>:<environment>".
func StateKey(project, environment string) string {
	if environment == "" {
		return project
	}
	return project + ":" + environment
}

// SplitStateKey is StateKey's exact inverse: splits on the LAST colon (a
// project name is not forbidden from containing one, so splitting on the
// first colon could misattribute a multi-colon key). A key with no colon
// returns (key, "").
func SplitStateKey(key string) (project, environment string) {
	i := strings.LastIndex(key, ":")
	if i < 0 {
		return key, ""
	}
	return key[:i], key[i+1:]
}

// MonitorState is the persisted monitoring state, written to
// ~/Library/Application Support/commandem/monitor.json via
// store.WriteAtomic.
type MonitorState struct {
	SchemaVersion int                     `json:"schema_version"`
	Projects      map[string]ProjectState `json:"projects"`
}

// ProjectState tracks the monitoring history for a single project.
type ProjectState struct {
	CurrentStatus   Status         `json:"current_status"`
	LastUp          time.Time      `json:"last_up,omitempty"`
	LastDown        time.Time      `json:"last_down,omitempty"`
	LastChecked     time.Time      `json:"last_checked"`
	ConsecutiveUp   int            `json:"consecutive_up"`
	ConsecutiveDown int            `json:"consecutive_down"`
	History         []HistoryEntry `json:"history"`
}

// MarshalJSON omits LastUp/LastDown when zero (a project monitored for the
// first time has seen neither yet) -- both struct tags already said
// `,omitempty`, which never fires for a plain time.Time field.
func (p ProjectState) MarshalJSON() ([]byte, error) {
	type wire ProjectState
	return json.Marshal(struct {
		wire
		LastUp   *time.Time `json:"last_up,omitempty"`
		LastDown *time.Time `json:"last_down,omitempty"`
	}{
		wire:     wire(p),
		LastUp:   wiretime.Ptr(p.LastUp),
		LastDown: wiretime.Ptr(p.LastDown),
	})
}

// HistoryEntry records one check in the rolling history buffer.
type HistoryEntry struct {
	Status    Status    `json:"status"`
	Latency   int64     `json:"latency_ms"`
	CheckedAt time.Time `json:"checked_at"`
}

// maxHistory is the number of history entries retained per project.
const maxHistory = 100

// statePath returns the monitor state file location.
func statePath() string { return support.Path("monitor.json") }

func emptyState() MonitorState {
	return MonitorState{SchemaVersion: CurrentSchemaVersion, Projects: map[string]ProjectState{}}
}

// LoadState reads the persisted monitor state from disk. Returns a
// zero-value state (schema v1, empty projects map) if the file is
// missing or unreadable. A corrupt file is quarantined (not silently
// returned empty) so MutateState's next save can't destroy the
// ConsecutiveDown counters that drive the attention bucket.
func LoadState() MonitorState {
	p := statePath()
	if p == "" {
		return emptyState()
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return emptyState()
	}
	var ms MonitorState
	if err := json.Unmarshal(data, &ms); err != nil {
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("monitor: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("monitor: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return emptyState()
	}
	if ms.Projects == nil {
		ms.Projects = map[string]ProjectState{}
	}
	return ms
}

// SaveState persists the monitor state atomically.
func SaveState(ms MonitorState) error {
	p := statePath()
	if p == "" {
		return nil
	}
	ms.SchemaVersion = 1
	data, err := json.MarshalIndent(ms, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, data, 0o644)
}

// MutateState runs load -> update -> save for monitor.json under a
// cross-process lock, so concurrent writers (the menubar shelling
// `commandem monitor --json`, a CLI one-shot, and the `--watch` loop)
// can't lose a ConsecutiveDown increment -- the count that drives the
// attention bucket once it reaches the down threshold. update sees
// freshly-loaded state.
func MutateState(update func(*MonitorState)) error {
	return store.WithLock(statePath(), func() error {
		state := LoadState()
		if state.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("monitor.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)",
				state.SchemaVersion, CurrentSchemaVersion)
		}
		update(&state)
		return SaveState(state)
	})
}

// UpdateState merges a batch of check results into the persisted
// state. It updates current status, consecutive counts, timestamps,
// and trims history to maxHistory entries.
func UpdateState(state *MonitorState, results []CheckResult) {
	for _, r := range results {
		ps := state.Projects[r.Project]
		prev := ps.CurrentStatus

		ps.CurrentStatus = r.Status
		ps.LastChecked = r.CheckedAt

		switch r.Status {
		case StatusUp:
			ps.LastUp = r.CheckedAt
			ps.ConsecutiveUp++
			ps.ConsecutiveDown = 0
		case StatusDown:
			ps.LastDown = r.CheckedAt
			ps.ConsecutiveDown++
			ps.ConsecutiveUp = 0
		}

		// On transition, reset the gaining counter to 1.
		if prev != "" && prev != r.Status {
			switch r.Status {
			case StatusUp:
				ps.ConsecutiveUp = 1
			case StatusDown:
				ps.ConsecutiveDown = 1
			}
		}

		// Append to history, trim to maxHistory.
		ps.History = append(ps.History, HistoryEntry{
			Status:    r.Status,
			Latency:   r.Latency.Milliseconds(),
			CheckedAt: r.CheckedAt,
		})
		if len(ps.History) > maxHistory {
			ps.History = ps.History[len(ps.History)-maxHistory:]
		}

		state.Projects[r.Project] = ps
	}
}
