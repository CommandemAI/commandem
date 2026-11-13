package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Which persona slugs have resolved from a PROJECT definition. If a slug that
// did resolve from the project is later missing, falling back to the built-in
// template of the same name would silently swap in different instructions and
// wider tools under the same persona name (the project file is agent-writable,
// so deleting it is as easy as breaking it). The record holds only
// "<dir>|<slug>" keys, never persona text.
func projectPersonaRecordPath() string { return support.Path("chat_persona_projects.json") }

func projectPersonaKey(dir, slug string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return filepath.Clean(dir) + "|" + slug
}

func readProjectPersonaRecord() map[string]bool {
	m := map[string]bool{}
	if b, err := os.ReadFile(projectPersonaRecordPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// noteProjectPersona records that slug resolved from dir's project definition.
func noteProjectPersona(dir, slug string) {
	m := readProjectPersonaRecord()
	k := projectPersonaKey(dir, slug)
	if m[k] {
		return
	}
	m[k] = true
	if b, err := json.Marshal(m); err == nil {
		_ = store.WriteAtomic(projectPersonaRecordPath(), b, 0o600)
	}
}

func wasProjectPersona(dir, slug string) bool {
	return readProjectPersonaRecord()[projectPersonaKey(dir, slug)]
}
