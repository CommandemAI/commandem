// Package privacyrecovery describes blocked chat work, never permission to
// continue it. This pure layer performs no persistence, dispatch or I/O apart
// from generating an opaque identity in NewDescriptor.
package privacyrecovery

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/privacy"
)

const (
	SchemaVersion      = 1
	MaxDescriptorBytes = 1024
	MaxProjectBytes    = 256
)

var (
	ErrDescriptor = errors.New("privacy recovery descriptor is unavailable or invalid")
	ErrIdentity   = errors.New("privacy recovery identity is unavailable")
	ErrTransition = errors.New("privacy recovery review transition is unavailable")
)

type Kind string

const (
	Blocked        Kind = "blocked"
	ReviewRequired Kind = "review_required"
	CheckFailed    Kind = "check_failed"
)

// Scope describes the failed dispatch, rather than an individual message's
// existing privacy phase. A combined dispatch may emit both turn and steer
// events while retaining one Mixed recovery descriptor.
type Scope string

const (
	Startup      Scope = "startup"
	Turn         Scope = "turn"
	Steer        Scope = "steer"
	Continuation Scope = "continuation"
	Mixed        Scope = "mixed"
	Unknown      Scope = "unknown"
)

type Retention string

const (
	Standard  Retention = "standard"
	Ephemeral Retention = "ephemeral"
)

// Context is captured at the failed check, not reconstructed during encoding.
// It is intentionally not serializable: raw mode spelling and caller state
// must not become part of a saved recovery record.
type Context struct {
	Project     string `json:"-"`
	Scope       Scope  `json:"-"`
	Incognito   bool   `json:"-"`
	PrivacyMode string `json:"-"`
}

// ResolveRetention cannot turn a private signal or unknown mode into a saved
// Standard episode. Empty mode retains the existing compatibility meaning only
// when the separate Incognito signal is false.
func ResolveRetention(incognito bool, mode string) Retention {
	parsed, err := privacy.ParseMode(mode)
	if incognito || err != nil || parsed != privacy.ModeStandard {
		return Ephemeral
	}
	return Standard
}

// Descriptor contains immutable content-free identity. Publication and Reviewed
// state live separately so an unknown write can later be confirmed without
// changing the episode's identity or its description of the failed dispatch.
type Descriptor struct {
	SchemaVersion int       `json:"schema_version"`
	ID            string    `json:"id"`
	Project       string    `json:"project"`
	CreatedAt     time.Time `json:"created_at"`
	Kind          Kind      `json:"kind"`
	Scope         Scope     `json:"scope"`
	AuditFailed   bool      `json:"audit_failed"`
	Retention     Retention `json:"retention"`
}

func NewDescriptor(context Context, kind Kind, auditFailed bool) (Descriptor, error) {
	return newDescriptor(context, kind, auditFailed, time.Now().UTC(), rand.Reader)
}

func newDescriptor(context Context, kind Kind, auditFailed bool, now time.Time, entropy io.Reader) (Descriptor, error) {
	d := Descriptor{SchemaVersion: SchemaVersion, ID: "pvr-000000000000000000000000",
		Project: context.Project, CreatedAt: now.UTC(), Kind: kind, Scope: context.Scope,
		AuditFailed: auditFailed, Retention: ResolveRetention(context.Incognito, context.PrivacyMode)}
	if err := d.Validate(); err != nil {
		return Descriptor{}, err
	}
	var token [12]byte
	if entropy == nil {
		return Descriptor{}, ErrIdentity
	}
	if _, err := io.ReadFull(entropy, token[:]); err != nil {
		return Descriptor{}, ErrIdentity
	}
	d.ID = "pvr-" + hex.EncodeToString(token[:])
	return d, nil
}

func validID(id string) bool {
	if len(id) != 28 || !strings.HasPrefix(id, "pvr-") {
		return false
	}
	for _, c := range id[4:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (d Descriptor) Validate() error {
	if d.SchemaVersion != SchemaVersion || !validID(d.ID) || d.CreatedAt.IsZero() ||
		len(d.Project) == 0 || len(d.Project) > MaxProjectBytes || !utf8.ValidString(d.Project) ||
		strings.TrimSpace(d.Project) != d.Project || strings.ContainsAny(d.Project, "/\\") {
		return ErrDescriptor
	}
	for _, c := range d.Project {
		if unicode.IsControl(c) || c == '\u2028' || c == '\u2029' {
			return ErrDescriptor
		}
	}
	switch d.Kind {
	case Blocked, ReviewRequired, CheckFailed:
	default:
		return ErrDescriptor
	}
	switch d.Scope {
	case Startup, Turn, Steer, Continuation, Mixed, Unknown:
	default:
		return ErrDescriptor
	}
	if d.Retention != Standard && d.Retention != Ephemeral {
		return ErrDescriptor
	}
	_, offset := d.CreatedAt.Zone()
	if offset != 0 {
		return ErrDescriptor
	}
	encoded, err := json.Marshal(d)
	if err != nil || len(encoded) > MaxDescriptorBytes {
		return ErrDescriptor
	}
	return nil
}

// SameDescriptor deliberately ignores publication/review state, which are not
// immutable identity. A repeated ID with different fields remains a conflict.
func SameDescriptor(a, b Descriptor) bool {
	if a.Validate() != nil || b.Validate() != nil {
		return false
	}
	return a.SchemaVersion == b.SchemaVersion && a.ID == b.ID && a.Project == b.Project &&
		a.CreatedAt.Equal(b.CreatedAt) && a.Kind == b.Kind && a.Scope == b.Scope &&
		a.AuditFailed == b.AuditFailed && a.Retention == b.Retention
}

type Publication string

const (
	Saved              Publication = "saved"
	InMemory           Publication = "ephemeral"
	Unavailable        Publication = "unavailable"
	PersistenceUnknown Publication = "persistence_unknown"
)

type Reason string

const (
	NoReason          Reason = ""
	Busy              Reason = "busy"
	Deadline          Reason = "deadline"
	UnsafeSource      Reason = "unsafe_source"
	CorruptSource     Reason = "corrupt_source"
	UnsupportedSchema Reason = "unsupported_schema"
	Capacity          Reason = "capacity"
	IOFailed          Reason = "io_failed"
	IdentityFailed    Reason = "identity_failed"
	InvalidDescriptor Reason = "invalid_descriptor"
	WorkerUnresolved  Reason = "worker_unresolved"
)

type ReviewState string

const (
	Unreviewed ReviewState = "unreviewed"
	Reviewed   ReviewState = "reviewed"
)

type Episode struct {
	Descriptor  Descriptor  `json:"descriptor"`
	Publication Publication `json:"publication"`
	Reason      Reason      `json:"reason"`
	ReviewState ReviewState `json:"review_state"`
	ReviewedAt  *time.Time  `json:"reviewed_at"`
}

func NewEpisode(d Descriptor, publication Publication, reason Reason) (Episode, error) {
	e := Episode{Descriptor: d, Publication: publication, Reason: reason, ReviewState: Unreviewed}
	if err := e.Validate(); err != nil {
		return Episode{}, err
	}
	return e, nil
}

func (e Episode) Validate() error {
	if err := e.Descriptor.Validate(); err != nil {
		return err
	}
	switch e.Publication {
	case InMemory:
		if e.Descriptor.Retention != Ephemeral || e.Reason != NoReason {
			return ErrDescriptor
		}
	case Saved:
		if e.Descriptor.Retention != Standard || e.Reason != NoReason {
			return ErrDescriptor
		}
	case Unavailable, PersistenceUnknown:
		if e.Descriptor.Retention != Standard {
			return ErrDescriptor
		}
		switch e.Reason {
		case Busy, Deadline, UnsafeSource, CorruptSource, UnsupportedSchema, Capacity,
			IOFailed, IdentityFailed, InvalidDescriptor, WorkerUnresolved:
		default:
			return ErrDescriptor
		}
	default:
		return ErrDescriptor
	}
	switch e.ReviewState {
	case Unreviewed:
		if e.ReviewedAt != nil {
			return ErrDescriptor
		}
	case Reviewed:
		if e.ReviewedAt == nil || e.ReviewedAt.IsZero() || e.ReviewedAt.Before(e.Descriptor.CreatedAt) {
			return ErrDescriptor
		}
		_, offset := e.ReviewedAt.Zone()
		if offset != 0 {
			return ErrDescriptor
		}
		if _, err := json.Marshal(e.ReviewedAt); err != nil {
			return ErrDescriptor
		}
	default:
		return ErrDescriptor
	}
	return nil
}

// ReviewEphemeral is a pure acknowledgement over a supplied descriptor. It
// cannot look up an ID, write a store, approve a tool or retry a request. A
// Standard episode requires a confirmed store transition instead. The native
// caller separately owns and validates the chat lifetime before applying this.
func ReviewEphemeral(e Episode, expectedID string, now time.Time) (Episode, error) {
	if e.Validate() != nil || e.Descriptor.ID != expectedID ||
		e.Descriptor.Retention != Ephemeral || e.Publication != InMemory {
		return Episode{}, ErrTransition
	}
	if e.ReviewState == Reviewed {
		return e, nil
	}
	if now.IsZero() || now.Before(e.Descriptor.CreatedAt) {
		return Episode{}, ErrTransition
	}
	reviewedAt := now.UTC()
	e.ReviewState = Reviewed
	e.ReviewedAt = &reviewedAt
	if e.Validate() != nil {
		return Episode{}, ErrTransition
	}
	return e, nil
}
