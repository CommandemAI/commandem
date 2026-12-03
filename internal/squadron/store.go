package squadron

import (
	"bytes"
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
	if s.Handle == "" {
		s.Handle = UniqueHandle(Slug(s.Title), st.openHandles(s.ID))
	}
	release, err := store.Lock(p)
	if err != nil {
		return err
	}
	defer release()
	if _, err := os.Stat(p); err == nil {
		return fmt.Errorf("%w: %s", ErrExists, s.ID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return write(p, s, nil)
}

// Load reads one record and restamps older records when their lock is free.
// A corrupt file is quarantined to <id>.json.corrupt and
// reported as ErrNotFound (read as empty), never returned for a caller to save
// over. A newer-schema record reads fine; only writes are refused.
func (st *Store) Load(id string) (*Squadron, error) {
	p, err := st.path(id)
	if err != nil {
		return nil, err
	}
	sq, err := read(p)
	if err != nil {
		return nil, err
	}
	return st.prepare(sq), nil
}

// prepare handles the two read migrations allowed on the writable store.
// A busy writer can defer restamping to the next read.
func (st *Store) prepare(sq *Squadron) *Squadron {
	if sq.SchemaVersion < CurrentSchemaVersion {
		if updated, err := st.restamp(sq.ID); err == nil {
			sq = updated
		}
	}
	if sq.Handle == "" {
		sq = st.backfill(sq)
	}
	return sq
}

func (st *Store) restamp(id string) (*Squadron, error) {
	p, err := st.path(id)
	if err != nil {
		return nil, err
	}
	release, ok, err := store.TryLock(p)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrStoreBusy
	}
	defer release()

	sq, raw, err := readRecord(p)
	if err != nil || sq.SchemaVersion >= CurrentSchemaVersion {
		return sq, err
	}
	// Restamping changes only the stamp. The regular writer applies bounds
	// and known field changes, so it is deliberately avoided here.
	var record map[string]json.RawMessage
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, err
	}
	record["schema_version"] = json.RawMessage(fmt.Sprint(CurrentSchemaVersion))
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := store.WriteAtomic(p, encoded, 0o600); err != nil {
		return nil, err
	}
	sq.SchemaVersion = CurrentSchemaVersion
	return sq, nil
}

// openHandles is the set of handles held by open squadrons other than except.
func (st *Store) openHandles(except string) map[string]bool {
	taken := map[string]bool{}
	for _, o := range st.listRaw() {
		if o.ID != except && !o.Closed() && o.Handle != "" {
			taken[o.Handle] = true
		}
	}
	return taken
}

// OpenHandles is openHandles for callers renaming a squadron.
func (st *Store) OpenHandles(except string) map[string]bool { return st.openHandles(except) }

// backfill gives a record read without a handle one, stores it, and returns the
// updated record. Failing to store (a newer schema, a read-only file) leaves the
// record as read; it is retried on the next read.
func (st *Store) backfill(sq *Squadron) *Squadron {
	taken := st.openHandles(sq.ID)
	if sq.Closed() {
		// A closed squadron may reuse a handle, but prefer a free one.
		for _, o := range st.listRaw() {
			if o.ID != sq.ID && o.Handle != "" {
				taken[o.Handle] = true
			}
		}
	}
	h := UniqueHandle(Slug(sq.Title), taken)
	err := st.Update(sq.ID, func(s *Squadron) error {
		if s.Handle != "" {
			return ErrSkipWrite
		}
		s.Handle = h
		return nil
	})
	if err != nil {
		return sq
	}
	if fresh, rerr := read(filepath.Join(st.dir, sq.ID+".json")); rerr == nil {
		return fresh
	}
	sq.Handle = h
	return sq
}

// Update runs fn against the freshly reloaded record under its lock and writes
// it back atomically. It refuses (ErrNewerSchema) to rewrite a record a newer
// commandem wrote, and writes nothing when fn returns an error. fn may return
// ErrSkipWrite to leave the file untouched with no error.
func (st *Store) Update(id string, fn func(*Squadron) error) error {
	return st.updateRecord(id, func(s *Squadron, _ []byte) error { return fn(s) }, false)
}

// ErrStoreBusy means a best-effort mutation was skipped without waiting.
var ErrStoreBusy = errors.New("squadron record is locked by another writer")

// TryUpdate uses the same atomic update as Update but never waits for its lock.
func (st *Store) TryUpdate(id string, fn func(*Squadron) error) error {
	return st.updateRecord(id, func(s *Squadron, _ []byte) error { return fn(s) }, true)
}

func (st *Store) updateRecord(id string, fn func(*Squadron, []byte) error, nonblocking bool) error {
	p, err := st.path(id)
	if err != nil {
		return err
	}
	mutate := func() error {
		s, prior, err := readRecord(p)
		if err != nil {
			return err
		}
		if s.SchemaVersion > CurrentSchemaVersion {
			return fmt.Errorf("%w (v%d > v%d): refusing to rewrite %s; run `commandem update`",
				ErrNewerSchema, s.SchemaVersion, CurrentSchemaVersion, id)
		}
		if err := fn(s, prior); err != nil {
			if errors.Is(err, ErrSkipWrite) {
				return nil
			}
			return err
		}
		return write(p, s, prior)
	}
	if nonblocking {
		release, ok, err := store.TryLock(p)
		if err != nil {
			return err
		}
		if !ok {
			return ErrStoreBusy
		}
		defer release()
		return mutate()
	}
	release, err := store.Lock(p)
	if err != nil {
		return err
	}
	defer release()
	return mutate()
}

// ErrSkipWrite is returned by an Update callback to skip persisting.
var ErrSkipWrite = errNoChange

// List returns every readable record, newest first, restamping older records
// when their locks are free. Corrupt files are
// quarantined and skipped; a missing directory is empty.
func (st *Store) List() ([]*Squadron, error) {
	out, err := st.listAll()
	if err != nil {
		return nil, err
	}
	// Backfill oldest first so the earliest squadron keeps the plain handle.
	for i := len(out) - 1; i >= 0; i-- {
		out[i] = st.prepare(out[i])
	}
	return out, nil
}

func (st *Store) listRaw() []*Squadron {
	out, _ := st.listAll()
	return out
}

func (st *Store) listAll() ([]*Squadron, error) {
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

// Resolve finds a record by reference, the way projects resolve: exact first
// (id, handle or name), then a unique prefix, then a unique substring (of the
// handle or name). More than one match at a tier is refused, listing the
// candidates.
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
	return resolveFrom(ref, all)
}

// ResolveID is Resolve for a hot path that must not wait on a lock: it reads
// the records without the handle backfill or quarantine List does, so it never
// writes. A record that has no handle yet still matches by id, name or title.
func (st *Store) ResolveID(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if IsID(ref) {
		return ref, nil
	}
	if ref == "" {
		return "", fmt.Errorf("%w: empty reference", ErrNotFound)
	}
	all, _, err := st.ListReadOnly()
	if err != nil {
		return "", err
	}
	sq, err := resolveFrom(ref, all)
	if err != nil {
		return "", err
	}
	return sq.ID, nil
}

func resolveFrom(ref string, all []*Squadron) (*Squadron, error) {
	low := strings.ToLower(ref)
	tiers := []func(s *Squadron) bool{
		func(s *Squadron) bool {
			return s.ID == ref || strings.ToLower(s.Handle) == low || strings.ToLower(s.Title) == low
		},
		func(s *Squadron) bool {
			return strings.HasPrefix(s.ID, ref) || strings.HasPrefix(strings.ToLower(s.Handle), low) ||
				strings.HasPrefix(strings.ToLower(s.Title), low)
		},
		func(s *Squadron) bool {
			return strings.Contains(strings.ToLower(s.Handle), low) || strings.Contains(strings.ToLower(s.Title), low)
		},
	}
	for ti, match := range tiers {
		var hits []*Squadron
		for _, s := range all {
			if match(s) {
				hits = append(hits, s)
			}
		}
		if ti == 0 && len(hits) > 1 {
			// A closed squadron may share a name with the open one: the open one wins.
			var open []*Squadron
			for _, h := range hits {
				if !h.Closed() {
					open = append(open, h)
				}
			}
			if len(open) == 1 {
				hits = open
			}
		}
		switch len(hits) {
		case 0:
			continue
		case 1:
			return hits[0], nil
		}
		return nil, fmt.Errorf("%w %q matches %d squadrons: %s", ErrAmbiguous, ref, len(hits), candidateList(hits))
	}
	return nil, fmt.Errorf("%w: %q", ErrNotFound, ref)
}

func read(p string) (*Squadron, error) {
	sq, _, err := readRecord(p)
	return sq, err
}

// readRecord provides the original object to locked writers so future fields
// can survive a read-modify-write without appearing in the typed view.
func readRecord(p string) (*Squadron, []byte, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w: %s", ErrNotFound, filepath.Base(p))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("squadron: read %s: %w", p, err)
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
		return nil, nil, fmt.Errorf("%w: %s was corrupt and is quarantined", ErrNotFound, filepath.Base(p))
	}
	if s.Members == nil {
		s.Members = []Member{}
	}
	return &s, b, nil
}

func write(p string, s *Squadron, prior []byte) error {
	s.SchemaVersion = CurrentSchemaVersion
	s.Bound()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("squadron: encode %s: %w", s.ID, err)
	}
	if len(prior) > 0 {
		merged, err := preserveRecordFields(prior, b)
		if err != nil {
			return fmt.Errorf("squadron: retain record fields for %s: %w", s.ID, err)
		}
		var indented bytes.Buffer
		if err := json.Indent(&indented, merged, "", "  "); err != nil {
			return fmt.Errorf("squadron: indent %s: %w", s.ID, err)
		}
		b = indented.Bytes()
	}
	return store.WriteAtomic(p, b, 0o600)
}
