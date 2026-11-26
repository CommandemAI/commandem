// Package writewindow stores a project's coordination state for push and land.
package writewindow

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const schemaVersion = 1

// State is the current write window state. Only Held blocks a write.
type State string

const (
	Open     State = "open"
	Held     State = "held"
	Released State = "released"
)

// Lease is the persisted state for one resolved project.
type Lease struct {
	Project string `json:"project"`
	State   State  `json:"state"`
	Reason  string `json:"reason"`
}

var (
	// ErrHeld means the current hold must be released before it can be replaced.
	ErrHeld = errors.New("write window is held")
	// ErrNewerSchema means this build cannot safely use or change a newer lease.
	ErrNewerSchema = errors.New("write window was written by a newer Commandem")
)

// Store holds one file per project. Use the registered project name as the key.
type Store struct{ dir string }

// New uses the supplied absolute directory for the lease files.
func New(dir string) Store { return Store{dir: dir} }

// Default uses the configured Commandem support directory.
func Default() Store { return New(support.Path("write-windows")) }

type document struct {
	SchemaVersion int `json:"schema_version"`
	Lease
}

// Read loads the lease. A missing or successfully quarantined lease returns
// the zero value. A readable newer lease can be observed without changing it.
func (s Store) Read(project string) (Lease, error) {
	return s.access(project, "", "")
}

// Open records an available write window unless there is an active hold.
func (s Store) Open(project, reason string) (Lease, error) {
	return s.access(project, Open, reason)
}

// Hold blocks writes and records why, unless there is already an active hold.
func (s Store) Hold(project, reason string) (Lease, error) {
	return s.access(project, Held, reason)
}

// Release records the end of the window and clears any active hold.
func (s Store) Release(project, reason string) (Lease, error) {
	return s.access(project, Released, reason)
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
func (s Store) access(project string, next State, reason string) (Lease, error) {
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

	unlock, err := store.Lock(p)
	if err != nil {
		return Lease{}, err
	}
	defer unlock()
	current, err := load(p, project, writing)
	if err != nil || !writing {
		return current, err
	}
	if current.State == Held && next != Released {
		return current, fmt.Errorf("%w for %q: %s", ErrHeld, current.Project, current.Reason)
	}
	want := Lease{Project: strings.TrimSpace(project), State: next, Reason: reason}
	if current == want {
		return current, nil
	}
	data, err := json.Marshal(document{SchemaVersion: schemaVersion, Lease: want})
	if err != nil {
		return current, err
	}
	if err := store.WriteAtomic(p, data, 0o600); err != nil {
		return current, err
	}
	return want, nil
}

func load(path, project string, writing bool) (Lease, error) {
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
		return doc.Lease, nil
	}
	if newer {
		return Lease{}, fmt.Errorf("%w (schema %d): %v", ErrNewerSchema, header.SchemaVersion, err)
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
