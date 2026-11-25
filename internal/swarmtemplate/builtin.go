package swarmtemplate

import (
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Built-in squadron templates ship inside the binary. They are read-only:
// no user command writes or removes them. A user template with the same name
// shadows the built-in (the user's wins, and ls says so); removing the user's
// copy makes the built-in visible again.

//go:embed builtin/*.toml
var builtinFS embed.FS

// Builtin is one shipped template: parsed, with its exact bytes and a
// version-1 identity whose revision is the SHA-256 of those bytes.
type Builtin struct {
	Template *Template
	Version  Version
	Raw      []byte
}

// Builtins returns the shipped templates sorted by name. A shipped file that
// fails to parse is an error (a build defect, caught by tests).
func Builtins() ([]Builtin, error) {
	entries, err := builtinFS.ReadDir("builtin")
	if err != nil {
		return nil, err
	}
	var out []Builtin
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".toml") {
			continue
		}
		raw, err := builtinFS.ReadFile("builtin/" + e.Name())
		if err != nil {
			return nil, err
		}
		t, err := Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("built-in template %s: %w", e.Name(), err)
		}
		if t.Name+".toml" != e.Name() {
			return nil, fmt.Errorf("built-in template file %s declares name %q", e.Name(), t.Name)
		}
		v := Version{Name: t.Name, Version: 1, Revision: fmt.Sprintf("%x", sha256.Sum256(raw)), SavedAt: time.Time{}}
		t.source = &v
		out = append(out, Builtin{Template: t, Version: v, Raw: raw})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Template.Name < out[j].Template.Name })
	return out, nil
}

// IsBuiltin reports whether name is a shipped template name.
func IsBuiltin(name string) bool {
	b, err := Builtins()
	if err != nil {
		return false
	}
	for _, x := range b {
		if x.Template.Name == name {
			return true
		}
	}
	return false
}

func lookupBuiltin(name string) (Builtin, bool) {
	b, err := Builtins()
	if err != nil {
		return Builtin{}, false
	}
	for _, x := range b {
		if x.Template.Name == name {
			return x, true
		}
	}
	return Builtin{}, false
}

// userDirExists reports whether the user store holds any directory for name.
func (s *Store) userDirExists(name string) bool {
	if validateName(name) != nil {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.dir, name))
	return err == nil
}

// LoadReadOnlyOrBuiltin loads the user's template when one exists (it shadows
// the built-in), else the shipped one (version 0 or 1 only).
func (s *Store) LoadReadOnlyOrBuiltin(name string, version int) (*Template, Version, []byte, error) {
	if !s.userDirExists(name) {
		if b, ok := lookupBuiltin(name); ok && (version == 0 || version == 1) {
			return b.Template, b.Version, b.Raw, nil
		}
	}
	return s.LoadReadOnly(name, version)
}

// HistoryReadOnlyOrBuiltin is HistoryReadOnly with the built-in fallback.
func (s *Store) HistoryReadOnlyOrBuiltin(name string) ([]Version, []VersionProblem, error) {
	if !s.userDirExists(name) {
		if b, ok := lookupBuiltin(name); ok {
			return []Version{b.Version}, []VersionProblem{}, nil
		}
	}
	return s.HistoryReadOnly(name)
}

// ListReadOnlyWithBuiltins lists user templates and shipped ones, one row per
// name, sorted. A shipped row has Builtin set. A user template that shares a
// built-in's name wins the row and carries ShadowsBuiltin.
func (s *Store) ListReadOnlyWithBuiltins() ([]Summary, error) {
	rows, err := s.ListReadOnly()
	if err != nil {
		return nil, err
	}
	builtins, err := Builtins()
	if err != nil {
		return nil, err
	}
	have := map[string]int{}
	for i, r := range rows {
		have[r.Name] = i
	}
	for _, b := range builtins {
		if i, ok := have[b.Template.Name]; ok {
			rows[i].ShadowsBuiltin = true
			continue
		}
		rows = append(rows, Summary{Name: b.Template.Name, Description: b.Template.Description, Latest: b.Version, Builtin: true})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows, nil
}

// ErrBuiltinRemove is returned when asked to remove a template that exists
// only as a shipped built-in.
var ErrBuiltinRemove = errors.New("is a built-in template and cannot be removed; save a template with the same name to shadow it")
