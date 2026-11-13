package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// Which persona slugs have resolved from a PROJECT definition. If a slug that
// did resolve from the project is later missing, falling back to the built-in
// template of the same name would silently swap in different instructions and
// wider tools under the same persona name (the project file is agent-writable,
// so deleting it is as easy as breaking it). The record holds only
// "<repo>|<slug>" keys, never persona text. The key is the repository's PRIMARY
// checkout, so a fresh worktree or workbench of the same repo shares it.
func projectPersonaRecordPath() string { return support.Path("chat_persona_projects.json") }

func projectPersonaKey(dir, slug string) string {
	if primary, err := workbench.PrimaryDir(dir); err == nil && primary != "" {
		dir = primary
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	return filepath.Clean(dir) + "|" + slug
}

// readProjectPersonaRecord reads the record. A corrupt file is quarantined to
// <name>.corrupt and read as empty (never overwritten in place).
func readProjectPersonaRecord() map[string]bool {
	m := map[string]bool{}
	path := projectPersonaRecordPath()
	b, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	if json.Unmarshal(b, &m) != nil {
		_, _ = store.QuarantineCorrupt(path)
		return map[string]bool{}
	}
	return m
}

// noteProjectPersona records that slug resolved from dir's project definition,
// as a locked read-modify-write so two chat starts cannot lose each other's key.
func noteProjectPersona(dir, slug string) {
	path := projectPersonaRecordPath()
	release, err := store.Lock(path)
	if err != nil {
		return
	}
	defer release()
	m := readProjectPersonaRecord()
	k := projectPersonaKey(dir, slug)
	if m[k] {
		return
	}
	m[k] = true
	if b, err := json.Marshal(m); err == nil {
		_ = store.WriteAtomic(path, b, 0o600)
	}
}

func wasProjectPersona(dir, slug string) bool {
	return readProjectPersonaRecord()[projectPersonaKey(dir, slug)]
}
