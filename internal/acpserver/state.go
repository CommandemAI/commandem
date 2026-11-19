package acpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// StateSchema is the acp_serve.json schema version. The file evolves additively.
const StateSchema = 1

// State is the saved answers for editor sessions. The zero value is the
// default: ask before registering, editor buffers on.
type State struct {
	SchemaVersion    int      `json:"schema_version"`
	AutoRegister     bool     `json:"auto_register_folders,omitempty"`
	EditorBuffersOff bool     `json:"editor_buffers_off,omitempty"`
	DeclinedFolders  []string `json:"declined_folders,omitempty"`
}

// Declined reports whether the owner already said no for this folder.
func (s State) Declined(dir string) bool {
	for _, d := range s.DeclinedFolders {
		if d == dir {
			return true
		}
	}
	return false
}

// AddDeclined remembers a "no" so it is never asked again.
func (s *State) AddDeclined(dir string) {
	if !s.Declined(dir) {
		s.DeclinedFolders = append(s.DeclinedFolders, dir)
	}
}

// FilePrefs stores State in a JSON file. A corrupt file is quarantined to
// <name>.corrupt and read as defaults; a file from a newer schema is never
// rewritten.
type FilePrefs struct {
	Path string
	mu   sync.Mutex
}

// DefaultPrefs is the support-dir store.
func DefaultPrefs() *FilePrefs { return &FilePrefs{Path: support.Path("acp_serve.json")} }

func (f *FilePrefs) Load() State {
	st, _ := f.load()
	return st
}

func (f *FilePrefs) load() (State, bool) {
	b, err := os.ReadFile(f.Path)
	if err != nil {
		return State{}, true
	}
	var st State
	if json.Unmarshal(b, &st) != nil {
		_ = os.Rename(f.Path, f.Path+".corrupt")
		return State{}, true
	}
	return st, st.SchemaVersion <= StateSchema
}

func (f *FilePrefs) Save(st State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.load(); !ok {
		return os.ErrInvalid // newer schema: do not rewrite
	}
	st.SchemaVersion = StateSchema
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(f.Path, append(b, '\n'), 0o600)
}
