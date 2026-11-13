package main

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// The CLI health notification fires once per CHANGE of the drift set, never
// for an unchanged state (owner rule, 2026-11-12: the daily job sent the same
// "codex 0.167.0 -> 0.167.2; gemini ..." text about five times a day).
// Items are the exact drift strings, so a new latest version is a new item.
// A resolved item notifies nothing (quiet), and the stored set shrinks so a
// later recurrence counts as new.

const cliHealthNotifiedSchema = 1

type cliHealthNotifiedFile struct {
	SchemaVersion int       `json:"schema_version"`
	Items         []string  `json:"items"`
	NotifiedAt    time.Time `json:"notified_at"`
}

// cliHealthStatePath is a var so tests can isolate it.
var cliHealthStatePath = func() string { return support.Path("cli_health_notified.json") }

// readCLIHealthNotified returns the last notified set. A missing file is an
// empty set; a corrupt or newer-schema file is quarantined (corrupt only) and
// read as empty, so the next drift notifies once.
func readCLIHealthNotified(path string) []string {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f cliHealthNotifiedFile
	if err := json.Unmarshal(data, &f); err != nil {
		_, _ = store.QuarantineCorrupt(path)
		return nil
	}
	return f.Items
}

func writeCLIHealthNotified(path string, items []string) {
	if path == "" {
		return
	}
	sorted := append([]string(nil), items...)
	sort.Strings(sorted)
	data, err := json.Marshal(cliHealthNotifiedFile{SchemaVersion: cliHealthNotifiedSchema, Items: sorted, NotifiedAt: time.Now().UTC()})
	if err != nil {
		return
	}
	if err := store.WriteAtomic(path, data, 0o600); err != nil && !errors.Is(err, support.ErrTestWritesRealSupportDir) {
		// Best effort: a failed write only risks one repeat notification.
		return
	}
}

// cliHealthHasNewItem reports whether current holds any item absent from last.
func cliHealthHasNewItem(last, current []string) bool {
	seen := make(map[string]bool, len(last))
	for _, item := range last {
		seen[item] = true
	}
	for _, item := range current {
		if !seen[item] {
			return true
		}
	}
	return false
}
