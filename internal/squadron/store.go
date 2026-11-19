package squadron

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Store persists one file per squadron: <dir>/<id>.json, each guarded by its
// own flock (<id>.json.lck). A corrupt record quarantines only itself and one
// squadron never contends with another (the swarm store precedent).
type Store struct{ dir string }

// DefaultDir is <support>/squadrons.
func DefaultDir() string { return support.Path("squadrons") }

// Open returns the store at DefaultDir.
func Open() *Store { return &Store{dir: DefaultDir()} }

// OpenAt returns a store rooted at dir (tests).
func OpenAt(dir string) *Store { return &Store{dir: dir} }

// Dir is the directory holding the records.
func (st *Store) Dir() string { return st.dir }

func (st *Store) path(id string) (string, error) {
	if !IsID(id) {
		return "", fmt.Errorf("%w: %q is not a squadron id", ErrNotFound, id)
	}
	return filepath.Join(st.dir, id+".json"), nil
}

// Create persists a NEW record; ErrExists if the id is taken.
func (st *Store) Create(s *Squadron) error {
	p, err := st.path(s.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return fmt.Errorf("squadron: mkdir %s: %w", st.dir, err)
	}
	return store.WithLock(p, func() error {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%w: %s", ErrExists, s.ID)
		}
		return write(p, s)
	})
}

// Load reads one record. A corrupt file is quarantined to <id>.json.corrupt and
// reported as ErrNotFound (read as empty), never returned for a caller to save
// over. A newer-schema record reads fine; only writes are refused.
func (st *Store) Load(id string) (*Squadron, error) {
	p, err := st.path(id)
	if err != nil {
		return nil, err
	}
	return read(p)
}

// Update runs fn against the freshly reloaded record under its lock and writes
// it back atomically. It refuses (ErrNewerSchema) to rewrite a record a newer
// commandem wrote, and writes nothing when fn returns an error. fn may return
// ErrSkipWrite to leave the file untouched with no error.
func (st *Store) Update(id string, fn func(*Squadron) error) error {
	p, err := st.path(id)
	if err != nil {
		return err
	}
	return store.WithLock(p, func() error {
		s, err := read(p)
		if err != nil {
			return err
		}
		if s.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("%w (v%d > v%d): refusing to rewrite %s; run `commandem update`",
				ErrNewerSchema, s.SchemaVersion, CurrentSchemaVersion, id)
		}
		if err := fn(s); err != nil {
			if errors.Is(err, ErrSkipWrite) {
				return nil
			}
			return err
		}
		return write(p, s)
	})
}

// ErrSkipWrite is returned by an Update callback to skip persisting.
var ErrSkipWrite = errNoChange

// List returns every readable record, newest first. Corrupt files are
// quarantined and skipped; a missing directory is empty.
func (st *Store) List() ([]*Squadron, error) {
	entries, err := os.ReadDir(st.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("squadron: list %s: %w", st.dir, err)
	}
	var out []*Squadron
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !IsID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		s, err := read(filepath.Join(st.dir, name))
		if err != nil {
			continue
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// Resolve finds a record by exact id, then unique id prefix.
func (st *Store) Resolve(ref string) (*Squadron, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("%w: empty reference", ErrNotFound)
	}
	if IsID(ref) {
		return st.Load(ref)
	}
	all, err := st.List()
	if err != nil {
		return nil, err
	}
	var hits []*Squadron
	for _, s := range all {
		if strings.HasPrefix(s.ID, ref) {
			hits = append(hits, s)
		}
	}
	switch len(hits) {
	case 0:
		return nil, fmt.Errorf("%w: %q", ErrNotFound, ref)
	case 1:
		return hits[0], nil
	}
	ids := make([]string, len(hits))
	for i, h := range hits {
		ids[i] = h.ID
	}
	return nil, fmt.Errorf("%w %q matches %d squadrons: %s", ErrAmbiguous, ref, len(hits), strings.Join(ids, ", "))
}

func read(p string) (*Squadron, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(p))
	}
	if err != nil {
		return nil, fmt.Errorf("squadron: read %s: %w", p, err)
	}
	var s Squadron
	if err := json.Unmarshal(b, &s); err != nil || !IsID(s.ID) {
		if err == nil {
			err = fmt.Errorf("missing or malformed id %q", s.ID)
		}
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("squadron: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("squadron: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return nil, fmt.Errorf("%w: %s was corrupt and is quarantined", ErrNotFound, filepath.Base(p))
	}
	if s.Members == nil {
		s.Members = []Member{}
	}
	return &s, nil
}

func write(p string, s *Squadron) error {
	s.SchemaVersion = CurrentSchemaVersion
	s.Bound()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("squadron: encode %s: %w", s.ID, err)
	}
	return store.WriteAtomic(p, b, 0o600)
}
