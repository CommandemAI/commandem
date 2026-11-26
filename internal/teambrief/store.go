package teambrief

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// StoredSchemaVersion is the schema of one stored Orders file. Additive only.
const StoredSchemaVersion = 1

// ErrNotFound means no stored Orders carry the id (a corrupt file, once
// quarantined, reads the same way).
var ErrNotFound = errors.New("teambrief: no stored Orders with that id")

// ErrNewerSchema means a stored file was written by a newer Commandem; this
// build reads it but never rewrites it.
var ErrNewerSchema = errors.New("teambrief: stored Orders have a newer schema; not rewriting")

var idPattern = regexp.MustCompile(`^tb-[0-9a-f]{12}$`)

// IsID reports whether s has the shape of an Orders id.
func IsID(s string) bool { return idPattern.MatchString(s) }

// Stored is one delivered Orders text. The text is the exact bytes a lane
// received; its hash is the id, so a receipt can prove what a lane got.
type Stored struct {
	SchemaVersion int    `json:"schema_version"`
	ID            string `json:"id"`
	CreatedAt     string `json:"created_at"`
	Text          string `json:"text"`
	// Project and Worker say who the text was delivered to (additive,
	// informational; the same text may reach several workers).
	Project string `json:"project,omitempty"`
	Worker  string `json:"worker,omitempty"`
}

// Store keeps delivered Orders under <dir>/<id>.json, one file per id (the id
// is the hash of the text, so identical text shares one file).
type Store struct{ dir string }

// NewStore returns a store rooted at dir (normally <support>/team_briefs).
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

// Save records text as delivered to project/worker and returns its id. The
// text must carry a verifying id. An existing valid file is kept as is; a
// newer-schema file is never rewritten (ErrNewerSchema, nothing changes); a
// corrupt file is quarantined to <name>.corrupt and replaced.
func (s *Store) Save(text, project, worker string, now time.Time) (string, error) {
	id, ok := TextID(text)
	if !ok {
		return "", fmt.Errorf("teambrief: text does not carry a verifying id")
	}
	p := s.path(id)
	if b, err := os.ReadFile(p); err == nil {
		var cur Stored
		if json.Unmarshal(b, &cur) == nil && cur.ID == id {
			if cur.SchemaVersion > StoredSchemaVersion {
				return id, ErrNewerSchema
			}
			if cur.Text == text {
				return id, nil
			}
		}
		if _, err := store.QuarantineCorrupt(p); err != nil {
			return "", err
		}
	}
	b, err := json.MarshalIndent(Stored{SchemaVersion: StoredSchemaVersion, ID: id,
		CreatedAt: now.UTC().Format(time.RFC3339), Text: text, Project: project, Worker: worker}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := store.WriteAtomic(p, append(b, '\n'), 0o600); err != nil {
		return "", err
	}
	return id, nil
}

// Load returns the stored Orders for id. A corrupt file is quarantined and
// reads as ErrNotFound.
func (s *Store) Load(id string) (*Stored, error) {
	if !IsID(id) {
		return nil, fmt.Errorf("teambrief: %q is not an Orders id (tb- and 12 hex digits)", id)
	}
	p := s.path(id)
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var st Stored
	if json.Unmarshal(b, &st) != nil || st.ID != id {
		_, _ = store.QuarantineCorrupt(p)
		return nil, ErrNotFound
	}
	return &st, nil
}

// List returns every readable stored Orders, newest first. It never writes:
// an unreadable file is counted in skipped, not quarantined.
func (s *Store) List() (out []Stored, skipped int, err error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") || !IsID(strings.TrimSuffix(name, ".json")) {
			continue
		}
		b, rerr := os.ReadFile(filepath.Join(s.dir, name))
		var st Stored
		if rerr != nil || json.Unmarshal(b, &st) != nil || st.ID != strings.TrimSuffix(name, ".json") {
			skipped++
			continue
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, skipped, nil
}
