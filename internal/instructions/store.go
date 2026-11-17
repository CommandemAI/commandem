package instructions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Paths are the on-disk locations. DefaultPaths resolves under the support
// directory; tests pass a private root.
type Paths struct {
	Store     string // instruction_fingerprints.json
	Changes   string // instruction_changes.jsonl
	Snapshots string // instruction_snapshots/
}

// DefaultPaths resolves the paths under the support directory.
func DefaultPaths() Paths { return PathsIn(support.Dir()) }

// PathsIn builds the paths under dir.
func PathsIn(dir string) Paths {
	if dir == "" {
		return Paths{}
	}
	return Paths{
		Store:     filepath.Join(dir, "instruction_fingerprints.json"),
		Changes:   filepath.Join(dir, "instruction_changes.jsonl"),
		Snapshots: filepath.Join(dir, "instruction_snapshots"),
	}
}

// StoreFile is the persisted fingerprint store.
type StoreFile struct {
	SchemaVersion int                     `json:"schema_version"`
	Files         map[string]*Fingerprint `json:"files"`
	// ProjectSeen is when Commandem first saw each project (fresh-clone rule).
	ProjectSeen map[string]time.Time `json:"project_seen,omitempty"`
	// Accepted maps an event id to when the owner accepted it.
	Accepted map[string]time.Time `json:"accepted,omitempty"`
	// Trusted lists paths the owner marked as their own (`instructions trust`).
	Trusted map[string]time.Time `json:"trusted,omitempty"`
}

// ErrNewerSchema is returned when the store was written by a newer Commandem.
var ErrNewerSchema = errors.New("instruction fingerprint store has a newer schema than this build understands")

func newStoreFile() *StoreFile {
	return &StoreFile{SchemaVersion: SchemaVersion, Files: map[string]*Fingerprint{},
		ProjectSeen: map[string]time.Time{}, Accepted: map[string]time.Time{}, Trusted: map[string]time.Time{}}
}

// LoadStore reads the store. A missing file is empty; a corrupt file is
// quarantined to <name>.corrupt and read as empty; a newer schema is refused.
func LoadStore(p Paths) (*StoreFile, error) {
	data, err := os.ReadFile(p.Store)
	if errors.Is(err, os.ErrNotExist) {
		return newStoreFile(), nil
	}
	if err != nil {
		return nil, err
	}
	sf := newStoreFile()
	if jerr := json.Unmarshal(data, sf); jerr != nil {
		if _, qerr := store.QuarantineCorrupt(p.Store); qerr != nil {
			return nil, fmt.Errorf("quarantine corrupt %s: %w", p.Store, qerr)
		}
		return newStoreFile(), nil
	}
	if sf.SchemaVersion > SchemaVersion {
		return nil, ErrNewerSchema
	}
	sf.SchemaVersion = SchemaVersion
	if sf.Files == nil {
		sf.Files = map[string]*Fingerprint{}
	}
	if sf.ProjectSeen == nil {
		sf.ProjectSeen = map[string]time.Time{}
	}
	if sf.Accepted == nil {
		sf.Accepted = map[string]time.Time{}
	}
	if sf.Trusted == nil {
		sf.Trusted = map[string]time.Time{}
	}
	return sf, nil
}

// SaveStore writes the store atomically (0600) and prunes snapshots that no
// fingerprint references.
func SaveStore(p Paths, sf *StoreFile) error {
	sf.SchemaVersion = SchemaVersion
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(p.Store, data, 0o600); err != nil {
		return err
	}
	pruneSnapshots(p, sf)
	return nil
}

func pruneSnapshots(p Paths, sf *StoreFile) {
	ents, err := os.ReadDir(p.Snapshots)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	for _, f := range sf.Files {
		keep[f.SHA256] = true
	}
	for _, e := range ents {
		if !keep[e.Name()] {
			_ = os.Remove(filepath.Join(p.Snapshots, e.Name()))
		}
	}
}

const snapshotCap = 64 << 10

func writeSnapshot(p Paths, sha string, data []byte) {
	if sha == "" {
		return
	}
	if len(data) > snapshotCap {
		data = data[:snapshotCap]
	}
	// Unconditional redaction: COMMANDEM_NO_REDACT must not weaken stored data.
	_ = store.WriteAtomic(filepath.Join(p.Snapshots, sha), []byte(redact(string(data))), 0o600)
}

func readSnapshot(p Paths, sha string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(p.Snapshots, sha))
	if err != nil {
		return "", false
	}
	return string(b), true
}
