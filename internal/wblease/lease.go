// Package wblease persists the reported owner and task for a pooled workbench.
// Progress and lifecycle state are derived from Git and the lane ledger.
package wblease

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SchemaVersion is the current on-disk lease version.
const SchemaVersion = 1

// ErrNewerSchema means the lease was written by a newer Commandem and must
// remain byte-identical until that version is available.
var ErrNewerSchema = errors.New("workbench lease uses a newer schema")

// Lease records facts known at take or reported by the slot's holder.
type Lease struct {
	SchemaVersion int    `json:"schema_version"`
	Slot          string `json:"slot"`
	BaseProject   string `json:"base_project"`
	Owner         Owner  `json:"owner"`
	Task          string `json:"task,omitempty"`
	Mission       string `json:"mission,omitempty"`
	Squadron      string `json:"squadron,omitempty"`
	Blocked       string `json:"blocked,omitempty"`
	TakenAt       string `json:"taken_at"`
	UpdatedAt     string `json:"updated_at"`
}

// Owner identifies a lane or a sub-agent within its parent chat session.
type Owner struct {
	Agent         string `json:"agent,omitempty"`
	Account       string `json:"account,omitempty"`
	SessionID     string `json:"session_id,omitempty"`
	LaneKey       string `json:"lane_key,omitempty"`
	ParentSession string `json:"parent_session,omitempty"`
	MemberID      string `json:"member_id,omitempty"`
	PID           int    `json:"pid,omitempty"`
	PIDStart      string `json:"pid_start,omitempty"`
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func validSlug(s string) bool { return len(s) <= 128 && slugPattern.MatchString(s) }

// Validate checks required keys, bounded one-line fields and UTC timestamps.
func (l Lease) Validate() error {
	if l.SchemaVersion > SchemaVersion {
		return fmt.Errorf("%w (schema_version %d)", ErrNewerSchema, l.SchemaVersion)
	}
	if l.SchemaVersion != SchemaVersion {
		return errors.New("workbench lease requires schema_version 1")
	}
	if !validSlug(l.Slot) {
		return errors.New("workbench lease requires a valid slot")
	}
	if strings.TrimSpace(l.BaseProject) == "" {
		return errors.New("workbench lease requires base_project")
	}
	for _, field := range []struct {
		name, value string
		cap         int
	}{
		{"base_project", l.BaseProject, 200},
		{"owner.agent", l.Owner.Agent, 128},
		{"owner.account", l.Owner.Account, 128},
		{"owner.session_id", l.Owner.SessionID, 256},
		{"owner.lane_key", l.Owner.LaneKey, 256},
		{"owner.parent_session", l.Owner.ParentSession, 256},
		{"owner.member_id", l.Owner.MemberID, 128},
		{"owner.pid_start", l.Owner.PIDStart, 128},
		{"task", l.Task, 200},
		{"mission", l.Mission, 256},
		{"squadron", l.Squadron, 128},
		{"blocked", l.Blocked, 512},
	} {
		if !utf8.ValidString(field.value) || utf8.RuneCountInString(field.value) > field.cap ||
			strings.ContainsFunc(field.value, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
			return fmt.Errorf("workbench lease %s must be one line of at most %d characters", field.name, field.cap)
		}
	}
	if l.Owner.PID < 0 || (l.Owner.PID == 0) != (l.Owner.PIDStart == "") {
		return errors.New("workbench lease owner.pid and owner.pid_start must identify the same process or both be absent")
	}
	takenAt, err := parseUTC(l.TakenAt)
	if err != nil {
		return fmt.Errorf("workbench lease taken_at: %w", err)
	}
	updatedAt, err := parseUTC(l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("workbench lease updated_at: %w", err)
	}
	if updatedAt.Before(takenAt) {
		return errors.New("workbench lease updated_at is before taken_at")
	}
	return nil
}

func parseUTC(value string) (time.Time, error) {
	stamp, err := time.Parse(time.RFC3339, value)
	if err != nil || !strings.HasSuffix(value, "Z") {
		return time.Time{}, errors.New("expected an RFC3339 UTC timestamp")
	}
	return stamp, nil
}

// State is derived at read time by workbench status callers and never persisted
// in the lease.
type State string

const (
	Abandoned State = "abandoned"
	Blocked   State = "blocked"
	Landed    State = "landed"
	Stale     State = "stale"
	Ready     State = "ready"
	Active    State = "active"
)

// AllStates returns the workbench lease state vocabulary.
func AllStates() []State { return []State{Abandoned, Blocked, Landed, Stale, Ready, Active} }
