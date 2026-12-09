// Package writewindow stores a project's coordination state for push and land.
package writewindow

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Keep separate writer fences for ordinary, tokenized, and Mission-linked leases.
const (
	legacySchemaVersion = 2
	tokenSchemaVersion  = 3
	schemaVersion       = 4
)

// DefaultHoldTTL limits a new hold when the caller supplies no duration.
const DefaultHoldTTL = 2 * time.Hour

// State is the recorded write window state. A Held lease blocks a write
// until it expires or is released.
type State string

const (
	Open     State = "open"
	Held     State = "held"
	Released State = "released"
)

// Lease is the persisted state for one resolved project.
type Lease struct {
	Project       string    `json:"project"`
	MissionRef    string    `json:"mission_ref,omitempty"`
	State         State     `json:"state"`
	Reason        string    `json:"reason"`
	HolderSession string    `json:"holder_session,omitempty"`
	HeldAt        time.Time `json:"held_at,omitzero"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
	ExpiresAt     time.Time `json:"expires_at,omitzero"`
	// Expired is derived when the lease is read and is never stored.
	Expired         bool `json:"expired,omitempty"`
	holdTokenSHA256 string
}

var (
	// ErrHeld means the current hold must be released before it can be replaced.
	ErrHeld = errors.New("write window is held")
	// ErrNewerSchema means this build cannot safely use or change a newer lease.
	ErrNewerSchema = errors.New("write window was written by a newer Commandem")
)

// Store holds one file per project. Use the registered project name as the key.
type Store struct {
	dir string
	now func() time.Time
}

// New uses the supplied absolute directory for the lease files.
func New(dir string) Store { return Store{dir: dir, now: time.Now} }

// Default uses the configured Commandem support directory.
func Default() Store { return New(support.Path("write-windows")) }

type document struct {
	SchemaVersion int `json:"schema_version"`
	Lease
	HoldTokenSHA256 string `json:"hold_token_sha256,omitempty"`
}

// Read loads the lease. A missing or successfully quarantined lease returns
// the zero value. A readable newer lease can be observed without changing it.
func (s Store) Read(project string) (Lease, error) {
	return s.access(project, "", "", HoldOptions{}, store.Lock)
}

// Open records an available write window unless there is an active hold.
func (s Store) Open(project, reason string) (Lease, error) {
	return s.access(project, Open, reason, HoldOptions{}, store.Lock)
}

// Hold blocks writes and records why, unless there is already an active hold.
func (s Store) Hold(project, reason string) (Lease, error) {
	return s.HoldWithOptions(project, reason, HoldOptions{})
}

// Release records the end of a legacy or inactive window.
func (s Store) Release(project, reason string) (Lease, error) {
	return s.access(project, Released, reason, HoldOptions{}, store.Lock)
}

// HoldTokenized acquires a hold and returns its private release token only
// when the lease was successfully written.
func (s Store) HoldTokenized(project, reason string, opts HoldOptions) (Lease, string, error) {
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return Lease{}, "", fmt.Errorf("generate write window token: %w", err)
	}
	token := hex.EncodeToString(random[:])
	opts.token = token
	lease, err := s.HoldWithOptions(project, reason, opts)
	if err != nil {
		return lease, "", err
	}
	return lease, token, nil
}

// ReleaseTokenized releases the same active lease that issued token. A token
// cannot release an expired, replaced, missing, or legacy lease.
func (s Store) ReleaseTokenized(project, reason, token string) (Lease, error) {
	if len(token) != 64 {
		return Lease{}, errors.New("invalid write window hold token")
	}
	if _, err := hex.DecodeString(token); err != nil {
		return Lease{}, errors.New("invalid write window hold token")
	}
	return s.access(project, Released, reason, HoldOptions{token: token}, store.Lock)
}

func holdTokenDigest(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

// HoldOptions supplies the caller's known chat session and an optional TTL.
// A zero TTL selects DefaultHoldTTL.
type HoldOptions struct {
	HolderSession string
	MissionRef    string
	TTL           time.Duration
	token         string
}

// HoldWithOptions records a hold with the caller's supplied metadata.
func (s Store) HoldWithOptions(project, reason string, opts HoldOptions) (Lease, error) {
	if opts.MissionRef != "" {
		ref, ok := roadmap.ParseRef(opts.MissionRef)
		if !ok || ref.ID == "" || ref.Project != strings.TrimSpace(project) {
			return Lease{}, errors.New("write window hold needs a canonical Mission ref in its own project")
		}
	}
	if opts.TTL < 0 {
		return Lease{}, errors.New("write window hold TTL must be positive")
	}
	if opts.TTL == 0 {
		opts.TTL = DefaultHoldTTL
	}
	return s.access(project, Held, reason, opts, store.Lock)
}

func projectKey(project string) string { return strings.ToLower(strings.TrimSpace(project)) }

func (s Store) path(project string) (string, error) {
	key := projectKey(project)
	if key == "" {
		return "", errors.New("write window requires a project name")
	}
	if !filepath.IsAbs(s.dir) {
		return "", errors.New("write window requires an absolute state directory")
	}
	digest := sha256.Sum256([]byte(key))
	return filepath.Join(s.dir, fmt.Sprintf("%x.json", digest)), nil
}

// An empty next state makes this a read. Both reads and transitions take the
// same lock when a record is present because a read can quarantine corruption.
func (s Store) access(project string, next State, reason string, opts HoldOptions, lock func(string) (func(), error)) (Lease, error) {
	p, err := s.path(project)
	if err != nil {
		return Lease{}, err
	}
	writing := next != ""
	if err := support.GuardTestWrite(p); err != nil {
		return Lease{}, err
	}
	if writing {
		reason = strings.TrimSpace(reason)
		if reason == "" {
			return Lease{}, fmt.Errorf("write window %s requires a reason", next)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return Lease{}, err
		}
	}
	dir, err := os.Lstat(filepath.Dir(p))
	if !writing && errors.Is(err, os.ErrNotExist) {
		return Lease{}, nil
	}
	if err != nil {
		return Lease{}, err
	}
	if !dir.IsDir() {
		return Lease{}, fmt.Errorf("write window state path %s is not a directory", filepath.Dir(p))
	}
	if !writing {
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return Lease{}, nil
		} else if err != nil {
			return Lease{}, err
		}
	}

	unlock, err := lock(p)
	readOnly := false
	if err != nil {
		// A sandboxed chat may not create the lease's .lck file (write-windows/
		// is not one of its lane stores). A read then runs without the lock:
		// it never writes, and a corrupt lease is reported, not quarantined.
		// Transitions keep the lock requirement.
		if writing || !errors.Is(err, fs.ErrPermission) {
			return Lease{}, err
		}
		readOnly = true
		unlock = func() {}
	}
	defer unlock()
	current, err := load(p, project, writing, readOnly)
	if err != nil {
		return current, err
	}
	now := s.now().UTC()
	current.Expired = current.State == Held && !current.ExpiresAt.IsZero() && !now.Before(current.ExpiresAt)
	if !writing {
		return current, nil
	}
	active := current.State == Held && !current.Expired
	if active && next != Released {
		return current, heldError(current)
	}
	if next == Released {
		switch {
		case opts.token != "":
			if !active || subtle.ConstantTimeCompare([]byte(current.holdTokenSHA256), []byte(holdTokenDigest(opts.token))) != 1 {
				return current, errors.New("write window token does not match an active hold")
			}
		case active && current.holdTokenSHA256 != "":
			return current, errors.New("active write window requires its hold token")
		}
	}
	project = strings.TrimSpace(project)
	if next != Held && current.Project == project && current.State == next && current.Reason == reason {
		return current, nil
	}
	want := Lease{Project: project, State: next, Reason: reason, UpdatedAt: now}
	if next == Released {
		want.MissionRef = current.MissionRef
	}
	if next == Held {
		want.MissionRef = opts.MissionRef
		want.HolderSession = opts.HolderSession
		want.HeldAt = now
		want.ExpiresAt = now.Add(opts.TTL)
	}
	doc := document{SchemaVersion: legacySchemaVersion, Lease: want}
	if next == Held && opts.token != "" {
		doc.SchemaVersion = tokenSchemaVersion
		doc.HoldTokenSHA256 = holdTokenDigest(opts.token)
		want.holdTokenSHA256 = doc.HoldTokenSHA256
	}
	if want.MissionRef != "" {
		doc.SchemaVersion = schemaVersion
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return current, err
	}
	if err := store.WriteAtomic(p, data, 0o600); err != nil {
		return current, err
	}
	return want, nil
}

func load(path, project string, writing, readOnly bool) (Lease, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Lease{}, nil
	}
	if err != nil {
		return Lease{}, err
	}
	if !fi.Mode().IsRegular() {
		return Lease{}, fmt.Errorf("write window lease %s is not a regular file", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Lease{}, err
	}
	var header struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		if readOnly {
			return Lease{}, fmt.Errorf("corrupt write window %s (read without a lock): %w", path, err)
		}
		return quarantine(path, err)
	}
	newer := header.SchemaVersion > schemaVersion
	if newer && writing {
		return Lease{}, fmt.Errorf("%w (schema %d > %d)", ErrNewerSchema, header.SchemaVersion, schemaVersion)
	}
	var doc document
	err = json.Unmarshal(data, &doc)
	if err == nil {
		err = doc.validate(project)
	}
	if err == nil {
		doc.Lease.holdTokenSHA256 = doc.HoldTokenSHA256
		return doc.Lease, nil
	}
	if newer {
		return Lease{}, fmt.Errorf("%w (schema %d): %v", ErrNewerSchema, header.SchemaVersion, err)
	}
	if readOnly {
		return Lease{}, fmt.Errorf("corrupt write window %s (read without a lock): %w", path, err)
	}
	return quarantine(path, err)
}

func (d document) validate(project string) error {
	if d.SchemaVersion < 1 {
		return errors.New("missing or invalid schema_version")
	}
	if projectKey(d.Project) != projectKey(project) {
		return errors.New("project does not match the lease key")
	}
	if strings.TrimSpace(d.Reason) == "" {
		return errors.New("missing reason")
	}
	switch d.State {
	case Open, Held, Released:
		return nil
	default:
		return fmt.Errorf("unknown state %q", d.State)
	}
}

func quarantine(path string, cause error) (Lease, error) {
	saved, err := store.QuarantineCorrupt(path)
	if err != nil {
		return Lease{}, fmt.Errorf("corrupt write window (%v): %w", cause, err)
	}
	log.Warnf("writewindow: corrupt lease %s quarantined to %s: %v", path, saved, cause)
	return Lease{}, nil
}
