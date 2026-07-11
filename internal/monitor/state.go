package monitor

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/example-org/private-repo/internal/log"
	"github.com/example-org/private-repo/internal/store"
	"github.com/example-org/private-repo/internal/support"
)

// CurrentSchemaVersion is the monitor.json schema this binary writes. A
// loaded file stamped higher was written by a newer polaris; MutateState
// refuses to rewrite it so a downgrade can't strip its fields.
const CurrentSchemaVersion = 1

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
// `polaris monitor --json`, a CLI one-shot, and the `--watch` loop)
// can't lose a ConsecutiveDown increment -- the count that drives the
// attention bucket once it reaches the down threshold. update sees
// freshly-loaded state.
func MutateState(update func(*MonitorState)) error {
	return store.WithLock(statePath(), func() error {
		state := LoadState()
		if state.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("monitor.json written by a newer polaris (v%d > v%d); refusing to rewrite (run `polaris update`)",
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
