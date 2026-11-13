package journal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const Version = 1
const MaxLine = 64 << 10
const (
	SegmentOpened     = "journal.segment_opened"
	TornTail          = "journal.torn_tail"
	CheckRunCompleted = "check.run_completed"
	OwnerSeen         = "owner.seen"
	OwnerDismissed    = "owner.dismissed"
)

var (
	ErrUnknownType         = errors.New("unknown journal event type")
	ErrReservedType        = errors.New("journal event type is reserved")
	ErrProofNotSupported   = errors.New("journal proof verification is not supported")
	ErrInvalidEvent        = errors.New("invalid journal event")
	ErrSuppressedIncognito = errors.New("journal writes are suppressed in incognito/strict mode")
	ErrTestOrigin          = errors.New("test harness cannot write the default journal")
	ErrLockUnavailable     = errors.New("journal lock unavailable")
	ErrLockBusy            = errors.New("journal lock budget exhausted")
	ErrClockBehindSeal     = errors.New("journal clock is behind the newest sealed segment")
	ErrSyncMayPersist      = errors.New("journal sync failed; bytes may already be on disk")
)

var ErrIncompleteHeader = errors.New("journal segment has no complete opening header; preserve it and run journal verify before manual repair")

type Subject struct {
	Project      string `json:"project"`
	Run          string `json:"run"`
	Mission      string `json:"mission"`
	Check        string `json:"check"`
	Verification string `json:"verification"`
}
type Proof struct {
	Method string `json:"method"`
	KeyID  string `json:"key_id"`
	Sig    string `json:"sig"`
}
type Actor struct {
	Kind  string `json:"kind"`
	Basis string `json:"basis"`
	Proof *Proof `json:"proof"`
}
type Origin struct {
	Binary string `json:"binary"`
	PID    int    `json:"pid"`
	Test   bool   `json:"test"`
}
type Event struct {
	V       int             `json:"v"`
	ID      string          `json:"id"`
	TS      time.Time       `json:"ts"`
	Type    string          `json:"type"`
	Origin  Origin          `json:"origin"`
	Subject Subject         `json:"subject"`
	Actor   Actor           `json:"actor"`
	Idem    string          `json:"idem"`
	Payload json.RawMessage `json:"payload"`
	Raw     json.RawMessage `json:"-"`
}
type Ref struct {
	Segment string `json:"segment"`
	Offset  int64  `json:"offset"`
}
type Cursor = Ref

type Journal struct {
	AdmitSubject SubjectAdmission
	RefusalSink  func(Refusal)
	Dir          string
	ops          *fsOps
	now          func() time.Time
}

func Default() *Journal { return &Journal{Dir: support.InspectionPath("journal")} }
func (j *Journal) clock() time.Time {
	if j.now != nil {
		return j.now().UTC()
	}
	return time.Now().UTC()
}
func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "e-" + hex.EncodeToString(b[:]), nil
}
func binaryVersion() string {
	if b, ok := debug.ReadBuildInfo(); ok {
		if b.Main.Version != "" {
			return b.Main.Version
		}
	}
	return "dev"
}
func Confirmed(Event) bool { return false }
func (j *Journal) Append(ctx context.Context, e Event) (Ref, error) {
	refs, err := j.AppendBatch(ctx, []Event{e})
	if err != nil {
		return Ref{}, err
	}
	return refs[0], nil
}
func (j *Journal) segmentPath() string {
	return filepath.Join(j.Dir, j.clock().Format("2006-01")+".jsonl")
}
func knownType(t string) bool {
	switch t {
	case SegmentOpened, TornTail, CheckRunCompleted, OwnerSeen, OwnerDismissed:
		return true
	}
	return false
}
func reservedType(t string) bool {
	switch t {
	case "owner.accepted", "check.accepted", "mission.comment", "journal.excised":
		return true
	}
	return false
}
func (j *Journal) prepare(e Event) (Event, error) {
	if len(e.Raw) != 0 {
		return e, fmt.Errorf("%w: raw reader envelopes cannot be appended", ErrInvalidEvent)
	}
	if reservedType(e.Type) {
		return e, ErrReservedType
	}
	if !knownType(e.Type) {
		return e, ErrUnknownType
	}
	if e.Actor.Proof != nil {
		return e, ErrProofNotSupported
	}
	if e.V != 0 && e.V != Version {
		return e, fmt.Errorf("%w: unsupported envelope version", ErrInvalidEvent)
	}
	e.V = Version
	if e.ID == "" {
		id, err := newID()
		if err != nil {
			return e, err
		}
		e.ID = id
	}
	if len(e.ID) != 18 || e.ID[:2] != "e-" {
		return e, fmt.Errorf("%w: invalid id", ErrInvalidEvent)
	}
	if _, err := hex.DecodeString(e.ID[2:]); err != nil {
		return e, fmt.Errorf("%w: invalid id", ErrInvalidEvent)
	}
	if e.TS.IsZero() {
		e.TS = j.clock()
	}
	e.TS = e.TS.UTC()
	if e.Actor.Kind == "owner" {
		return e, fmt.Errorf("%w: owner attribution needs a later proof stage", ErrProofNotSupported)
	}
	if e.Actor.Kind == "" {
		e.Actor.Kind = "commandem"
		if e.Type == OwnerSeen || e.Type == OwnerDismissed {
			e.Actor.Kind = "unknown"
		}
	}
	if e.Actor.Kind != "commandem" && e.Actor.Kind != "agent" && e.Actor.Kind != "unknown" {
		return e, fmt.Errorf("%w: actor kind", ErrInvalidEvent)
	}
	if e.Actor.Basis == "" {
		e.Actor.Basis = "none"
	}
	if e.Actor.Basis != "none" {
		return e, fmt.Errorf("%w: unsupported actor basis", ErrProofNotSupported)
	}
	if e.Type == OwnerSeen || e.Type == OwnerDismissed {
		if e.Subject.Project == "" || e.Subject.Run == "" {
			return e, fmt.Errorf("%w: a run and project are required", ErrInvalidEvent)
		}
		if e.Idem == "" {
			e.Idem = e.Type + ":" + e.Subject.Run
		}
	}
	if e.Type == CheckRunCompleted && (e.Subject.Project == "" || e.Subject.Verification == "") {
		return e, fmt.Errorf("%w: project and verification are required", ErrInvalidEvent)
	}
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage(`{}`)
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(e.Payload, &body) != nil || body == nil {
		return e, fmt.Errorf("%w: payload must be an object", ErrInvalidEvent)
	}
	if e.Type == OwnerSeen || e.Type == OwnerDismissed {
		var err error
		e.Payload, err = normalizeOwnerPayload(e.Payload)
		if err != nil {
			return e, err
		}
	}
	if e.Type == CheckRunCompleted && len(e.Payload) > 48<<10 {
		return e, fmt.Errorf("%w: verification payload exceeds 48 KiB", ErrInvalidEvent)
	}
	e.Origin = Origin{Binary: e.Origin.Binary, PID: os.Getpid(), Test: j.fs().testOrigin()}
	if e.Origin.Binary == "" {
		e.Origin.Binary = binaryVersion()
	}
	b, err := json.Marshal(e)
	if err != nil {
		return e, err
	}
	if len(b)+1 > MaxLine {
		return e, fmt.Errorf("%w: event exceeds 64 KiB", ErrInvalidEvent)
	}
	return e, nil
}

// MarshalJSON preserves unknown reader envelopes; prepare refuses them as writes.
func (e Event) MarshalJSON() ([]byte, error) {
	if len(e.Raw) != 0 {
		if !json.Valid(e.Raw) {
			return nil, fmt.Errorf("invalid raw reader envelope")
		}
		return append([]byte(nil), e.Raw...), nil
	}
	type wire Event
	return json.Marshal(wire(e))
}
