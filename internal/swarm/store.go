package swarm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Store persists one file per swarm under a directory: <dir>/<id>.json, each
// guarded by its own flock (<id>.json.lck). Per-swarm files (the internal/steer
// precedent) mean a corrupt record quarantines ONLY itself, and a control on
// one swarm never contends with another swarm's launcher.
type Store struct{ dir string }

// DefaultDir is <support>/swarms.
func DefaultDir() string { return support.Path("swarms") }

// Open returns the store at DefaultDir.
func Open() *Store { return &Store{dir: DefaultDir()} }

// OpenAt returns a store rooted at dir (tests, alternate homes).
func OpenAt(dir string) *Store { return &Store{dir: dir} }

// Dir is the directory holding the records.
func (st *Store) Dir() string { return st.dir }

func (st *Store) path(id string) (string, error) {
	if !IsID(id) {
		return "", fmt.Errorf("%w: %q is not a swarm id", ErrNotFound, id)
	}
	return filepath.Join(st.dir, id+".json"), nil
}

// Create persists a NEW record. Refuses an id that already exists (ErrExists)
// or is malformed. The record is bounded and stamped with the current schema.
func (st *Store) Create(s *Swarm) error {
	p, err := st.path(s.ID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return fmt.Errorf("swarm: mkdir %s: %w", st.dir, err)
	}
	return store.WithLock(p, func() error {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%w: %s", ErrExists, s.ID)
		}
		return write(p, s)
	})
}

// Load reads one record. A corrupt record is quarantined to <id>.json.corrupt
// (its bytes survive for recovery) and reported as ErrNotFound -- never
// returned empty for a caller to save over. A newer-schema record reads fine
// (unknown fields are ignored); only writes are refused.
func (st *Store) Load(id string) (*Swarm, error) {
	p, err := st.path(id)
	if err != nil {
		return nil, err
	}
	return read(p)
}

// Update runs fn against the freshly reloaded record under the record's lock
// and writes it back atomically. Refuses (ErrNewerSchema) to rewrite a record
// a newer commandem wrote. If fn returns an error nothing is written.
func (st *Store) Update(id string, fn func(*Swarm) error) error {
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
			return err
		}
		return write(p, s)
	})
}

// List returns every readable record, newest first (CreatedAt, then id). A
// corrupt record is quarantined and skipped; a missing directory is empty.
func (st *Store) List() ([]*Swarm, error) {
	entries, err := os.ReadDir(st.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("swarm: list %s: %w", st.dir, err)
	}
	var out []*Swarm
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !IsID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		s, err := read(filepath.Join(st.dir, name))
		if err != nil {
			continue // quarantined or vanished; read already logged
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

// Resolve finds a record by exact id, then unique id prefix, then unique name
// (case-insensitive) -- the resolveProject ladder applied to swarms. An
// ambiguous reference is ErrAmbiguous naming every candidate.
func (st *Store) Resolve(ref string) (*Swarm, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("%w: empty reference", ErrNotFound)
	}
	if IsID(ref) {
		if s, err := st.Load(ref); err == nil {
			return s, nil
		}
	}
	all, err := st.List()
	if err != nil {
		return nil, err
	}
	pick := func(match func(*Swarm) bool) ([]*Swarm, []string) {
		var hits []*Swarm
		var ids []string
		for _, s := range all {
			if match(s) {
				hits = append(hits, s)
				ids = append(ids, s.ID)
			}
		}
		return hits, ids
	}
	for _, match := range []func(*Swarm) bool{
		func(s *Swarm) bool { return strings.HasPrefix(s.ID, ref) },
		func(s *Swarm) bool { return s.Name != "" && strings.EqualFold(s.Name, ref) },
	} {
		hits, ids := pick(match)
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		default:
			return nil, fmt.Errorf("%w %q matches %d swarms: %s", ErrAmbiguous, ref, len(hits), strings.Join(ids, ", "))
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrNotFound, ref)
}

func read(p string) (*Swarm, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(p))
	}
	if err != nil {
		return nil, fmt.Errorf("swarm: read %s: %w", p, err)
	}
	var s Swarm
	if err := json.Unmarshal(b, &s); err != nil || !IsID(s.ID) {
		if err == nil {
			err = fmt.Errorf("missing or malformed id %q", s.ID)
		}
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("swarm: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("swarm: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return nil, fmt.Errorf("%w: %s was corrupt and is quarantined", ErrNotFound, filepath.Base(p))
	}
	if s.Workers == nil {
		s.Workers = []Worker{}
	}
	return &s, nil
}

func write(p string, s *Swarm) error {
	s.SchemaVersion = CurrentSchemaVersion
	s.Bound()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("swarm: encode %s: %w", s.ID, err)
	}
	return store.WriteAtomic(p, b, 0o600)
}

// MaxReadOnlyBytes bounds only the selected-record observation path. This is
// a new inspection limit, not a size ceiling on legacy store reads or writes.
const MaxReadOnlyBytes = 16 << 20

// LoadReadOnly observes one exact full ID without scanning or changing the
// store. Unknown fields and future schemas remain untouched on disk; callers
// translating records must separately enforce their schema-admission policy.
// This does not provide a concurrent snapshot or a parent-path race guarantee.
func (st *Store) LoadReadOnly(id string) (*Swarm, error) {
	if !IsID(id) {
		return nil, fmt.Errorf("%w: read_only_invalid_id", ErrNotFound)
	}
	p := filepath.Join(st.dir, id+".json")
	before, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: read_only_missing_record", ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read_only_unavailable", ErrNotFound)
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: read_only_nonregular", ErrNotFound)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, fmt.Errorf("%w: read_only_unavailable", ErrNotFound)
	}
	current, statErr := f.Stat()
	if statErr != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) {
		_ = f.Close()
		return nil, fmt.Errorf("%w: read_only_identity_changed", ErrNotFound)
	}
	result, readErr := decodeReadOnlySwarm(f, id)
	closeErr := f.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, fmt.Errorf("%w: read_only_unavailable", ErrNotFound)
	}
	return result, nil
}

func decodeReadOnlySwarm(r io.Reader, id string) (*Swarm, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxReadOnlyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read_only_unavailable", ErrNotFound)
	}
	if len(data) > MaxReadOnlyBytes {
		return nil, fmt.Errorf("%w: read_only_size", ErrNotFound)
	}
	var s Swarm
	if err := json.Unmarshal(data, &s); err != nil || !IsID(s.ID) {
		return nil, fmt.Errorf("%w: read_only_invalid_record", ErrNotFound)
	}
	if s.ID != id {
		return nil, fmt.Errorf("%w: read_only_identity_mismatch", ErrNotFound)
	}
	if s.Workers == nil {
		s.Workers = []Worker{}
	}
	return &s, nil
}
