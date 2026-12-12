// Package lanerecord is the per-lane record described in
// the lane record note (internal) (Mission m-ec173beb): one JSON file per open
// tab, keyed by the tab namespace (lane_id). This wave is the contract and
// the reader/writer only; nothing in the runtime uses it yet.
package lanerecord

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// SchemaVersion is the newest schema this build understands.
const SchemaVersion = 1

// ErrNewerSchema is returned by Write when the file on disk is stamped with a
// schema newer than this build knows; the file is left untouched.
var ErrNewerSchema = errors.New("lanerecord: file has a newer schema_version; refusing to rewrite")

// Lane states (mirrored in contract/vocab.json as lane_record_states).
const (
	StateNeverStarted     = "never_started"
	StateIdle             = "idle"
	StateMidTurn          = "mid_turn"
	StateAwaitingDecision = "awaiting_decision"
	StateQuotaHeld        = "quota_held"
	StateStopped          = "stopped"
	StatePrivate          = "private"
)

// States lists every valid state.
var States = []string{StateNeverStarted, StateIdle, StateMidTurn, StateAwaitingDecision, StateQuotaHeld, StateStopped, StatePrivate}

type Session struct {
	ID        string `json:"id,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
	Source    string `json:"source,omitempty"`
}

type Episode struct {
	ID          string `json:"id,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
	ContinuedAt string `json:"continued_at,omitempty"`
}

type Process struct {
	PID         int    `json:"pid,omitempty"`
	Lstart      string `json:"lstart,omitempty"`
	OwnerPID    int    `json:"owner_pid,omitempty"`
	OwnerLstart string `json:"owner_lstart,omitempty"`
	Generation  int    `json:"generation,omitempty"`
}

type LastStart struct {
	Starter string `json:"starter,omitempty"`
	At      string `json:"at,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// Record is one lane's record. All fields after v1 are additive.
type Record struct {
	SchemaVersion int        `json:"schema_version"`
	LaneID        string     `json:"lane_id"`
	Project       string     `json:"project,omitempty"`
	Open          bool       `json:"open"`
	Agent         string     `json:"agent,omitempty"`
	Account       string     `json:"account,omitempty"`
	Session       *Session   `json:"session,omitempty"`
	State         string     `json:"state"`
	StateSince    string     `json:"state_since,omitempty"`
	Episode       *Episode   `json:"episode,omitempty"`
	Awaiting      string     `json:"awaiting,omitempty"`
	Quota         string     `json:"quota,omitempty"`
	StoppedBy     string     `json:"stopped_by,omitempty"`
	Process       *Process   `json:"process,omitempty"`
	LastStart     *LastStart `json:"last_start,omitempty"`
	LastTurnEnd   string     `json:"last_turn_end,omitempty"`
	UpdatedAt     string     `json:"updated_at,omitempty"`
}

// ValidState reports whether s is one of the seven states.
func ValidState(s string) bool {
	for _, v := range States {
		if v == s {
			return true
		}
	}
	return false
}

// Dir is the lanes directory under the support directory.
func Dir() string { return filepath.Join(support.Dir(), "lanes") }

// Path is the record file for laneID: <support>/lanes/<sha256(lane_id)>.json.
func Path(laneID string) string {
	sum := sha256.Sum256([]byte(laneID))
	return filepath.Join(Dir(), hex.EncodeToString(sum[:])+".json")
}

// Read loads a lane's record. A missing file returns (nil, nil). A corrupt
// file is quarantined to <name>.corrupt and also reads as absent.
func Read(laneID string) (*Record, error) {
	p := Path(laneID)
	b, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lanerecord: read %s: %w", p, err)
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
			return nil, qerr
		}
		return nil, nil
	}
	return &r, nil
}

// Write stores r atomically (dir 0700, file 0600). It stamps schema_version,
// validates the state, and refuses to rewrite a file stamped newer than
// SchemaVersion. An unreadable existing file is quarantined first.
func Write(r *Record) error {
	if r == nil || r.LaneID == "" {
		return errors.New("lanerecord: lane_id is required")
	}
	if !ValidState(r.State) {
		return fmt.Errorf("lanerecord: unknown state %q", r.State)
	}
	p := Path(r.LaneID)
	if b, err := os.ReadFile(p); err == nil {
		var head struct {
			SchemaVersion int `json:"schema_version"`
		}
		if json.Unmarshal(b, &head) != nil {
			if _, qerr := store.QuarantineCorrupt(p); qerr != nil {
				return qerr
			}
		} else if head.SchemaVersion > SchemaVersion {
			return ErrNewerSchema
		}
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return fmt.Errorf("lanerecord: mkdir: %w", err)
	}
	out := *r
	out.SchemaVersion = SchemaVersion
	b, err := json.MarshalIndent(&out, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(p, append(b, '\n'), 0o600)
}
