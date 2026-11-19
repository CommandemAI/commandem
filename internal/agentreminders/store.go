// Package agentreminders owns one-shot, project-agent-owned notification state.
// A durable claim precedes an external send; claimed records are never retried
// automatically because a crash cannot prove whether that send took effect.
package agentreminders

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/filelock"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	CurrentSchemaVersion = 1
	MaxRecords           = 1024
	MaxFileBytes         = 2 << 20
	MaxTextRunes         = 1024
	Pending              = "pending"
	Claimed              = "delivery_unknown"
	Delivered            = "delivered"
	Failed               = "failed"
	Cancelled            = "cancelled"
)

var ErrNewerSchema = errors.New("owned reminders use a newer schema; incompatible data is unknown and writes are refused")

type Reminder struct {
	ID          string     `json:"id"`
	Project     string     `json:"project"`
	ProjectRoot string     `json:"project_root"`
	Owner       string     `json:"owner"`
	Mission     string     `json:"mission,omitempty"`
	Text        string     `json:"text"`
	DueAt       time.Time  `json:"due_at"`
	CreatedAt   time.Time  `json:"created_at"`
	State       string     `json:"state"`
	ClaimedAt   *time.Time `json:"claimed_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	CancelledAt *time.Time `json:"cancelled_at,omitempty"`
	Reason      string     `json:"reason,omitempty"`
}

type document struct {
	SchemaVersion int        `json:"schema_version"`
	Reminders     []Reminder `json:"reminders"`
}

type Store struct {
	path             string
	write            func(string, []byte) error // injected storage failure in tests only
	beforeQuarantine func()                     // unexported exclusion probe; production always nil
}

func New(path string) *Store { return &Store{path: path, write: writeAtomic} }
func Default() *Store        { return New(support.Path("owned_reminders.json")) }

// List creates no missing file. Corruption is quarantined rather than silently
// overwritten; callers receive the error so they do not mistake damage for an
// empty set of reminders. A subsequent explicit mutation may start fresh.
func (s *Store) List() ([]Reminder, error) {
	// A missing store remains a no-create read. Existing-file reads may
	// quarantine, so they must share the required mutation lock.
	if s.path == "" {
		return nil, errors.New("cannot resolve owned reminder store")
	}
	if info, err := os.Lstat(s.path); errors.Is(err, os.ErrNotExist) {
		return []Reminder{}, nil
	} else if err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, errors.New("owned reminder store must be a regular file")
	}
	if err := support.GuardTestWrite(s.path); err != nil {
		return nil, err
	}
	unlock, err := strictLock(s.path + ".lck")
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, err := s.read()
	if err != nil {
		return nil, err
	}
	rows := append([]Reminder{}, d.Reminders...)
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].DueAt.Equal(rows[j].DueAt) {
			return rows[i].ID < rows[j].ID
		}
		return rows[i].DueAt.Before(rows[j].DueAt)
	})
	return rows, nil
}

func validate(r Reminder) error {
	if strings.TrimSpace(r.Project) == "" || strings.TrimSpace(r.Project) != r.Project || !filepath.IsAbs(r.ProjectRoot) {
		return errors.New("owned reminder requires a project and absolute project root")
	}
	if !agentdef.IsSlug(r.Owner) {
		return errors.New("owned reminder requires a valid project agent slug")
	}
	if r.Mission != "" && (!strings.HasPrefix(r.Mission, "m-") || strings.ContainsAny(r.Mission, " \t\r\n/\\")) {
		return errors.New("owned reminder Mission must be an m-id")
	}
	if strings.TrimSpace(r.Text) == "" || !utf8.ValidString(r.Text) || utf8.RuneCountInString(r.Text) > MaxTextRunes {
		return errors.New("owned reminder text must contain 1-1024 Unicode characters")
	}
	for _, c := range r.Text {
		if unicode.IsControl(c) || c == '\u2028' || c == '\u2029' {
			return errors.New("owned reminder text must be one line without control characters")
		}
	}
	if r.DueAt.IsZero() {
		return errors.New("owned reminder requires a due time")
	}
	return nil
}

func (s *Store) Add(r Reminder, now time.Time) (Reminder, error) {
	if err := validate(r); err != nil {
		return Reminder{}, err
	}
	if !r.DueAt.After(now) {
		return Reminder{}, errors.New("owned reminder due time must be in the future")
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return Reminder{}, err
	}
	r.ID = "owned:" + hex.EncodeToString(token[:])
	r.CreatedAt = now.UTC()
	r.DueAt = r.DueAt.UTC()
	r.State = Pending
	r.ClaimedAt = nil
	r.CompletedAt = nil
	r.CancelledAt = nil
	r.Reason = ""
	err := s.mutate(func(d *document) (bool, error) {
		if len(d.Reminders) >= MaxRecords {
			return false, errors.New("owned reminder store is full; no records were removed")
		}
		d.Reminders = append(d.Reminders, r)
		return true, nil
	})
	return r, err
}

// Cancel is idempotent for known records, including delivered/failed/unknown
// ones. It does not retract an external attempt already admitted by Claim.
func (s *Store) Cancel(id string, now time.Time) error {
	return s.mutate(func(d *document) (bool, error) {
		for i := range d.Reminders {
			r := &d.Reminders[i]
			if r.ID == id {
				if r.State == Cancelled {
					return false, nil
				}
				r.State = Cancelled
				t := now.UTC()
				r.CancelledAt = &t
				return true, nil
			}
		}
		return false, errors.New("unknown owned reminder id")
	})
}

// Claim is the only admission point. It persists before returning admitted=true.
// A claimed record is intentionally not reclaimable after restart.
func (s *Store) Claim(id string, now time.Time) (Reminder, bool, error) {
	var claimed Reminder
	admitted := false
	err := s.mutate(func(d *document) (bool, error) {
		for i := range d.Reminders {
			r := &d.Reminders[i]
			if r.ID == id {
				if r.State != Pending || r.DueAt.After(now) {
					return false, nil
				}
				r.State = Claimed
				t := now.UTC()
				r.ClaimedAt = &t
				claimed = *r
				admitted = true
				return true, nil
			}
		}
		return false, nil
	})
	if err != nil {
		return Reminder{}, false, err
	}
	return claimed, admitted, nil
}

func (s *Store) complete(id string, now time.Time, reason string) error {
	return s.mutate(func(d *document) (bool, error) {
		for i := range d.Reminders {
			r := &d.Reminders[i]
			if r.ID == id {
				// A concurrent cancellation remains authoritative. Outcome metadata
				// is still retained: cancellation cannot unsend an admitted attempt.
				if r.State != Claimed && r.State != Cancelled {
					return false, errors.New("owned reminder has no admitted attempt")
				}
				if r.State != Cancelled {
					r.State = Delivered
					if reason != "" {
						r.State = Failed
					}
				}
				t := now.UTC()
				r.CompletedAt = &t
				r.Reason = reason
				return true, nil
			}
		}
		return false, errors.New("owned reminder disappeared after claim")
	})
}

func (s *Store) mutate(change func(*document) (bool, error)) error {
	if s.path == "" {
		return errors.New("cannot resolve owned reminder store")
	}
	if err := support.GuardTestWrite(s.path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	unlock, err := strictLock(s.path + ".lck")
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.read()
	if err != nil {
		return err
	}
	if d.SchemaVersion > CurrentSchemaVersion {
		return ErrNewerSchema
	}
	changed, err := change(&d)
	if err != nil || !changed {
		return err
	}
	d.SchemaVersion = CurrentSchemaVersion
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > MaxFileBytes {
		return errors.New("owned reminder store exceeds size bound")
	}
	return s.write(s.path, append(b, '\n'))
}

func (s *Store) read() (document, error) {
	d := document{SchemaVersion: CurrentSchemaVersion, Reminders: []Reminder{}}
	if s.path == "" {
		return d, errors.New("cannot resolve owned reminder store")
	}
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if !info.Mode().IsRegular() {
		return d, errors.New("owned reminder store must be a regular file")
	}
	f, err := os.Open(s.path)
	if err != nil {
		return d, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		f.Close()
		return d, errors.New("owned reminder store changed while opening")
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		return d, err
	}
	if len(b) > MaxFileBytes {
		return d, errors.New("owned reminder store exceeds size bound")
	}
	quarantine := func() (document, error) {
		if e := support.GuardTestWrite(s.path); e != nil {
			return d, e
		}
		current, e := os.Lstat(s.path)
		if e != nil || !os.SameFile(opened, current) {
			return d, errors.New("owned reminder store changed before quarantine")
		}
		if s.beforeQuarantine != nil {
			s.beforeQuarantine()
		}
		if _, e := store.QuarantineCorrupt(s.path); e != nil {
			return d, fmt.Errorf("owned reminder corruption quarantine failed: %w", e)
		}
		return d, errors.New("owned reminder store was corrupt and quarantined; original bytes preserved")
	}
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(b, &header); err != nil {
		return quarantine()
	}
	var parsed document
	if err = json.Unmarshal(b, &parsed); err != nil {
		// A future producer changing an existing field's type is outside
		// additive compatibility. Still preserve it defensively as opaque,
		// never quarantine it using this binary's older field decoder.
		if header.SchemaVersion > CurrentSchemaVersion {
			return document{SchemaVersion: header.SchemaVersion}, ErrNewerSchema
		}
		return quarantine()
	}
	d = parsed
	if d.SchemaVersion > CurrentSchemaVersion && len(d.Reminders) > MaxRecords {
		// Additive future count growth must not be quarantined by an older
		// binary's smaller operational cap. Do not claim an empty listing.
		return document{SchemaVersion: d.SchemaVersion}, ErrNewerSchema
	}
	if d.SchemaVersion < 1 || len(d.Reminders) > MaxRecords {
		return quarantine()
	}
	// Future data is inspectable but never eligible for Claim/mutation.
	if d.SchemaVersion <= CurrentSchemaVersion {
		seen := map[string]bool{}
		for _, r := range d.Reminders {
			if err := validate(r); err != nil {
				return quarantine()
			}
			if !validID(r.ID) || seen[r.ID] {
				return quarantine()
			}
			seen[r.ID] = true
			switch r.State {
			case Pending, Claimed, Delivered, Failed, Cancelled:
			default:
				return quarantine()
			}
		}
	}
	return d, nil
}

func validID(id string) bool {
	if !strings.HasPrefix(id, "owned:") || len(id) != 38 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimPrefix(id, "owned:"))
	return err == nil
}

func strictLock(path string) (func(), error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("owned reminder lock must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	current, e := os.Lstat(path)
	if err != nil || e != nil || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		f.Close()
		return nil, errors.New("owned reminder lock changed while opening")
	}
	if err := filelock.Lock(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = filelock.Unlock(f); _ = f.Close() }, nil
}

func writeAtomic(path string, b []byte) error {
	if err := support.GuardTestWrite(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".owned-reminders-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	owned, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	defer func() {
		if current, e := os.Lstat(tmp); e == nil && os.SameFile(owned, current) {
			_ = os.Remove(tmp)
		}
	}()
	n, err := f.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	current, err := os.Lstat(tmp)
	if err != nil || !os.SameFile(owned, current) {
		return errors.New("owned reminder temporary identity changed before publication")
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
