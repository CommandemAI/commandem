// Package timedgrant is the pure core of an owner-granted authority that
// expires: a deadline, a heartbeat window for "until I leave", the reasons a
// grant ends, and the on-disk record (yolo_grants.json, schema v1).
//
// It knows nothing about YOLO or any gate. The timed approval task reuses it.
// Two rules shape everything here:
//
//   - A clock is passed in. No decision in this package reads the wall clock;
//     every function takes "now". NewStore takes the clock the store stamps
//     its own writes with.
//   - The record is a record, not authority. A reader treats a missing,
//     ended, expired or unreadable record as OFF, so the file can only
//     tighten. Nothing here turns a grant on from a file.
package timedgrant

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// SchemaV is the record schema this build writes. A file stamped with a newer
// schema is read but never rewritten.
const SchemaV = 1

// Scopes: one tab, or every tab.
const (
	ScopeTab   = "tab"
	ScopeFleet = "fleet"
)

// Expiry choices the owner is offered.
const (
	ExpiryHour        = "1h"
	ExpiryFourHours   = "4h"
	ExpiryUntilILeave = "until_i_leave"
	ExpiryNone        = "none"
)

// Why a grant ended. Pinned against contract/vocab.json yolo_end_reasons.
const (
	EndExpired          = "expired"
	EndOwnerOff         = "owner_off"
	EndOwnerLeft        = "owner_left"
	EndScreenLocked     = "screen_locked"
	EndAppRestarted     = "app_restarted"
	EndChatEnded        = "chat_ended"
	EndPolicyUnreadable = "policy_unreadable"
	EndReset            = "reset"
)

const (
	// BeatInterval is how often the app beats while the owner is present.
	BeatInterval = 60 * time.Second
	// BeatWindow is how long after the last beat an until-I-leave grant lives.
	// The deadline is the last beat plus this; at the deadline it is ended.
	BeatWindow = 180 * time.Second
)

// AllScopes lists the scope vocabulary.
func AllScopes() []string { return []string{ScopeTab, ScopeFleet} }

// AllExpiries lists the expiry vocabulary.
func AllExpiries() []string {
	return []string{ExpiryHour, ExpiryFourHours, ExpiryUntilILeave, ExpiryNone}
}

// AllEndReasons lists the end-reason vocabulary.
func AllEndReasons() []string {
	return []string{EndExpired, EndOwnerOff, EndOwnerLeft, EndScreenLocked,
		EndAppRestarted, EndChatEnded, EndPolicyUnreadable, EndReset}
}

func validEndReason(r string) bool {
	for _, v := range AllEndReasons() {
		if v == r {
			return true
		}
	}
	return false
}

// Publishing is the separate, owner-only opt-in carried on a grant. It is off
// by default, has its own deadline, and can never outlive the grant.
type Publishing struct {
	On          bool       `json:"on"`
	ExpiresAt   *time.Time `json:"expires_at"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

// Grant is one record. Beats are not stored: they live in the holder's memory
// and are passed to Status.
type Grant struct {
	ID           string     `json:"id"`
	Scope        string     `json:"scope"`
	Project      string     `json:"project"`
	Conversation string     `json:"conversation"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    *time.Time `json:"expires_at"`
	UntilILeave  bool       `json:"until_i_leave"`
	Publishing   Publishing `json:"publishing"`
	EndedAt      *time.Time `json:"ended_at"`
	EndReason    string     `json:"end_reason"`
}

// Status reports whether the grant is active at now, and when it is not, why.
// lastBeat is the holder's last heartbeat (zero if none). Rules, in order:
// an ended record is off; a fixed deadline is off at and after it; an
// until-I-leave grant is off without a beat in the last BeatWindow.
func (g Grant) Status(now, lastBeat time.Time) (active bool, reason string) {
	if g.EndedAt != nil {
		if g.EndReason != "" {
			return false, g.EndReason
		}
		return false, EndOwnerOff
	}
	if g.ExpiresAt != nil && !now.Before(*g.ExpiresAt) {
		return false, EndExpired
	}
	if g.UntilILeave {
		if lastBeat.IsZero() || !now.Before(lastBeat.Add(BeatWindow)) {
			return false, EndOwnerLeft
		}
	}
	return true, ""
}

// PublishingActive reports whether the publishing opt-in is in force: the
// grant is active, the opt-in is on, and its own deadline (required, never
// open-ended) has not passed.
func (g Grant) PublishingActive(now, lastBeat time.Time) bool {
	if ok, _ := g.Status(now, lastBeat); !ok {
		return false
	}
	p := g.Publishing
	if !p.On || p.ExpiresAt == nil {
		return false
	}
	return now.Before(*p.ExpiresAt)
}

// ExpiryFor turns an expiry choice into a deadline from now. until_i_leave has
// no fixed deadline (the heartbeat decides) and none has no deadline at all.
func ExpiryFor(choice string, now time.Time) (at *time.Time, untilILeave bool, err error) {
	switch choice {
	case ExpiryHour:
		t := now.Add(time.Hour)
		return &t, false, nil
	case ExpiryFourHours:
		t := now.Add(4 * time.Hour)
		return &t, false, nil
	case ExpiryUntilILeave:
		return nil, true, nil
	case ExpiryNone:
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("timedgrant: unknown expiry %q", choice)
}

// Doc is the file shape.
type Doc struct {
	V      int     `json:"v"`
	Grants []Grant `json:"grants"`
}

// ErrNewerSchema is returned by every write when the file carries a schema
// newer than this build knows. The file is left untouched.
var ErrNewerSchema = errors.New("timedgrant: record has a newer schema; refusing to rewrite it")

// Store reads and writes the record. It is a record only.
type Store struct {
	path string
	now  func() time.Time
}

// NewStore binds a path and the clock used to stamp ended_at. A nil clock is
// replaced with the wall clock here, once, and nowhere in a decision.
func NewStore(path string, now func() time.Time) *Store {
	if now == nil {
		now = time.Now
	}
	return &Store{path: path, now: now}
}

// Load reads the record. A missing file is empty. A corrupt file is
// quarantined to <name>.corrupt and read as empty. A newer schema is returned
// as read with ErrNewerSchema.
func (s *Store) Load() (Doc, error) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return Doc{V: SchemaV}, nil
		}
		return Doc{V: SchemaV}, err
	}
	var d Doc
	if err := json.Unmarshal(b, &d); err != nil {
		if _, qerr := store.QuarantineCorrupt(s.path); qerr != nil {
			return Doc{V: SchemaV}, qerr
		}
		return Doc{V: SchemaV}, nil
	}
	if d.V > SchemaV {
		return d, ErrNewerSchema
	}
	d.V = SchemaV
	return d, nil
}

func (s *Store) update(fn func(*Doc) error) error {
	return store.WithLock(s.path, func() error {
		d, err := s.Load()
		if err != nil {
			return err
		}
		if err := fn(&d); err != nil {
			return err
		}
		b, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(s.path, append(b, '\n'), 0o600)
	})
}

// Add appends a grant record.
func (s *Store) Add(g Grant) error {
	if g.ID == "" {
		return errors.New("timedgrant: a grant needs an id")
	}
	return s.update(func(d *Doc) error {
		d.Grants = append(d.Grants, g)
		return nil
	})
}

// End marks one grant ended. Ending an already-ended grant keeps its first
// reason. An unknown reason is refused.
func (s *Store) End(id, reason string) error {
	if !validEndReason(reason) {
		return fmt.Errorf("timedgrant: unknown end reason %q", reason)
	}
	return s.update(func(d *Doc) error {
		at := s.now()
		for i := range d.Grants {
			if d.Grants[i].ID == id && d.Grants[i].EndedAt == nil {
				d.Grants[i].EndedAt, d.Grants[i].EndReason = &at, reason
			}
		}
		return nil
	})
}

// EndAll marks every live grant ended with one reason (reset, app restart).
func (s *Store) EndAll(reason string) error {
	if !validEndReason(reason) {
		return fmt.Errorf("timedgrant: unknown end reason %q", reason)
	}
	return s.update(func(d *Doc) error {
		at := s.now()
		for i := range d.Grants {
			if d.Grants[i].EndedAt == nil {
				d.Grants[i].EndedAt, d.Grants[i].EndReason = &at, reason
			}
		}
		return nil
	})
}
