package operation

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

// Store persists one file per operation under a directory: <dir>/<id>.json,
// each guarded by its own flock (<id>.json.lck) -- the exact internal/swarm
// Store pattern (itself the internal/steer precedent), so a corrupt record
// quarantines only itself and a control on one operation never contends with
// another's scheduler tick.
type Store struct{ dir string }

// DefaultDir is <support>/operations.
func DefaultDir() string { return support.Path("operations") }

// Open returns the store at DefaultDir.
func Open() *Store { return &Store{dir: DefaultDir()} }

// OpenAt returns a store rooted at dir (tests, alternate homes).
func OpenAt(dir string) *Store { return &Store{dir: dir} }

// Dir is the directory holding the records.
func (st *Store) Dir() string { return st.dir }

func (st *Store) path(id string) (string, error) {
	if !IsID(id) {
		return "", fmt.Errorf("%w: %q is not an operation id", ErrNotFound, id)
	}
	return filepath.Join(st.dir, id+".json"), nil
}

// Create persists a NEW record. Refuses an id that already exists (ErrExists),
// a malformed id, or a structurally invalid record (Validate). The record is
// bounded and stamped with the current schema before the write.
func (st *Store) Create(c *Operation) error {
	p, err := st.path(c.ID)
	if err != nil {
		return err
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return fmt.Errorf("operation: mkdir %s: %w", st.dir, err)
	}
	return store.WithLock(p, func() error {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%w: %s", ErrExists, c.ID)
		}
		return write(p, c)
	})
}

// Load reads one record. A corrupt record is quarantined to <id>.json.corrupt
// (its bytes survive for recovery) and reported as ErrNotFound -- never
// returned empty for a caller to save over. A newer-schema record reads fine
// (unknown fields are ignored); only writes are refused.
func (st *Store) Load(id string) (*Operation, error) {
	p, err := st.path(id)
	if err != nil {
		return nil, err
	}
	return read(p)
}

// Update runs fn against the freshly reloaded record under the record's lock
// and writes it back atomically. Refuses (ErrNewerSchema) to rewrite a record
// a newer commandem wrote, and refuses a structurally invalid result
// (Validate) before anything touches disk. If fn returns an error nothing is
// written.
func (st *Store) Update(id string, fn func(*Operation) error) error {
	p, err := st.path(id)
	if err != nil {
		return err
	}
	return store.WithLock(p, func() error {
		c, err := read(p)
		if err != nil {
			return err
		}
		if c.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("%w (v%d > v%d): refusing to rewrite %s; run `commandem update`",
				ErrNewerSchema, c.SchemaVersion, CurrentSchemaVersion, id)
		}
		if err := fn(c); err != nil {
			return err
		}
		if err := c.Validate(); err != nil {
			return err
		}
		return write(p, c)
	})
}

// List returns every readable record, newest first (CreatedAt, then id). A
// corrupt record is quarantined and skipped; a missing directory is empty.
func (st *Store) List() ([]*Operation, error) {
	entries, err := os.ReadDir(st.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("operation: list %s: %w", st.dir, err)
	}
	var out []*Operation
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !IsID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		c, err := read(filepath.Join(st.dir, name))
		if err != nil {
			continue // quarantined or vanished; read already logged
		}
		out = append(out, c)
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
// (case-insensitive) -- the resolveProject/swarm ladder applied to
// operations. An ambiguous reference is ErrAmbiguous naming every candidate.
func (st *Store) Resolve(ref string) (*Operation, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, fmt.Errorf("%w: empty reference", ErrNotFound)
	}
	if IsID(ref) {
		if c, err := st.Load(ref); err == nil {
			return c, nil
		}
	}
	all, err := st.List()
	if err != nil {
		return nil, err
	}
	pick := func(match func(*Operation) bool) ([]*Operation, []string) {
		var hits []*Operation
		var ids []string
		for _, c := range all {
			if match(c) {
				hits = append(hits, c)
				ids = append(ids, c.ID)
			}
		}
		return hits, ids
	}
	for _, match := range []func(*Operation) bool{
		func(c *Operation) bool { return strings.HasPrefix(c.ID, ref) },
		func(c *Operation) bool { return c.Name != "" && strings.EqualFold(c.Name, ref) },
	} {
		hits, ids := pick(match)
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		default:
			return nil, fmt.Errorf("%w %q matches %d operations: %s", ErrAmbiguous, ref, len(hits), strings.Join(ids, ", "))
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrNotFound, ref)
}

func read(p string) (*Operation, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(p))
	}
	if err != nil {
		return nil, fmt.Errorf("operation: read %s: %w", p, err)
	}
	var c Operation
	if err := json.Unmarshal(b, &c); err != nil || !IsID(c.ID) {
		if err == nil {
			err = fmt.Errorf("missing or malformed id %q", c.ID)
		}
		if q, qerr := store.QuarantineCorrupt(p); qerr == nil {
			log.Errorf("operation: corrupt %s quarantined to %s: %v", p, q, err)
		} else {
			log.Errorf("operation: corrupt %s (quarantine failed: %v): %v", p, qerr, err)
		}
		return nil, fmt.Errorf("%w: %s was corrupt and is quarantined", ErrNotFound, filepath.Base(p))
	}
	if c.Stages == nil {
		c.Stages = []Stage{}
	}
	return &c, nil
}

func write(p string, c *Operation) error {
	c.SchemaVersion = CurrentSchemaVersion
	c.Bound()
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("operation: encode %s: %w", c.ID, err)
	}
	return store.WriteAtomic(p, b, 0o600)
}
